package worker

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/shivamdev-lgtm/go-mirror/services"
	"github.com/shivamdev-lgtm/go-mirror/uploaders"
)

type Worker interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

type TaskWorker struct {
	cacheService    services.CacheService
	dbService       services.Service
	aria2Downloader downloaders.Downloader
	uploader        uploaders.Uploader
	pollInterval    time.Duration
	context         context.Context
	workerID        string
	consumerID      string
	channel         chan struct{}
}

func NewTaskWorker(cacheService services.CacheService, dbService services.Service, downloader downloaders.Downloader, uploader uploaders.Uploader, pollInterval time.Duration, workerID string, consumerID string, context context.Context, channel chan struct{}) *TaskWorker {
	return &TaskWorker{
		cacheService:    cacheService,
		dbService:       dbService,
		aria2Downloader: downloader,
		uploader:        uploader,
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
		case <-time.After(w.pollInterval):
			res, err := w.cacheService.DequeueTask(ctx, 1, w.workerID, w.consumerID)
			if err != nil {
				continue
			}

			if len(res) != 0 {
				w.channel <- struct{}{}
			}

			for _, task := range res {
				slog.InfoContext(ctx, "Processing task", slog.String("task_id", task.ID), slog.String("url", task.URL))

				if status, err := w.dbService.GetTaskStatusByID(ctx, task.ID); err != nil {
					slog.ErrorContext(ctx, "Error fetching task status from DB", slog.Any("error", err.Error()), slog.String("task_id", task.ID))
					<-w.channel
					continue
				} else {
					// Update cache with DB status to ensure consistency
					if err := w.cacheService.SaveStatus(ctx, status); err != nil {
						slog.ErrorContext(ctx, "Error saving task status to cache", slog.Any("error", err.Error()), slog.String("task_id", task.ID))
					}
				}
				if _, err := w.aria2Downloader.StartDownload(ctx, task.URL, task.ID, w.onDownloadComplete, w.onDownloadCancelled, w.onDownloadError, w.onDownloadStarted); err != nil {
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

	if status, err := w.aria2Downloader.GetStatus(context, downloadID); err != nil {
		slog.ErrorContext(context, "Error getting download status", slog.Any("error", err.Error()), slog.String("download_id", downloadID))
	} else {
		status.TaskID = taskID
		slog.InfoContext(context, "Download completed", slog.String("download_id", downloadID), slog.String("task_id", taskID))
		w.dbService.UpdateTask(context, status)
		w.cacheService.SaveStatus(context, status)

		// Start upload in a separate goroutine to avoid blocking aria2c callbacks
		go func() {
			last_updated_time := time.Now()
			last_uploaded_bytes := int64(0)

			defer os.RemoveAll(filePath)
			uploadID, _, err := w.uploader.Upload(context, filePath, int64(status.SizeInBytes), func(uploaded_bytes, percentage int64) {
				slog.InfoContext(context, "Upload progress", slog.String("task_id", taskID), slog.Int64("uploaded_bytes", uploaded_bytes), slog.Int64("percentage", percentage))

				status.CompletedLengthInBytes = uint64(uploaded_bytes)
				status.UpdatedAtUTC = time.Now().UTC().Format(time.RFC3339)
				status.TaskType = models.TaskUploading

				// Update speed
				status.SpeedInBytesPerSecond = uint(uploaded_bytes-last_uploaded_bytes) / (uint(time.Since(last_updated_time).Seconds()) + 1)

				last_updated_time = time.Now()
				last_uploaded_bytes = uploaded_bytes

				w.cacheService.SaveStatus(context, status)
			})
			if err != nil {
				slog.ErrorContext(context, "Error uploading file", slog.Any("error", err.Error()), slog.String("file_path", filePath))
				status.TaskType = models.TaskFailed
				status.ErrorMessage = err.Error()
				status.SpeedInBytesPerSecond = 0
				w.dbService.UpdateTask(context, status)
				w.cacheService.SaveStatus(context, status)
				return
			}

			slog.InfoContext(context, "Upload completed", slog.String("upload_id", uploadID), slog.String("task_id", taskID), slog.String("file_path", filePath))

			status.TaskType = models.TaskCompleted
			status.SpeedInBytesPerSecond = 0
			status.UploadID = uploadID
			w.dbService.UpdateTask(context, status)
			w.cacheService.SaveStatus(context, status)

			if status.InitiatedByUserID == "" {
				// fallback to fetch from DB if not present in cache status
				status, err = w.dbService.GetTaskStatusByID(context, taskID)
				if err != nil {
					slog.ErrorContext(context, "Error fetching task status from DB", slog.Any("error", err.Error()), slog.String("task_id", taskID))
					return
				}
			}

			userEmail, err := w.dbService.GetEmailByUserID(context, status.InitiatedByUserID)
			if err != nil || userEmail == "" {
				slog.ErrorContext(context, "Error fetching user email", slog.Any("error", err.Error()), slog.String("user_id", status.InitiatedByUserID))
			} else {
				if err := w.uploader.MakeAccesibleToUser(context, uploadID, userEmail); err != nil {
					slog.ErrorContext(context, "Error making file accessible to user", slog.Any("error", err.Error()), slog.String("upload_id", uploadID), slog.String("user_email", userEmail))
				}
			}
		}()
	}
}

func (w *TaskWorker) onDownloadCancelled(context context.Context, downloadID, taskID, filePath string) {
	slog.InfoContext(context, "Download cancelled", slog.String("download_id", downloadID), slog.String("task_id", taskID), slog.String("file_path", filePath))

	if status, err := w.aria2Downloader.GetStatus(context, downloadID); err != nil {
		slog.ErrorContext(context, "Error getting download status", slog.Any("error", err.Error()), slog.String("download_id", downloadID))
	} else {
		status.TaskID = taskID
		slog.InfoContext(context, "Download completed", slog.String("download_id", downloadID), slog.String("task_id", taskID))
		w.dbService.UpdateTask(context, status)
		w.cacheService.SaveStatus(context, status)
	}

	if err := os.Remove(filePath); err != nil {
		slog.ErrorContext(context, "Error removing file after cancellation", slog.Any("error", err.Error()), slog.String("file_path", filePath))
	}

	<-w.channel
}

func (w *TaskWorker) onDownloadStarted(context context.Context, downloadID, taskID, filePath string) {
	// Wait for 5 seconds to allow aria2 to initialize the download properly
	<-time.After(3 * time.Second)

	if status, err := w.aria2Downloader.GetStatus(context, downloadID); err != nil {
		slog.ErrorContext(context, "Error getting download status", slog.Any("error", err.Error()), slog.String("download_id", downloadID))
	} else {
		status.TaskID = taskID
		status.DownloadID = downloadID
		slog.InfoContext(context, "Download started", slog.String("download_id", downloadID), slog.String("task_id", taskID), slog.String("file_path", filePath), slog.String("message", status.ErrorMessage))
		w.dbService.UpdateTask(context, status)
		w.cacheService.SaveStatus(context, status)
	}
}

func (w *TaskWorker) onDownloadError(context context.Context, downloadID, taskID, filePath string) {
	if status, err := w.aria2Downloader.GetStatus(context, downloadID); err != nil {
		slog.ErrorContext(context, "Error getting download status", slog.Any("error", err.Error()), slog.String("download_id", downloadID))
	} else {
		status.TaskID = taskID
		slog.InfoContext(context, "Download error", slog.String("download_id", downloadID), slog.String("task_id", taskID), slog.String("file_path", filePath), slog.String("message", status.ErrorMessage))
		w.dbService.UpdateTask(context, status)
		w.cacheService.SaveStatus(context, status)
	}

	if err := os.Remove(filePath); err != nil {
		slog.ErrorContext(context, "Error removing file after download error", slog.Any("error", err.Error()), slog.String("file_path", filePath))
	}

	<-w.channel
}
