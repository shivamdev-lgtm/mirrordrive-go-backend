package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/handlers"
	middleware "github.com/shivamdev-lgtm/go-mirror/middlewares"
	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/shivamdev-lgtm/go-mirror/router"
	"github.com/shivamdev-lgtm/go-mirror/services"
	"github.com/shivamdev-lgtm/go-mirror/worker"
	"github.com/siku2/arigo"
)

var (
	ctx = context.Background()
)

func main() {
	err := godotenv.Load()
	if err != nil {
		slog.ErrorContext(ctx, "Error loading .env file")
	}

	issuer := os.Getenv("AUTH0_DOMAIN") // must be like: https://TENANT_NAME.auth0.com/
	audience := []string{os.Getenv("AUTH0_AUDIENCE")}
	aria2cJSONRPC := os.Getenv("ARIA2C_JSONRPC_ENDPOINT")
	redisURL := os.Getenv("REDIS_URL")
	redisPassword := os.Getenv("REDIS_PASSWORD")
	workerCount, err := strconv.ParseUint(os.Getenv("WORKER_COUNT"), 10, 32)
	if err != nil {
		slog.ErrorContext(ctx, "Error parsing WORKER_COUNT", slog.Any("error", err.Error()))
		return
	}

	aria2cClient, err := arigo.Dial(aria2cJSONRPC, "")
	if err != nil {
		slog.ErrorContext(ctx, "There was an error connecting to aria2c", slog.Any("error", err.Error()))
		return
	}

	defer aria2cClient.Close()

	aria2Downloader := downloaders.NewAria2cDownloader(&aria2cClient)

	rdb := redis.NewClient(&redis.Options{
		Addr:     redisURL,
		Password: redisPassword,
		DB:       0,
	})
	defer rdb.Close()

	_, err = rdb.XGroupCreateMkStream(ctx, string(models.TaskStream), "mirror_group", "$").Result()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		log.Fatalf("could not create group: %v", err)
	}

	cacheService := services.NewRedisCacheService(rdb)

	// Context for shutdown
	shutDownCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Start workers
	var wg sync.WaitGroup
	for i := uint64(1); i <= workerCount; i++ {
		wg.Add(1)
		consumerID := "consumer-" + strconv.FormatUint(i, 10)

		go func(consumerID string) {
			defer wg.Done()
			w := worker.NewTaskWorker(cacheService, &aria2Downloader, 5*time.Second, "mirror_group", consumerID, shutDownCtx)
			w.Start(ctx)
		}(consumerID)
	}

	server := gin.Default()
	api := server.Group("/api")

	requestHandler := handlers.NewRequestHandler(cacheService)
	r := router.NewRoutes(requestHandler)
	router.AttachRoutes(api, r, middleware.CheckJWT(ctx, issuer, audience))

	// HTTP server with graceful shutdown
	srv := &http.Server{
		Addr:    "0.0.0.0:3000",
		Handler: server,
	}

	go func() {
		slog.Info("Server listening on http://localhost:3000")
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

	// Wait for workers
	wg.Wait()
	slog.Info("All workers stopped, exiting")
}
