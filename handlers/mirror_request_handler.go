package handlers

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

func (h *RequestHandler) MirrorRequestHandler(c *gin.Context) {

	req := models.TaskRequest{}

	if err := c.ShouldBindJSON(&req); err != nil {
		if strings.Contains(err.Error(), "'required'") {
			c.JSON(400, gin.H{"error": "URL or Magnet link is required"})
			return
		}
		if strings.Contains(err.Error(), "'link'") {
			c.JSON(400, gin.H{"error": "Invalid URL or Magnet link"})
			return
		}
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	userID, err := h.getAuthenticatedUserID(c)
	if err != nil {
		c.JSON(500, gin.H{"error": "Failed to get authenticated user"})
		return
	}

	task := models.Task{
		URL:    req.URL,
		ID:     uuid.New().String(),
		UserID: userID,
	}

	if err := h.cacheService.EnqueueTask(c, task); err != nil {
		c.JSON(500, gin.H{"error": "Failed to enqueue task"})
		return
	}

	c.JSON(200, gin.H{"message": "Task enqueued", "task_id": task.ID})
}
