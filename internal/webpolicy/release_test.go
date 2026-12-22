//go:build !dev

package webpolicy

import (
	"strings"
	"testing"
)

// Without the dev tag nothing of live reload is allowed.
func TestReleaseHasNoDevAllowance(t *testing.T) {
	for _, s := range []string{"ws:", "blob:", "localhost", "127.0.0.1", "worker-src"} {
		if strings.Contains(Policy, s) {
			t.Errorf("%q in the release policy: %s", s, Policy)
		}
	}
}
