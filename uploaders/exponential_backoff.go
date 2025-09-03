package uploaders

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"math/rand"
	"time"
)

type backoffPermanentError struct {
	Err error
}

func (e backoffPermanentError) Error() string { return e.Err.Error() }
func (e backoffPermanentError) Unwrap() error { return e.Err }

// retryWithExponentialBackoff runs callback with exponential backoff and jitter.
func retryWithExponentialBackoff(
	ctx context.Context,
	callback func() error,
	maxRetries int,
	baseDelay, maxDelay time.Duration,
) error {
	var err error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		err = callback()
		if err == nil {
			return nil
		}

		// Stop retrying on permanent errors
		if errors.As(err, &backoffPermanentError{}) {
			return err
		}

		if attempt == maxRetries {
			break
		}

		// Exponential backoff with jitter
		backoff := float64(baseDelay) * math.Pow(2, float64(attempt))
		if backoff > float64(maxDelay) {
			backoff = float64(maxDelay)
		}
		jitter := backoff * (0.5 + rand.Float64())
		time.Sleep(time.Duration(jitter))
	}

	slog.ErrorContext(ctx, "Too many errors, giving up! Exceeded allowed retries", slog.Any("error", err.Error()))
	return err
}
