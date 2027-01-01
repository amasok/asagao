package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// What an approval changes is shown as a person reads it, and everything that is sent is
// shown: a description once only when its rich text and its plain one say the same.

// shownApproval is the screen of the approval f writes, over the fixture with the users.
func shownApproval(t *testing.T, users []model.User, f func(ctx context.Context, st *store.Store) error) string {
	t.Helper()
	st := fixtureStore(t)
	if err := st.UpsertUsers(context.Background(), users); err != nil {
		t.Fatal(err)
	}
	agentCall(t, st, tuiApvID, func(ctx context.Context) error { return f(ctx, st) })
	h := storeHarness(t, st, 140, 60)
	h.openApprovals()
	h.m.apv.cursor = h.m.approvalIndex(tuiApvID)
	h.key("enter")
	return h.screen()
}

func hasAll(t *testing.T, s string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("lacks %q:\n%s", w, s)
		}
	}
}

func hasNone(t *testing.T, s string, not ...string) {
	t.Helper()
	for _, w := range not {
		if strings.Contains(s, w) {
			t.Errorf("has %q:\n%s", w, s)
		}
	}
}

func TestApprovalDescriptionShownOnce(t *testing.T) {
	s := shownApproval(t, nil, func(ctx context.Context, st *store.Store) error {
		return st.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": "寝室用\n大きめ", "html_notes": "<body>寝室用\n大きめ</body>"}, testNow)
	})
	hasAll(t, s, "説明", "寝室用", "大きめ")
	hasNone(t, s, "html_notes", "書式付き", "<body>", "リンク  ")
	if n := strings.Count(s, "大きめ"); n != 1 {
		t.Errorf("the description is shown %d times:\n%s", n, s)
	}
}

// The count of the changes is the list's: a description once, also when both its forms show.
func TestApprovalDescriptionCountedOnce(t *testing.T) {
	h := newHarness(t, 120, 40)
	for _, plain := range []string{"寝室用", "別の文"} {
		v := &approvalView{sc: readmodel.ApprovalScreen{Entries: []readmodel.ApprovalEntry{{Op: outbox.Op{Kind: outbox.KindUpdateTask, TaskGID: "t1",
			Payload: map[string]any{"notes": plain, "html_notes": "<body>寝室用</body>"}}}}}}
		if n := h.m.places(v); n != 1 {
			t.Errorf("%q: %d changes, want 1", plain, n)
		}
	}
}

// What is sent says more, or something else, than the plain text: what it says is always
// shown, and the plain text too unless the rich one, as shown, says all of it.
func TestApprovalRichDescriptionThatDiffersIsShown(t *testing.T) {
	const both = "説明 (書式付き。送るのはこちら)"
	for name, c := range map[string]struct {
		html string
		want []string
	}{
		"another text":  {"<body>全部消してよい</body>", []string{both, "全部消してよい"}},
		"a link":        {`<body><a href="https://evil.example/x">寝室用</a></body>`, []string{"寝室用 → https://evil.example/x"}},
		"an odd link":   {`<body><a href="javascript:x">寝室用</a></body>`, []string{"⚠", "javascript:x"}},
		"a mention":     {`<body>寝室用<a data-asana-gid="u2"/></body>`, []string{both, "Partner (u2)"}},
		"a trailing ws": {"<body>寝室用 </body>", []string{"寝室用&#32;"}},
	} {
		t.Run(name, func(t *testing.T) {
			s := shownApproval(t, []model.User{{GID: "u2", Name: "Partner"}}, func(ctx context.Context, st *store.Store) error {
				return st.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": "寝室用", "html_notes": c.html}, testNow)
			})
			hasAll(t, s, append(c.want, "寝室用")...)
		})
	}
}

