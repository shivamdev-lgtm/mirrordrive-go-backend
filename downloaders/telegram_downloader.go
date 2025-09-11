package downloaders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"strconv"
	"sync"
	"time"

	"github.com/gotd/td/telegram"
	tg_downloader "github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/shivamdev-lgtm/go-mirror/utils"
)

type TelegramDownloader struct {
	client   *telegram.Client
	basePath string
	botToken string
	mu       sync.Mutex
	statuses map[string]models.DownloadStatus // map[string]models.DownloadStatus
}

var (
	ErrAuthFailed      = errors.New("telegram authentication failed")
	ErrDowloadNotFound = errors.New("downnload not found")
	ErrGetStatusFailed = errors.New("failed to get download status")
)

func NewTelegramDownloader(client *telegram.Client, basePath, botToken string) *TelegramDownloader {
	return &TelegramDownloader{
		client:   client,
		basePath: basePath,
		botToken: botToken,
		statuses: map[string]models.DownloadStatus{},
		mu:       sync.Mutex{},
	}
}

// progressWriter wraps an io.Writer and tracks how many bytes are written.
type progressWriter struct {
	f         *os.File
	total     int64
	written   int64
	lastPrint time.Time
	mu        sync.Mutex
	progress  func(written, total int64, speed float64)
}

func (pw *progressWriter) WriteAt(p []byte, off int64) (int, error) {
	n, err := pw.f.WriteAt(p, off)

	pw.mu.Lock()
	pw.written += int64(n)
	if time.Since(pw.lastPrint) > 3*time.Second {
		if pw.progress != nil {
			pw.progress(pw.written, pw.total, float64(pw.written)/time.Since(pw.lastPrint).Seconds())
		}
		pw.lastPrint = time.Now()
	}
	pw.mu.Unlock()

	return n, err
}

func (t *TelegramDownloader) StartDownload(ctx context.Context, url string, options *StartDownloadOptions) (string, error) {
	go t.download(ctx, url, options)

	return options.TaskID, nil
}

