package downloaders

import (
	"context"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sync"
	"time"

	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/shivamdev-lgtm/go-mirror/utils"
	"github.com/siku2/arigo"
)

type sharedState struct {
	Context     context.Context
	Cancel      context.CancelFunc
	TaskID      string
	HandlerFunc DownloaderEventHandler
	DownloadDir string
	rootContext context.Context // The root context passed during downloader initialization
}

type Aria2cDownloader struct {
	client                 *arigo.Client
	rootDir                string // Root directory where downloads will be stored.
	progressUpdateInterval uint   // Interval in ms for progress updates.
	mutex                  *sync.Mutex
	progressContexts       *sync.Map // map[downloadID]*sharedState
}

func NewAria2cDownloader(client *arigo.Client, rootDir string, progressUpdateInterval uint) Aria2cDownloader {
	a := Aria2cDownloader{client: client, rootDir: rootDir, progressUpdateInterval: progressUpdateInterval, mutex: &sync.Mutex{}, progressContexts: &sync.Map{}}

	a.client.Subscribe(arigo.StartEvent, func(event *arigo.DownloadEvent) {
		slog.DebugContext(context.Background(), "Start event received", slog.String("gid", event.GID))
		a.mutex.Lock()
		defer a.mutex.Unlock()
		if value, ok := a.progressContexts.Load(event.GID); ok {
			// this means this is a download we have already take care of.
			state := value.(*sharedState)

			go a.startProgressNotifications(event.GID)

			status, _ := a.client.TellStatus(event.GID)
			downloaderEvent := DownloaderEvent{
				Type:               EventStart,
				DownloadID:         event.GID,
				TaskID:             state.TaskID,
				FilePath:           state.DownloadDir,
				InfoHash:           status.InfoHash,
				IsMetadataDownload: status.InfoHash != "" && status.BitTorrent.Info.Name == "",
			}

			slog.InfoContext(state.Context, "Download started", slog.String("gid", event.GID), slog.String("task_id", state.TaskID))
			if status.InfoHash != "" && len(status.Files) > 0 {
				for _, file := range status.Files {
					relativeFilePath, err := filepath.Rel(path.Join(rootDir, "downloads", state.TaskID, a.getName(status)), file.Path)
					if err != nil {
						relativeFilePath = file.Path
					}

					downloaderEvent.Files = append(downloaderEvent.Files, FileInfo{
						Name:     relativeFilePath,
						Size:     file.Length,
						Selected: file.Selected,
						Index:    file.Index,
					})
				}
			}

			state.HandlerFunc(state.Context, downloaderEvent)
			return
		}

		status, err := a.client.TellStatus(event.GID)
		if err != nil {
			slog.ErrorContext(context.Background(), "Failed fetching status", slog.Any("error", err))
			return
		}

		slog.DebugContext(context.Background(), "No context found for download, assuming follow-up download", slog.String("new-gid", event.GID), slog.String("following", status.Following))

		if status.Following != "" {
			// This means this is a download that was not initiated by us, but started automatically by aria2c (e.g. follow-up downloads for torrents)
			parentVal, ok := a.progressContexts.Load(status.Following)
			if !ok {
				slog.DebugContext(context.Background(), "No parent context found for follow-up download, ignoring", slog.String("gid", event.GID), slog.String("following", status.Following))
				return
			}

			parentState := parentVal.(*sharedState)
			childState := sharedState{
				TaskID:      parentState.TaskID,
				DownloadDir: parentState.DownloadDir,
				HandlerFunc: parentState.HandlerFunc,
				rootContext: parentState.rootContext,
			}
			childState.Context, childState.Cancel = context.WithCancel(parentState.rootContext)

			a.progressContexts.Store(event.GID, &childState)

			go a.startProgressNotifications(event.GID)

			downloaderEvent := DownloaderEvent{
				Type:       EventBTMetaComplete,
				DownloadID: event.GID, // Send the new download ID for the same taskID
				TaskID:     parentState.TaskID,
				FilePath:   parentState.DownloadDir,
				Files:      []FileInfo{},
				InfoHash:   status.InfoHash,
			}

			status, err := a.client.TellStatus(event.GID)
			if err != nil {
				slog.ErrorContext(context.Background(), "Failed fetching status", slog.Any("error", err))
				parentState.HandlerFunc(parentState.rootContext, downloaderEvent)
			}

			for _, file := range status.Files {
				relativeFilePath, err := filepath.Rel(path.Join(rootDir, "downloads", downloaderEvent.TaskID, a.getName(status)), file.Path)
				if err != nil {
					relativeFilePath = file.Path
				}
				downloaderEvent.Files = append(downloaderEvent.Files, FileInfo{
					Name:     relativeFilePath,
					Size:     file.Length,
					Selected: file.Selected,
					Index:    file.Index,
				})
			}

			parentState.HandlerFunc(parentState.rootContext, downloaderEvent)
		}
	})

	a.client.Subscribe(arigo.CompleteEvent, func(event *arigo.DownloadEvent) {
		slog.DebugContext(context.Background(), "Complete event received", slog.String("gid", event.GID))

		a.mutex.Lock()
		defer a.mutex.Unlock()

		value, ok := a.progressContexts.Load(event.GID)
		if !ok {
			return
		}

		state := value.(*sharedState)

		status, err := a.client.TellStatus(event.GID)
		if err != nil {
			slog.ErrorContext(state.Context, "Failed fetching status", slog.Any("error", err))
			return
		}

		defer state.Cancel()

		// Case 1: BT metadata complete -> children spawned
		if len(status.FollowedBy) > 0 {
			// Do not send complete event for parent torrent
			return
		}

		a.progressContexts.Delete(event.GID)
		slog.DebugContext(state.rootContext, "Download completed, progress updates stopped", slog.String("gid", event.GID), slog.String("task_id", state.TaskID))
		// Case 2: Normal completion or non-BT download
		// pass a new context as this current one is cancelled.
		state.HandlerFunc(state.rootContext, DownloaderEvent{
			Type:       EventComplete,
			DownloadID: event.GID,
			TaskID:     state.TaskID,
			FilePath:   state.DownloadDir,
		})
	})

	a.client.Subscribe(arigo.ErrorEvent, func(event *arigo.DownloadEvent) {
		slog.DebugContext(context.Background(), "Error event received", slog.String("gid", event.GID))

		a.mutex.Lock()
		// do not use defer here to unlock, as there is a network call below
		// and we don't want to hold the lock for that duration
		value, ok := a.progressContexts.Load(event.GID)
		a.mutex.Unlock()

		if ok {
			state := value.(*sharedState)
			state.Cancel()
			a.progressContexts.Delete(event.GID)

			eventErrMessage := "unknown error"

			if status, err := a.client.TellStatus(event.GID, "errorMessage"); err != nil {
				slog.ErrorContext(state.Context, "Failed fetching status", slog.Any("error", err))
			} else {
				eventErrMessage = status.ErrorMessage
			}

			slog.InfoContext(state.rootContext, "Download errored, progress updates stopped", slog.String("gid", event.GID), slog.String("task_id", state.TaskID), slog.String("error", eventErrMessage))

			state.HandlerFunc(state.rootContext, DownloaderEvent{
				Type:       EventError,
				DownloadID: event.GID,
				TaskID:     state.TaskID,
				Error:      eventErrMessage,
			})
		}
	})

	a.client.Subscribe(arigo.StopEvent, func(event *arigo.DownloadEvent) {
		slog.DebugContext(context.Background(), "Stop event received", slog.String("gid", event.GID))

		a.mutex.Lock()
		defer a.mutex.Unlock()
		if value, ok := a.progressContexts.Load(event.GID); ok {
			state := value.(*sharedState)
			state.Cancel()
			a.progressContexts.Delete(event.GID)
			slog.InfoContext(state.rootContext, "Download stopped, progress updates stopped", slog.String("gid", event.GID), slog.String("task_id", state.TaskID))

			state.HandlerFunc(state.Context, DownloaderEvent{
				Type:       EventCancelled,
				DownloadID: event.GID,
				TaskID:     state.TaskID,
				FilePath:   state.DownloadDir,
			})
		}
	})

	a.client.Subscribe(arigo.PauseEvent, func(event *arigo.DownloadEvent) {
		slog.DebugContext(context.Background(), "Pause event received", slog.String("gid", event.GID))
		a.mutex.Lock()
		defer a.mutex.Unlock()

		if value, ok := a.progressContexts.Load(event.GID); ok {
			state := value.(*sharedState)
			state.Cancel()
			a.progressContexts.Delete(event.GID)
			slog.InfoContext(state.rootContext, "Download paused, progress updates stopped", slog.String("gid", event.GID), slog.String("task_id", state.TaskID))
		}
	})

	return a
}

