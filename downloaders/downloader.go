package downloaders

import (
	"context"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

type OnDownloadCompleteFunc func(downloadID, taskID, filePath string)

type Downloader interface {
	StartDownload(c context.Context, url string, onComplete OnDownloadCompleteFunc) (string, error)
	PauseDownload(c context.Context, downloadID string) error
	ResumeDownload(c context.Context, downloadID string) error
	CancelDownload(c context.Context, downloadID string) error
	GetStatus(c context.Context, downloadID string) (*models.Status, error)
}