func (t *TelegramDownloader) download(ctx context.Context, url string, options *StartDownloadOptions) error {
	slog.DebugContext(ctx, "Starting Telegram download", "url", url, "task_id", options.TaskID)
	t.mu.Lock()
	t.statuses[options.TaskID] = models.DownloadStatus{
		SizeInBytes:            0,
		CompletedLengthInBytes: 0,
		SpeedInBytesPerSecond:  0,
		TaskID:                 options.TaskID,
		DownloadID:             options.TaskID,
		Status:                 "initializing",
	}
	t.mu.Unlock()

	err := t.client.Run(ctx, func(ctx context.Context) error {
		api := t.client.API()

		urlMatches := utils.TelegramRegex.FindStringSubmatch(url)
		if len(urlMatches) < 3 {
			return fmt.Errorf("invalid telegram url: %s", url)
		}

		msgID, err := strconv.ParseInt(urlMatches[2], 10, 64)
		if err != nil {
			return fmt.Errorf("invalid URL: %w", err)
		}

		msgs, err := api.MessagesGetMessages(ctx, []tg.InputMessageClass{
			&tg.InputMessageID{ID: int(msgID)},
		})
		if err != nil {
			return err
		}

		msg, ok := msgs.(*tg.MessagesMessages)
		if !ok || len(msg.Messages) == 0 {
			return fmt.Errorf("no message found")
		}

		message, ok := msg.GetMessages()[0].(*tg.Message)
		if !ok {
			return fmt.Errorf("message is not of expected type")
		}
		// ensure media is a document (video/media are usually documents)
		media, ok := message.GetMedia()
		if !ok {
			return fmt.Errorf("no media found in message %d", msgID)
		}

		document, ok := media.(*tg.MessageMediaDocument)
		if !ok {
			slog.InfoContext(ctx, "No Downloadable media found", "message_id", msgID, "task_id", options.TaskID)

			return fmt.Errorf("no downloadable media found in message %d", msgID)
		}

		fileClass, ok := document.GetDocument()
		if !ok {
			return fmt.Errorf("no document found")
		}

		doc, ok := fileClass.(*tg.Document)
		if !ok {
			return fmt.Errorf("unexpected document type")
		}

		file, ok := document.Document.AsNotEmpty()
		if !ok {
			return fmt.Errorf("no document found")
		}

		var filename string = ""
		for _, attr := range file.Attributes {
			if f, ok := attr.(*tg.DocumentAttributeFilename); ok {
				filename = f.FileName
				break
			}
		}

		// fallback if it's a photo/video without filename, try mime
		if filename == "unknown_file.bin" {
			if doc.MimeType != "" {
				// attempt to guess extension from mime (simple mapping)
				switch doc.MimeType {
				case "video/mp4":
					filename = fmt.Sprintf("video_%d.mp4", msgID)
				case "image/jpeg":
					filename = fmt.Sprintf("photo_%d.jpg", msgID)
				case "audio/ogg":
					filename = fmt.Sprintf("audio_%d.ogg", msgID)
				default:
					filename = fmt.Sprintf("file_%d", msgID)
				}
			} else {
				filename = fmt.Sprintf("file_%d", msgID)
			}
		}

		filePath := path.Join(t.basePath, options.TaskID, filename)
		// ensure directory exists
		if err := os.MkdirAll(path.Dir(filePath), 0o755); err != nil {
			return err
		}

		// download
		out, err := os.Create(filePath)
		if err != nil {
			return err
		}
		defer out.Close()

		onProgress := func(written, total int64, speed float64) {
			t.mu.Lock()
			t.statuses[options.TaskID] = models.DownloadStatus{
				SizeInBytes:            uint64(total),
				CompletedLengthInBytes: uint64(written),
				SpeedInBytesPerSecond:  uint(speed),
				TaskID:                 options.TaskID,
				DownloadID:             options.TaskID,
				Status:                 "downloading",
				Path:                   filePath,
				Name:                   filename,
			}
			t.mu.Unlock()

			options.Handler(ctx, DownloaderEvent{
				Type:       EventProgress,
				DownloadID: options.TaskID,
				TaskID:     options.TaskID,
				FilePath:   out.Name(),
				DownloadProgress: &DownloadProgress{
					TotalBytes:      uint64(total),
					DownloadedBytes: uint64(written),
					DownloadSpeed:   uint(speed),
				},
			})
		}

		pw := &progressWriter{
			f:        out,
			total:    file.Size,
			progress: onProgress,
		}

		options.Handler(ctx, DownloaderEvent{
			Type:       EventStart,
			DownloadID: options.TaskID,
			TaskID:     options.TaskID,
			FilePath:   filePath,
		})

		dl := tg_downloader.NewDownloader()

		if _, err := dl.Download(api, file.AsInputDocumentFileLocation()).WithThreads(5).Parallel(ctx, pw); err != nil {
			return err
		}

		slog.InfoContext(ctx, "Download completed", "file", filePath)

		options.Handler(ctx, DownloaderEvent{
			Type:       EventComplete,
			DownloadID: options.TaskID,
			TaskID:     options.TaskID,
			FilePath:   filePath,
		})

		return nil
	})

	if err != nil {
		slog.ErrorContext(ctx, "Download failed", "error", err, "task_id", options.TaskID)

		t.mu.Lock()
		status, ok := t.statuses[options.TaskID]
		if ok {
			status.Status = "error"
			status.Error = err.Error()
		}
		t.statuses[options.TaskID] = status
		t.mu.Unlock()

		options.Handler(ctx, DownloaderEvent{
			Type:       EventError,
			DownloadID: options.TaskID,
			TaskID:     options.TaskID,
			Error:      err.Error(),
		})
	}

	return err
}

func (t *TelegramDownloader) PauseDownload(ctx context.Context, downloadID string) error {
	return nil
}

func (t *TelegramDownloader) ResumeDownload(ctx context.Context, downloadID string) error {
	return nil
}

func (t *TelegramDownloader) CancelDownload(ctx context.Context, downloadID string) error {
	return nil
}

func (t *TelegramDownloader) GetStatus(ctx context.Context, downloadID string) (*models.DownloadStatus, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	status, ok := t.statuses[downloadID]
	if !ok {
		return nil, ErrDowloadNotFound
	}

	return &status, nil
}

func (t *TelegramDownloader) RemoveDownload(ctx context.Context, downloadID string) error {
	return nil
}