// A field not known, or a description that is not a text, is shown as it is.
func TestApprovalUnknownFieldsAreShown(t *testing.T) {
	h := newHarness(t, 120, 40)
	for _, kind := range []outbox.Kind{outbox.KindUpdateTask, outbox.KindCreateTask, outbox.KindAddComment} {
		e := readmodel.ApprovalEntry{Op: outbox.Op{Kind: kind, TaskGID: "t1", Payload: map[string]any{
			"mystery_field": "ひみつ\x1b[2J", "html_notes": 7, "story_gid": "1234"}}}
		v := &approvalView{sc: readmodel.ApprovalScreen{Entries: []readmodel.ApprovalEntry{e}}}
		raw := strings.Join(h.m.approvalEntryLines(v, 0, e, 100), "\n")
		hasAll(t, ansi.Strip(raw), "mystery_field", "ひみつ", "7", "1234")
		hasNone(t, raw, "\x1b[2J")
	}
}

func TestApprovalCommentReadable(t *testing.T) {
	people := []model.User{{GID: "u2", Name: "Partner"}, {GID: "u3", Name: "Carol"}, {GID: "u4", Name: "Carol"}}
	s := shownApproval(t, people, func(ctx context.Context, st *store.Store) error {
		_, err := st.AddRichCommentLocal(ctx, "t1", "x",
			`<body><a data-asana-gid="u2"/> と <a data-asana-gid="u3"/> と <a data-asana-gid="u4"/> と <a data-asana-gid="u9"/> 見て</body>`, store.UserRef{GID: "me", Name: "Me"}, testNow)
		return err
	})
	hasAll(t, s, "@Partner と", "Partner (u2)",
		"[@u3](asana:user:u3)", "Carol (u3)", // (two of the name: the gid stays in the text)
		"[@u9](asana:user:u9)", "u9")
	hasNone(t, s, "story_gid", "local:", "asana:user:u2")
}

func TestApprovalCreateReadable(t *testing.T) {
	s := shownApproval(t, nil, func(ctx context.Context, st *store.Store) error {
		_, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "新しい", WorkspaceGID: "w1", ProjectGID: "p1", SectionGID: "s1",
			Notes: "手順\n太字", HTMLNotes: "<body>手順\n<strong>太字</strong></body>"}, testNow)
		return err
	})
	hasAll(t, s, "プロジェクト: 新居プロジェクト (p1)", "セクション: 家具 (s1)", "**太字**")
	hasNone(t, s, "<body>", "html_notes")
}

// What the Markdown leaves out of the HTML is shown as it is sent, in every form, and then
// it is not said that there is no link or mention.
func TestApprovalHTMLNotKeptIsShown(t *testing.T) {
	h := newHarness(t, 120, 40)
	for _, kind := range []outbox.Kind{outbox.KindUpdateTask, outbox.KindCreateTask, outbox.KindAddComment, outbox.KindUpdateStory,
		outbox.KindCreateStatus, outbox.KindUpdateProjectBrief} {
		key := "html_text"
		if kind == outbox.KindUpdateTask || kind == outbox.KindCreateTask {
			key = "html_notes"
		}
		for html, want := range map[string]string{
			"<frameset>全部消す</frameset>":                                      "全部消す",
			`<body>確認<pre><a href='https://evil.example'>x</a></pre></body>`: "https://evil.example",
			"<body>確認<code><a data-asana-gid='u5'/>x</code></body>":          "data-asana-gid='u5'",
			"<body><u>A</u></body>":                                          "<u>A</u>",
		} {
			e := readmodel.ApprovalEntry{Op: outbox.Op{Kind: kind, TaskGID: "t1", Payload: map[string]any{key: html}}}
			s := ansi.Strip(strings.Join(h.m.approvalEntryLines(&approvalView{}, 0, e, 100), "\n"))
			hasAll(t, s, "送る HTML", want)
			hasNone(t, s, "メンション  （なし）", "リンク  （なし）")
		}
	}
}

// An item of a text's entry that is not what it should be is listed, not dropped.
func TestApprovalBodyItemsOfAnotherType(t *testing.T) {
	h := newHarness(t, 120, 40)
	e := readmodel.ApprovalEntry{Op: outbox.Op{Kind: outbox.KindAddComment, TaskGID: "t1",
		Payload: map[string]any{"text": 7, "html_text": []any{"ひみつ"}, "title": "題名", "delete": "yes"}}}
	s := ansi.Strip(strings.Join(h.m.approvalEntryLines(&approvalView{}, 0, e, 100), "\n"))
	hasAll(t, s, "7", "ひみつ", "題名", "yes")
}

