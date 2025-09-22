package downloaders

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/lrstanley/go-ytdlp"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

type ytDLDownloadState struct {
	context context.Context
	cancel  context.CancelFunc
	DownloaderEvent
	DownloadName       string
	startHandlerCalled bool // This ensures we only call the start handler once
}

type YTDownloader struct {
	rootDir          string
	progressInterval time.Duration
	downloaderState  map[string]ytDLDownloadState
	mu               sync.Mutex
}

var (
	ErrYTDLPauseNotSupported  = errors.New("pausing yt-dl downloads are not supported")
	ErrYTDLResumeNotSupported = errors.New("resuming yt-dl downloads are not supported")
	ErrYTDLDownloadNotFound   = errors.New("yt-dl download not found")
)

func NewYTDownloader(progressInterval time.Duration, rootDir string) *YTDownloader {
	return &YTDownloader{
		downloaderState:  make(map[string]ytDLDownloadState),
		rootDir:          rootDir,
		progressInterval: progressInterval,
	}
}

func (y *YTDownloader) buildYTDownloadCommand(downloadDir string, options *StartDownloadOptions) (*ytdlp.Command, error) {
	err := os.MkdirAll(downloadDir, os.ModePerm)
	if err != nil {
		return nil, err
	}

	return ytdlp.New().
		FormatSort("res,ext:mp4:m4a").
		RecodeVideo("mp4").
		Format("bestvideo[ext=mp4]+bestaudio[ext=m4a]/mp4").
		NoCheckCertificates().
		ProgressFunc(y.progressInterval, func(update ytdlp.ProgressUpdate) {
			switch update.Status {
			case ytdlp.ProgressStatusError:
				slog.ErrorContext(context.Background(), "yt-dlp reported an error", slog.String("error", "ytdlp download error"), slog.String("task_id", options.TaskID))
				y.finalizeDownload(context.Background(), options.TaskID, options.Handler, errors.New("yt-dlp reported an error during download"))
				return
			case ytdlp.ProgressStatusFinished:
				// already handled in the main download goroutine
				slog.DebugContext(context.Background(), "yt-dlp reported download finished", slog.String("task_id", options.TaskID))
				return
			case ytdlp.ProgressStatusPostProcessing:
				// ignore post processing updates
				return
			}

			y.mu.Lock()
			state, ok := y.downloaderState[options.TaskID]
			if !ok {
				slog.DebugContext(context.Background(), "download state not found, ignoring progress update", slog.String("task_id", options.TaskID))
				y.mu.Unlock()
				return
			}

			if update.Info != nil && update.Info.Title != nil && state.DownloadName == "" {
				state.DownloadName = *update.Info.Title + "." + update.Info.Extension
			}

			elapsedTime := time.Since(update.Started).Seconds()
			if elapsedTime < 0 {
				elapsedTime = 1.0
			}

			eventType := EventProgress
			if !state.startHandlerCalled {
				eventType = EventStart
				state.startHandlerCalled = true
			}

			event := DownloaderEvent{
				Type:       eventType,
				DownloadID: options.TaskID,
				TaskID:     options.TaskID,
				FilePath:   downloadDir,
				DownloadProgress: &DownloadProgress{
					TotalBytes:      max(uint64(update.TotalBytes), state.TotalBytes),
					DownloadedBytes: max(uint64(update.DownloadedBytes), state.DownloadedBytes),
					DownloadSpeed:   uint(float64(update.DownloadedBytes) / elapsedTime),
				},
			}

			state.DownloaderEvent = event

			y.downloaderState[options.TaskID] = state
			y.mu.Unlock()

			if options.Handler != nil {
				options.Handler(state.context, event)
			}
		}).Output(path.Join(downloadDir, "%(title)s.%(ext)s")), nil
}

