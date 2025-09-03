package uploaders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

const (
	GoogleDriveFolderMimeType = "application/vnd.google-apps.folder"
	GoogleDriveFolderURL =  "https://drive.google.com/drive/folders/%s"
	GoogleDriveFileURL =  "https://drive.google.com/file/d/%s/view" 
)

type Uploader interface {
	Upload(ctx context.Context, taskID, filePath string, onProgress func(uploaded_bytes int64)) (string, string, error)
	MakeAccesibleToUser(ctx context.Context, ID, userEmail string) error
	Delete(fileID string) error
	CancelUpload(fileID string) error
}

type GoogleDriveUploader struct {
	client       *drive.Service
	rootFolderID string
}

func NewGoogleDriveUploader(client *drive.Service, rootFolderID string) GoogleDriveUploader {
	return GoogleDriveUploader{
		client:       client,
		rootFolderID: rootFolderID,
	}
}

var (
	ErrUploadCancelled = errors.New("upload cancelled")
	ErrUploadFailed    = errors.New("upload failed")
	ErrFailedToCreate  = errors.New("failed to create file/folder")
	ErrCouldNotStat    = errors.New("could not read file/folder")
	ErrCouldNotOpen    = errors.New("could not open file")
)

// UploadToDrive uploads a file or folder recursively to Google Drive.
func (u *GoogleDriveUploader) uploadToDrive(
	ctx context.Context,
	localPath, parentID string,
	uploadedSoFar *int64,
	onProgress func(uploadedSoFar int64),
) (string, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return "", err
	}

	if info.IsDir() {
		// Create folder on Drive
		createdFolder, err := u.createFolder(ctx, info.Name(), parentID)
		if err != nil {
			slog.ErrorContext(ctx, "Error creating folder on Drive", slog.Any("error", err.Error()))
			return "", err
		}

		entries, err := os.ReadDir(localPath)
		if err != nil {
			return "", err
		}

		for _, entry := range entries {
			childPath := filepath.Join(localPath, entry.Name())
			if entry.IsDir() {
				_, err := u.uploadToDrive(ctx, childPath, createdFolder.Id, uploadedSoFar, onProgress)
				if err != nil {
					return "", err
				}
			} else {
				_, err := u.uploadFile(ctx, childPath, createdFolder.Id, uploadedSoFar, onProgress)
				if err != nil {
					return "", err
				}
			}
		}

		return createdFolder.Id, nil
	}

	// Handle single file
	fileID, err := u.uploadFile(ctx, localPath, parentID, uploadedSoFar, onProgress)
	if err != nil {
		slog.ErrorContext(ctx, "Error uploading file to Drive", slog.Any("error", err.Error()))
		return "", err
	}
	return fileID, nil
}

func (u *GoogleDriveUploader) uploadFile(
	ctx context.Context,
	path, parentID string,
	uploadedSoFar *int64,
	onProgress func(uploadedSoFar int64),
) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	info, _ := f.Stat()

	fileMeta := &drive.File{Name: info.Name()}
	if parentID != "" {
		fileMeta.Parents = []string{parentID}
	}

	var createdFile *drive.File

	err = retryWithExponentialBackoff(func() error {
		var e error

		call := u.client.Files.
			Create(fileMeta).
			SupportsAllDrives(true).
			Context(ctx).
			Media(f, googleapi.ChunkSize(50*1024*1024)). // resumable upload
			ProgressUpdater(func(current, total int64) {
				delta := current - atomic.LoadInt64(uploadedSoFar)
				if delta > 0 {
					newVal := atomic.AddInt64(uploadedSoFar, delta)
					if onProgress != nil {
						onProgress(newVal)
					}
				}
			})

		createdFile, e = call.Do()
		if e != nil {
			if gErr, ok := e.(*googleapi.Error); ok {
				// Retry on 429 (Too Many Requests)
				if gErr.Code == http.StatusTooManyRequests {
					if retryAfter := gErr.Header.Get("Retry-After"); retryAfter != "" {
						slog.InfoContext(ctx, "Received 429 with Retry-After header while uploading file to Drive",
							slog.String("retry_after", retryAfter))
						if waitSec, parseErr := strconv.Atoi(retryAfter); parseErr == nil {
							time.Sleep(time.Duration(waitSec) * time.Second)
						}
					}

					slog.InfoContext(ctx, "Retryable error while uploading file to Drive", slog.Any("error", e.Error()))
					return e
				}
				// Retry on 5xx
				if gErr.Code >= http.StatusInternalServerError && gErr.Code <= 599 {
					slog.ErrorContext(ctx, "Retryable error while uploading file to Drive", slog.Any("error", e.Error()))
					return e
				}
			}

			slog.ErrorContext(ctx, "Non-retryable error while uploading file to Drive! Stopping", slog.Any("error", e.Error()))
			return backoffPermanentError{e}
		}

		return nil
	}, 5, 500*time.Millisecond, 30*time.Second)

	if err != nil {
		slog.ErrorContext(ctx, "Error uploading file to Drive", slog.Any("error", err.Error()))
		return "", err
	}

	return createdFile.Id, nil
}

