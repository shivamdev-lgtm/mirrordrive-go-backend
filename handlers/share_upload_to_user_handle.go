package handlers

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

func (h *RequestHandler) ShareUploadToUser(c *gin.Context) {
	req := models.ShareMirrorToUserRequest{}
	if err := c.BindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid request", "error": err.Error()})
		return
	}

	req.TaskID = c.Param("task_id")
	slog.InfoContext(c, "Share upload to user request", slog.String("task_id", req.TaskID), slog.String("target_user_email", req.TargetUserEmail))
	if req.TaskID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Task ID is required"})
		return
	}

	if _, err := uuid.Parse(req.TaskID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid Task ID"})
		return
	}

	status, err := h.dbService.GetTaskStatusByID(c, req.TaskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Failed to fetch task status", "error": err.Error()})
		return
	} else if status == nil {
		c.JSON(http.StatusNotFound, gin.H{"message": "Task not found"})
		return
	} else if status.Status != models.TaskCompleted {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Task is not completed yet"})
		return
	} else if status.UploadID == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Upload was not found! Please try again later or mirror again."})
		return
	}

	currentUserID, err := h.getAuthenticatedUserAuth0ID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "Unauthorized", "error": err.Error()})
		return
	}

	userID, err := h.dbService.GetUserIDByAuth0ID(c, currentUserID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Failed to fetch user ID", "error": err.Error()})
		return
	} else if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "User not found"})
		return
	} else if userID != status.InitiatedByUserID {
		c.JSON(http.StatusForbidden, gin.H{"message": "You are not the owner of this task!"})
		return
	}

	if err = h.uploader.MakeAccesibleToUser(c, status.UploadID, req.TargetUserEmail); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Failed to share upload with user", "error": err.Error()})
		return
	}

	c.JSON(200, gin.H{"message": "Upload shared successfully with user"})
}
