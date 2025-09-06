package utils

import "regexp"

func IsMagnetLink(s string) bool {
	// Matches magnet:?xt=urn:btih:<hash> with optional extra params
	re := regexp.MustCompile(`^magnet:\?xt=urn:btih:[a-zA-Z0-9]{32,40}.*$`)
	return re.MatchString(s)
}

func GoogleDriveIDToLink(fileID string) string {
	return "https://drive.google.com/drive/folders/" + fileID
}

func GetUploadPath(taskID, filename string) string {
	return "./uploads/" + taskID + "/" + filename
}