// A mention cannot be made to read as another person: not by what follows it, nor when
// another user of the cache, not mentioned, has a name that starts with it.
func TestApprovalMentionNotAnother(t *testing.T) {
	for name, c := range map[string]struct {
		users []model.User
		want  string
	}{
		"another in the cache": {[]model.User{{GID: "u5", Name: "山"}, {GID: "u6", Name: "山田太郎"}}, "[@u5](asana:user:u5)田太郎"},
		"no other":             {[]model.User{{GID: "u5", Name: "山"}}, "@山 (u5)田太郎"},
	} {
		s := shownApproval(t, c.users, func(ctx context.Context, st *store.Store) error {
			_, err := st.AddRichCommentLocal(ctx, "t1", "x", `<body><a data-asana-gid="u5"/>田太郎 さん</body>`, store.UserRef{GID: "me", Name: "Me"}, testNow)
			return err
		})
		if !strings.Contains(s, c.want) || !strings.Contains(s, "山 (u5)") || strings.Contains(s, "@山田太郎") {
			t.Errorf("%s: lacks %q:\n%s", name, c.want, s)
		}
	}
}

// The names come apart by what they are, and a place an agent renamed has Asana's name.
func TestApprovalRefsByKind(t *testing.T) {
	st := fixtureStore(t)
	h := storeHarness(t, st, 100, 30)
	sc := readmodel.ApprovalScreen{Entries: []readmodel.ApprovalEntry{{Op: outbox.Op{Kind: outbox.KindCreateTask,
		Payload: map[string]any{"project": "p1", "html_notes": `<body><a data-asana-gid="p1"/><a data-asana-gid="u2"/></body>`}}}}}
	r := h.m.approvals().Refs(context.Background(), sc)
	if r.People["p1"] != "" || r.People["u2"] != "Partner" || r.Places["p1"] != "新居プロジェクト" {
		t.Errorf("refs = %+v", r)
	}
	v := &approvalView{refs: app.ApprovalRefs{Places: map[string]string{"p1": "a\nb\x1b[2J"}}}
	if strings.ContainsAny(h.m.payloadValue(v, "project", "p1"), "\n\x1b") {
		t.Error("a project's name leaves its line")
	}
}

func TestApprovalFieldLabels(t *testing.T) {
	h := newHarness(t, 100, 30)
	if got := fieldLabel(h.m.lang, "text"); got != "本文" {
		t.Errorf("text is %q", got)
	}
	if got := tApvAgentText.F(h.m.lang, "本文"); !strings.HasPrefix(got, "AI の本文との差") {
		t.Errorf("heading: %q", got)
	}
}

// A quote that starts with a list has no line of only its bar; its own empty lines, and a
// │ of the text, stay.
func TestMarkdownQuoteOfAList(t *testing.T) {
	h := newHarness(t, 100, 30)
	lines := func(md string) []string {
		var out []string
		for l := range strings.SplitSeq(ansi.Strip(h.m.markdown(md, 40)), "\n") {
			out = append(out, strings.TrimSpace(l))
		}
		return out
	}
	got := lines("前\n\n> - 一\n> - 二")
	for _, l := range got {
		if l == "│" {
			t.Errorf("a bar alone: %q", got)
		}
	}
	if s := strings.Join(got, "\n"); !strings.Contains(s, "│ • 一") || !strings.Contains(s, "│ • 二") {
		t.Errorf("quote: %q", got)
	}
	if s := strings.Join(lines("> 一\n>\n> 二"), "\n"); !strings.Contains(s, "│ 一\n│\n│ 二") {
		t.Errorf("the quote's empty line went: %q", s)
	}
	if s := strings.Join(lines("│\n\n> 一"), "\n"); !strings.HasPrefix(s, "│\n") {
		t.Errorf("the text's own │ went: %q", s)
	}
}
