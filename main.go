package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/MyAnimeStream/arias/aria2"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/handlers"
	middleware "github.com/shivamdev-lgtm/go-mirror/middlewares"
	"github.com/shivamdev-lgtm/go-mirror/services"
	"github.com/shivamdev-lgtm/go-mirror/worker"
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

	router := gin.Default()

	api := router.Group("/api")

	api.GET("/ping", handlers.HealthHandler)

	private := api.Use(middleware.CheckJWT(ctx, issuer, audience))

	private.GET("/private", handlers.SamplePrivateHandler)

	aria2cClient, err := aria2.Dial(aria2cJSONRPC)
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

	for i := uint64(1); i <= workerCount; i++ {
		go setupWorker(rdb, aria2Downloader, "worker-1", "consumer-"+strconv.FormatUint(i, 10))
	}

	slog.InfoContext(ctx, "Server listening on http://localhost:3000")
	if err := http.ListenAndServe("0.0.0.0:3000", router); err != nil {
		slog.ErrorContext(ctx, "There was an error with the http server", slog.Any("error", err.Error()))
	}
}

func setupWorker(rdb *redis.Client, aria2cDownloader downloaders.Aria2cDownloader, workerID string, consumerID string) {
	cacheService := services.NewRedisCacheService(rdb)

	worker := worker.NewTaskWorker(cacheService, &aria2cDownloader, 5*time.Second, workerID, consumerID)

	worker.Start(ctx)
}
