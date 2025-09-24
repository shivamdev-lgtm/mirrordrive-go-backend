// Upload for drive
//
// Docs
// Resumable upload: https://developers.google.com/drive/web/manage-uploads#resumable
// Best practices: https://developers.google.com/drive/web/manage-uploads#best-practices
// Files insert: https://developers.google.com/drive/v2/reference/files/insert
// Files update: https://developers.google.com/drive/v2/reference/files/update
//
// This contains code adapted from google.golang.org/api (C) the GO AUTHORS

package uploaders

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shivamdev-lgtm/go-mirror/models"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
)

const (
	statusResumeIncomplete    = 308
	uploadBaseURL             = "https://www.googleapis.com/upload/drive/v3/files"
	GoogleDriveFolderMimeType = "application/vnd.google-apps.folder"
	GoogleDriveFolderURL      = "https://drive.google.com/drive/folders/%s"
	GoogleDriveFileURL        = "https://drive.google.com/file/d/%s/view"
)

// GoogleDriveUploader manages Google Drive uploads.
type GoogleDriveUploader struct {
	client       *http.Client
	driveSvc     *drive.Service
	chunkSize    int64
	rootFolderID string
	maxWorkers   uint
}

// NewGoogleDriveUploader creates a new uploader.
func NewGoogleDriveUploader(ctx context.Context, client *http.Client, chunkSize int64, rootFolder string, maxWorkers uint) (*GoogleDriveUploader, error) {
	svc, err := drive.NewService(ctx, option.WithHTTPClient(client))
	if err != nil {
		return nil, err
	}
	if chunkSize <= 0 {
		chunkSize = 50 * 1024 * 1024 // default 50MB
	}
	return &GoogleDriveUploader{client: client, driveSvc: svc, chunkSize: chunkSize, rootFolderID: rootFolder, maxWorkers: maxWorkers}, nil
}

// UploadFolder uploads a folder recursively to Google Drive.
// UploadToDrive uploads a file or folder recursively to Google Drive.
// uses worker pool internally to parallelize uploads.
func (u *GoogleDriveUploader) uploadFolder(ctx context.Context, localPath, parentID string, onProgress func(uploadedSoFar int64, speed int)) (*drive.File, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return nil, err
	}

	// Create folder in Drive
	createdFolder, err := u.createDriveFolder(ctx, info.Name(), parentID)
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(localPath)
	if err != nil {
		return nil, err
	}

	// Channels for worker pool
	tasks := make(chan string, len(entries))
	results := make(chan error, len(entries))

	var wg sync.WaitGroup
	worker := func() {
		defer wg.Done()
		for path := range tasks {
			fullPath := filepath.Join(localPath, path)
			fi, _ := os.Stat(fullPath)
			if fi.IsDir() {
				_, err := u.uploadFolder(ctx, fullPath, createdFolder.Id, onProgress)
				results <- err
			} else {
				_, err := u.uploadFile(ctx, fullPath, createdFolder.Id, onProgress)
				results <- err
			}
		}
	}

	// Start workers
	for i := uint(0); i < u.maxWorkers; i++ {
		wg.Add(1)
		go worker()
	}

	// Send tasks
	for _, entry := range entries {
		tasks <- entry.Name()
	}
	close(tasks)

	// Wait for workers
	wg.Wait()
	close(results)

	for err := range results {
		if err != nil {
			return nil, err
		}
	}

	return createdFolder, nil
}

