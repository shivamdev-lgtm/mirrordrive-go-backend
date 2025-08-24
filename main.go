package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/shivamdev-lgtm/go-mirror/handlers"
	middleware "github.com/shivamdev-lgtm/go-mirror/middlewares"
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

	router := gin.Default()

	api := router.Group("/api")

	api.GET("/ping", handlers.HealthHandler)

	private := api.Use(middleware.CheckJWT(ctx, issuer, audience))

	private.GET("/private", handlers.SamplePrivateHandler)

	slog.InfoContext(ctx, "Server listening on http://localhost:3000")
	if err := http.ListenAndServe("0.0.0.0:3000", router); err != nil {
		slog.ErrorContext(ctx, "There was an error with the http server", slog.Any("error", err.Error()))
	}
}