func (a *Aria2cDownloader) startProgressNotifications(gid string) {
	slog.DebugContext(context.Background(), "Starting progress notifications", slog.String("gid", gid))
	ticker := time.NewTicker(time.Duration(a.progressUpdateInterval) * time.Millisecond)
	defer ticker.Stop()

	a.mutex.Lock()
	value, ok := a.progressContexts.Load(gid)
	if !ok {
		return
	}
	a.mutex.Unlock()

	state := value.(*sharedState)

	for {
		select {
		case <-state.Context.Done():
			slog.DebugContext(state.rootContext, "Progress notifications stopped", slog.String("gid", gid))
			return
		case <-ticker.C:
			status, err := a.client.TellStatus(gid)
			if err != nil {
				slog.ErrorContext(state.rootContext, "Failed fetching status", slog.Any("error", err))
				continue
			}

			// Cancel progress updates if progress update is cancelled by passing the progressCtx context
			state.HandlerFunc(state.Context, DownloaderEvent{
				Type:       EventProgress,
				DownloadID: gid,
				TaskID:     state.TaskID,
				FilePath:   state.DownloadDir,
				InfoHash:   status.InfoHash,
				DownloadProgress: &DownloadProgress{
					TotalBytes:      uint64(status.TotalLength),
					DownloadedBytes: uint64(status.CompletedLength),
					DownloadSpeed:   status.DownloadSpeed,
					SeedCount:       status.NumSeeders,
					PeerCount:       status.Connections,
				},
			})
		}
	}
}