func (u *GoogleDriveUploader) createFolder(ctx context.Context, name string, parentID string) (*drive.File, error) {
	folderMeta := &drive.File{
		Name:     name,
		MimeType: GoogleDriveFolderMimeType,
	}

	if parentID != "" {
		folderMeta.Parents = []string{parentID}
	}

	var createdFolder *drive.File

	err := retryWithExponentialBackoff(func() error {
		var e error
		createdFolder, e = u.client.Files.
			Create(folderMeta).
			SupportsAllDrives(true).
			Context(ctx).
			Do()
		if e != nil {
			if gErr, ok := e.(*googleapi.Error); ok {
				// Retry on 429 or 5xx
				if gErr.Code == http.StatusTooManyRequests || (gErr.Code >= http.StatusInternalServerError && gErr.Code <= 599) {
					slog.ErrorContext(ctx, "Retryable error while creating folder on Drive", slog.Any("error", e.Error()))
					return e
				}
			}

			slog.ErrorContext(ctx, "Non-retryable error while creating folder on Drive! Stopping", slog.Any("error", e.Error()))
			// Fail immediately for other errors (auth, 4xx, etc.)
			return backoffPermanentError{e}
		}
		return nil
	}, 5, 500*time.Millisecond, 30*time.Second)

	if err != nil {
		return nil, err
	}

	return createdFolder, nil
}

func (u *GoogleDriveUploader) Upload(
	ctx context.Context,
	taskID, filePath string,
	onProgress func(uploadedSoFar int64),
) (string, string, error) {
	var uploadedSoFar int64 = 0

	fi, err := os.Stat(filePath)
	if err != nil {
		slog.ErrorContext(ctx, "Error stating file/folder", slog.Any("error", err.Error()))
		return "", "", ErrCouldNotStat
	}

	if fi.Mode().IsRegular() {
		// Create a folder named after taskID
		createdFolder, err := u.createFolder(ctx, taskID, u.rootFolderID)
		if err != nil {
			slog.ErrorContext(ctx, "Error creating task folder on Drive", slog.Any("error", err.Error()))
			return "", "", err
		}

		// Upload the single file into that folder
		fileID, err := u.uploadFile(ctx, filePath, createdFolder.Id, &uploadedSoFar, onProgress)
		if err != nil {
			slog.ErrorContext(ctx, "Error uploading file to Drive", slog.Any("error", err.Error()))
			return "", "", err
		}
		return fileID, fmt.Sprintf(GoogleDriveFileURL, fileID), nil
	}

	// Folder upload
	uploadID, err := u.uploadToDrive(ctx, filePath, u.rootFolderID, &uploadedSoFar, onProgress)

	return uploadID, fmt.Sprintf(GoogleDriveFolderURL, uploadID), err
}

func (u *GoogleDriveUploader) MakeAccesibleToUser(ctx context.Context, ID, userEmail string) error {
	permission := &drive.Permission{
		Type:         "user",
		Role:         "reader",
		EmailAddress: userEmail,
	}

	err := retryWithExponentialBackoff(func() error {
		_, err := u.client.Permissions.Create(ID, permission).SendNotificationEmail(true).Context(ctx).SupportsAllDrives(true).Do()
		if err != nil {
			slog.ErrorContext(ctx, "Error sharing file/folder on Drive", slog.Any("error", err.Error()))
			if gErr, ok := err.(*googleapi.Error); ok {
				if gErr.Code == http.StatusTooManyRequests || (gErr.Code >= http.StatusInternalServerError && gErr.Code <= 599) {
					slog.ErrorContext(ctx, "Retryable error while sharing file/folder on Drive", slog.Any("error", err.Error()))
					return err
				}

				slog.ErrorContext(ctx, "Non-retryable error while sharing file/folder on Drive! Stopping", slog.Any("error", err.Error()))

				return backoffPermanentError{err}
			}
			return err
		}

		return nil
	}, 3, 1*time.Second, 10*time.Second)

	return err
}

func (g *GoogleDriveUploader) Delete(fileID string) error {
	return nil
}

func (g *GoogleDriveUploader) CancelUpload(fileID string) error {
	return nil
}
