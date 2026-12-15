package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Linking pull requests to desk tasks by hand (Issue #263 段 1, design 2.1).

const deskLinkTask = "desk:0123456789abcdef"

// A desk task on the desk is linked and unlinked as an Asana task is.
func TestManualLinkDeskTask(t *testing.T) {
	ctx := context.Background()
	m, st := newLinks("mcp:x", nil)
	st.desk = map[string]error{deskLinkTask: nil}
	res, err := m.Link(ctx, deskLinkTask, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1})
	if err != nil || len(st.writes) != 1 || st.writes[0].Task != deskLinkTask || st.writes[0].Max != MaxManualPulls || res.Task != deskLinkTask {
		t.Fatalf("%v, %+v", err, st.writes)
	}
	if _, err := m.Unlink(ctx, deskLinkTask, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1}); err != nil || len(st.writes) != 2 || !st.writes[1].Remove {
		t.Fatalf("unlink: %v, %+v", err, st.writes)
	}
}

// 8 章 2: a desk task being sent, sent to Asana or GitHub, or not there is refused in
// words of its own (both languages), before anything is fetched or written; and the same
// when the store refuses it in its transaction (sent meanwhile, 8 章 3).
func TestManualLinkDeskTaskRefused(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		err    error
		want   error
		ja, en string
		not    string
	}{
		{"sending", &readmodel.DeskSentError{What: "task", GID: deskLinkTask, SentTo: "local:abc"}, ErrLinkDeskSending,
			"上げている途中", "being put in Asana", "local:"},
		{"sending (no placeholder)", &readmodel.DeskSentError{What: "task", GID: deskLinkTask}, ErrLinkDeskSending,
			"上げている途中", "being put in Asana", "local:"},
		{"sent", &readmodel.DeskSentError{What: "task", GID: deskLinkTask, SentTo: "1209876543210"}, ErrLinkDeskSent,
			"Asana に上げました (1209876543210)", "put in Asana (1209876543210)", "local:"},
		{"on GitHub", &readmodel.DeskSentError{What: "task", GID: deskLinkTask, SentTo: "gh:PVTI_x"}, ErrLinkDeskOnGitHub,
			"GitHub に送った", "sent to GitHub", ""},
		{"being sent to GitHub", &readmodel.DeskSentError{What: "task", GID: deskLinkTask, SentTo: "gh:new:abcdefghijklmnopqrstuv"}, ErrLinkDeskOnGitHub,
			"GitHub に送った", "sent to GitHub", ""},
		{"gone", readmodel.ErrNotFound, ErrLinkTask, "ローカルのタスク (desk:)", "local-only task (desk:)", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			check := func(err error, writes int, st *fakeLinkWriter) {
				t.Helper()
				if !errors.Is(err, c.want) || len(st.writes) != writes {
					t.Fatalf("%v, %d writes", err, len(st.writes))
				}
				ja, en := i18n.Message(i18n.Ja, err), i18n.Message(i18n.En, err)
				if !strings.Contains(ja, c.ja) || !strings.Contains(en, c.en) {
					t.Fatalf("ja %q / en %q", ja, en)
				}
				if c.not != "" && (strings.Contains(ja, c.not) || strings.Contains(en, c.not)) {
					t.Fatalf("names %q: %q / %q", c.not, ja, en)
				}
			}
			f := fetched(true, true)
			m, st := newLinks("mcp:x", f)
			st.desk = map[string]error{deskLinkTask: c.err}
			_, err := m.Link(ctx, deskLinkTask, spec2)
			check(err, 0, st)
			if f.calls != 0 {
				t.Fatalf("fetched %d", f.calls)
			}
			_, err = m.Unlink(ctx, deskLinkTask, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1})
			check(err, 0, st)

			// checked fine, refused in the store's transaction
			m, st = newLinks("tui", nil)
			st.desk = map[string]error{deskLinkTask: nil}
			st.err = c.err
			_, err = m.Link(ctx, deskLinkTask, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1})
			check(err, 0, st)
		})
	}
}

// Other desk gids, and anything else, are ErrLinkTask; an Asana task's DeskSentError-like
// errors are not taken for a desk task's.
func TestManualLinkDeskTaskOthers(t *testing.T) {
	ctx := context.Background()
	m, st := newLinks("mcp:x", nil)
	st.desk = map[string]error{}
	for _, task := range []string{"desk:" + strings.Repeat("a", 100), "local:abc", "gh:PVTI_x", "desk:", ""} {
		if _, err := m.Link(ctx, task, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1}); !errors.Is(err, ErrLinkTask) {
			t.Errorf("%q: %v", task, err)
		}
	}
	m, st = newLinks("mcp:x", nil)
	st.err = readmodel.ErrNotFound
	if _, err := m.Link(ctx, linkTask, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1}); errors.Is(err, ErrLinkTask) {
		t.Errorf("an Asana task's store error became %v", err)
	}
}

// The words of ErrLinkTask name the desk tasks.
func TestLinkTaskWords(t *testing.T) {
	if ja, en := i18n.Message(i18n.Ja, ErrLinkTask), i18n.Message(i18n.En, ErrLinkTask); !strings.Contains(ja, "desk:") || !strings.Contains(en, "desk:") {
		t.Errorf("%q / %q", ja, en)
	}
}

// The dry run of a send to GitHub says how many pull requests stay behind (none: nothing).
func TestGitHubPreviewPullsNote(t *testing.T) {
	var none *GitHubSendPreview
	if none.PullsNote(i18n.En) != "" || (&GitHubSendPreview{}).PullsNote(i18n.Ja) != "" {
		t.Error("a note of none")
	}
	p := &GitHubSendPreview{PullsNotCarried: 2}
	if ja, en := p.PullsNote(i18n.Ja), p.PullsNote(i18n.En); !strings.Contains(ja, "PR 2 件は引き継ぎません") || !strings.Contains(en, "2 linked pull requests") {
		t.Errorf("%q / %q", ja, en)
	}
	if en := (&GitHubSendPreview{PullsNotCarried: 1}).PullsNote(i18n.En); !strings.Contains(en, "1 linked pull request is") {
		t.Errorf("%q", en)
	}
}
