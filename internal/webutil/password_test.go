package webutil

import (
	"strconv"
	"testing"
	"time"
)

// An account or team stored without a hash must not accept any password.
// The timing fallback hash is built from a string anyone can read in the source.
func TestEmptyHashAcceptsNothing(t *testing.T) {
	for _, pw := range []string{"", "ctf-platform-unmatched", "x"} {
		if CheckPassword("", pw) {
			t.Errorf("empty hash accepted %q", pw)
		}
	}
}

func TestRateLimiterForgetsOldKeys(t *testing.T) {
	r := NewRateLimiter(20*time.Millisecond, 5)
	for i := 0; i < 500; i++ {
		r.Allow("k" + strconv.Itoa(i))
	}
	time.Sleep(30 * time.Millisecond)
	r.Allow("last")
	if len(r.hits) != 1 {
		t.Fatalf("limiter keeps %d keys, want 1", len(r.hits))
	}
}
