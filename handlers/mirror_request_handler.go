package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shivamdev-lgtm/go-mirror/models"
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
		URL:    req.URL,
		ID:     uuid.New().String(),
		UserID: userID,
	}

	if err := h.dbService.InsertTask(c, &models.Task{
		ID:     task.ID,
		UserID: userID,
		URL:    req.URL,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create task"})
		return
	}

	if err := h.cacheService.EnqueueTask(c, task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to enqueue task"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"status": "Task enqueued", "task_id": task.ID})
}
