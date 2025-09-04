package models

import (
	"strconv"
)

type TaskStatus string

var (
	TaskDownloading TaskStatus = "downloading"
	TaskUploading   TaskStatus = "uploading"
	TaskExtracting  TaskStatus = "extracting"
	TaskArchiving   TaskStatus = "archiving"
	TaskQueued      TaskStatus = "queued"
	TaskCompleted   TaskStatus = "completed"
	TaskCancelled   TaskStatus = "cancelled"
	TaskFailed      TaskStatus = "failed"
	TaskOther       TaskStatus = "other"
)

// ProgressFunc reports progress updates in bytes.
// processed: total bytes written so far
// total: total bytes to process
type ProgressFunc func(processed, total int64)

type Stream string

var (
	TaskStream          Stream = "mirror_stream"
	SecondaryTaskStream Stream = "secondary_stream" // small tasks like metadata fetching
)

type PostDownloadTask string

var (
	PostDownloadNone    PostDownloadTask = "none"
	PostDownloadArchive PostDownloadTask = "archive"
	PostDownloadExtract PostDownloadTask = "extract"
)

type Status struct {
	TaskID                 string           `json:"task_id,omitempty"`
	URL                    string           `json:"url,omitempty"`
	DownloadID             string           `json:"-"` // This should not be exposed in API responses
	UploadID               string           `json:"upload_id,omitempty"`  // The google drive ID or any other upload service ID if implemented in future
	UploadURL              string           `json:"upload_url,omitempty"` // The shareable link to the uploaded file/folder
	InitiatedByUserID      string           `json:"initiated_by_user_id"`
	CompletedLengthInBytes uint64           `json:"completed_length_bytes,omitempty"`
	SizeInBytes            uint64           `json:"size_bytes,omitempty"`
	SpeedInBytesPerSecond  uint             `json:"speed,omitempty"`
	PeerCount              uint             `json:"peer_count,omitempty"` // BitTorrent specific
	SeedCount              uint             `json:"seed_count,omitempty"` // BitTorrent specific
	Name                   string           `json:"name,omitempty"`
	Path                   string           `json:"-"`
	IsPublic               bool             `json:"is_public,omitempty"`
	Status                 TaskStatus       `json:"status,omitempty"`
	PostDownloadTask       PostDownloadTask `json:"post_download_task"`
	CreatedAtUTC           string           `json:"created_at_utc"`
	UpdatedAtUTC           string           `json:"updated_at_utc,omitempty"`
	ErrorMessage           string           `json:"error_message,omitempty"`
}

func (s Status) ToJSON() map[string]interface{} {
	return map[string]interface{}{
		"task_id":                s.TaskID,
		"url":                    s.URL,
		"download_id":            s.DownloadID,
		"upload_id":              s.UploadID,
		"upload_url":             s.UploadURL,
		"initiated_by_user_id":   s.InitiatedByUserID,
		"completed_length_bytes": s.CompletedLengthInBytes,
		"size_bytes":             s.SizeInBytes,
		"speed":                  s.SpeedInBytesPerSecond,
		"peer_count":             s.PeerCount,
		"seed_count":             s.SeedCount,
		"name":                   s.Name,
		"path":                   s.Path,
		"is_public":              s.IsPublic,
		"status":                 string(s.Status),
		"post_download_task":     s.PostDownloadTask,
		"created_at_utc":         s.CreatedAtUTC,
		"updated_at_utc":         s.UpdatedAtUTC,
		"error_message":          s.ErrorMessage,
	}
}

// Only includes non-empty fields.
// DO NOT add checks for boolean fields as they can be false.
func (s *Status) ToPartialJSON() map[string]interface{} {
	data := make(map[string]interface{})

	if s.TaskID != "" {
		data["task_id"] = s.TaskID
	}
	if s.URL != "" {
		data["url"] = s.URL
	}
	if s.DownloadID != "" {
		data["download_id"] = s.DownloadID
	}
	if s.UploadID != "" {
		data["upload_id"] = s.UploadID
	}
	if s.UploadURL != "" {
		data["upload_url"] = s.UploadURL
	}
	if s.InitiatedByUserID != "" {
		data["initiated_by_user_id"] = s.InitiatedByUserID
	}
	if s.CompletedLengthInBytes != 0 {
		data["completed_length_bytes"] = s.CompletedLengthInBytes
	}
	if s.SizeInBytes != 0 {
		data["size_bytes"] = s.SizeInBytes
	}
	if s.SpeedInBytesPerSecond != 0 {
		data["speed"] = s.SpeedInBytesPerSecond
	}
	if s.PeerCount != 0 {
		data["peer_count"] = s.PeerCount
	}
	if s.SeedCount != 0 {
		data["seed_count"] = s.SeedCount
	}
	if s.Name != "" {
		data["name"] = s.Name
	}
	if s.Path != "" {
		data["path"] = s.Path
	}
	if s.Status != "" {
		data["status"] = string(s.Status)
	}
	if s.CreatedAtUTC != "" {
		data["created_at_utc"] = s.CreatedAtUTC
	}
	if s.UpdatedAtUTC != "" {
		data["updated_at_utc"] = s.UpdatedAtUTC
	}
	if s.ErrorMessage != "" {
		data["error_message"] = s.ErrorMessage
	}
	if s.PostDownloadTask != "" {
		data["post_download_task"] = string(s.PostDownloadTask)
	}

	// Always include boolean fields
	data["is_public"] = s.IsPublic

	return data
}

func NewStatusFromJSON(data map[string]string) (*Status, error) {
	var status Status

	status.TaskID = data["task_id"]
	status.URL = data["url"]
	status.DownloadID = data["download_id"]
	status.UploadID = data["upload_id"]
	status.UploadURL = data["upload_url"]
	status.InitiatedByUserID = data["initiated_by_user_id"]
	if peers, err := strconv.ParseUint(data["peer_count"], 10, 32); err != nil {
		status.PeerCount = 0
	} else {
		status.PeerCount = uint(peers)
	}
	if seeds, err := strconv.ParseUint(data["seed_count"], 10, 32); err != nil {
		status.SeedCount = 0
	} else {
		status.SeedCount = uint(seeds)
	}
	status.Name = data["name"]
	status.Path = data["path"]
	status.Status = TaskStatus(data["status"])
	status.IsPublic = data["is_public"] == "true"
	status.CreatedAtUTC = data["created_at_utc"]
	status.UpdatedAtUTC = data["updated_at_utc"]
	status.ErrorMessage = data["error_message"]
	status.PostDownloadTask = PostDownloadTask(data["post_download_task"])
	if completedLengthInBytes, err := strconv.ParseUint(data["completed_length_bytes"], 10, 64); err != nil {
		status.CompletedLengthInBytes = 0
	} else {
		status.CompletedLengthInBytes = completedLengthInBytes
	}

	if sizeInBytes, err := strconv.ParseUint(data["size_bytes"], 10, 64); err != nil {
		status.SizeInBytes = 0
	} else {
		status.SizeInBytes = sizeInBytes
	}

	if speed, err := strconv.ParseUint(data["speed"], 10, 64); err != nil {
		status.SpeedInBytesPerSecond = 0
	} else {
		status.SpeedInBytesPerSecond = uint(speed)
	}

	return &status, nil
}
