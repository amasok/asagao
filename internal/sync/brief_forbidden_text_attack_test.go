package sync

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/ui/format"
)

// The refusal of a brief (403) carries format.ErrBriefForbidden: errors.Is finds it, its
// text is written in the language it is shown in, and the cause stays reachable.
func TestBriefForbiddenWrappedAttack(t *testing.T) {
	ctx := context.Background()
	_, s, _ := setupBrief(t, "", "")
	cause := &model.Error{Status: http.StatusForbidden}
	err := s.Details().briefs().briefRefusal(ctx, "p1", cause)
	if err == nil {
		t.Fatal("no error")
	}
	var apiErr *model.Error
	if !errors.As(err, &apiErr) {
		t.Error("the cause is lost")
	}
	en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
	if i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
		t.Errorf("en %q ja %q", en, ja)
	}
	if want := format.BriefForbiddenMessage(i18n.En) + ": "; len(en) < len(want) || en[:len(want)] != want {
		t.Errorf("en does not begin with the message: %q", en)
	}
	// Anything else is returned as it came.
	other := errors.New("boom")
	if got := s.Details().briefs().briefRefusal(ctx, "p1", other); got != other {
		t.Errorf("other error changed: %v", got)
	}
}
