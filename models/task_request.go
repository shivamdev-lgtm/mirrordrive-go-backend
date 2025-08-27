package models

import (
	"net/url"

	"github.com/go-playground/validator/v10"
	"github.com/shivamdev-lgtm/go-mirror/utils"
)

type Task struct {
	ID      string `json:"id,omitempty"`
	URL     string `json:"url" binding:"required"`
	UserID  string `json:"user_id,omitempty"`
	QueueID string `json:"-"`
}

func (t Task) JSON() map[string]any {
	return map[string]any{
		"id":      t.ID,
		"url":     t.URL,
		"user_id": t.UserID,
	}
}

func NewTaskFromJSON(data map[string]any) Task {
	task := Task{}

	if id, ok := data["id"].(string); ok {
		task.ID = id
	}
	if url, ok := data["url"].(string); ok {
		task.URL = url
	}
	if userID, ok := data["user_id"].(string); ok {
		task.UserID = userID
	}

	return task
}

// custom validator for URL or magnet
func LinkValidator(fl validator.FieldLevel) bool {
	val := fl.Field().String()

	// Magnet link regex (basic check)
	if utils.IsMagnetLink(val) {
		return true
	}

	// Try parsing as a normal URL
	u, err := url.ParseRequestURI(val)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "ftp") {
		return true
	}

	return false
}

type TaskRequest struct {
	URL string `json:"url,omitempty" binding:"required,link"`
}

type TaskResponse struct {
	ID     string `json:"task_id,omitempty"`
	Status `json:"status,omitempty"`
}
