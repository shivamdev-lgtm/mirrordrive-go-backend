package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/shivamdev-lgtm/go-mirror/services"
	"github.com/shivamdev-lgtm/go-mirror/smtpclient"
	"github.com/shivamdev-lgtm/go-mirror/uploaders"
)

type Worker interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

type TaskWorker struct {
	cacheService     services.CacheService
	dbService        services.Service
	downloadRegistry Registry
	uploader         uploaders.Uploader
	archiveManager   ArchiveManager
	smtpclient       smtpclient.ISMTPClient
	commonAppData    models.CommonEmailData
	pollInterval     time.Duration
	context          context.Context
	workerID         string
	consumerID       string
	channel          chan struct{}
}

func NewTaskWorker(cacheService services.CacheService, dbService services.Service, downloadRegistry Registry, uploader uploaders.Uploader, archiveManager ArchiveManager, smtpclient smtpclient.ISMTPClient, commonAppData models.CommonEmailData, pollInterval time.Duration, workerID string, consumerID string, context context.Context, channel chan struct{}) *TaskWorker {
	return &TaskWorker{
		cacheService:     cacheService,
		dbService:        dbService,
		uploader:         uploader,
		downloadRegistry: downloadRegistry,
		archiveManager:   archiveManager,
		smtpclient:       smtpclient,
		commonAppData:    commonAppData,
		pollInterval:     pollInterval,
		context:          context,
		workerID:         workerID,
		consumerID:       consumerID,
		channel:          channel,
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

				startDownloadOptions := &downloaders.StartDownloadOptions{
					MetadataOnly:  false,
					SelectedFiles: task.SelectedFiles,
					TaskID:        task.ID,
					Handler:       w.handleDownloadEvent,
					IsTorrentFile: false,
				}

				downloader, err := w.downloadRegistry.GetDownloader(task)
				if err != nil {
					<-w.channel
					slog.ErrorContext(ctx, "No suitable downloader found for task", slog.Any("error", err.Error()), slog.String("task_id", task.ID))

					status := &models.Status{
						TaskID:       task.ID,
						Status:       models.TaskFailed,
						ErrorMessage: err.Error(),
					}

					w.cacheService.SaveStatus(ctx, status)
					w.dbService.UpdateTask(ctx, status)
				}

				if task.FilePath != "" {
					startDownloadOptions.IsTorrentFile = true
					slog.InfoContext(ctx, "Task has an uploaded file.", slog.String("task_id", task.ID), slog.String("file_path", task.FilePath))
					_, err = downloader.StartDownload(ctx, task.FilePath, startDownloadOptions)
				} else {
					_, err = downloader.StartDownload(ctx, task.URL, startDownloadOptions)
				}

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
	status.Status = models.TaskDownloading

	w.dbService.UpdateTask(ctx, status)
	w.cacheService.SaveStatus(ctx, status)
}

func (w *TaskWorker) onTorrentMetaDownloadComplete(ctx context.Context, event downloaders.DownloaderEvent) {
	slog.InfoContext(ctx, "Torrent metadata download completed", slog.String("new download_id", event.DownloadID), slog.String("task_id", event.TaskID))

	downloader, err := w.downloadRegistry.GetDownloaderByID(event.TaskID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting downloader by task ID", slog.Any("error", err.Error()), slog.String("task_id", event.TaskID))
		return
	}

	// Here, we changed the download_id to the new one which will download the actual files
	// So, we need to update the status in DB and cache with the new download_id
	if status, err := downloader.GetStatus(ctx, event.DownloadID); err != nil {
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

		w.saveTorrentDetails(ctx, &event, dbStatus)
		w.dbService.UpdateTask(ctx, dbStatus)
		w.cacheService.SaveStatus(ctx, dbStatus)
	}
}

func (w *TaskWorker) saveTorrentDetails(ctx context.Context, event *downloaders.DownloaderEvent, status *models.Status) error {
	var torrentFiles []models.TorrentFile

	for _, file := range event.Files {
		torrentFiles = append(torrentFiles, models.TorrentFile{
			Length: int64(file.Size),
			Path:   strings.Split(file.Name, "/"),
		})
	}

	err := w.dbService.SaveTorrentDetails(ctx, &models.TorrentDetails{
		Info: models.TorrentInfo{
			Name:   status.Name,
			Length: int64(status.SizeInBytes),
			Files:  torrentFiles,
		},
	}, event.InfoHash)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to save torrent details", "error", err.Error())
		return err
	}

	return nil
}

