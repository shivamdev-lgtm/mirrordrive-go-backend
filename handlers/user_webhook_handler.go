package handlers

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

func (h *RequestHandler) Auth0UserCreatedOrUpdatedWebhookHandler(c *gin.Context) {
	auth0User := models.Auth0UserWebhookRequest{}

	slog.InfoContext(c, "Received Auth0 user webhook", slog.Any("json", c.Request.GetBody))

	if err := c.BindJSON(&auth0User); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	authHeader := c.GetHeader("Authorization")
	if authHeader != "Bearer "+h.auth0WebhookToken {
		slog.WarnContext(c, "Unauthorized webhook request", slog.String("provided_token", authHeader))
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	if auth0User.Type == models.Auth0WebHookTypeUserCreated || auth0User.Type == models.Auth0WebHookTypeUserUpdated {
		if userID, err := h.dbService.UpsertUser(c, &auth0User.Data.Object.Auth0User); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		} else {
			slog.InfoContext(c, "User upserted successfully", slog.String("user_id", userID))
			c.JSON(http.StatusOK, gin.H{"message": "User upserted successfully"})
		}
	}

	if auth0User.Type == models.Auth0WebHookTypeUserDeleted {
		if err := h.dbService.DeleteUserByAuth0ID(c, auth0User.Data.Object.ID); err != nil {
			slog.ErrorContext(c, "Failed to delete user", slog.String("auth0_user_id", auth0User.Data.Object.ID), slog.Any("error", err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete user"})
			return
		}

		slog.InfoContext(c, "User marked as deleted successfully", slog.String("auth0_user_id", auth0User.Data.Object.ID))
		c.JSON(http.StatusOK, gin.H{"message": "User deleted webhook received"})
		return
	}
}
