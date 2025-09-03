package worker

import (
	"context"
	"log/slog"
	"os"
	"path"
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
	cacheService services.CacheService
	dbService    services.Service
	downloader   downloaders.Downloader
	uploader     uploaders.Uploader
	pollInterval time.Duration
	context      context.Context
	workerID     string
	consumerID   string
	channel      chan struct{}
}

func NewTaskWorker(cacheService services.CacheService, dbService services.Service, downloader downloaders.Downloader, uploader uploaders.Uploader, pollInterval time.Duration, workerID string, consumerID string, context context.Context, channel chan struct{}) *TaskWorker {
	return &TaskWorker{
		cacheService: cacheService,
		dbService:    dbService,
		downloader:   downloader,
		uploader:     uploader,
		pollInterval: pollInterval,
		context:      context,
		workerID:     workerID,
		consumerID:   consumerID,
		channel:      channel,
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
					if err := w.cacheService.SaveStatus(ctx, status); err != nil {
						slog.ErrorContext(ctx, "Error saving task status to cache", slog.Any("error", err.Error()), slog.String("task_id", task.ID))
					}
				}

				_, err = w.downloader.StartDownload(ctx, task.URL, task.ID, w.handleDownloadEvent)
				if err != nil {
					<-w.channel
					slog.ErrorContext(ctx, "Failed to start download", slog.Any("error", err.Error()))

					status := &models.Status{
						TaskID:       task.ID,
						Status:       models.TaskFailed,
						ErrorMessage: err.Error(),
					}
					if err := w.cacheService.SaveStatus(ctx, status); err != nil {
						slog.ErrorContext(ctx, "Error saving task status to cache", slog.Any("error", err.Error()), slog.String("task_id", task.ID))
					}

					if err := w.dbService.UpdateTask(ctx, status); err != nil {
						slog.ErrorContext(ctx, "Error saving task status to cache", slog.Any("error", err.Error()), slog.String("task_id", task.ID))
					}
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

func (w *TaskWorker) handleDownloadEvent(ctx context.Context, event downloaders.DownloaderEvent) {
	switch event.Type {
	case downloaders.EventStart:
		w.onDownloadStarted(ctx, event)
	case downloaders.EventProgress:
		w.onDownloadProgress(ctx, event)
	case downloaders.EventComplete:
		w.onDownloadComplete(ctx, event)
	case downloaders.EventCancelled:
		w.onDownloadCancelled(ctx, event)
	case downloaders.EventError:
		w.onDownloadError(ctx, event)
	case downloaders.EventBTMetaComplete:
		w.onTorrentMetaDownloadComplete(ctx, event)
	}
}

func (w *TaskWorker) onDownloadProgress(ctx context.Context, event downloaders.DownloaderEvent) {
	if ctx.Err() != nil {
		slog.DebugContext(ctx, "context cancelled, skipping progress update", slog.String("download_id", event.DownloadID), slog.String("task_id", event.TaskID))
		return
	}

	slog.DebugContext(ctx, "Download progress", slog.String("download_id", event.DownloadID), slog.String("task_id", event.TaskID), slog.Uint64("downloaded_bytes", event.DownloadedBytes), slog.Uint64("total_bytes", event.TotalBytes), slog.Any("speed_bytes_per_sec", event.DownloadSpeed))

	status, err := w.cacheService.GetStatus(ctx, event.TaskID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting status from cache", slog.Any("error", err.Error()), slog.String("task_id", event.TaskID))
		return
	}

	status.TaskID = event.TaskID
	status.CompletedLengthInBytes = event.DownloadedBytes
	status.SizeInBytes = event.TotalBytes
	status.SpeedInBytesPerSecond = event.DownloadSpeed
	status.PeerCount = event.PeerCount
	status.SeedCount = event.SeedCount

	w.dbService.UpdateTask(ctx, status)
	w.cacheService.SaveStatus(ctx, status)
}

func (w *TaskWorker) onTorrentMetaDownloadComplete(ctx context.Context, event downloaders.DownloaderEvent) {
	slog.InfoContext(ctx, "Torrent metadata download completed", slog.String("new download_id", event.DownloadID), slog.String("task_id", event.TaskID))

	// Here, we changed the download_id to the new one which will download the actual files
	// So, we need to update the status in DB and cache with the new download_id
	if status, err := w.downloader.GetStatus(ctx, event.DownloadID); err != nil {
		slog.ErrorContext(ctx, "Error getting download status", slog.Any("error", err.Error()), slog.String("download_id", event.DownloadID))
		return
	} else {
		var dbStatus = &models.Status{
			TaskID:                 event.TaskID,
			DownloadID:             status.DownloadID,
			ErrorMessage:           status.Error,
			Name:                   status.Name,
			Path:                   status.Path,
			SizeInBytes:            status.SizeInBytes,
			CompletedLengthInBytes: status.CompletedLengthInBytes,
			SpeedInBytesPerSecond:  status.SpeedInBytesPerSecond,
			Status:                 models.TaskDownloading,
		}

		w.dbService.UpdateTask(ctx, dbStatus)
		w.cacheService.SaveStatus(ctx, dbStatus)
	}
}

func (w *TaskWorker) onDownloadComplete(ctx context.Context, event downloaders.DownloaderEvent) {
	slog.InfoContext(ctx, "Download completed", slog.String("download_id", event.DownloadID), slog.String("task_id", event.TaskID), slog.String("file_path", event.FilePath))
	<-w.channel

	status, err := w.downloader.GetStatus(ctx, event.DownloadID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting download status", slog.Any("error", err.Error()), slog.String("download_id", event.DownloadID))
		return
	}

	dbStatus, err := w.cacheService.GetStatus(ctx, event.TaskID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting status from cache", slog.Any("error", err.Error()), slog.String("task_id", event.TaskID))
		return
	}

	dbStatus.SizeInBytes = status.SizeInBytes
	dbStatus.CompletedLengthInBytes = status.CompletedLengthInBytes

	eventPath := event.FilePath

	// Do not block downloader thread
	go func(ctx context.Context, event downloaders.DownloaderEvent, status models.Status) {
		if status.PostDownloadTask == models.PostDownloadArchive {
			filePath, err := w.archiveFilePath(ctx, event, &status)
			if err != nil {
				slog.ErrorContext(ctx, "Error archiving file", slog.Any("error", err.Error()), slog.String("task_id", event.TaskID))
				status.Status = models.TaskFailed
				status.ErrorMessage = err.Error()
				status.SpeedInBytesPerSecond = 0
				w.dbService.UpdateTask(ctx, &status)
				w.cacheService.SaveStatus(ctx, &status)
				return
			}

			eventPath = filePath
			slog.InfoContext(ctx, "Files archived", slog.String("archive_path", eventPath), slog.String("task_id", event.TaskID))
		}

		status.Status = models.TaskUploading
		w.dbService.UpdateTask(ctx, &status)
		w.cacheService.SaveStatus(ctx, &status)

		// Upload in background
		w.startUpload(ctx, &status, eventPath)
	}(ctx, event, *dbStatus)
}

func (w *TaskWorker) archiveFilePath(ctx context.Context, event downloaders.DownloaderEvent, status *models.Status) (string, error) {
	destPath := path.Join(event.FilePath, status.Name) + ".zip"
	srcPath := path.Join(event.FilePath, status.Name)

	slog.InfoContext(ctx, "Starting to archive downloaded files", slog.String("source_path", srcPath), slog.String("archive_path", destPath), slog.String("task_id", event.TaskID))
	lastProcessedBytes := int64(0)
	lastProgressUpdated := time.Now()

	archiver := NewZipArchiver(3 * time.Second)
	err := archiver.ArchiveWithProgress(ctx, srcPath, destPath, func(processedBytes, total int64) {
		slog.DebugContext(ctx, "Archiving progress", slog.String("task_id", event.TaskID), slog.Int64("bytes_done", processedBytes), slog.Int64("total_bytes", total), slog.Float64("percent_done", float64(processedBytes)/float64(total)*100.0))
		status.CompletedLengthInBytes = uint64(processedBytes)
		status.SizeInBytes = uint64(total)
		timePassed := uint64(time.Since(lastProgressUpdated).Seconds())
		if timePassed != 0 {
			status.SpeedInBytesPerSecond = uint(uint64(processedBytes-lastProcessedBytes) / timePassed)
		}
		status.Status = models.TaskArchiving

		lastProcessedBytes = processedBytes
		lastProgressUpdated = time.Now()
		w.cacheService.SaveStatus(ctx, status)
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error archiving files", slog.Any("error", err.Error()), slog.String("source_dir", srcPath), slog.String("archive_path", destPath), slog.String("task_id", event.TaskID))
		status.Status = models.TaskFailed
		status.ErrorMessage = err.Error()
		status.SpeedInBytesPerSecond = 0
		w.dbService.UpdateTask(ctx, status)
		w.cacheService.SaveStatus(ctx, status)
		_ = os.RemoveAll(event.FilePath)
		return "", err
	}

	slog.InfoContext(ctx, "Archiving completed", slog.String("archive_path", destPath), slog.String("task_id", event.TaskID))
	go os.RemoveAll(srcPath) // remove the original files in background, not blocking the main flow

	return destPath, nil
}

func (w *TaskWorker) onDownloadCancelled(ctx context.Context, event downloaders.DownloaderEvent) {
	slog.InfoContext(ctx, "Download cancelled", slog.String("download_id", event.DownloadID), slog.String("task_id", event.TaskID))

	if status, err := w.downloader.GetStatus(ctx, event.DownloadID); err == nil {
		var dbStatus = &models.Status{
			TaskID:                 event.TaskID,
			DownloadID:             status.DownloadID,
			ErrorMessage:           status.Error,
			Name:                   status.Name,
			Path:                   status.Path,
			SizeInBytes:            status.SizeInBytes,
			CompletedLengthInBytes: status.CompletedLengthInBytes,
			SpeedInBytesPerSecond:  status.SpeedInBytesPerSecond,
			Status:                 models.TaskDownloading,
		}

		w.dbService.UpdateTask(ctx, dbStatus)
		w.cacheService.SaveStatus(ctx, dbStatus)
	}

	_ = os.Remove(event.FilePath)
	<-w.channel
}

func (w *TaskWorker) onDownloadStarted(ctx context.Context, event downloaders.DownloaderEvent) {
	<-time.After(3 * time.Second)
	if status, err := w.downloader.GetStatus(ctx, event.DownloadID); err == nil {
		var dbStatus = &models.Status{
			TaskID:                 event.TaskID,
			DownloadID:             status.DownloadID,
			ErrorMessage:           status.Error,
			Name:                   status.Name,
			Path:                   status.Path,
			SizeInBytes:            status.SizeInBytes,
			CompletedLengthInBytes: status.CompletedLengthInBytes,
			SpeedInBytesPerSecond:  status.SpeedInBytesPerSecond,
			Status:                 models.TaskDownloading,
		}

		w.dbService.UpdateTask(ctx, dbStatus)
		w.cacheService.SaveStatus(ctx, dbStatus)
	}
}

func (w *TaskWorker) onDownloadError(ctx context.Context, event downloaders.DownloaderEvent) {
	if status, err := w.downloader.GetStatus(ctx, event.DownloadID); err == nil {
		var dbStatus = &models.Status{
			TaskID:                 event.TaskID,
			DownloadID:             status.DownloadID,
			ErrorMessage:           status.Error,
			Name:                   status.Name,
			Path:                   status.Path,
			SizeInBytes:            status.SizeInBytes,
			CompletedLengthInBytes: status.CompletedLengthInBytes,
			SpeedInBytesPerSecond:  status.SpeedInBytesPerSecond,
			Status:                 models.TaskDownloading,
		}

		w.dbService.UpdateTask(ctx, dbStatus)
		w.cacheService.SaveStatus(ctx, dbStatus)
	}
	_ = os.Remove(event.FilePath)
	<-w.channel
}

func (w *TaskWorker) startUpload(ctx context.Context, status *models.Status, filePath string) {
	slog.InfoContext(ctx, "Starting upload", slog.String("file_path", filePath), slog.String("task_id", status.TaskID))

	lastUpdated := time.Now()
	lastUploaded := int64(0)
	defer os.RemoveAll(filePath)

	uploadID, uploadURL, err := w.uploader.Upload(ctx, status.TaskID, filePath, func(uploadedBytes int64) {
		status.CompletedLengthInBytes = uint64(uploadedBytes)
		status.Status = models.TaskUploading
		status.SpeedInBytesPerSecond = uint(uploadedBytes-lastUploaded) / (uint(time.Since(lastUpdated).Seconds()) + 1)

		lastUpdated = time.Now()
		lastUploaded = uploadedBytes

		w.cacheService.SaveStatus(ctx, status)
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error uploading file", slog.String("file_path", filePath), slog.String("task_id", status.TaskID), slog.Any("error", err))
		status.Status = models.TaskFailed
		status.ErrorMessage = err.Error()
		status.SpeedInBytesPerSecond = 0
		w.dbService.UpdateTask(ctx, status)
		w.cacheService.SaveStatus(ctx, status)
		return
	}

	slog.InfoContext(ctx, "Upload completed", slog.String("file_path", filePath), slog.String("task_id", status.TaskID), slog.String("upload_id", uploadID), slog.Any("error", err))

	status.Status = models.TaskCompleted
	status.SpeedInBytesPerSecond = 0
	status.UploadID = uploadID
	status.UploadURL = uploadURL

	go func(status models.Status) {
		w.dbService.UpdateTask(ctx, &status)
		w.cacheService.SaveStatus(ctx, &status)
	}(*status)

	if status.InitiatedByUserID == "" {
		// fallback to fetch from DB if not present in cache status
		status, err = w.dbService.GetTaskStatusByID(ctx, status.TaskID)
		if err != nil {
			slog.ErrorContext(ctx, "Error fetching task status from DB", slog.Any("error", err.Error()), slog.String("task_id", status.TaskID))
			return
		}
	}

	userEmail, err := w.dbService.GetEmailByUserID(ctx, status.InitiatedByUserID)
	if err == nil && userEmail != "" {
		_ = w.uploader.MakeAccesibleToUser(ctx, uploadID, userEmail)
		return
	}

	slog.WarnContext(ctx, "Could not fetch user email to make the upload accessible", slog.String("user_id", status.InitiatedByUserID), slog.Any("error", err))
}
