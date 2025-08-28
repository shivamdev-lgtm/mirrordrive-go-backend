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

func (a *Aria2cDownloader) StartDownload(ctx context.Context, url, taskID string, handler DownloaderEventHandler) (string, error) {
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

	// Subscribe to events
	a.client.Subscribe(arigo.ErrorEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}
		handler(ctx, DownloaderEvent{Type: EventError, DownloadID: event.GID, TaskID: taskID, FilePath: downloadDir})
	})

	a.client.Subscribe(arigo.StartEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}
		handler(ctx, DownloaderEvent{Type: EventStart, DownloadID: event.GID, TaskID: taskID, FilePath: downloadDir})
	})

	// Map to track parent-child relations
	followedByMap := make(map[string]string) // childGID -> parentTaskID

	a.client.Subscribe(arigo.CompleteEvent, func(event *arigo.DownloadEvent) {
		status, err := a.client.TellStatus(event.GID)
		if err != nil {
			slog.ErrorContext(ctx, "Failed fetching status", slog.Any("error", err))
			return
		}

		// Case 1: Parent BT metadata is complete -> new child GIDs spawned
		if len(status.FollowedBy) > 0 {
			for _, child := range status.FollowedBy {
				followedByMap[child] = taskID
				handler(ctx, DownloaderEvent{
					Type:       EventBTMetaComplete,
					DownloadID: child,
					TaskID:     taskID,
					FilePath:   downloadDir,
				})
			}
			return
		}

		// Case 2: Normal completion (could be parent without FollowedBy or a child)
		parentTaskID, ok := followedByMap[event.GID]
		if ok {
			// Child completion
			handler(ctx, DownloaderEvent{
				Type:       EventComplete,
				DownloadID: event.GID,
				TaskID:     parentTaskID,
				FilePath:   downloadDir,
			})
		} else if event.GID == gid.GID {
			// Parent completion (non-BT download)
			handler(ctx, DownloaderEvent{
				Type:       EventComplete,
				DownloadID: event.GID,
				TaskID:     taskID,
				FilePath:   downloadDir,
			})
		}
	})

	a.client.Subscribe(arigo.StopEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}

		handler(ctx, DownloaderEvent{Type: EventCancelled, DownloadID: event.GID, TaskID: taskID, FilePath: downloadDir})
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

	var name string
	if status.BitTorrent.Info.Name != "" {
		name = status.BitTorrent.Info.Name
	} else if len(status.Files) > 0 {
		name = path.Base(status.Files[0].Path)
	} else {
		// This should ideally never happen, but just in case
		name = "unknown"
	}

	return &models.Status{
		DownloadID:             status.GID,
		CompletedLengthInBytes: uint64(status.CompletedLength),
		SizeInBytes:            uint64(status.TotalLength),
		SpeedInBytesPerSecond:  status.DownloadSpeed,
		Name:                   name,
		Path:                   status.Dir,
		TaskType:               models.TaskDownloading,
		ErrorMessage:           status.ErrorMessage,
	}, nil
}
