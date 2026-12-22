package tui

import (
	"testing"

	"github.com/amasok/asagao/internal/testguard"
)

// TestMain keeps the tests away from the user's own folders and keychain (Issue #53).
//
// The waits before a detail or a preview is read are zero here: the harness runs every
// command to its end, so each move of the cursor would sleep them for real (Issue #312:
// half the time of the tests that walk a list). They still come back as messages of their
// own, and what a later move drops is told by their seq, not by the time. They are set once
// before any test starts, so parallel tests only read them.
func TestMain(m *testing.M) {
	detailLoadDelay, approvalPreviewDelay = 0, 0
	testguard.Main(m)
}
