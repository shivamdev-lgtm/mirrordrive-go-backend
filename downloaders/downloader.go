package downloaders

import (
	"context"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

// Event types
const (
	EventStart          = "start"
	EventComplete       = "complete"
	EventCancelled      = "cancelled"
	EventProgress       = "progress"
	EventError          = "error"
	EventBTMetaComplete = "bt_meta_complete"
)

type FileInfo struct {
	Name     string
	Size     uint
	Selected bool // for multi-file torrents
}

// DownloaderEvent represents a generic download-related event
type DownloaderEvent struct {
	Type              string
	DownloadID        string
	TaskID            string
	FilePath          string
	Error             string
	Files             []FileInfo // only present for metadata complete events and complete events
	*DownloadProgress            // only present for progress events
}

type DownloadProgress struct {
	TotalBytes      uint64
	DownloadedBytes uint64
	DownloadSpeed   uint // bytes per second
	SeedCount       uint // only present for BitTorrent downloads
	PeerCount       uint // only present for BitTorrent downloads
}

// Handler function for any event
type DownloaderEventHandler func(ctx context.Context, event DownloaderEvent)

type Downloader interface {
	StartDownload(ctx context.Context, url, taskID string, handler DownloaderEventHandler) (string, error)
	// This might not be supported by all downloaders
	StartTorrentDownload(ctx context.Context, filePath, taskID string, handler DownloaderEventHandler) (string, error)
	PauseDownload(ctx context.Context, downloadID string) error
	ResumeDownload(ctx context.Context, downloadID string) error
	CancelDownload(ctx context.Context, downloadID string) error
	GetStatus(ctx context.Context, downloadID string) (*models.DownloadStatus, error)
	// maybe ignored for some downloaders if does not make sense
	StartMetadataDownload(ctx context.Context, url, taskID string, handler DownloaderEventHandler) (string, error)
	RemoveDownload(ctx context.Context, downloadID string) error
}
