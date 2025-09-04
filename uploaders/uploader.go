package uploaders

import "context"

type Uploader interface {
	Upload(ctx context.Context, taskID, filePath string, onProgress func(uploaded_bytes int64, speed int)) (string, string, error)
	MakeAccesibleToUser(ctx context.Context, ID, userEmail string) error
	Delete(fileID string) error
	CancelUpload(fileID string) error
}