// finalizeDownload safely removes the task state, cancels context, and sends the event.
func (y *YTDownloader) finalizeDownload(ctx context.Context, taskID string, handler DownloaderEventHandler, err error) {
	y.mu.Lock()
	state, exists := y.downloaderState[taskID]
	y.mu.Unlock()

	if !exists {
		slog.DebugContext(ctx, "download state not found, ignoring", slog.String("task_id", taskID))
		return
	}

	if handler == nil {
		return
	}

	if err != nil {
		event := DownloaderEvent{
			Type:       EventError,
			TaskID:     taskID,
			DownloadID: taskID,
			Error:      err.Error(),
		}
		handler(state.context, event)
		return
	}

	handler(state.context, DownloaderEvent{
		Type:       EventComplete,
		TaskID:     taskID,
		FilePath:   state.FilePath,
		DownloadID: taskID,
	})

	// schedule cleanup after 10 minutes
	go func() {
		<-time.After(10 * time.Minute)
		y.mu.Lock()
		delete(y.downloaderState, taskID)
		y.mu.Unlock()
	}()
}

func (y *YTDownloader) StartDownload(ctx context.Context, url string, options *StartDownloadOptions) (string, error) {
	downloadDir := path.Join(y.rootDir, "downloads", options.TaskID)

	command, err := y.buildYTDownloadCommand(downloadDir, options)
	if err != nil {
		return "", err
	}

	if options == nil {
		options = &StartDownloadOptions{}
	}

	go func(options StartDownloadOptions, downloadDir string) {
		downloadCtx, cancel := context.WithCancel(ctx)
		y.mu.Lock()
		y.downloaderState[options.TaskID] = ytDLDownloadState{
			context: downloadCtx,
			cancel:  cancel,
			DownloaderEvent: DownloaderEvent{
				Type:             EventStart,
				DownloadID:       options.TaskID,
				TaskID:           options.TaskID,
				FilePath:         downloadDir,
				DownloadProgress: &DownloadProgress{},
			},
		}
		y.mu.Unlock()

		_, err := command.Run(ctx, url)
		y.finalizeDownload(ctx, options.TaskID, options.Handler, err)
	}(*options, downloadDir)

	return options.TaskID, nil
}

func (y *YTDownloader) CancelDownload(ctx context.Context, taskID string) error {
	y.mu.Lock()
	state, exists := y.downloaderState[taskID]
	y.mu.Unlock()

	if !exists {
		slog.DebugContext(ctx, "download state not found, ignoring", slog.String("task_id", taskID))
		return nil
	}

	state.cancel()
	return nil
}

func (y *YTDownloader) GetStatus(ctx context.Context, taskID string) (*models.DownloadStatus, error) {
	y.mu.Lock()
	state, exists := y.downloaderState[taskID]
	y.mu.Unlock()

	if !exists {
		slog.DebugContext(ctx, "download state not found, ignoring", slog.String("task_id", taskID))
		return nil, ErrYTDLDownloadNotFound
	}
	return &models.DownloadStatus{
		TaskID:                 state.TaskID,
		DownloadID:             state.DownloadID,
		Status:                 state.Type,
		Error:                  state.Error,
		Path:                   state.FilePath,
		Name:                   state.DownloadName,
		CompletedLengthInBytes: state.DownloadedBytes,
		SizeInBytes:            state.TotalBytes,
		SpeedInBytesPerSecond:  state.DownloadSpeed,
	}, nil
}

func (y *YTDownloader) IsSupportedURL(ctx context.Context, url string) bool {
	slog.DebugContext(ctx, "checking if URL is supported by yt-dlp", slog.String("url", url))
	res, err := ytdlp.New().Quiet().Simulate().Run(ctx, url)
	if err != nil {
		slog.ErrorContext(ctx, "yt-dlp simulation failed", slog.String("url", url), slog.String("error", err.Error()))
		return false
	}

	return res != nil && !strings.Contains(res.Stderr, "[generic]")
}

func (y *YTDownloader) PauseDownload(ctx context.Context, downloadID string) error {
	// Can't pause yt-dlp downloads
	return ErrYTDLPauseNotSupported
}

func (y *YTDownloader) ResumeDownload(ctx context.Context, downloadID string) error {
	return ErrYTDLResumeNotSupported
}

func (y *YTDownloader) RemoveDownload(ctx context.Context, downloadID string) error {
	err := y.CancelDownload(ctx, downloadID)
	if err != nil {
		return err
	}

	downloadDir := path.Join(y.rootDir, "downloads", downloadID)
	return os.RemoveAll(downloadDir)
}
