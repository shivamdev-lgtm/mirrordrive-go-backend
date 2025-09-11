package worker

import (
	"fmt"
	"sync"

	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

type DownloaderMatcher func(task models.Task) bool

type Registry interface {
	Register(DownloaderMatcher, downloaders.Downloader)
	GetDownloader(models.Task) (downloaders.Downloader, error)
	GetDownloaderByID(string) (downloaders.Downloader, error)
}

type DownloaderRegistry struct {
	entries []struct {
		matcher    DownloaderMatcher
		downloader downloaders.Downloader
	}
	downloaderEntries map[string]downloaders.Downloader
	mu                sync.Mutex
}

func NewDownloaderRegistry() *DownloaderRegistry {
	return &DownloaderRegistry{
		downloaderEntries: map[string]downloaders.Downloader{},
		mu:                sync.Mutex{},
	}
}

func (r *DownloaderRegistry) Register(matcher DownloaderMatcher, d downloaders.Downloader) {
	r.entries = append(r.entries, struct {
		matcher    DownloaderMatcher
		downloader downloaders.Downloader
	}{matcher, d})
}

// This method finds a suitable downloader for the given task using the registered matchers.
// If a match is found, it stores the downloader instance in a map with the task ID as the key
// for future retrieval and returns the downloader. If no match is found, it returns an error.
func (r *DownloaderRegistry) GetDownloader(task models.Task) (downloaders.Downloader, error) {
	for _, entry := range r.entries {
		if entry.matcher(task) {
			r.mu.Lock()
			defer r.mu.Unlock()

			r.downloaderEntries[task.ID] = entry.downloader

			return entry.downloader, nil
		}
	}
	return nil, fmt.Errorf("no suitable downloader found for task %s", task.ID)
}

// GetDownloaderByID retrieves a downloader instance by its associated task ID.
// This will always return null if GetDownloader has not been called for the given ID.
func (r *DownloaderRegistry) GetDownloaderByID(id string) (downloaders.Downloader, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	d, ok := r.downloaderEntries[id]
	if !ok {
		return nil, fmt.Errorf("no downloader found for task ID %s", id)
	}
	return d, nil
}
