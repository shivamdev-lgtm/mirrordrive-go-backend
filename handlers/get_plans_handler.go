package handlers

import (
	"log/slog"

	"github.com/gin-gonic/gin"
)

func (h *RequestHandler) GetPlansHandler(c *gin.Context) {
	slog.InfoContext(c, "GetPlansHandler called", slog.String("country code", c.Request.Header.Get("CF-IPCountry")))

	res, err := h.dbService.GetPlans(c)
	if err != nil {
		slog.ErrorContext(c, "Error fetching plans", slog.Any("error", err.Error()))
		c.JSON(500, gin.H{"error": "Failed to fetch plans"})
		return
	}

	c.JSON(200, res)
}
