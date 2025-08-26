package handlers

import (
	"log/slog"
	"net/http"

	jwtmiddleware "github.com/auth0/go-jwt-middleware/v2"
	"github.com/auth0/go-jwt-middleware/v2/validator"
	"github.com/gin-gonic/gin"
)

func (h *RequestHandler) SamplePrivateHandler(ctx *gin.Context) {
	claims, ok := ctx.Request.Context().Value(jwtmiddleware.ContextKey{}).(*validator.ValidatedClaims)
	if !ok {
		ctx.AbortWithStatusJSON(
			http.StatusInternalServerError,
			map[string]string{"message": "Failed to get validated JWT claims."},
		)
		return
	}

	slog.DebugContext(ctx, "Validated JWT claims", slog.Any("claims", claims))

	ctx.JSON(http.StatusOK, map[string]string{
		"message": "Hello from a private endpoint! You need to be authenticated to see this.",
	})
}
