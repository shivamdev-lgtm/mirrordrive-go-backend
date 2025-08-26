package handlers

import (
	"log/slog"

	"github.com/gin-gonic/gin"
)

func (h *RequestHandler) GetMirrorStatusHandler(c *gin.Context) {
	// Fetch ID from the URL parameter
	taskID := c.Param("task_id")

	slog.Info("Fetching status for task", slog.String("task_id", taskID))

	status, err := h.aria2Downloader.GetStatus(c, taskID)
	if err != nil {
		c.JSON(500, gin.H{"error": "Failed to get status"})
		return
	}

	c.JSON(200, status)
}