func (w *TaskWorker) onDownloadComplete(ctx context.Context, event downloaders.DownloaderEvent) {
	slog.InfoContext(ctx, "Download completed", slog.String("download_id", event.DownloadID), slog.String("task_id", event.TaskID), slog.String("file_path", event.FilePath))
	<-w.channel

	downloader, err := w.downloadRegistry.GetDownloaderByID(event.TaskID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting downloader by task ID", slog.Any("error", err.Error()), slog.String("task_id", event.TaskID))
		return
	}

	status, err := downloader.GetStatus(ctx, event.DownloadID)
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
	dbStatus.Name = status.Name

	// Do not block downloader thread
	go func(ctx context.Context, event downloaders.DownloaderEvent, status models.Status) {
		var (
			err      error
			destPath string
		)

		eventPath := event.FilePath

		switch status.PostDownloadTask {
		case models.PostDownloadArchive:
			destPath, err = w.archiveFilePath(ctx, event, &status)
			eventPath = destPath // for upload

			removePath := event.FilePath
			if err == nil {
				removePath = path.Join(event.FilePath, status.Name)
			}

			go os.RemoveAll(removePath)

		case models.PostDownloadExtract:
			filePath := path.Join(event.FilePath, status.Name)
			s, statErr := os.Stat(filePath)
			if statErr != nil {
				slog.ErrorContext(ctx, "Error stating downloaded file for extraction", slog.Any("error", statErr.Error()), slog.String("task_id", event.TaskID))
				status.Status = models.TaskFailed
				status.ErrorMessage = statErr.Error()
				status.SpeedInBytesPerSecond = 0
				w.dbService.UpdateTask(ctx, &status)
				w.cacheService.SaveStatus(ctx, &status)
				return
			}

			if s.IsDir() {
				slog.ErrorContext(ctx, "Downloaded file is a directory, cannot extract", slog.String("task_id", event.TaskID))
				err = ErrUnsupportedFmt
			} else {
				destDir := strings.TrimSuffix(filePath, path.Ext(status.Name))
				status.CompletedLengthInBytes = uint64(0)
				status.Status = models.TaskExtracting
				w.cacheService.SaveStatus(ctx, &status)

				err := w.archiveManager.Extract(ctx, filePath, destDir, func(processed, total int64) {
					slog.DebugContext(ctx, "Extracting archive", slog.String("task_id", event.TaskID), slog.Int64("bytes_done", processed), slog.Int64("total_bytes", total), slog.Float64("percent_done", float64(processed)/float64(total)*100.0))
					status.CompletedLengthInBytes = uint64(processed)
					status.SizeInBytes = uint64(total)

					w.cacheService.SaveStatus(ctx, &status)
				})

				if err != nil {
					// We ignore errors for extraction and proceed to upload the original file if extraction fails
					slog.ErrorContext(ctx, "Error extracting archive", slog.Any("error", err.Error()), slog.String("file_path", filePath), slog.String("task_id", event.TaskID))
					go os.RemoveAll(destDir)
				} else {
					// if extraction is successful, we upload the extracted folder and delete the original archive
					go os.RemoveAll(filePath)
				}
			}
		}

		// If post download task failed, do not proceed to upload
		if err != nil && !errors.Is(err, ErrUnsupportedFmt) {
			slog.ErrorContext(ctx, "Error in post download stage", slog.Any("error", err.Error()), slog.String("task_id", event.TaskID))
			status.Status = models.TaskFailed
			status.ErrorMessage = err.Error()
			status.SpeedInBytesPerSecond = 0

			w.dbService.UpdateTask(ctx, &status)
			w.cacheService.SaveStatus(ctx, &status)
			return
		}

		w.dbService.UpdateTask(ctx, &status)
		w.cacheService.SaveStatus(ctx, &status)

		// Start upload
		uploadID, uploadURL, err := w.startUpload(ctx, &status, eventPath)
		if err != nil {
			// already logged in startUpload
			return
		}

		user, err := w.dbService.GetUserByID(ctx, status.InitiatedByUserID)
		if err != nil || user == nil {
			slog.ErrorContext(ctx, "Error fetching user details", slog.Any("error", err.Error()), slog.String("user_id", status.InitiatedByUserID), slog.String("task_id", event.TaskID))
			return
		}

		if err := w.uploader.MakeAccesibleToUser(ctx, uploadID, user.Email); err != nil {
			slog.ErrorContext(ctx, "Could not make the upload accessible to user", slog.String("user_id", status.InitiatedByUserID), slog.String("task_id", status.TaskID), slog.Any("error", err))
		}

		frontendTaskURL, err := url.JoinPath(w.commonAppData.FrontendBaseURL, fmt.Sprintf(models.EmailFrontendTaskDetailsPath, status.TaskID))
		if err != nil {
			slog.ErrorContext(ctx, "Could not create frontend task URL", slog.String("frontend_base_url", w.commonAppData.FrontendBaseURL), slog.String("task_id", status.TaskID), slog.Any("error", err))
			frontendTaskURL = w.commonAppData.FrontendBaseURL // still send email with base URL
		}
		if err := w.smtpclient.SendMailTemplate(ctx, []string{user.Email}, "Your file has been processed", models.TaskCompletedTemplate, models.TaskCompletedEmailData{
			CommonEmailData: &w.commonAppData,
			Name:            user.Name,
			TaskLink:        frontendTaskURL,
			UploadLink:      uploadURL,
		}); err != nil {
			slog.ErrorContext(ctx, "Error sending task completed email", slog.Any("error", err.Error()), slog.String("user_email", user.Email), slog.String("task_id", status.TaskID))
		}
	}(ctx, event, *dbStatus)
}

