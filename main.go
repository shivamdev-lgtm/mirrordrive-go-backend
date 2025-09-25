package main

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/handlers"
	"github.com/shivamdev-lgtm/go-mirror/infrastructure"
	middleware "github.com/shivamdev-lgtm/go-mirror/middlewares"
	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/shivamdev-lgtm/go-mirror/router"
	"github.com/shivamdev-lgtm/go-mirror/services"
	"github.com/shivamdev-lgtm/go-mirror/smtpclient"
	"github.com/shivamdev-lgtm/go-mirror/uploaders"
	"github.com/shivamdev-lgtm/go-mirror/utils"
	"github.com/shivamdev-lgtm/go-mirror/worker"
	"github.com/siku2/arigo"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"google.golang.org/api/drive/v3"

	"github.com/newrelic/go-agent/v3/integrations/logcontext-v2/logWriter"
	nrgin "github.com/newrelic/go-agent/v3/integrations/nrgin"
	"github.com/newrelic/go-agent/v3/newrelic"
)

var (
	ctx = context.Background()
)

func newDriveClient(ctx context.Context, serviceAccountKeyPath string) (*http.Client, error) {
	// Read service account JSON key file
	data, err := os.ReadFile(serviceAccountKeyPath)
	if err != nil {
		return nil, err
	}

	creds, err := google.CredentialsFromJSON(ctx, data, drive.DriveScope) // or drive.DriveScope if you need full access

	if err != nil {
		return nil, err
	}

	return oauth2.NewClient(ctx, creds.TokenSource), nil
}