func (a *Aria2cDownloader) startDownload(ctx context.Context, url, taskID string, handler DownloaderEventHandler, metadataOnly, torrentFileDownload bool, selectedFiles []int) (string, error) {
	downloadDir := path.Join(a.rootDir, "downloads", taskID)
	if err := os.MkdirAll(downloadDir, os.ModePerm); err != nil {
		slog.ErrorContext(ctx, "Error creating download directory", slog.Any("error", err.Error()))
		return "", err
	}

	var (
		gid arigo.GID
		err error
	)

	aria2Options := &arigo.Options{
		AllowOverwrite:         true,
		Dir:                    downloadDir,
		BTMetadataOnly:         metadataOnly,
		BTLoadSavedMetadata:    !metadataOnly,
		BTSaveMetadata:         metadataOnly,
		BTRemoveUnselectedFile: true,
	}

	if len(selectedFiles) > 0 {
		aria2Options.SelectFile = utils.IntSliceToString(selectedFiles, ",")
	}

	if torrentFileDownload {
		// treat url as a file path for torrent downloads
		var data []byte
		data, err = os.ReadFile(url)
		if err != nil {
			slog.ErrorContext(ctx, "Error reading torrent file", slog.Any("error", err.Error()))
			return "", err
		}

		gid, err = a.client.AddTorrent(data, []string{}, aria2Options)
	} else {
		gid, err = a.client.AddURI(arigo.URIs(url), aria2Options)
	}

	if err != nil {
		slog.ErrorContext(ctx, "Error starting download", slog.Any("error", err.Error()))
		return "", err
	}

	// Progress monitoring context
	a.mutex.Lock()

	state := sharedState{
		TaskID:      taskID,
		DownloadDir: downloadDir,
		HandlerFunc: handler,
		rootContext: ctx,
	}

	state.Context, state.Cancel = context.WithCancel(ctx)

	a.progressContexts.Store(gid.GID, &state)
	a.mutex.Unlock()

	slog.InfoContext(ctx, "Download started",
		slog.String("gid", gid.String()), slog.String("url", url))

	return gid.GID, nil
}

func (a *Aria2cDownloader) StartDownload(ctx context.Context, url string, options *StartDownloadOptions) (string, error) {
	return a.startDownload(ctx, url, options.TaskID, options.Handler, options.MetadataOnly, options.IsTorrentFile, options.SelectedFiles)
}

func (a *Aria2cDownloader) PauseDownload(ctx context.Context, downloadID string) error {
	if err := a.client.Pause(downloadID); err != nil {
		slog.ErrorContext(ctx, "Error pausing download", slog.Any("error", err.Error()))
		return err
	}
	return nil
}

func (a *Aria2cDownloader) ResumeDownload(ctx context.Context, downloadID string) error {
	if err := a.client.Unpause(downloadID); err != nil {
		slog.ErrorContext(ctx, "Error resuming download", slog.Any("error", err.Error()))
		return err
	}

	return nil
}

func (a *Aria2cDownloader) CancelDownload(ctx context.Context, downloadID string) error {
	if err := a.client.Remove(downloadID); err != nil {
		slog.ErrorContext(ctx, "Error cancelling download", slog.Any("error", err.Error()))
		return err
	}
	return nil
}

func (a *Aria2cDownloader) RemoveDownload(ctx context.Context, downloadID string) error {
	if err := a.client.Remove(downloadID); err != nil {
		slog.ErrorContext(ctx, "Error removing download", slog.Any("error", err.Error()))
		return err
	}

	return nil
}

func (a *Aria2cDownloader) GetStatus(ctx context.Context, downloadID string) (*models.DownloadStatus, error) {
	status, err := a.client.TellStatus(downloadID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting status", slog.Any("error", err.Error()))
		return nil, err
	}

	name := a.getName(status)

	return &models.DownloadStatus{
		DownloadID:             status.GID,
		CompletedLengthInBytes: uint64(status.CompletedLength),
		SizeInBytes:            uint64(status.TotalLength),
		SpeedInBytesPerSecond:  status.DownloadSpeed,
		Name:                   name,
		Path:                   status.Dir,
		Error:                  status.ErrorMessage,
	}, nil
}
func (a *Aria2cDownloader) getName(status arigo.Status) string {
	if status.BitTorrent.Info.Name != "" {
		return status.BitTorrent.Info.Name
	} else if len(status.Files) > 0 {
		return path.Base(status.Files[0].Path)
	} else {
		// This should ideally never happen, but just in case
		return "unknown"
	}
}
