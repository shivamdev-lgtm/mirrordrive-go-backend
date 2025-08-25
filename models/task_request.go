package models

type Task struct {
	ID     string `json:"id,omitempty"`
	URL    string `json:"url" binding:"required"`
	userID string `json:"user_id,omitempty"`
}

func (t Task) JSON() map[string]any {
	return map[string]any{
		"id":      t.ID,
		"url":     t.URL,
		"user_id": t.userID,
	}
}

func FromJSON(data map[string]any) Task {
	task := Task{}

	if id, ok := data["id"].(string); ok {
		task.ID = id
	}
	if url, ok := data["url"].(string); ok {
		task.URL = url
	}
	if userID, ok := data["user_id"].(string); ok {
		task.userID = userID
	}

	return task
}

type TaskRequest struct {
	URL string `json:"url,omitempty"`
}

type TaskResponse struct {
	ID     string `json:"task_id,omitempty"`
	Status `json:"status,omitempty"`
}
