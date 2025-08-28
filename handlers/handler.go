package handlers

import (
	"net/http"

	jwtmiddleware "github.com/auth0/go-jwt-middleware/v2"
	"github.com/auth0/go-jwt-middleware/v2/validator"
	"github.com/gin-gonic/gin"
	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/services"
	"github.com/shivamdev-lgtm/go-mirror/uploaders"
)

type RequestHandler struct {
	cacheService      services.CacheService
	aria2Downloader   downloaders.Downloader
	uploader          uploaders.Uploader
	dbService         services.Service
	auth0WebhookToken string
}

func NewRequestHandler(cacheService services.CacheService, aria2Downloader downloaders.Downloader, uploader uploaders.Uploader, dbService services.Service, auth0WebhookToken string) *RequestHandler {
	return &RequestHandler{
		cacheService:      cacheService,
		aria2Downloader:   aria2Downloader,
		uploader:          uploader,
		dbService:         dbService,
		auth0WebhookToken: auth0WebhookToken,
	}
}

func (h *RequestHandler) getAuthenticatedUserID(ctx *gin.Context) (string, error) {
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
