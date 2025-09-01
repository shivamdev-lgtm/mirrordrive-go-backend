package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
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

	mirrors, err := h.dbService.GetTasksByUserID(c, userID)
	if err != nil {
		c.JSON(500, gin.H{"error": "Failed to fetch mirrors"})
		return
	}

	if len(mirrors) == 0 {
		c.JSON(200, gin.H{"mirrors": []interface{}{}})
		return
	}

	c.JSON(200, gin.H{"mirrors": mirrors})
}