func (u *GoogleDriveUploader) Upload(ctx context.Context, taskID, filePath string, onProgress func(uploadedBytes int64, speed int)) (string, string, error) {
	slog.InfoContext(ctx, "Starting upload to Google Drive", slog.String("task_id", taskID), slog.String("file_path", filePath))

	var uploadedSoFar int64 = 0

	onProgressInternal := func(uploaded int64, speed int) {
		uploadedSoFar += uploaded

		if onProgress != nil {
			onProgress(uploadedSoFar, speed)
		}
	}

	fi, err := os.Stat(filePath)
	if err != nil {
		slog.ErrorContext(ctx, "Error stating file/folder", slog.Any("error", err.Error()))
		return "", "", err
	}

	if fi.Mode().IsRegular() {
		// Create a folder named after taskID
		createdFolder, err := u.createDriveFolder(ctx, taskID, u.rootFolderID)
		if err != nil {
			slog.ErrorContext(ctx, "Error creating task folder on Drive", slog.Any("error", err.Error()))
			return "", "", err
		}

		file, err := u.uploadFile(ctx, filePath, createdFolder.Id, onProgressInternal)
		if err != nil {
			slog.ErrorContext(ctx, "Error uploading file to Drive", slog.Any("error", err.Error()))
			return "", "", err
		}

		return file.Id, fmt.Sprintf(GoogleDriveFileURL, file.Id), nil
	}

	folder, err := u.uploadFolder(ctx, filePath, u.rootFolderID, onProgressInternal)
	if err != nil {
		slog.ErrorContext(ctx, "Error uploading folder to Drive", slog.Any("error", err.Error()))
		return "", "", err
	}

	return folder.Id, fmt.Sprintf(GoogleDriveFolderURL, folder.Id), err
}