func (w *TaskWorker) archiveFilePath(ctx context.Context, event downloaders.DownloaderEvent, status *models.Status) (string, error) {
	destPath := path.Join(event.FilePath, status.Name) + ".zip"
	srcPath := path.Join(event.FilePath, status.Name)

	slog.InfoContext(ctx, "Starting to archive downloaded files", slog.String("source_path", srcPath), slog.String("archive_path", destPath), slog.String("task_id", event.TaskID))
	lastProcessedBytes := int64(0)
	lastProgressUpdated := time.Now()

	err := w.archiveManager.Archive(ctx, srcPath, destPath, func(processedBytes, total int64) {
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

		user, e := w.dbService.GetUserByID(ctx, status.InitiatedByUserID)
		if e != nil || user == nil {
			slog.ErrorContext(ctx, "Error fetching user details - unable to send email", slog.Any("error", e.Error()), slog.String("user_id", status.InitiatedByUserID), slog.String("task_id", event.TaskID))
			w.smtpclient.SendMail(ctx, []string{w.commonAppData.SupportEmail}, "Task failed as there was an error archiving files", fmt.Sprintf("Error archiving files for task %s: %s", event.TaskID, err.Error()), models.EmailContentTypeText)
			return "", e
		}

		taskURL, e := url.JoinPath(w.commonAppData.FrontendBaseURL, fmt.Sprintf(models.EmailFrontendTaskDetailsPath, status.TaskID))
		if e != nil {
			slog.ErrorContext(ctx, "Error creating frontend task URL", slog.Any("error", e.Error()), slog.String("task_id", status.TaskID))
			taskURL = w.commonAppData.FrontendBaseURL // fallback to base URL
		}

		dashboardURL, e := url.JoinPath(w.commonAppData.FrontendBaseURL, models.EmailFrontendDashboardPath)
		if e != nil {
			slog.ErrorContext(ctx, "Error creating frontend task URL", slog.Any("error", e.Error()), slog.String("task_id", status.TaskID))
			dashboardURL = w.commonAppData.FrontendBaseURL // fallback to base URL
		}

		w.smtpclient.SendMailTemplate(ctx, []string{w.commonAppData.SupportEmail, user.Email}, "Error archiving files", models.TaskFailedTemplate, models.TaskFailedEmailData{
			CommonEmailData: &w.commonAppData,
			Name:            user.GivenName,
			TaskLink:        taskURL,
			MirrorName:      status.Name,
			ErrorMessage:    err.Error(),
			DashboardURL:    dashboardURL,
		})
		return "", err
	}

	slog.InfoContext(ctx, "Archiving completed", slog.String("archive_path", destPath), slog.String("task_id", event.TaskID))

	return destPath, nil
}

func (w *TaskWorker) onDownloadCancelled(ctx context.Context, event downloaders.DownloaderEvent) {
	slog.InfoContext(ctx, "Download cancelled", slog.String("download_id", event.DownloadID), slog.String("task_id", event.TaskID))

	downloader, err := w.downloadRegistry.GetDownloaderByID(event.TaskID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting downloader by task ID", slog.Any("error", err.Error()), slog.String("task_id", event.TaskID))
		return
	}

	if status, err := downloader.GetStatus(ctx, event.DownloadID); err == nil {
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
	downloader, err := w.downloadRegistry.GetDownloaderByID(event.TaskID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting downloader by task ID", slog.Any("error", err.Error()), slog.String("task_id", event.TaskID))
		return
	}

	if status, err := downloader.GetStatus(ctx, event.DownloadID); err == nil {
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
		if !event.IsMetadataDownload && event.InfoHash != "" {
			w.saveTorrentDetails(ctx, &event, dbStatus)
		}
		w.cacheService.SaveStatus(ctx, dbStatus)
	}
}

func (w *TaskWorker) onDownloadError(ctx context.Context, event downloaders.DownloaderEvent) {
	downloader, err := w.downloadRegistry.GetDownloaderByID(event.TaskID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting downloader by task ID", slog.Any("error", err.Error()), slog.String("task_id", event.TaskID))
		return
	}

	if status, err := downloader.GetStatus(ctx, event.DownloadID); err == nil {
		var dbStatus = &models.Status{
			TaskID:                 event.TaskID,
			DownloadID:             status.DownloadID,
			ErrorMessage:           status.Error,
			Name:                   status.Name,
			Path:                   status.Path,
			SizeInBytes:            status.SizeInBytes,
			CompletedLengthInBytes: status.CompletedLengthInBytes,
			SpeedInBytesPerSecond:  status.SpeedInBytesPerSecond,
			Status:                 models.TaskFailed,
		}

		w.dbService.UpdateTask(ctx, dbStatus)
		w.cacheService.SaveStatus(ctx, dbStatus)
	}
	_ = os.Remove(event.FilePath)
	<-w.channel
}

func (w *TaskWorker) startUpload(ctx context.Context, status *models.Status, filePath string) (string, string, error) {
	slog.InfoContext(ctx, "Starting upload", slog.String("file_path", filePath), slog.String("task_id", status.TaskID))

	defer os.RemoveAll(filePath)

	uploadID, uploadURL, err := w.uploader.Upload(ctx, status.TaskID, filePath, func(uploadedBytes int64, speed int) {
		status.CompletedLengthInBytes = uint64(uploadedBytes)
		status.Status = models.TaskUploading
		status.SpeedInBytesPerSecond = uint(speed)

		w.cacheService.SaveStatus(ctx, status)
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error uploading file", slog.String("file_path", filePath), slog.String("task_id", status.TaskID), slog.Any("error", err))
		status.Status = models.TaskFailed
		status.ErrorMessage = err.Error()
		status.SpeedInBytesPerSecond = 0
		w.dbService.UpdateTask(ctx, status)
		w.cacheService.SaveStatus(ctx, status)
		return "", "", err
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

	return uploadID, uploadURL, nil
}
