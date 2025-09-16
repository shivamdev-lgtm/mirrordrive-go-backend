package handlers

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

func (h *RequestHandler) GetMirrorStatusHandler(c *gin.Context) {
	taskID := c.Param("task_id")

	status, err := h.getStatus(c, taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if status == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Status not found"})
		return
	}

	userID, err := h.getAuthenticatedUserID(c)
	if err != nil {
		return // Error already handled in getAuthenticatedUserID
	}

	if status.InitiatedByUserID != userID {
		c.JSON(http.StatusNotFound, gin.H{"error": "Status not found"})
		return
	}

	if c.GetHeader("Accept") != "text/event-stream" {
		// Regular HTTP request, return JSON
		c.JSON(http.StatusOK, status)
		return
	}

	h.startSSEConnection(c)

	// If task is already completed/failed/cancelled or has an error, send a single SSE event
	if isTerminalStatus(status) {
		h.sendTerminalEvent(c, status)
		return
	}

	h.sseWrite(c, "progress", status) // Send initial status instantly

	ch, err := h.cacheService.SubscribeToStatusUpdates(c.Request.Context(), taskID)
	if err != nil {
		slog.ErrorContext(c, "Failed to subscribe to status updates",
			slog.String("task_id", taskID), slog.String("error", err.Error()))
		return
	}

	for {
		select {
		case <-c.Request.Context().Done():
			slog.InfoContext(c, "SSE connection closed by client", slog.String("task_id", taskID))
			return

		case s, ok := <-ch:
			if !ok {
				slog.WarnContext(c, "Status subscription channel closed", slog.String("task_id", taskID))
				return
			}

			slog.DebugContext(c, "Sending status update via SSE", slog.String("task_id", taskID))

			h.sseWrite(c, "progress", s)

			if isTerminalStatus(s) {
				h.sendTerminalEvent(c, s)
				return
			}
		}
	}
}

// helper for sending terminal events
func (h *RequestHandler) sendTerminalEvent(c *gin.Context, status *models.Status) {
	eventName := "complete"
	switch status.Status {
	case models.TaskFailed:
		eventName = "failed"
	case models.TaskCancelled:
		eventName = "cancelled"
	}
	h.sseWrite(c, eventName, status)
}

// Consolidated cache + DB lookup
func (h *RequestHandler) getStatus(c *gin.Context, taskID string) (*models.Status, error) {
	status, err := h.cacheService.GetStatus(c, taskID)
	if err != nil {
		slog.ErrorContext(c, "Error fetching status from cache", slog.String("task_id", taskID), slog.String("error", err.Error()))
	}

	if status != nil {
		return status, nil
	}

	slog.DebugContext(c, "Status not found in cache, checking DB", slog.String("task_id", taskID))
	status, err = h.dbService.GetTaskStatusByID(c, taskID)
	if err != nil {
		slog.ErrorContext(c, "Error fetching status from DB", slog.String("task_id", taskID), slog.String("error", err.Error()))
		return nil, err
	}

	if status != nil {
		h.cacheService.SaveStatus(c, status) // Cache it for future requests
	}

	return status, nil
}

// Check if status is completed, failed, cancelled, or has an error
func isTerminalStatus(status *models.Status) bool {
	return status.Status == models.TaskCompleted ||
		status.Status == models.TaskFailed ||
		status.Status == models.TaskCancelled ||
		status.ErrorMessage != ""
}
