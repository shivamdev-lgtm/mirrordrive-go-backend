package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

func (h *RequestHandler) GetMirrorsByUser(c *gin.Context) {
	var query models.GetAllMirrorsQueryParams

	if err := c.ShouldBindQuery(&query); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid query parameters"})
		return
	}
	authID, err := h.getAuthenticatedUserAuth0ID(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get authenticated user ID"})
		return
	}

	userID, err := h.dbService.GetUserIDByAuth0ID(c, authID)
	if err != nil || userID == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user ID"})
		return
	}

	mirrors, err := h.dbService.GetTasksByUserID(c, userID, &query)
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
