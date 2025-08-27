package downloaders

import (
	"context"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

type DownloaderEventFunc func(ctx context.Context, downloadID, taskID, filePath string)

type Downloader interface {
	StartDownload(ctx context.Context, url, taskID string, onComplete, onCancelled, onError, onStart DownloaderEventFunc) (string, error)
	PauseDownload(c context.Context, downloadID string) error
	ResumeDownload(c context.Context, downloadID string) error
	CancelDownload(c context.Context, downloadID string) error
	GetStatus(c context.Context, downloadID string) (*models.Status, error)
}
