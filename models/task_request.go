package models

type Task struct {
	ID               string           `json:"id,omitempty"`
	URL              string           `json:"url" binding:"required"`
	UserID           string           `json:"user_id,omitempty"`
	QueueID          string           `json:"-"`
	PostDownloadTask PostDownloadTask `json:"post_download_task,omitempty" binding:"omitempty,oneof=none archive extract"`
}

func (t Task) JSON() map[string]any {
	return map[string]any{
		"id":                 t.ID,
		"url":                t.URL,
		"user_id":            t.UserID,
		"post_download_task": string(t.PostDownloadTask),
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
	if pdt, ok := data["post_download_task"].(string); ok {
		task.PostDownloadTask = PostDownloadTask(pdt)
	}

	return task
}

type TaskRequest struct {
	URL              string           `json:"url,omitempty" binding:"required,link"`
	PostDownloadTask PostDownloadTask `json:"post_download_task,omitempty" binding:"omitempty,oneof=none archive extract"`
}

type TaskResponse struct {
	ID     string `json:"task_id,omitempty"`
	Status `json:"status,omitempty"`
}
