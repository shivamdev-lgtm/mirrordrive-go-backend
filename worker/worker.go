package worker

import (
	"context"
	"time"

	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/services"
	"github.com/shivamdev-lgtm/go-mirror/utils"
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
				if utils.IsMagnetLink(task.URL) {
					w.aria2Downloader.StartDownload(ctx, task.URL)
				}

				err = w.cacheService.AcknowledgeTask(ctx, w.workerID, task.ID)
				if err != nil {
					continue
				}
			}
		}
	}
}
