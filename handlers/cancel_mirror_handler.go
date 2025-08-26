package handlers

import (
	"log/slog"

	"github.com/gin-gonic/gin"
)

func (h *RequestHandler) CancelMirrorHandler(c *gin.Context) {
	// Fetch ID from the URL parameter
	taskID := c.Param("task_id")

	slog.Info("Cancelling download for task", slog.String("task_id", taskID))

	err := h.aria2Downloader.CancelDownload(c, taskID)
	if err != nil {
		c.JSON(500, gin.H{"error": "Failed to cancel download"})
		return
	}

	c.JSON(200, gin.H{"message": "Download cancelled successfully"})
}
