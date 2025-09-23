package uploaders

import (
	"context"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

type Uploader interface {
	Upload(ctx context.Context, taskID, filePath string, onProgress func(uploaded_bytes int64, speed int)) (string, string, error)
	MakeAccesibleToUser(ctx context.Context, ID, userEmail string) error
	Delete(fileID string) error
	CancelUpload(fileID string) error
	ListFiles(ctx context.Context, id string) ([]models.DriveItem, error)
}
