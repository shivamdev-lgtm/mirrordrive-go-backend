package middleware

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	jwtmiddleware "github.com/auth0/go-jwt-middleware/v2"
	"github.com/auth0/go-jwt-middleware/v2/jwks"
	"github.com/auth0/go-jwt-middleware/v2/validator"
	"github.com/gin-gonic/gin"
)

// CheckJWT is a gin.HandlerFunc middleware
// that will check the validity of our JWT.
func CheckJWT(c context.Context, issuer string, audience []string) gin.HandlerFunc {
	slog.InfoContext(
		c,
		"JWT Middleware Config",
		slog.String("issuer", issuer),
		slog.String("audience", audience[0]),
	)

	// JWKS provider for RS256
	issuerURL, err := url.Parse(issuer)
	if err != nil {
		log.Fatalf("invalid issuer URL: %v", err)
	}

	provider := jwks.NewCachingProvider(issuerURL, 5*time.Minute)

	// Set up the validator with RS256 + JWKS
	jwtValidator, err := validator.New(
		provider.KeyFunc,
		validator.RS256,
		issuer,
		audience,
		validator.WithAllowedClockSkew(24*time.Hour),
	)
	if err != nil {
		log.Fatalf("failed to set up the validator: %v", err)
	}

	// Custom error handler
	errorHandler := func(w http.ResponseWriter, r *http.Request, err error) {
		slog.ErrorContext(c, "Encountered error while validating JWT", slog.Any("error", err))
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	}

	middleware := jwtmiddleware.New(
		jwtValidator.ValidateToken,
		jwtmiddleware.WithErrorHandler(errorHandler),
	)

	// Return Gin-compatible handler
	return func(ctx *gin.Context) {
		encounteredError := true
		var handler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
			encounteredError = false
			ctx.Request = r
			ctx.Next()
		}

		middleware.CheckJWT(handler).ServeHTTP(ctx.Writer, ctx.Request)

		if encounteredError {
			ctx.AbortWithStatusJSON(
				http.StatusUnauthorized,
				map[string]string{"message": "JWT is invalid."},
			)

			slog.WarnContext(c, "Aborted request with invalid JWT %v")
		}
	}
}
