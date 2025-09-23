package router

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/shivamdev-lgtm/go-mirror/handlers"
)

// Route Structure of new routes.
type Route struct {
	Name           string
	Method         string
	Pattern        string
	ProtectedRoute bool
	IsBlacklisted  bool
	HandlerFunc    gin.HandlerFunc
}

// Routes Array of all available routes.
type Routes []Route

// NewRoutes returns the list of available routes.
func NewRoutes(requestHandler *handlers.RequestHandler) Routes {
	return Routes{
		Route{
			Name:           "Health",
			Method:         http.MethodGet,
			Pattern:        "/health",
			ProtectedRoute: false,
			IsBlacklisted:  false,
			HandlerFunc:    requestHandler.HealthHandler,
		},

		Route{
			Name:           "Create Mirror Request",
			Method:         http.MethodPost,
			Pattern:        "/mirror",
			ProtectedRoute: true,
			IsBlacklisted:  false,
			HandlerFunc:    requestHandler.MirrorRequestHandler,
		},
		Route{
			Name:           "Get Mirror Status",
			Method:         http.MethodGet,
			Pattern:        "/mirror/:task_id",
			ProtectedRoute: true,
			IsBlacklisted:  false,
			HandlerFunc:    requestHandler.GetMirrorStatusHandler,
		},

		Route{
			Name:           "Get Mirror Files",
			Method:         http.MethodGet,
			Pattern:        "/mirror/:task_id/files",
			ProtectedRoute: true,
			IsBlacklisted:  false,
			HandlerFunc:    requestHandler.GetMirrorFiles,
		},

		Route{
			Name:           "Share Upload to User",
			Method:         http.MethodPost,
			Pattern:        "/mirror/:task_id/share",
			ProtectedRoute: true,
			IsBlacklisted:  false,
			HandlerFunc:    requestHandler.ShareUploadToUser,
		},

		Route{
			Name:           "Get Tasks By UserID",
			Method:         http.MethodGet,
			Pattern:        "/users/mirrors",
			ProtectedRoute: true,
			IsBlacklisted:  false,
			HandlerFunc:    requestHandler.GetMirrorsByUser,
		},

		Route{
			Name:           "Webhook: Auth0 User Created or Updated",
			Method:         http.MethodPost,
			Pattern:        "/auth0/users",
			ProtectedRoute: false,
			IsBlacklisted:  false,
			HandlerFunc:    requestHandler.Auth0UserCreatedOrUpdatedWebhookHandler,
		},
		Route{
			Name:           "Get Torrent Details",
			Method:         http.MethodGet,
			Pattern:        "/torrent",
			ProtectedRoute: true,
			HandlerFunc:    requestHandler.GetTorrentDetailsHandler,
		},
		Route{
			Name:           "Get Plans",
			Method:         http.MethodGet,
			Pattern:        "/plans",
			ProtectedRoute: false,
			HandlerFunc:    requestHandler.GetPlansHandler,
		},
		Route{
			Name:           "Create PG Order/Subscription",
			Method:         http.MethodPost,
			Pattern:        "/subscription",
			ProtectedRoute: true,
			HandlerFunc:    requestHandler.StartPaymentHandler,
		},
		Route{
			Name:           "Razorpay Webhook",
			Method:         http.MethodPost,
			Pattern:        "/webhooks/razorpay",
			ProtectedRoute: false,
			HandlerFunc:    requestHandler.RazorpayWebhookHandler,
		},
	}
}

// AttachRoutes Attaches routes to the provided server.
func AttachRoutes(server *gin.RouterGroup, routes Routes, authMiddleware gin.HandlerFunc) {
	for _, route := range routes {
		if route.ProtectedRoute {
			server.
				Handle(route.Method, route.Pattern, authMiddleware, route.HandlerFunc)
		} else {
			server.
				Handle(route.Method, route.Pattern, route.HandlerFunc)
		}
	}
}
