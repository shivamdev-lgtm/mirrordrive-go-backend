package utils

import (
	"regexp"
	"strconv"
	"strings"
)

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

// IntSliceToString converts a slice of ints to a single string separated by the given delimiter.
func IntSliceToString(nums []int, delimiter string) string {
	if len(nums) == 0 {
		return ""
	}

	strs := make([]string, len(nums))
	for i, n := range nums {
		strs[i] = strconv.Itoa(n)
	}

	return strings.Join(strs, delimiter)
}
