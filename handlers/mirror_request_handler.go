package handlers

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/shivamdev-lgtm/go-mirror/utils"
)

func (h *RequestHandler) MirrorRequestHandler(c *gin.Context) {

	req := models.TaskRequest{}

	if err := c.ShouldBindJSON(&req); err != nil {
		if strings.Contains(err.Error(), "'required'") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "URL or Magnet link is required"})
			return
		}
		if strings.Contains(err.Error(), "'link'") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid URL or Magnet link"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	auth0UserID, err := h.getAuthenticatedUserID(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get authenticated user"})
		return
	}

	if uploadID, err := h.dbService.GetUploadIDByDownloadURL(c, req.URL); err != nil {
		slog.ErrorContext(c, "Error checking existing URL", slog.String("url", req.URL), slog.String("error", err.Error()))
	} else if uploadID != "" {
		email, err := h.dbService.GetEmailByAuth0ID(c, auth0UserID)
		if err != nil {
			slog.ErrorContext(c, "Error fetching email by Auth0 ID", slog.String("auth0_user_id", auth0UserID), slog.String("error", err.Error()))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user email"})
			return
		} else if email != "" {
			// TODO: This could fail silently, which could be an issue.
			go func() {
				if err := h.uploader.MakeAccesibleToUser(c, uploadID, email); err != nil {
					slog.ErrorContext(c, "Error making file accessible to user", slog.String("upload_id", uploadID), slog.String("email", email), slog.String("error", err.Error()))
					return
				}
			}()

			c.JSON(http.StatusConflict, gin.H{"error": "This URL has already been processed", "URL": utils.GoogleDriveIDToLink(uploadID), "email": email})
			return
		}
	}

	userID, err := h.dbService.GetUserIDByAuth0ID(c, auth0UserID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user ID"})
		return
	}
	if userID == "" {
		// TODO: Should we fetch user details from Auth0 and create a new user in our DB here?
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not found"})
		return
	}

	task := models.Task{
		URL:              req.URL,
		ID:               uuid.New().String(),
		UserID:           userID,
		PostDownloadTask: req.PostDownloadTask,
	}

	if err := h.dbService.InsertTask(c, &task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create task"})
		return
	}

	if err := h.cacheService.EnqueueTask(c, task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to enqueue task"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"status": "Task enqueued", "task_id": task.ID})
}
