package worker

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/klauspost/compress/zip"
)

type Archiver interface {
	ArchiveWithProgress(ctx context.Context, source, destination string, progress ProgressFunc) error
}

type ZipArchiver struct {
	progressInterval time.Duration
}

func NewZipArchiver(progressInterval time.Duration) *ZipArchiver {
	return &ZipArchiver{
		progressInterval: progressInterval,
	}
}

// ProgressFunc reports progress updates in bytes.
// processed: total bytes written so far
// total: total bytes to process
type ProgressFunc func(processed, total int64)

// ZipWithProgress compresses a file or a folder with support for cancellation and byte-level progress updates.
func (z *ZipArchiver) ArchiveWithProgress(ctx context.Context, source, destination string, progress ProgressFunc) error {
	var totalSize int64

	// Pass 1: calculate total size
	err := filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			totalSize += info.Size()
		}
		return nil
	})
	if err != nil {
		return err
	}

	// Create the zip file
	zipFile, err := os.Create(destination)
	if err != nil {
		return err
	}
	defer zipFile.Close()

	zipWriter := zip.NewWriter(zipFile)
	defer zipWriter.Close()

	var processed int64
	lastReport := time.Now()

	// Pass 2: actually zip files
	err = filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Check cancellation
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}

		relPath, err := filepath.Rel(filepath.Dir(source), path)
		if err != nil {
			return err
		}
		header.Name = relPath

		if info.IsDir() {
			header.Name += "/"
			_, err = zipWriter.CreateHeader(header)
			return err
		}

		header.Method = zip.Deflate
		writer, err := zipWriter.CreateHeader(header)
		if err != nil {
			return err
		}

		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()

		// Wrap writer to track progress
		progressWriter := &progressTracker{
			Writer:     writer,
			Callback:   progress,
			Processed:  &processed,
			Total:      totalSize,
			Interval:   z.progressInterval,
			LastReport: &lastReport,
		}

		_, err = io.Copy(progressWriter, file)
		return err
	})

	// Ensure a final report is sent
	progress(processed, totalSize)

	return err
}

// progressTracker wraps an io.Writer to report progress in bytes
// but only at given intervals.
type progressTracker struct {
	Writer     io.Writer
	Callback   ProgressFunc
	Processed  *int64
	Total      int64
	Interval   time.Duration
	LastReport *time.Time
}

func (pt *progressTracker) Write(p []byte) (int, error) {
	n, err := pt.Writer.Write(p)
	if err != nil {
		return n, err
	}

	*pt.Processed += int64(n)

	if pt.Callback != nil && time.Since(*pt.LastReport) >= pt.Interval {
		pt.Callback(*pt.Processed, pt.Total)
		*pt.LastReport = time.Now()
	}

	return n, nil
}
