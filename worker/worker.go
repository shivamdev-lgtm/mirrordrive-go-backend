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
}

func NewTaskWorker(cacheService services.CacheService, downloader downloaders.Downloader, pollInterval time.Duration, workerID string, consumerID string, context context.Context) *TaskWorker {
	return &TaskWorker{
		cacheService:    cacheService,
		aria2Downloader: downloader,
		pollInterval:    pollInterval,
		context:         context,
		workerID:        workerID,
		consumerID:      consumerID,
	}
}

func (w *TaskWorker) Start(ctx context.Context) {
	for {
		select {
		case <-w.context.Done():
			return
		case <-time.After(w.pollInterval):
			res, err := w.cacheService.DequeueTask(ctx, 1, w.workerID, w.consumerID)
			if err != nil {
				continue
			}

			for _, task := range res {
				slog.InfoContext(ctx, "Processing task", slog.String("task_id", task.ID), slog.String("url", task.URL))
				if _, err := w.aria2Downloader.StartDownload(ctx, task.URL, task.ID); err != nil {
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
