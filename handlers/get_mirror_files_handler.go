package handlers

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

func (h *RequestHandler) GetMirrorFiles(c *gin.Context) {
	taskID := c.Param("task_id")

	userID, err := h.getAuthenticatedUserID(c)
	if err != nil {
		return // Error already handled in getAuthenticatedUserID
	}

	status, err := h.dbService.GetTaskStatusByID(c, taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get task status"})
		return
	}

	if status == nil || status.InitiatedByUserID != userID {
		c.JSON(http.StatusNotFound, gin.H{"error": "Status not found"})
		return
	}

	if status.Status != models.TaskCompleted || status.UploadID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Upload not completed yet"})
		return
	}

	cachedFiles, err := h.cacheService.GetDriveFiles(c, taskID)
	if err == nil && len(cachedFiles) > 0 {
		c.JSON(http.StatusOK, gin.H{"files": cachedFiles})
		return
	}

	files, err := h.uploader.ListFiles(c, status.UploadID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list files"})
		return
	}

	// Cache the files for future requests
	err = h.cacheService.SaveDriveFiles(c, taskID, files)
	if err != nil {
		slog.ErrorContext(c, "Failed to cache drive files", slog.Any("error", err.Error()))
	}

	c.JSON(http.StatusOK, gin.H{"files": files})
}
