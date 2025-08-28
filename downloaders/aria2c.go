package downloaders

import (
	"context"
	"log/slog"
	"os"
	"path"

	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/siku2/arigo"
)

type Aria2cDownloader struct {
	client  *arigo.Client
	rootDir string // Root directory where downloads will be stored.
}

func NewAria2cDownloader(client *arigo.Client, rootDir string) Aria2cDownloader {
	return Aria2cDownloader{client: client, rootDir: rootDir}
}

func (a *Aria2cDownloader) StartDownload(ctx context.Context, url, taskID string, onComplete, onCancelled, onError, onStart DownloaderEventFunc) (string, error) {
	downloadDir := path.Join(a.rootDir, "downloads", taskID)
	if err := os.MkdirAll(downloadDir, os.ModePerm); err != nil {
		slog.ErrorContext(ctx, "Error creating download directory", slog.Any("error", err.Error()))
		return "", err
	}

	gid, err := a.client.AddURI(arigo.URIs(url), &arigo.Options{
		AllowOverwrite: true,
		Dir:            downloadDir,
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error starting download", slog.Any("error", err.Error()))
		return "", err
	}

	a.client.Subscribe(arigo.ErrorEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}

		slog.ErrorContext(ctx, "Download error", slog.String("gid", event.GID), slog.String("message", "Download failed"))
		onError(ctx, event.GID, taskID, downloadDir)
	})

	a.client.Subscribe(arigo.StartEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}

		onStart(ctx, event.GID, taskID, downloadDir)
	})

	a.client.Subscribe(arigo.CompleteEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}

		onComplete(ctx, event.GID, taskID, downloadDir)
	})

	a.client.Subscribe(arigo.StopEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}

		onCancelled(ctx, event.GID, taskID, downloadDir)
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
		DownloadID:             status.GID,
		CompletedLengthInBytes: uint64(status.CompletedLength),
		SizeInBytes:            uint64(status.TotalLength),
		SpeedInBytesPerSecond:  status.DownloadSpeed,
		Name:                   path.Base(status.Files[0].Path),
		Path:                   status.Dir,
		TaskType:               models.TaskDownloading,
		ErrorMessage:           status.ErrorMessage,
	}, nil
}
