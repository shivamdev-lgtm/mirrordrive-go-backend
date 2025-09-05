package handlers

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

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackpal/bencode-go"
	"github.com/shivamdev-lgtm/go-mirror/downloaders"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

func (h *RequestHandler) GetTorrentDetailsHandler(c *gin.Context) {
	var req struct {
		URL string `form:"url" binding:"required,magnet"`
	}

	// Set headers for SSE
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Flush()

	if err := c.ShouldBindQuery(&req); err != nil {
		h.sseWrite(c, "error", map[string]string{"error": "URL is required and must be a valid torrent magnet"})
		return
	}

	infoHash, err := extractInfoHash(req.URL)
	if err != nil {
		h.sseWrite(c, "error", map[string]string{"error": err.Error()})
		return
	}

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

	_, err = h.aria2Downloader.StartMetadataDownload(ctx, req.URL, uuid.New().String(), func(ctx context.Context, event downloaders.DownloaderEvent) {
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
	u, err := url.Parse(magnetLink)
	if err != nil {
		return "", fmt.Errorf("invalid magnet link: %w", err)
	}

	params, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", fmt.Errorf("failed to parse query: %w", err)
	}

	xtValues, ok := params["xt"]
	if !ok || len(xtValues) == 0 {
		return "", fmt.Errorf("magnet link does not contain an infohash")
	}

	// xt usually looks like "urn:btih:<hash>"
	xt := xtValues[0]
	const prefix = "urn:btih:"
	if !strings.HasPrefix(xt, prefix) {
		return "", fmt.Errorf("unexpected xt format: %s", xt)
	}

	infoHash := strings.TrimPrefix(xt, prefix)
	return infoHash, nil
}
