package models

import (
	"encoding/json"
	"log/slog"
)

type Task struct {
	ID               string           `json:"id,omitempty"`
	URL              string           `json:"url" binding:"required"`
	FilePath         string           `json:"file_path,omitempty"`
	UserID           string           `json:"user_id,omitempty"`
	QueueID          string           `json:"-"`
	PostDownloadTask PostDownloadTask `json:"post_download_task,omitempty" binding:"omitempty,oneof=none archive extract"`
	SelectedFiles    []int            `json:"selected_files,omitempty" binding:"omitempty,dive,min=0"`
}

func (t Task) JSON() map[string]any {
	selectedFilesJSON := ""
	if len(t.SelectedFiles) > 0 {
		data, err := json.Marshal(t.SelectedFiles)
		if err != nil {
			slog.Error("Failed to marshal SelectedFiles", "error", err)
		} else {
			selectedFilesJSON = string(data)
		}
	}

	return map[string]any{
		"id":                 t.ID,
		"url":                t.URL,
		"file_path":          t.FilePath,
		"user_id":            t.UserID,
		"post_download_task": string(t.PostDownloadTask),
		"selected_files":     selectedFilesJSON,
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
	if filePath, ok := data["file_path"].(string); ok {
		task.FilePath = filePath
	}
	if userID, ok := data["user_id"].(string); ok {
		task.UserID = userID
	}
	if pdt, ok := data["post_download_task"].(string); ok {
		task.PostDownloadTask = PostDownloadTask(pdt)
	}
	if selectedFilesStr, ok := data["selected_files"].(string); ok && selectedFilesStr != "" {
		var selectedFiles []int
		if err := json.Unmarshal([]byte(selectedFilesStr), &selectedFiles); err != nil {
			slog.Error("Failed to unmarshal SelectedFiles", "error", err)
		} else {
			task.SelectedFiles = selectedFiles
		}
	}

	return task
}

type TaskRequest struct {
	URL              string           `form:"url" json:"url" binding:"omitempty,link"`
	PostDownloadTask PostDownloadTask `form:"post_download_task" json:"post_download_task" binding:"omitempty,oneof=none archive extract"`
	SelectedFiles    []int            `form:"selected_files[]" json:"selected_files" binding:"omitempty,dive,min=0"`
}

type TaskResponse struct {
	ID     string `json:"task_id,omitempty"`
	Status `json:"status,omitempty"`
}

type Pagination struct {
	TotalCount uint `json:"total_count"` // Total number of items
	TotalPages uint `json:"total_pages"`
}

type GetAllMirrorsResponse struct {
	*Pagination
	Mirrors []*Status `json:"mirrors"`
}
