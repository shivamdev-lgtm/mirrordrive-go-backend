package uploaders

import "github.com/shivamdev-lgtm/go-mirror/models"

type Uploader interface {
	Upload(filePath string) (string, error)
	Delete(fileID string) error
	GetStatus(fileID string) (models.Status, error)
}
