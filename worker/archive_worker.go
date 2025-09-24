package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/klauspost/compress/zip"
	"github.com/mholt/archives"
	"github.com/shivamdev-lgtm/go-mirror/models"
)

type ArchiveManager interface {
	Archive(ctx context.Context, source, destination string, progress models.ProgressFunc) error
	Extract(ctx context.Context, archivePath, dest string, cb models.ProgressFunc) error
}

var (
	ErrOpeningArchive       = errors.New("opening archive failed")
	ErrExtractingFile       = errors.New("extracting file failed")
	ErrUnsupportedFmt       = errors.New("unsupported archive format")
	ErrIdentifying          = errors.New("identifying archive format failed")
	ErrStatFailed           = errors.New("stat on archive file failed")
	ErrCreatingOutputFolder = errors.New("creating output folder failed")
)

type FileArchiveManager struct {
	progressInterval time.Duration
}

func NewFileArchiveManager(progressInterval time.Duration) *FileArchiveManager {
	return &FileArchiveManager{
		progressInterval: progressInterval,
	}
}

// Archive compresses a file or a folder into a zip file with support for cancellation and byte-level progress updates.
func (z *FileArchiveManager) Archive(ctx context.Context, source, destination string, progress models.ProgressFunc) error {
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

func (a *FileArchiveManager) Extract(ctx context.Context, srcFile, destDir string, progress models.ProgressFunc) error {
	// Open archive file
	f, err := os.Open(srcFile)
	if err != nil {
		slog.ErrorContext(ctx, "failed to open archive", "error", err)
		return ErrOpeningArchive
	}
	defer f.Close()

	// Try to identify archive format automatically
	format, stream, err := archives.Identify(ctx, srcFile, f)
	if err != nil {
		if errors.Is(err, archives.NoMatch) {
			slog.DebugContext(ctx, "No extractable format found for the file provided", "error", err)

			return ErrUnsupportedFmt
		}

		slog.ErrorContext(ctx, "failed to identify archive format", "error", err)

		return ErrIdentifying
	}

	extractor, ok := format.(archives.Extractor)
	if !ok {
		return ErrUnsupportedFmt
	}

	// Get total size if available (for progress)
	stat, err := f.Stat()
	if err != nil {
		return ErrStatFailed
	}

	totalSize := stat.Size()

	var written int64
	lastReport := time.Now()

	// Extraction loop
	err = extractor.Extract(ctx, stream, func(ctx context.Context, fi archives.FileInfo) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		targetPath := filepath.Join(destDir, fi.NameInArchive)

		if fi.IsDir() {
			if err := os.MkdirAll(targetPath, 0755); err != nil {
				slog.ErrorContext(ctx, "failed to create directory", "error", err, "dir", targetPath)
				return err
			}

			// Restore timestamps if available
			if fi.ModTime() != (time.Time{}) {
				_ = os.Chtimes(targetPath, time.Now(), fi.ModTime())
			}

			return nil
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			slog.ErrorContext(ctx, "failed to create output folder", "error", err)
			return err
		}

		// Open reader for this file
		rc, err := fi.Open()
		if err != nil {
			slog.ErrorContext(ctx, "failed to create file", "error", err)
			return err
		}
		defer rc.Close()

		// Create output file
		out, err := os.Create(targetPath)
		if err != nil {
			slog.ErrorContext(ctx, "failed to create output file", "error", err)
			return err
		}
		defer out.Close()

		// Copy with progress reporting
		buf := make([]byte, 32*1024)
		for {
			n, readErr := rc.Read(buf)
			if n > 0 {
				if _, writeErr := out.Write(buf[:n]); writeErr != nil {
					slog.ErrorContext(ctx, "failed to write to output file", "error", writeErr)
					return writeErr
				}
				written += int64(n)
				if progress != nil {
					now := time.Now()
					if now.Sub(lastReport) >= a.progressInterval {
						progress(written, totalSize)
						lastReport = now
					}
				}
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				slog.ErrorContext(ctx, "failed to read from archive", "error", readErr)
				return readErr
			}
		}

		// Restore timestamps for extracted file
		if fi.ModTime() != (time.Time{}) {
			_ = os.Chtimes(targetPath, time.Now(), fi.ModTime())
		}
		return nil
	})
	if err != nil {
		return ErrExtractingFile
	}

	return nil
}

// progressTracker wraps an io.Writer to report progress in bytes
// but only at given intervals.
type progressTracker struct {
	Writer     io.Writer
	Callback   models.ProgressFunc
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
