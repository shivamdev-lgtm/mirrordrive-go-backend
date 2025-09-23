package handlers

import (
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

	files, err := h.uploader.ListFiles(c, status.UploadID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list files"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"files": files})
}
