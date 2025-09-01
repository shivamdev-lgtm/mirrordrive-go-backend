package models

type DownloadStatus struct {
	TaskID                 string `json:"task_id,omitempty"`
	DownloadID             string `json:"download_id,omitempty"`
	Status                 string `json:"status,omitempty"`
	Error                  string `json:"error,omitempty"`
	Path                   string `json:"path,omitempty"`
	Name                   string `json:"name,omitempty"`
	CompletedLengthInBytes uint64 `json:"completed_length_bytes,omitempty"`
	SizeInBytes            uint64 `json:"size_bytes,omitempty"`
	SpeedInBytesPerSecond  uint   `json:"speed,omitempty"`
}
