package downloaders

import (
	"context"
	"log/slog"

	"github.com/MyAnimeStream/arias/aria2"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

type Aria2cDownloader struct {
	client *aria2.Client
}

func NewAria2cDownloader(client *aria2.Client) Aria2cDownloader {
	return Aria2cDownloader{client: client}
}

func (a *Aria2cDownloader) StartDownload(c context.Context, url string) (*models.Status, error) {
	status, err := a.client.DownloadWithContext(c, []string{url}, nil)
	if err != nil {
		slog.ErrorContext(c, "Error starting download", slog.Any("error", err.Error()))
		return nil, err
	}

	return &models.Status{
		CompletedLengthInBytes: status.CompletedLength,
		SizeInBytes:            status.TotalLength,
		SpeedInBytesPerSecond:  status.DownloadSpeed,
		ETAInSeconds:           (status.TotalLength - status.CompletedLength) / status.DownloadSpeed,
		Name:                   status.Bittorrent.Info.Name,
		Path:                   status.Dir,
		TaskType:               models.Download,
	}, nil
}

func (a *Aria2cDownloader) PauseDownload(c context.Context, downloadID string) error {
	err := a.client.Pause(downloadID)
	if err != nil {
		slog.ErrorContext(c, "Error pausing download", slog.Any("error", err.Error()))
		return err
	}

	return nil
}

func (a *Aria2cDownloader) ResumeDownload(c context.Context, downloadID string) error {
	err := a.client.Unpause(downloadID)
	if err != nil {
		slog.ErrorContext(c, "Error resuming download", slog.Any("error", err.Error()))
		return err
	}

	return nil
}

func (a *Aria2cDownloader) CancelDownload(c context.Context, downloadID string) error {
	err := a.client.Remove(downloadID)
	if err != nil {
		slog.ErrorContext(c, "Error cancelling download", slog.Any("error", err.Error()))
		return err
	}

	return nil
}

func (a *Aria2cDownloader) GetStatus(c context.Context, downloadID string) (*models.Status, error) {
	status, err := a.client.TellStatus(downloadID)
	if err != nil {
		slog.ErrorContext(c, "Error getting status", slog.Any("error", err.Error()))
		return nil, err
	}

	return &models.Status{
		CompletedLengthInBytes: status.CompletedLength,
		SizeInBytes:            status.TotalLength,
		SpeedInBytesPerSecond:  status.DownloadSpeed,
		ETAInSeconds:           (status.TotalLength - status.CompletedLength) / status.DownloadSpeed,
		Name:                   status.Bittorrent.Info.Name,
		Path:                   status.Dir,
		TaskType:               models.Download,
	}, nil
}
