// This file waits out Slack's rate limits for reads that take several
// requests, so they do not fail halfway.

package slackclient

import (
	"context"
	"errors"

	"time"

	"github.com/slack-go/slack"
)

// defaultRateLimitWait is how long to back off when Slack rate-limits
// a call without saying for how long.
const defaultRateLimitWait = 30 * time.Second

// WaitOutRateLimit reports whether err is a Slack rate-limit error
// and, if so, sleeps for the advised interval first. A false return
// means err is some other failure the caller should surface. The sleep
// is cut short, returning ctx's error, when ctx is cancelled.
func WaitOutRateLimit(ctx context.Context, err error) (bool, error) {
	var rlErr *slack.RateLimitedError
	if !errors.As(err, &rlErr) {
		return false, nil
	}
	wait := rlErr.RetryAfter
	if wait == 0 {
		wait = defaultRateLimitWait
	}
	select {
	case <-ctx.Done():
		return true, ctx.Err()
	case <-time.After(wait):
		return true, nil
	}
}
