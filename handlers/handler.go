package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"

	jwtmiddleware "github.com/auth0/go-jwt-middleware/v2"
	"github.com/auth0/go-jwt-middleware/v2/validator"
	"github.com/gin-gonic/gin"
	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/services"
	"github.com/shivamdev-lgtm/go-mirror/uploaders"
)

type RequestHandler struct {
	cacheService          services.CacheService
	aria2Downloader       downloaders.Downloader
	uploader              uploaders.Uploader
	dbService             services.Service
	auth0WebhookToken     string
	razorPayWebhookSecret string
}

func NewRequestHandler(cacheService services.CacheService, aria2Downloader downloaders.Downloader, uploader uploaders.Uploader, dbService services.Service, auth0WebhookToken, razorPayWebhookSecret string) *RequestHandler {
	return &RequestHandler{
		cacheService:          cacheService,
		aria2Downloader:       aria2Downloader,
		uploader:              uploader,
		dbService:             dbService,
		auth0WebhookToken:     auth0WebhookToken,
		razorPayWebhookSecret: razorPayWebhookSecret,
	}
}

func (h *RequestHandler) getAuthenticatedUserAuth0ID(ctx *gin.Context) (string, error) {
	claims, ok := ctx.Request.Context().Value(jwtmiddleware.ContextKey{}).(*validator.ValidatedClaims)
	if !ok {
		ctx.AbortWithStatusJSON(
			http.StatusInternalServerError,
			map[string]string{"message": "Failed to get validated JWT claims."},
		)
		return "", http.ErrNoCookie
	}

	return claims.RegisteredClaims.Subject, nil
}

func (h *RequestHandler) getAuthenticatedUserID(ctx *gin.Context) (string, error) {
	auth0ID, err := h.getAuthenticatedUserAuth0ID(ctx)
	if err != nil {
		return "", err
	}

	userID, err := h.dbService.GetUserIDByAuth0ID(ctx, auth0ID)
	if err != nil || userID == "" {
		ctx.AbortWithStatusJSON(
			http.StatusInternalServerError,
			map[string]string{"message": "Failed to get user ID."},
		)
		return "", fmt.Errorf("failed to get user ID")
	}

	return userID, nil
}

func (h *RequestHandler) startSSEConnection(c *gin.Context) {
	// Set headers for SSE
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Flush()
}

// SSE-friendly writer wrapper
func (h *RequestHandler) sseWrite(c *gin.Context, event string, data interface{}) {
	dataBytes, _ := json.Marshal(data)
	fmt.Fprintf(c.Writer, "event: %s\n", event)
	fmt.Fprintf(c.Writer, "data: %s\n\n", dataBytes)
	c.Writer.Flush()
}
