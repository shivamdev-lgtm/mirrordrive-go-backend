package downloaders

import (
	"context"
	"log/slog"
	"os"
	"path"
	"sync"
	"time"

	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/siku2/arigo"
)

type Aria2cDownloader struct {
	client                 *arigo.Client
	rootDir                string // Root directory where downloads will be stored.
	progressUpdateInterval uint   // Interval in ms for progress updates.
}

func NewAria2cDownloader(client *arigo.Client, rootDir string, progressUpdateInterval uint) Aria2cDownloader {
	return Aria2cDownloader{client: client, rootDir: rootDir, progressUpdateInterval: progressUpdateInterval}
}

func (a *Aria2cDownloader) startProgressNotifications(ctx context.Context, cancelProgressUpdate context.CancelFunc, gid, taskID, downloadDir string, handler DownloaderEventHandler) {
	ticker := time.NewTicker(time.Duration(a.progressUpdateInterval) * time.Millisecond)
	defer ticker.Stop()
	defer cancelProgressUpdate()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			status, err := a.client.TellStatus(gid)
			if err != nil {
				slog.ErrorContext(ctx, "Failed fetching status", slog.Any("error", err))
				continue
			}

			// Cancel progress updates if progress update is cancelled by passing the progressCtx context
			handler(ctx, DownloaderEvent{
				Type:       EventProgress,
				DownloadID: gid,
				TaskID:     taskID,
				FilePath:   downloadDir,
				DownloadProgress: &DownloadProgress{
					TotalBytes:      uint64(status.TotalLength),
					DownloadedBytes: uint64(status.CompletedLength),
					DownloadSpeed:   status.DownloadSpeed,
				},
			})
		}
	}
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

	// Progress monitoring context
	progressCtx, cancelProgressUpdate := context.WithCancel(ctx)

	// Concurrency-safe mapping for followedBy
	var followedByMap sync.Map // childGID -> parentTaskID

	// Start progress updates in a separate goroutine
	go a.startProgressNotifications(progressCtx, cancelProgressUpdate, gid.GID, taskID, downloadDir, handler)

	// Subscribe to events
	a.client.Subscribe(arigo.ErrorEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}
		cancelProgressUpdate()
		handler(ctx, DownloaderEvent{
			Type:       EventError,
			DownloadID: event.GID,
			TaskID:     taskID,
			FilePath:   downloadDir,
		})
	})

	a.client.Subscribe(arigo.StartEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}
		handler(ctx, DownloaderEvent{
			Type:       EventStart,
			DownloadID: event.GID,
			TaskID:     taskID,
			FilePath:   downloadDir,
		})
	})

	a.client.Subscribe(arigo.CompleteEvent, func(event *arigo.DownloadEvent) {
		status, err := a.client.TellStatus(event.GID)
		if err != nil {
			slog.ErrorContext(ctx, "Failed fetching status", slog.Any("error", err))
			return
		}

		// Case 1: BT metadata complete -> children spawned
		if len(status.FollowedBy) > 0 {
			for _, child := range status.FollowedBy {
				followedByMap.Store(child, taskID)
				cancelProgressUpdate()
				handler(ctx, DownloaderEvent{
					Type:       EventBTMetaComplete,
					DownloadID: child,
					TaskID:     taskID,
					FilePath:   downloadDir,
				})
			}
			return
		}

		// Case 2: Normal completion (parent or child)
		if parentTaskID, ok := followedByMap.Load(event.GID); ok {
			cancelProgressUpdate()
			handler(ctx, DownloaderEvent{
				Type:       EventComplete,
				DownloadID: event.GID,
				TaskID:     parentTaskID.(string),
				FilePath:   downloadDir,
			})
		} else if event.GID == gid.GID {
			cancelProgressUpdate()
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
		cancelProgressUpdate()
		handler(ctx, DownloaderEvent{
			Type:       EventCancelled,
			DownloadID: event.GID,
			TaskID:     taskID,
			FilePath:   downloadDir,
		})
	})

	a.client.Subscribe(arigo.PauseEvent, func(event *arigo.DownloadEvent) {
		if event.GID != gid.GID {
			return
		}
		cancelProgressUpdate()
	})

	slog.InfoContext(ctx, "Download started",
		slog.String("gid", gid.String()), slog.String("url", url))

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
