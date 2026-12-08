package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// A section with one task says "1 task" in English, not "1 tasks" (Issue #201).
func TestSectionHasTasksSingular(t *testing.T) {
	s := newTestStore(t)
	err := s.DeleteSectionLocal(context.Background(), "s1", now)
	if !errors.Is(err, ErrSectionNotEmpty) {
		t.Fatalf("err = %v", err)
	}
	if en := i18n.Message(i18n.En, err); !strings.Contains(en, "(1 task):") {
		t.Errorf("en = %q, want (1 task)", en)
	}
	if ja := i18n.Message(i18n.Ja, err); !strings.Contains(ja, "(1 件)") {
		t.Errorf("ja = %q", ja)
	}
}