func main() {

	// Ensure yt-dlp and it's dependencies are installed
	// ytdlp.MustInstall(ctx, nil)

	var newRelicApp *newrelic.Application
	env := models.Environment(os.Getenv("ENV"))
	switch env {
	case "", models.DevelopmentEnvironment:
		logger := slog.New(
			slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
				Level: slog.LevelDebug,
			}),
		)

		slog.SetDefault(logger)

		if err := godotenv.Load(".env.local"); err != nil {
			slog.Warn("Error loading .env file")
		}
	case models.ProductionEnvironment:
		newRelicAppName := os.Getenv("NEW_RELIC_APP_NAME")
		newRelicLicenseKey := os.Getenv("NEW_RELIC_LICENSE_KEY")

		var err error
		newRelicApp, err = newrelic.NewApplication(
			newrelic.ConfigAppName(newRelicAppName),
			newrelic.ConfigLicense(newRelicLicenseKey),
			newrelic.ConfigAppLogForwardingEnabled(true),
		)
		if err != nil {
			slog.ErrorContext(ctx, "Could not initialize New Relic", slog.Any("error", err.Error()))
			return
		}

		writer := logWriter.New(os.Stdout, newRelicApp)
		logger := slog.New(
			slog.NewJSONHandler(&writer, &slog.HandlerOptions{
				Level: slog.LevelDebug,
			}),
		)

		slog.SetDefault(logger)
	}

	issuer := os.Getenv("AUTH0_DOMAIN") // must be like: https://TENANT_NAME.auth0.com/
	audience := []string{os.Getenv("AUTH0_AUDIENCE")}
	aria2cJSONRPC := os.Getenv("ARIA2C_JSONRPC_ENDPOINT")
	redisURL := os.Getenv("REDIS_URL")
	redisPassword := os.Getenv("REDIS_PASSWORD")
	port := os.Getenv("PORT")
	auth0WebhookToken := os.Getenv("AUTH0_SECRET_TOKEN")
	rootDownloadDir := os.Getenv("DOWNLOAD_DIR")
	rootDriveFolderID := os.Getenv("GOOGLE_DRIVE_ROOT_FOLDER_ID")

	frontendBaseURL := os.Getenv("FRONTEND_BASE_URL")
	appName := os.Getenv("APP_NAME")
	supportEmail := os.Getenv("SUPPORT_EMAIL_ID")
	smtpHost := os.Getenv("SMTP_HOST")
	smtpPort, err := strconv.Atoi(os.Getenv("SMTP_PORT"))
	if err != nil {
		slog.ErrorContext(ctx, "Error parsing SMTP_PORT", slog.Any("error", err.Error()))
		return
	}
	smtpUsername := os.Getenv("SMTP_USERNAME")
	smtpPassword := os.Getenv("SMTP_PASSWORD")
	smtpFromEmail := os.Getenv("SMTP_FROM_EMAIL")

	razorPayKeyID := os.Getenv("RAZORPAY_KEY_ID")
	razorPayKeySecret := os.Getenv("RAZORPAY_KEY_SECRET")
	razorPayWebhookSecret := os.Getenv("RAZORPAY_WEBHOOK_SECRET")

	// Validate SMTP configuration
	if smtpHost == "" || smtpPort == 0 {
		slog.ErrorContext(ctx, "SMTP configuration is incomplete. Please set SMTP_HOST, SMTP_PORT, SMTP_USERNAME, and SMTP_PASSWORD environment variables.")
		return
	}

	smtpClient := smtpclient.NewSMTPClient(ctx, smtpHost, smtpPort, smtpUsername, smtpPassword, smtpFromEmail, appName)
	if smtpClient == nil {
		slog.ErrorContext(ctx, "Failed to create SMTP client. Please check SMTP configuration and ensure email templates are available and correct.")
		return
	}

	models.InitValidations(env)

	workerCount, err := strconv.ParseUint(os.Getenv("WORKER_COUNT"), 10, 32)
	if err != nil {
		slog.ErrorContext(ctx, "Error parsing WORKER_COUNT", slog.Any("error", err.Error()))
		return
	}

	aria2cClient, err := arigo.DialContext(ctx, aria2cJSONRPC, "")
	if err != nil {
		slog.ErrorContext(ctx, "There was an error connecting to aria2c", slog.Any("error", err.Error()))
		return
	}

	defer aria2cClient.ForcePauseAll()
	defer aria2cClient.Close()

	ytdlDownloader := downloaders.NewYTDownloader(10*time.Second, rootDownloadDir)

	aria2Downloader := downloaders.NewAria2cDownloader(aria2cClient, rootDownloadDir, uint(3000)) // progress notification every 3 seconds
	downloaderRegistry := worker.NewDownloaderRegistry()
	downloaderRegistry.Register(func(task models.Task) bool {
		return task.FilePath != ""
	}, &aria2Downloader)
	downloaderRegistry.Register(func(task models.Task) bool {
		if utils.IsMagnetLink(task.URL) {
			return false
		}
		return ytdlDownloader.IsSupportedURL(ctx, task.URL)
	}, ytdlDownloader)
	downloaderRegistry.Register(func(task models.Task) bool {
		return true // default fallback
	}, &aria2Downloader)

	rdb := redis.NewClient(&redis.Options{
		Addr:     redisURL,
		Password: redisPassword,
		DB:       0,
	})
	defer rdb.Close()

	cacheService := services.NewRedisCacheService(ctx, rdb)

	// Context for shutdown
	shutDownCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Dialing Postgres and creating DB service
	db, err := sql.Open("postgres", os.Getenv("DATABASE_URL"))
	if err != nil {
		slog.ErrorContext(ctx, "Error connecting to database", slog.Any("error", err.Error()))
		return
	}
	defer db.Close()

	razorpayClient := infrastructure.NewRazorpayPaymentGateway(razorPayKeyID, razorPayKeySecret)
	paymentGatewayRegistry := infrastructure.NewPaymentGatewayRegistry()

	paymentGatewayRegistry.Register(func(gateway models.PaymentGatewayVendor) bool {
		return gateway == models.PGVendorRazorpay
	}, razorpayClient)

	dbSerivce := services.NewMirrorService(db, paymentGatewayRegistry)

	// Mark any tasks that were in-progress as failed (these were interrupted due to server restart/crash)
	// TODO: Implement retries if possible after restart
	taskIDs, err := dbSerivce.MarkStaleTasksAsFailed(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Error marking stale tasks as failed", slog.Any("error", err.Error()))
		return
	}
	cacheService.DeleteStatusKeys(ctx, taskIDs...)
	slog.InfoContext(ctx, "Marked stale tasks as failed", slog.Any("task_ids", taskIDs))

	client, err := newDriveClient(ctx, "credentials.json")
	if err != nil {
		slog.ErrorContext(ctx, "Unable to create Drive client", slog.Any("error", err.Error()))
		return
	}

	uploader, err := uploaders.NewGoogleDriveUploader(ctx, client, 16*1024*1024, rootDriveFolderID, 3) // 16MB chunk size
	if err != nil {
		slog.ErrorContext(ctx, "Unable to create Drive client", slog.Any("error", err.Error()))
		return
	}

	// Start workers
	var wg sync.WaitGroup
	channel := make(chan struct{}, workerCount)
	commonEmailData := models.CommonEmailData{
		AppName:         appName,
		Year:            time.Now().Year(),
		FrontendBaseURL: frontendBaseURL,
		SupportEmail:    supportEmail,
	}

	archiveManager := worker.NewFileArchiveManager(3 * time.Second)

	for i := uint64(1); i <= workerCount; i++ {
		wg.Add(1)
		consumerID := "consumer-" + strconv.FormatUint(i, 10)

		go func(consumerID string) {
			defer wg.Done()
			w := worker.NewTaskWorker(cacheService, dbSerivce, downloaderRegistry, uploader, archiveManager, smtpClient, commonEmailData, 5*time.Second, "mirror_group", consumerID, shutDownCtx, channel)
			w.Start(ctx)
		}(consumerID)
	}

	server := gin.Default()
	if newRelicApp != nil {
		server.Use(nrgin.Middleware(newRelicApp))
	}
	// CORS configuration
	server.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"*"},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Authorization", "Content-Type", "Access-Control-Allow-Origin"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))

	api := server.Group("/api")

	requestHandler := handlers.NewRequestHandler(cacheService, &aria2Downloader, uploader, dbSerivce, auth0WebhookToken, razorPayWebhookSecret)
	r := router.NewRoutes(requestHandler)

	router.AttachRoutes(api, r, middleware.CheckJWT(ctx, issuer, audience))

	// HTTP server with graceful shutdown
	srv := &http.Server{
		Addr:    "0.0.0.0:" + port,
		Handler: server,
	}

	go func() {
		slog.Info("Server listening on PORT:" + port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("HTTP server error", slog.Any("error", err))
			stop()
		}
	}()

	<-shutDownCtx.Done()
	slog.Info("Shutdown signal received")

	// Gracefully shutdown HTTP server
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("HTTP server forced to shutdown", slog.Any("error", err))
	}

	if newRelicApp != nil {
		newRelicApp.Shutdown(5 * time.Second)
	}

	// Wait for workers
	wg.Wait()
	slog.Info("All workers stopped, exiting")
}
