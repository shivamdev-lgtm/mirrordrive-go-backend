package downloaders

import (
	"context"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

type Downloader interface {
	StartDownload(c context.Context, url string) (*models.Status, error)
	PauseDownload(c context.Context, downloadID string) error
	ResumeDownload(c context.Context, downloadID string) error
	CancelDownload(c context.Context, downloadID string) error
	GetStatus(c context.Context, downloadID string) (*models.Status, error)
}
