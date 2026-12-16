package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/ui/format"
)

// #285: a start date Asana did not keep, read back from the store, is told under the
// withdrawal heading with its reason; a deletion keeps its heading and has no reason.
func TestAttackWithdrawnPrintedUnderOwnHeading(t *testing.T) {
	ctx := context.Background()
	st := createStore(t)
	now := time.Date(2026, 11, 13, 10, 0, 0, 0, time.Local)
	const why = "the plan has no start dates \x1b[31mRED\x1b[0m\nsecond line"
	if _, err := st.RecordStartOnIgnored(ctx, "t1", "2026-12-01", why, now); err != nil {
		t.Fatal(err)
	}
	gid, err := createTaskGID(ctx, localFor(st), createOpts{name: "牛乳を買う"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, gid, map[string]any{"name": "パン"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DiscardDeletedTask(ctx, gid, readmodel.DiscardReasonDeletedInAsana(i18n.En, "404 secret-cause"), now); err != nil {
		t.Fatal(err)
	}

	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		ds, err := st.PendingDiscards(ctx)
		if err != nil || len(ds) != 2 {
			t.Fatalf("discards = %+v, %v", ds, err)
		}
		var b bytes.Buffer
		printAnnounced(&b, l, ds)
		out := b.String()
		if strings.Contains(out, "\x1b") {
			t.Errorf("%v: control character in %q", l, out)
		}
		w, d := strings.Index(out, format.DiscardWithdrawnNotice(l)+":"), strings.Index(out, format.DiscardNotice(l)+":")
		if w < 0 || d < 0 {
			t.Fatalf("%v: headings missing (withdrawn %d, deleted %d): %q", l, w, d, out)
		}
		if !strings.Contains(out, "the plan has no start dates") {
			t.Errorf("%v: reason missing: %q", l, out)
		}
		if strings.Contains(out, "secret-cause") {
			t.Errorf("%v: the deletion's cause is shown: %q", l, out)
		}
		// the reason is on the withdrawn line only, under the withdrawn heading
		if d < w && strings.Contains(out[d:w], "the plan has no start dates") {
			t.Errorf("%v: reason under the deletion heading: %q", l, out)
		}
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "second line") && !strings.Contains(line, "the plan has no start dates") {
				t.Errorf("%v: the reason was split over lines: %q", l, out)
			}
		}
	}
}
