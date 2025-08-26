package downloaders

import (
	"context"
	"log/slog"

	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/siku2/arigo"
)

type Aria2cDownloader struct {
	client *arigo.Client
}

func NewAria2cDownloader(client *arigo.Client) Aria2cDownloader {
	return Aria2cDownloader{client: client}
}

func (a *Aria2cDownloader) StartDownload(ctx context.Context, url string) (*models.Status, error) {
	gid, err := a.client.AddURI(arigo.URIs(url), nil)
	if err != nil {
		slog.ErrorContext(ctx, "Error starting download", slog.Any("error", err.Error()))
		return nil, err
	}

	// Optionally wait for completion, but here let's fetch immediate status:
	status, err := gid.TellStatus() // you can pass keys if you want specific fields
	if err != nil {
		slog.ErrorContext(ctx, "Error getting status after starting download", slog.Any("error", err.Error()))
		return nil, err
	}

	return &models.Status{
		TaskID:                 gid.String(), // or use GID internally if preferred
		CompletedLengthInBytes: status.CompletedLength,
		SizeInBytes:            status.TotalLength,
		SpeedInBytesPerSecond:  status.DownloadSpeed,
		Name:                   status.BitTorrent.Info.Name,
		Path:                   status.Dir,
		TaskType:               models.Download,
	}, nil
}

func (a *Aria2cDownloader) PauseDownload(ctx context.Context, downloadID string) error {
	gid := arigo.GID{GID: downloadID}
	if err := gid.Pause(); err != nil {
		slog.ErrorContext(ctx, "Error pausing download", slog.Any("error", err.Error()))
		return err
	}
	return nil
}

func (a *Aria2cDownloader) ResumeDownload(ctx context.Context, downloadID string) error {
	gid := arigo.GID{GID: downloadID}
	if err := gid.Unpause(); err != nil {
		slog.ErrorContext(ctx, "Error resuming download", slog.Any("error", err.Error()))
		return err
	}
	return nil
}

func (a *Aria2cDownloader) CancelDownload(ctx context.Context, downloadID string) error {
	gid := arigo.GID{GID: downloadID}
	if err := gid.Remove(); err != nil {
		slog.ErrorContext(ctx, "Error cancelling download", slog.Any("error", err.Error()))
		return err
	}
	return nil
}

func (a *Aria2cDownloader) GetStatus(ctx context.Context, downloadID string) (*models.Status, error) {
	gid := arigo.GID(arigo.GID{GID: downloadID})
	status, err := gid.TellStatus()
	if err != nil {
		slog.ErrorContext(ctx, "Error getting status", slog.Any("error", err.Error()))
		return nil, err
	}

	return &models.Status{
		CompletedLengthInBytes: status.CompletedLength,
		SizeInBytes:            status.TotalLength,
		SpeedInBytesPerSecond:  status.DownloadSpeed,
		Name:                   status.BitTorrent.Info.Name,
		Path:                   status.Dir,
		TaskType:               models.Download,
	}, nil
}
