package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackpal/bencode-go"
	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

func (h *RequestHandler) GetTorrentDetailsHandler(c *gin.Context) {
	var req struct {
		URL string `form:"url" json:"url" binding:"required,magnet"`
	}

	// Set headers for SSE
	h.startSSEConnection(c)

	if err := c.ShouldBindQuery(&req); err != nil {
		h.sseWrite(c, "error", map[string]string{"error": err.Error()})
		return
	}

	infoHash, err := extractInfoHash(req.URL)
	if err != nil {
		h.sseWrite(c, "error", map[string]string{"error": err.Error()})
		return
	}

	infoHash = strings.ToLower(infoHash)

	// Check if already cached
	torrentFile, err := h.dbService.GetTorrentDetails(c, infoHash)
	if err != nil {
		// Proceed to fetch metadata if DB error occurs. User does not need to know.
		slog.ErrorContext(c, "Failed to get torrent details", "error", err.Error())
	}

	if torrentFile != nil {
		slog.InfoContext(c, "Serving cached torrent metadata", "infoHash", infoHash)
		h.sseWrite(c, "metadata", torrentFile.Info)
		return
	}

	slog.InfoContext(c, "Torrent metadata not found in DB. Hitting downloaders", "infoHash", infoHash)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 1*time.Minute)

	_, err = h.aria2Downloader.StartDownload(ctx, req.URL, &downloaders.StartDownloadOptions{
		MetadataOnly:  true,
		TaskID:        infoHash,
		IsTorrentFile: false,
		Handler: func(ctx context.Context, event downloaders.DownloaderEvent) {
			if event.Type == downloaders.EventError {
				h.sseWrite(c, "error", map[string]string{"error": event.Error})
				cancel()
				return
			}
			if event.Type == downloaders.EventComplete {
				defer os.Remove(event.FilePath) // clean up the download
				defer cancel()

				filePath := path.Join(event.FilePath, fmt.Sprintf("%s.torrent", infoHash))
				data, err := decodeTorrentFile(filePath)
				if err != nil {
					h.sseWrite(c, "error", map[string]string{"error": err.Error()})
					return
				}

				h.sseWrite(c, "metadata", data.Info)

				// Save to DB
				if err := h.dbService.SaveTorrentDetails(c, data, infoHash); err != nil {
					slog.ErrorContext(c, "Failed to save torrent details", "error", err.Error())
				}
			}
		},
	})
	if err != nil {
		h.sseWrite(c, "error", map[string]string{"error": err.Error()})
		cancel()
		return
	}

	<-ctx.Done()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		h.sseWrite(c, "timeout", map[string]string{
			"error": "Timeout reached while fetching metadata",
		})
	}
}

// DecodeTorrentFile opens a torrent file at the given path
// and decodes it into a generic map for inspection.
func decodeTorrentFile(filePath string) (*models.TorrentDetails, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	torrent := models.TorrentDetails{}
	if err := bencode.Unmarshal(file, &torrent); err != nil {
		return nil, fmt.Errorf("failed to decode torrent: %w", err)
	}

	return &torrent, nil
}

func extractInfoHash(magnetLink string) (string, error) {
	var magnetRegex = regexp.MustCompile(`(?i)xt=urn:btih:([a-z0-9]{32,40})`)
	matches := magnetRegex.FindStringSubmatch(magnetLink)
	if len(matches) < 2 {
		return "", fmt.Errorf("magnet link does not contain a valid infohash")
	}
	return matches[1], nil
}
