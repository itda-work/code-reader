//go:build dev

package webpolicy

import (
	"strings"
	"testing"
)

// The control of TestReleaseHasNoDevAllowance: with the dev tag they are there.
func TestDevAllowsLiveReload(t *testing.T) {
	for _, s := range []string{"ws://wails.localhost:*", "ws://localhost:*", "worker-src 'self' blob:"} {
		if !strings.Contains(Policy, s) {
			t.Errorf("%q is not in the dev policy: %s", s, Policy)
		}
	}
}
