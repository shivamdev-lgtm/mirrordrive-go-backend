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
	Selected bool
	Index    int
}

// DownloaderEvent represents a generic download-related event
type DownloaderEvent struct {
	Type               string
	DownloadID         string
	TaskID             string
	FilePath           string
	Error              string
	Files              []FileInfo // only present for metadata complete events and complete events
	InfoHash           string     // only present for BitTorrent downloads
	IsMetadataDownload bool       // if true, the file is a magnet and not the actual download
	*DownloadProgress // only present for progress events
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

type StartDownloadOptions struct {
	MetadataOnly  bool                   // For torrent files, if true, only download metadata
	SelectedFiles []int                  // indices of files to download, if empty, download all
	TaskID        string                 // Internal task ID to associate with this download
	Handler       DownloaderEventHandler // Callback to handle events
	IsTorrentFile bool                   // if true, the URL is a local path to a torrent file
}

type Downloader interface {
	StartDownload(ctx context.Context, url string, options *StartDownloadOptions) (string, error)
	// This might not be supported by all downloaders
	PauseDownload(ctx context.Context, downloadID string) error
	ResumeDownload(ctx context.Context, downloadID string) error
	CancelDownload(ctx context.Context, downloadID string) error
	GetStatus(ctx context.Context, downloadID string) (*models.DownloadStatus, error)
	RemoveDownload(ctx context.Context, downloadID string) error
}
