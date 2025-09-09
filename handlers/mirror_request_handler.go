package handlers

import (
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackpal/bencode-go"
	"github.com/shivamdev-lgtm/go-mirror/models"
	"github.com/shivamdev-lgtm/go-mirror/utils"
)

func (h *RequestHandler) MirrorRequestHandler(c *gin.Context) {
	if !strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Content-Type must be multipart/form-data"})
		return
	}

	req := models.TaskRequest{}

	if err := c.ShouldBind(&req); err != nil {
		if strings.Contains(err.Error(), "'required'") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "URL or Magnet link is required"})
			return
		}
		if strings.Contains(err.Error(), "'link'") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid URL or Magnet link"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	file, err := c.FormFile("file")
	if err != nil && err != http.ErrMissingFile {
		slog.ErrorContext(c, "Error retrieving the file", slog.String("error", err.Error()))
		c.JSON(http.StatusBadRequest, gin.H{"error": "Error retrieving the file"})
		return
	}

	if file != nil && req.URL != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Cannot provide both URL and file"})
		return
	}

	if file == nil && req.URL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Either URL or file must be provided"})
		return
	}

	task := models.Task{
		ID:               uuid.New().String(),
		URL:              req.URL,
		PostDownloadTask: req.PostDownloadTask,
		SelectedFiles:    req.SelectedFiles,
	}

	if file != nil {
		if status, err := h.validateUploadedTorrentFile(c, file); err != nil {
			slog.ErrorContext(c, "Uploaded torrent file validation failed", slog.String("error", err.Error()))
			c.JSON(status, gin.H{"error": err.Error()})
			return
		}

		uploadFilePath := utils.GetUploadPath(task.ID, file.Filename)
		if err := c.SaveUploadedFile(file, uploadFilePath); err != nil {
			slog.ErrorContext(c, "Error saving uploaded file", slog.String("error", err.Error()))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process uploaded file"})
			return
		}

		task.FilePath = uploadFilePath
	}

	auth0UserID, err := h.getAuthenticatedUserAuth0ID(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get authenticated user"})
		return
	}

	userID, err := h.dbService.GetUserIDByAuth0ID(c, auth0UserID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user ID"})
		return
	}
	if userID == "" {
		// TODO: Should we fetch user details from Auth0 and create a new user in our DB here?
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User not found"})
		return
	}

	if uploadID, err := h.dbService.GetUploadIDByDownloadURL(c, req.URL); err != nil {
		slog.ErrorContext(c, "Error checking existing URL", slog.String("url", req.URL), slog.String("error", err.Error()))
	} else if uploadID != "" {
		email, err := h.dbService.GetEmailByAuth0ID(c, auth0UserID)
		if err != nil {
			slog.ErrorContext(c, "Error fetching email by Auth0 ID", slog.String("auth0_user_id", auth0UserID), slog.String("error", err.Error()))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user email"})
			return
		} else if email != "" {
			// TODO: This could fail silently, which could be an issue.
			go func() {
				if err := h.uploader.MakeAccesibleToUser(c, uploadID, email); err != nil {
					slog.ErrorContext(c, "Error making file accessible to user", slog.String("upload_id", uploadID), slog.String("email", email), slog.String("error", err.Error()))
					return
				}
			}()

			c.JSON(http.StatusConflict, gin.H{"error": "This URL has already been processed", "URL": utils.GoogleDriveIDToLink(uploadID), "email": email})
			return
		}
	}

	task.UserID = userID

	if err := h.dbService.InsertTask(c, &task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create task"})
		return
	}

	if err := h.cacheService.EnqueueTask(c, task); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to enqueue task"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"status": "Task enqueued", "task_id": task.ID})
}

func (h *RequestHandler) validateUploadedTorrentFile(c *gin.Context, file *multipart.FileHeader) (int, error) {
	if file.Size > 5*1024*1024 {
		slog.DebugContext(c, "Uploaded file too large", slog.Int64("size", file.Size))
		return http.StatusBadRequest, fmt.Errorf("file size exceeds 5MB limit")
	}

	if !strings.HasSuffix(strings.ToLower(file.Filename), ".torrent") {
		slog.DebugContext(c, "Invalid file type", slog.String("filename", file.Filename))
		return http.StatusBadRequest, fmt.Errorf("invalid file type")
	}

	f, err := file.Open()
	if err != nil {
		slog.DebugContext(c, "Error opening uploaded file", slog.String("error", err.Error()))
		return http.StatusInternalServerError, fmt.Errorf("failed to open uploaded file: %w", err)
	}

	var torrent models.TorrentFile
	if err := bencode.Unmarshal(f, &torrent); err != nil {
		slog.DebugContext(c, "Error decoding torrent file", slog.String("error", err.Error()))
		return http.StatusBadRequest, fmt.Errorf("invalid torrent file: %w", err)
	}

	return http.StatusOK, nil
}
