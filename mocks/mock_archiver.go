package mocks

import (
	"context"
	"errors"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

type MockArchiver struct {
	ShouldFail bool
}

var (
	ErrMockArchiverFailed = errors.New("mock archiver failed")
)

func NewMockArchiver(shouldFail bool) *MockArchiver {
	return &MockArchiver{
		ShouldFail: shouldFail,
	}
}

func (m *MockArchiver) ArchiveWithProgress(ctx context.Context, source, destination string, progress models.ProgressFunc) error {
	if m.ShouldFail {
		return ErrMockArchiverFailed
	}
	return nil
}