// UploadFile uploads a single file to Google Drive.
func (u *GoogleDriveUploader) uploadFile(ctx context.Context, localPath, parentID string, onProgress func(deltaUploaded int64, speed int)) (*drive.File, error) {
	file, err := os.Open(localPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	stat, _ := file.Stat()
	total := stat.Size()

	// Step 1: initiate resumable session
	info := &drive.File{
		Name:    filepath.Base(localPath),
		Parents: []string{parentID},
	}

	if stat.Size() < 5*1024*1024 {
		var created *drive.File
		err = retryWithExponentialBackoff(ctx, func() error {
			// Reset file cursor on retry
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return fmt.Errorf("seek error: %w", err)
			}

			created, err = u.driveSvc.Files.Create(info).
				SupportsAllDrives(true).
				Media(file).
				Context(ctx).
				Do()
			if err == nil {
				slog.DebugContext(ctx, "Simple upload successful", slog.String("file", localPath), slog.String("id", created.Id))
			}
			return err
		}, 5, 1*time.Second, 30*time.Second)
		if err != nil {
			return nil, fmt.Errorf("simple upload failed for %s: %w", localPath, err)
		}

		return created, nil
	}

	uri, err := u.startResumableUploadSession(ctx, info, total, "application/octet-stream")
	if err != nil {
		return nil, err
	}

	// Step 2: upload in chunks
	var uploaded int64
	buf := make([]byte, u.chunkSize)

	for {
		startTime := time.Now()
		slog.DebugContext(ctx, "Uploading chunk", slog.String("file", localPath), slog.Int64("uploaded", uploaded), slog.Int64("total", total))
		file.Seek(uploaded, io.SeekStart)
		n, readErr := file.Read(buf)
		if n > 0 {
			chunk := bytes.NewReader(buf[:n])

			status, nextChunkIndex, driveFile, err := u.uploadChunk(ctx, uri, uploaded, chunk, int64(n), total)
			if err != nil {
				return nil, err
			}

			timeDiff := time.Since(startTime)
			if timeDiff <= 0 {
				timeDiff = 1
			}

			speed := int(float64(n) / time.Since(startTime).Seconds())
			if status == http.StatusOK || status == http.StatusCreated {
				return driveFile, nil
			}

			if onProgress != nil {
				onProgress(int64(n), speed)
			}

			uploaded = nextChunkIndex
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	return nil, fmt.Errorf("upload incomplete")
}

// startResumableUploadSession initializes a resumable session with retries.
func (u *GoogleDriveUploader) startResumableUploadSession(ctx context.Context, meta *drive.File, size int64, contentType string) (string, error) {
	var uploadURL string

	err := retryWithExponentialBackoff(ctx, func() error {
		body, err := googleapi.WithoutDataWrapper.JSONReader(meta)
		if err != nil {
			return backoffPermanentError{err}
		}

		req, _ := http.NewRequestWithContext(ctx,
			"POST",
			uploadBaseURL+"?uploadType=resumable&supportsAllDrives=true",
			body,
		)
		req.Header.Set("Content-Type", "application/json; charset=UTF-8")
		req.Header.Set("X-Upload-Content-Type", contentType)
		req.Header.Set("X-Upload-Content-Length", strconv.FormatInt(size, 10))

		res, err := u.client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()

		if res.StatusCode == http.StatusOK {
			uploadURL = res.Header.Get("Location")
			return nil
		}

		if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= http.StatusInternalServerError && res.StatusCode <= 599 {
			return fmt.Errorf("failed to start resumable upload: %s. Trying again", res.Status)
		}

		return backoffPermanentError{fmt.Errorf("failed to start resumable upload: %s", res.Status)}
	}, 5, 1*time.Second, 30*time.Second)

	return uploadURL, err
}

// uploadChunk sends a chunk of data to the resumable session with retries.
func (u *GoogleDriveUploader) uploadChunk(ctx context.Context, uri string, start int64, chunk io.Reader, size, total int64) (int, int64, *drive.File, error) {
	var status int
	nextChunkIndex := int64(0)

	var driveFile drive.File
	err := retryWithExponentialBackoff(ctx, func() error {
		req, _ := http.NewRequestWithContext(ctx, "PUT", uri, chunk)
		req.ContentLength = size
		end := start + size - 1
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
		req.Header.Set("Content-Type", "application/octet-stream")

		res, err := u.client.Do(req)
		if err != nil {
			return err
		}

		if res.StatusCode == statusResumeIncomplete {
			res.Body.Close()
			status = res.StatusCode
			nextChunkIndex, err = strconv.ParseInt(strings.Split(res.Header.Get("Range"), "-")[1], 10, 64)
			if err != nil {
				nextChunkIndex = int64(end + 1)
			}
			return nil
		}
		if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusCreated {
			status = res.StatusCode
			if err = json.NewDecoder(res.Body).Decode(&driveFile); err != nil {
				return err
			}
			return nil
		}

		res.Body.Close()
		return fmt.Errorf("upload failed: %s", res.Status)
	}, 5, 1*time.Second, 30*time.Second)

	return status, nextChunkIndex, &driveFile, err
}

// createDriveFolder makes a folder on Drive.
func (u *GoogleDriveUploader) createDriveFolder(ctx context.Context, name, parentID string) (*drive.File, error) {
	folder := &drive.File{
		Name:     name,
		MimeType: GoogleDriveFolderMimeType,
		Parents:  []string{parentID},
	}
	return u.driveSvc.Files.Create(folder).Context(ctx).SupportsAllDrives(true).Do()
}

func (u *GoogleDriveUploader) MakeAccesibleToUser(ctx context.Context, ID, userEmail string) error {
	permission := &drive.Permission{
		Type:         "user",
		Role:         "reader",
		EmailAddress: userEmail,
	}

	err := retryWithExponentialBackoff(ctx, func() error {
		_, err := u.driveSvc.Permissions.Create(ID, permission).SendNotificationEmail(true).Context(ctx).SupportsAllDrives(true).Do()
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

func (g *GoogleDriveUploader) listFilesRecursive(ctx context.Context, folderID string) ([]models.DriveItem, error) {
	query := fmt.Sprintf("'%s' in parents and trashed=false", folderID)
	r, err := g.driveSvc.Files.List().
		Q(query).
		Fields("files(id, name, mimeType, size)").
		SupportsAllDrives(true).
		IncludeTeamDriveItems(true).
		Context(ctx).
		Do()
	if err != nil {
		return nil, err
	}

	files := []models.DriveItem{}

	for _, f := range r.Files {
		var file = models.DriveItem{
			ID:       f.Id,
			Name:     f.Name,
			MimeType: f.MimeType,
			Size:     f.Size,
		}
		if f.MimeType == GoogleDriveFolderMimeType {
			// Recurse into subfolder
			filesInsideFolder, err := g.listFilesRecursive(ctx, f.Id)
			if err != nil {
				return nil, err
			}

			file.Files = filesInsideFolder
		}

		files = append(files, file)
	}

	return files, nil
}

func (g *GoogleDriveUploader) ListFiles(ctx context.Context, folderID string) ([]models.DriveItem, error) {
	return g.listFilesRecursive(ctx, folderID)
}
