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

func (a *Aria2cDownloader) StartDownload(ctx context.Context, url string, onComplete OnDownloadCompleteFunc) (string, error) {
	gid, err := a.client.AddURI(arigo.URIs(url), &arigo.Options{
		AllowOverwrite: true,
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error starting download", slog.Any("error", err.Error()))
		return "", err
	}

	a.client.Subscribe(arigo.CompleteEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}

		status, err := a.client.TellStatus(event.GID)
		if err != nil {
			slog.ErrorContext(ctx, "Error getting status on download complete", slog.Any("error", err.Error()))
			return
		}

		filePath := status.Dir + "/" + status.Files[0].Path
		onComplete(event.GID, "", filePath)
	})

	slog.InfoContext(ctx, "Download started", slog.String("gid", gid.String()), slog.String("url", url))

	return gid.GID, nil
}

func (a *Aria2cDownloader) PauseDownload(ctx context.Context, downloadID string) error {
	if err := a.client.Pause(downloadID); err != nil {
		slog.ErrorContext(ctx, "Error pausing download", slog.Any("error", err.Error()))
		return err
	}
	return nil
}

func (a *Aria2cDownloader) ResumeDownload(ctx context.Context, downloadID string) error {
	if err := a.client.Unpause(downloadID); err != nil {
		slog.ErrorContext(ctx, "Error resuming download", slog.Any("error", err.Error()))
		return err
	}
	return nil
}

func (a *Aria2cDownloader) CancelDownload(ctx context.Context, downloadID string) error {
	if err := a.client.Remove(downloadID); err != nil {
		slog.ErrorContext(ctx, "Error cancelling download", slog.Any("error", err.Error()))
		return err
	}
	return nil
}

func (a *Aria2cDownloader) GetStatus(ctx context.Context, downloadID string) (*models.Status, error) {
	status, err := a.client.TellStatus(downloadID)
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
