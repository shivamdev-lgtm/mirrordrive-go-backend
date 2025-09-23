package models

type DriveItem struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	MimeType string      `json:"mimeType"`
	Files    []DriveItem `json:"files,omitempty"`
}
