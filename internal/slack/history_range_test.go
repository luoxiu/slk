package slackclient

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/slack-go/slack"
)

func TestWaitOutRateLimit(t *testing.T) {
	limited, err := WaitOutRateLimit(context.Background(), errors.New("boom"))
	if limited || err != nil {
		t.Errorf("plain error: limited = %v, err = %v; want false, nil", limited, err)
	}

	wrapped := fmt.Errorf("getting user info: %w", &slack.RateLimitedError{RetryAfter: time.Millisecond})
	limited, err = WaitOutRateLimit(context.Background(), wrapped)
	if !limited || err != nil {
		t.Errorf("wrapped rate limit: limited = %v, err = %v; want true, nil", limited, err)
	}
}
