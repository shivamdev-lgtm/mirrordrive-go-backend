package models

type DriveItem struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	MimeType string      `json:"mimeType"`
	Size     int64       `json:"size,omitempty"`
	Files    []DriveItem `json:"files,omitempty"`
}
