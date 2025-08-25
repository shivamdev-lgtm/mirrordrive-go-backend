package models

type TaskType string

var (
	Download   TaskType = "download"
	Upload     TaskType = "upload"
	Extracting TaskType = "extracting"
	Archiving  TaskType = "archiving"
	Other      TaskType = "other"
)

type Status struct {
	CompletedLengthInBytes uint     `json:"completed_length_bytes,omitempty"`
	SizeInBytes            uint     `json:"size_bytes,omitempty"`
	SpeedInBytesPerSecond  uint     `json:"speed,omitempty"`
	ETAInSeconds           uint     `json:"eta,omitempty"`
	Name                   string   `json:"name,omitempty"`
	Path                   string   `json:"path,omitempty"`
	TaskType               TaskType `json:"task_type,omitempty"` // Whether the task is a download or an upload or other
}
