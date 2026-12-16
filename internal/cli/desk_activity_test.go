package cli

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// Issue #267 in the CLI: local activity, --json and as lines (design 3 章).
func TestDeskCLIActivity(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "task", "create", "NAME-MARK", "--local-only")
	mustRun(t, "--json", "local", "comment", "t1", "BODY-MARK")

	out, _ := mustRun(t, "--json", "local", "activity")
	p := decode[usecase.LocalActivityPage](t, out)
	if len(p.Items) < 2 || p.Gap || p.HasMore || p.NextAfter != p.Items[0].Seq {
		t.Fatalf("local activity --json = %+v", p)
	}
	if p.Items[0].Op != "add_comment" || p.Items[0].TaskGID != "t1" || p.Items[0].By != "cli" {
		t.Errorf("newest item %+v", p.Items[0])
	}
	if strings.Contains(out, "NAME-MARK") || strings.Contains(out, "BODY-MARK") {
		t.Errorf("a name or a text is out:\n%s", out)
	}
	newest := p.NextAfter

	// --after 0 is not --after left out; --after the newest reads nothing new
	out, _ = mustRun(t, "--json", "local", "activity", "--after", "0", "--limit", "1")
	if p := decode[usecase.LocalActivityPage](t, out); len(p.Items) != 1 || !p.HasMore || p.Items[0].Seq >= newest {
		t.Errorf("--after 0 --limit 1 = %+v", p)
	}
	text, _ := mustRun(t, "local", "activity", "--after", seqText(newest))
	if !strings.Contains(text, "新しい動きはありません (続きは --after "+seqText(newest)+")") {
		t.Errorf("nothing new:\n%s", text)
	}

	text, _ = mustRun(t, "local", "activity", "--after", "0", "--limit", "1")
	if !strings.Contains(text, "#1 ") || !strings.Contains(text, "まだあります。続きは --after 1") {
		t.Errorf("as lines:\n%s", text)
	}
	text, _ = mustRun(t, "local", "activity")
	if !strings.Contains(text, "コメント") || !strings.Contains(text, "続きは --after "+seqText(newest)) ||
		strings.Contains(text, "NAME-MARK") || strings.Contains(text, "BODY-MARK") {
		t.Errorf("as lines:\n%s", text)
	}

	for _, args := range [][]string{
		{"--limit", "0"}, {"--limit", "501"}, {"--after", "-1"}, {"--since", "yesterday"},
		{"--after", "1", "--since", "2026-12-15T00:00:00Z"},
	} {
		if _, _, err := runCLISplit(t, append([]string{"local", "activity"}, args...)...); err == nil {
			t.Errorf("local activity %v accepted", args)
		}
	}
	out, _ = mustRun(t, "--json", "local", "activity", "--since", "2000-01-01T00:00:00Z")
	if p := decode[usecase.LocalActivityPage](t, out); len(p.Items) < 2 || p.NextAfter != newest {
		t.Errorf("--since 2000 = %+v", p)
	}
}

// The lines (design 3.2): gap first, when in the zone given, seq, who, what, the gid.
func TestPrintLocalActivity(t *testing.T) {
	var b bytes.Buffer
	page := usecase.LocalActivityPage{
		Items: []usecase.LocalActivityItem{
			{Seq: 1042, At: "2026-12-15T00:50:00.123Z", By: "tui", Op: "add_comment", TaskGID: "1209876543210"},
			{Seq: 1040, At: "2026-12-15T00:48:00Z", By: "cli", Op: "create_section", SectionGID: "desk:s", ProjectGID: "desk:p"},
		},
		NextAfter: 1042, Gap: true,
	}
	printLocalActivity(&b, i18n.Ja, page, time.FixedZone("JST", 9*3600))
	lines := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "500 件より前の動きは") ||
		!strings.HasPrefix(lines[1], "12-15 09:50  #1042  あなた") || !strings.HasSuffix(lines[1], "1209876543210") ||
		!strings.HasPrefix(lines[2], "12-15 09:48  #1040  CLI") || !strings.HasSuffix(lines[2], "desk:s") ||
		lines[3] != "続きは --after 1042" {
		t.Fatalf("lines:\n%s", b.String())
	}
}

func seqText(n int64) string { return strconv.FormatInt(n, 10) }
