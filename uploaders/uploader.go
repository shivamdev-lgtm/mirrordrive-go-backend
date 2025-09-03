package uploaders

import (
	"context"
	"errors"
	"fmt"
	"io"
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

const GoogleDriveFolderMimeType = "application/vnd.google-apps.folder"

type Uploader interface {
	Upload(ctx context.Context, taskID, filePath string, totalSize int64, onProgress func(uploaded_bytes, percentage int64)) (string, string, error)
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

// ProgressReader now updates a *shared* uploadedSoFar counter
type ProgressReader struct {
	reader        io.Reader
	uploadedSoFar *int64
	totalSize     int64
	onProgress    func(uploadedSoFar, total int64)
}

func NewProgressReader(r io.Reader, uploadedSoFar *int64, totalSize int64, onProgress func(uploadedSoFar, total int64)) *ProgressReader {
	return &ProgressReader{
		reader:        r,
		uploadedSoFar: uploadedSoFar,
		totalSize:     totalSize,
		onProgress:    onProgress,
	}
}

func (pr *ProgressReader) Read(p []byte) (int, error) {
	n, err := pr.reader.Read(p)
	if n > 0 {
		// Update global uploadedSoFar atomically
		newVal := atomic.AddInt64(pr.uploadedSoFar, int64(n))
		if pr.onProgress != nil {
			pr.onProgress(newVal, pr.totalSize)
		}
	}
	return n, err
}

// UploadToDrive uploads a file or folder recursively to Google Drive.
func (u *GoogleDriveUploader) uploadToDrive(ctx context.Context, localPath, parentID string, uploadedSoFar *int64, totalSize int64, onProgress func(uploadedSoFar, total int64)) (string, string, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return "", "", err
	}

	if info.IsDir() {
		// Create folder on Drive
		createdFolder, err := u.createFolder(ctx, info.Name(), parentID)
		if err != nil {
			slog.ErrorContext(ctx, "Error creating folder on Drive", slog.Any("error", err.Error()))
			return "", "", err
		}

		// Walk all children
		entries, err := os.ReadDir(localPath)
		if err != nil {
			return "", "", err
		}

		for _, entry := range entries {
			childPath := filepath.Join(localPath, entry.Name())
			if entry.IsDir() {
				_, _, err := u.uploadToDrive(ctx, childPath, createdFolder.Id, uploadedSoFar, totalSize, onProgress)
				if err != nil {
					return "", "", err
				}
			} else {
				_, err := u.uploadFile(ctx, childPath, createdFolder.Id, uploadedSoFar, totalSize, onProgress)
				if err != nil {
					return "", "", err
				}
			}
		}

		return createdFolder.Id, fmt.Sprintf("https://drive.google.com/drive/folders/%s", createdFolder.Id), nil
	}

	// Handle single file
	fileID, err := u.uploadFile(ctx, localPath, parentID, uploadedSoFar, totalSize, onProgress)
	if err != nil {
		slog.ErrorContext(ctx, "Error uploading file to Drive", slog.Any("error", err.Error()))
		return "", "", err
	}
	return fileID, fmt.Sprintf("https://drive.google.com/file/d/%s/view", fileID), nil
}

func (u *GoogleDriveUploader) uploadFile(ctx context.Context, path, parentID string, uploadedSoFar *int64, totalSize int64, onProgress func(uploadedSoFar, total int64)) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	info, _ := f.Stat()
	pr := NewProgressReader(f, uploadedSoFar, totalSize, onProgress)

	fileMeta := &drive.File{Name: info.Name()}
	if parentID != "" {
		fileMeta.Parents = []string{parentID}
	}

	var createdFile *drive.File

	err = retryWithExponentialBackoff(func() error {
		var e error
		createdFile, e = u.client.Files.
			Create(fileMeta).
			SupportsAllDrives(true).
			Context(ctx).
			Media(pr, googleapi.ChunkSize(50*1024*1024)).
			Do()
		if e != nil {
			// Retry only on 429 or 5xx
			if gErr, ok := e.(*googleapi.Error); ok {
				if gErr.Code == http.StatusTooManyRequests {
					if retryAfter := gErr.Header.Get("Retry-After"); retryAfter != "" {
						slog.InfoContext(ctx, "Received 429 with Retry-After header while uploading file to Drive", slog.String("retry_after", retryAfter))
						if waitSec, parseErr := strconv.Atoi(retryAfter); parseErr == nil {
							time.Sleep(time.Duration(waitSec) * time.Second)
						}
					}

					return e
				}
				if gErr.Code >= http.StatusInternalServerError && gErr.Code <= 599 {
					slog.ErrorContext(ctx, "Retryable error while uploading file to Drive", slog.Any("error", e.Error()))
					return e
				}
			}

			slog.ErrorContext(ctx, "Non-retryable error while uploading file to Drive! Stopping", slog.Any("error", e.Error()))
			// Fail immediately for other errors (auth, 4xx, etc.)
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

func (u *GoogleDriveUploader) Upload(ctx context.Context, taskID, filePath string, totalSize int64, onProgress func(uploaded_bytes, percentage int64)) (string, string, error) {
	var uploadedSoFar int64 = 0

	// Wrap the callback to include percentage
	progressWrapper := func(uploaded, total int64) {
		if total > 0 {
			onProgress(uploaded, (uploaded*100)/total)
		} else {
			onProgress(uploaded, 0)
		}
	}

	fi, err := os.Stat(filePath)
	if err != nil {
		slog.ErrorContext(ctx, "Error stating file/folder", slog.Any("error", err.Error()))
		return "", "", ErrCouldNotStat
	}
	if fi.Mode().IsRegular() {
		createdFolder, err := u.createFolder(ctx, taskID, u.rootFolderID)
		if err != nil {
			slog.ErrorContext(ctx, "Error creating task folder on Drive", slog.Any("error", err.Error()))
			return "", "", err
		}

		// Upload file into that folder
		fileID, err := u.uploadFile(ctx, filePath, createdFolder.Id, &uploadedSoFar, totalSize, progressWrapper)
		if err != nil {
			slog.ErrorContext(ctx, "Error uploading file to Drive", slog.Any("error", err.Error()))
			return "", "", err
		}
		return fileID, fmt.Sprintf("https://drive.google.com/file/d/%s/view", fileID), nil
	}

	return u.uploadToDrive(ctx, filePath, u.rootFolderID, &uploadedSoFar, totalSize, progressWrapper)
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
