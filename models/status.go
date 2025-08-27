package models

import "encoding/json"

type TaskType string

var (
	TaskDownloading TaskType = "downloading"
	TaskUploading   TaskType = "uploading"
	TaskExtracting  TaskType = "extracting"
	TaskArchiving   TaskType = "archiving"
	TaskQueued      TaskType = "queued"
	TaskCompleted   TaskType = "completed"
	TaskCancelled   TaskType = "cancelled"
	TaskFailed      TaskType = "failed"
	TaskOther       TaskType = "other"
)

type Stream string

var (
	TaskStream Stream = "mirror_stream"
)

type Status struct {
	TaskID                 string   `json:"task_id,omitempty"`
	DownloadID             string   `json:"download_id,omitempty"`
	InitiatedByUserID      string   `json:"initiated_by_user_id,omitempty"`
	CompletedLengthInBytes uint     `json:"completed_length_bytes,omitempty"`
	SizeInBytes            uint     `json:"size_bytes,omitempty"`
	SpeedInBytesPerSecond  uint     `json:"speed,omitempty"`
	Name                   string   `json:"name,omitempty"`
	Path                   string   `json:"-"`
	IsPublic               bool     `json:"is_public,omitempty"`
	TaskType               TaskType `json:"task_type,omitempty"` // Whether the task is a download or an upload or other
	CreatedAtUTC           string   `json:"created_at_utc,omitempty"`
	UpdatedAtUTC           string   `json:"updated_at_utc,omitempty"`
	ErrorMessage           string   `json:"error_message,omitempty"`
}

func (s Status) ToJSON() map[string]interface{} {
	bytes, err := json.Marshal(s)
	if err != nil {
		return map[string]interface{}{}
	}

	var result map[string]interface{}
	if err := json.Unmarshal(bytes, &result); err != nil {
		return map[string]interface{}{}
	}
	return result
}
