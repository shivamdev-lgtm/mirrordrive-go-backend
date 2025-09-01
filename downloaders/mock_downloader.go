package downloaders

import (
	"context"
	"errors"
	"log/slog"
	"math/rand"
	"path"
	"sync"
	"time"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

type MockDownloader struct {
	rootDir                string
	progressUpdateInterval time.Duration
	mutex                  *sync.Mutex
	progressContexts       *sync.Map // map[downloadID]*sharedState
}

// Creates a new MockDownloader
func NewMockDownloader(rootDir string, progressUpdateInterval time.Duration) *MockDownloader {
	return &MockDownloader{
		rootDir:                rootDir,
		progressUpdateInterval: progressUpdateInterval,
		mutex:                  &sync.Mutex{},
		progressContexts:       &sync.Map{},
	}
}

func (m *MockDownloader) StartDownload(ctx context.Context, url, taskID string, handler DownloaderEventHandler) (string, error) {
	downloadDir := path.Join(m.rootDir, "downloads", taskID)
	gid := randomGID()

	state := sharedState{
		TaskID:      taskID,
		DownloadDir: downloadDir,
		HandlerFunc: handler,
		rootContext: ctx,
	}
	state.Context, state.Cancel = context.WithCancel(ctx)

	m.progressContexts.Store(gid, &state)

	// Notify start
	handler(ctx, DownloaderEvent{
		Type:       EventStart,
		DownloadID: gid,
		TaskID:     taskID,
		FilePath:   downloadDir,
	})

	// Simulate download in background
	go m.simulateDownload(gid, &state)

	return gid, nil
}

func (m *MockDownloader) simulateDownload(gid string, state *sharedState) {
	total := uint64(50 * 1024 * 1024) // 50 MB fake file
	var downloaded uint64

	ticker := time.NewTicker(m.progressUpdateInterval)
	defer ticker.Stop()

	for {
		select {
		case <-state.Context.Done():
			slog.InfoContext(state.rootContext, "Mock download cancelled", slog.String("gid", gid))
			state.HandlerFunc(state.rootContext, DownloaderEvent{
				Type:       EventCancelled,
				DownloadID: gid,
				TaskID:     state.TaskID,
				FilePath:   state.DownloadDir,
			})
			return
		case <-ticker.C:
			// Simulate download progress
			chunk := uint64(rand.Intn(30*1024*1024) + 1*1024*1024) // 1MB–30MB
			if downloaded+chunk > total {
				chunk = total - downloaded
			}
			downloaded += chunk

			state.HandlerFunc(state.Context, DownloaderEvent{
				Type:       EventProgress,
				DownloadID: gid,
				TaskID:     state.TaskID,
				FilePath:   state.DownloadDir,
				DownloadProgress: &DownloadProgress{
					TotalBytes:      total,
					DownloadedBytes: downloaded,
					DownloadSpeed:   uint(chunk / uint64(m.progressUpdateInterval.Seconds())),
				},
			})

			// Completion condition
			if downloaded >= total {
				m.progressContexts.Delete(gid)
				state.Cancel()
				state.HandlerFunc(state.rootContext, DownloaderEvent{
					Type:       EventComplete,
					DownloadID: gid,
					TaskID:     state.TaskID,
					FilePath:   state.DownloadDir,
				})
				return
			}
		}
	}
}

func (m *MockDownloader) PauseDownload(ctx context.Context, downloadID string) error {
	// Just stop sending progress temporarily
	if val, ok := m.progressContexts.Load(downloadID); ok {
		state := val.(*sharedState)
		state.Cancel()
		m.progressContexts.Delete(downloadID)

		state.HandlerFunc(ctx, DownloaderEvent{
			Type:       EventCancelled,
			DownloadID: downloadID,
			TaskID:     state.TaskID,
			FilePath:   state.DownloadDir,
		})
		return nil
	}
	return errors.New("download not found")
}

func (m *MockDownloader) ResumeDownload(ctx context.Context, downloadID string) error {
	// Not implemented (mock could simulate a restart instead of resume)
	return errors.New("resume not supported in mock")
}

func (m *MockDownloader) CancelDownload(ctx context.Context, downloadID string) error {
	if val, ok := m.progressContexts.Load(downloadID); ok {
		state := val.(*sharedState)
		state.Cancel()
		m.progressContexts.Delete(downloadID)
		state.HandlerFunc(ctx, DownloaderEvent{
			Type:       EventCancelled,
			DownloadID: downloadID,
			TaskID:     state.TaskID,
			FilePath:   state.DownloadDir,
		})
		return nil
	}
	return errors.New("download not found")
}

func (m *MockDownloader) GetStatus(ctx context.Context, downloadID string) (*models.DownloadStatus, error) {
	// Return dummy status
	return &models.DownloadStatus{
		DownloadID:             downloadID,
		CompletedLengthInBytes: uint64(rand.Intn(30 * 1024 * 1024)),
		SizeInBytes:            50 * 1024 * 1024,
		SpeedInBytesPerSecond:  uint(rand.Intn(1024 * 1024)),
		Name:                   "Big Buck Bunny",
		Path:                   path.Join(m.rootDir, "downloads", downloadID),
	}, nil
}

func randomGID() string {
	return randSeq(16)
}

var letters = []rune("abcdef0123456789")

func randSeq(n int) string {
	b := make([]rune, n)
	for i := range b {
		b[i] = letters[rand.Intn(len(letters))]
	}
	return string(b)
}
