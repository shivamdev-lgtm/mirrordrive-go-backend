package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

func (h *RequestHandler) GetMirrorsByUser(c *gin.Context) {
	authID, err := h.getAuthenticatedUserID(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get authenticated user ID"})
		return
	}

	userID, err := h.dbService.GetUserIDByAuth0ID(c, authID)
	if err != nil || userID == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user ID"})
		return
	}

	statusQuery := c.Query("status")
	var statuses []models.TaskStatus
	if statusQuery != "" {
		for _, s := range strings.Split(statusQuery, ",") {
			statuses = append(statuses, models.TaskStatus(strings.TrimSpace(s)))
		}
	}

	mirrors, err := h.dbService.GetTasksByUserID(c, userID, statuses)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch mirrors"})
		return
	}

	if len(mirrors) == 0 {
		c.JSON(http.StatusOK, gin.H{"mirrors": []interface{}{}})
		return
	}

	c.JSON(http.StatusOK, gin.H{"mirrors": mirrors})
}
