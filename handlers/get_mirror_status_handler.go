package handlers

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (h *RequestHandler) GetMirrorStatusHandler(c *gin.Context) {
	// Fetch ID from the URL parameter
	taskID := c.Param("task_id")

	status, err := h.cacheService.GetStatus(c, taskID)
	if err != nil {
		slog.ErrorContext(c, "Error fetching status", slog.String("task_id", taskID), slog.String("error", err.Error()))
	}

	if status != nil {
		c.JSON(http.StatusOK, status)
		return
	}

	slog.DebugContext(c, "Status not found in cache, checking DB", slog.String("task_id", taskID))

	// Fallback to DB if not found in cache.
	status, err = h.dbService.GetTaskStatusByID(c, taskID)
	if err != nil {
		slog.ErrorContext(c, "Error fetching status from DB", slog.String("task_id", taskID), slog.String("error", err.Error()))

		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if status == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Status not found"})
		return
	}

	go h.cacheService.SaveStatus(c, status) // Cache it for future requests

	c.JSON(http.StatusOK, status)
}
