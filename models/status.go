package models

type TaskType string

var (
	Download   TaskType = "download"
	Upload     TaskType = "upload"
	Extracting TaskType = "extracting"
	Archiving  TaskType = "archiving"
	Other      TaskType = "other"
)

type Stream string

var (
	TaskStream Stream = "mirror_stream"
)

type Status struct {
	TaskID                 string   `json:"task_id,omitempty"`
	DownloadID             string   `json:"download_id,omitempty"`
	CompletedLengthInBytes uint     `json:"completed_length_bytes,omitempty"`
	SizeInBytes            uint     `json:"size_bytes,omitempty"`
	SpeedInBytesPerSecond  uint     `json:"speed,omitempty"`
	Name                   string   `json:"name,omitempty"`
	Path                   string   `json:"-"`
	TaskType               TaskType `json:"task_type,omitempty"` // Whether the task is a download or an upload or other
}
