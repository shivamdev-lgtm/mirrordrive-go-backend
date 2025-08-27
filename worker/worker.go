package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/services"
)

type Worker interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

type TaskWorker struct {
	cacheService    services.CacheService
	aria2Downloader downloaders.Downloader
	pollInterval    time.Duration
	context         context.Context
	workerID        string
	consumerID      string
	channel         chan struct{}
}

func NewTaskWorker(cacheService services.CacheService, downloader downloaders.Downloader, pollInterval time.Duration, workerID string, consumerID string, context context.Context, channel chan struct{}) *TaskWorker {
	return &TaskWorker{
		cacheService:    cacheService,
		aria2Downloader: downloader,
		pollInterval:    pollInterval,
		context:         context,
		workerID:        workerID,
		consumerID:      consumerID,
		channel:         channel,
	}
}

func (w *TaskWorker) Start(ctx context.Context) {
	for {
		select {
		case <-w.context.Done():
			return
		default:
			res, err := w.cacheService.DequeueTask(ctx, 1, w.workerID, w.consumerID)
			if err != nil {
				continue
			}

			if len(res) != 0 {
				w.channel <- struct{}{}
			}

			for _, task := range res {
				slog.InfoContext(ctx, "Processing task", slog.String("task_id", task.ID), slog.String("url", task.URL))
				if _, err := w.aria2Downloader.StartDownload(ctx, task.URL, func(downloadID, taskID, filePath string) {
					w.onDownloadComplete(ctx, downloadID, taskID, filePath)
				}); err != nil {
					<-w.channel
					slog.ErrorContext(ctx, "Failed to start download", slog.Any("error", err.Error()))
					continue
				}

				slog.InfoContext(ctx, "Started task", slog.String("task_id", task.ID), slog.String("url", task.URL))
				err = w.cacheService.AcknowledgeTask(ctx, w.workerID, task.QueueID)
				if err != nil {
					continue
				}
			}
		}
	}
}

func (w *TaskWorker) onDownloadComplete(context context.Context, downloadID, taskID, filePath string) {
	slog.InfoContext(context, "Download completed", slog.String("download_id", downloadID), slog.String("task_id", taskID), slog.String("file_path", filePath))
	<-w.channel
}
