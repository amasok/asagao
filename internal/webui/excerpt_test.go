package webui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/store"
)

func TestExcerpts(t *testing.T) {
	long := strings.Repeat("長い説明の文。", 1000)
	many := func(mark string) string {
		return strings.Repeat(strings.Repeat("同じ文が続く。", 12)+mark, 60)
	}
	for _, c := range []struct {
		name, a, b   string
		was, is      string // what each must show
		all, onlyOne bool
	}{
		{"short", "前", "後", "前", "後", true, false},
		{"the end", long + "水曜まで", long + "金曜まで", "水曜まで", "金曜まで", true, false},
		{"the middle", long + "水曜" + long, long + "金曜" + long, "水曜", "金曜", true, false},
		{"both ends", "甲" + long[:1500] + "水", "乙" + long[:1500] + "金", "水", "金", true, false},
		{"cut", long, "", "長い説明", "", false, false},
		{"a long tail added", long, long + strings.Repeat("x", 500) + "END", "", "END", false, false},
		{"many", many("水"), many("金"), "水", "金", false, false},
		{"all else", strings.Repeat("a", 5000), strings.Repeat("b", 5000), "aaa", "bbb", false, false},
	} {
		was, is, all := excerpts(c.a, c.b)
		if !strings.Contains(was, c.was) || !strings.Contains(is, c.is) || all != c.all || was == is {
			t.Errorf("%s: %q → %q, all %v", c.name, was, is, all)
		}
		if n := max(utf8.RuneCountInString(was), utf8.RuneCountInString(is)); n > 700 {
			t.Errorf("%s: %d characters", c.name, n)
		}
	}
}

// A change at the end of a long description is seen in the preview; one too long to show,
// and one of characters that look the same, are said to be so.
func TestWebPreviewShowsWhereALongTextDiffers(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	long := strings.Repeat("前置きの文が続く。", 40)
	e.queue(apvA, func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": long + "期限は水曜⏎です"}, e.clock.Now())
	})
	b := e.browser()
	sc := e.screen(b, apvA)
	preview := func(v string) string {
		t.Helper()
		code, pv, raw := e.editPreview(b, previewRequest{Screen: sc.Screen, Changes: []app.WebChange{{Seq: 1, Field: "notes", Value: v}}})
		if code != 200 || len(pv.Lines) == 0 {
			t.Fatalf("preview = %d %s", code, raw)
		}
		e.clock.add(2e9)
		return pv.Lines[0]
	}
	l := preview(long + "期限は金曜⏎です")
	was, is, ok := strings.Cut(l, " → ")
	if !ok || !strings.Contains(was, "期限は水曜") || !strings.Contains(is, "期限は金曜") || strings.Contains(l, tPreviewPart.In(e.srv.lang)) {
		t.Errorf("line = %s", l)
	}
	if l := preview(strings.Repeat("別の文にする。", 200)); !strings.Contains(l, tPreviewPart.In(e.srv.lang)) {
		t.Errorf("a part only, not said: %s", l)
	}
	if l := preview(long + "期限は水曜\nです"); !strings.Contains(l, tPreviewSame.In(e.srv.lang)) {
		t.Errorf("they look the same, not said: %s", l)
	}
}

// Two comments on one task have the same summary: the begin says how each text starts.
func TestWebBeginSaysHowTheTextsStart(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	comment := func(id, text string) {
		e.queue(id, func(ctx context.Context) error {
			_, err := e.st.AddCommentLocal(ctx, "t1", text, store.UserRef{GID: "me", Name: "Me"}, e.clock.Now())
			return err
		})
	}
	comment(apvA, "\n\n承認します\n二行目")
	comment(apvB, "取り下げます\u202e"+strings.Repeat("長", 200))
	b := e.browser()
	code, bg, raw := e.begin(b, e.screen(b, apvA).Screen, e.screen(b, apvB).Screen)
	if code != 200 || len(bg.Items) != 2 || bg.Items[0].Summary != bg.Items[1].Summary {
		t.Fatalf("begin = %d %s", code, raw)
	}
	one, two := bg.Items[0].Heads, bg.Items[1].Heads
	if len(one) != 1 || one[0] != "承認します 二行目" {
		t.Errorf("heads = %q", one)
	}
	if len(two) != 1 || !strings.HasPrefix(two[0], "取り下げます") || strings.Contains(two[0], "\u202e") || utf8.RuneCountInString(two[0]) != headLen+1 {
		t.Errorf("heads = %q", two)
	}
}

func TestHeadsOf(t *testing.T) {
	body := "  \n "
	sc := webScreen{Entries: []screenEntry{
		{Seq: 1, Fields: []screenField{{Label: "名前", After: "新しい"}, {Label: "期日", After: "2027-01-02"}}},
		{Seq: 2, Items: []screenItem{{Key: "タグ", Value: "急ぎ"}}},
		{Seq: 3, Body: &body},
	}}
	got := headsOf(i18n.Ja, sc)
	if want := []string{"[1] 名前: 新しい / 期日: 2027-01-02", "[2] 急ぎ", "[3] (なし)"}; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("heads = %q", got)
	}
	long := webScreen{Entries: []screenEntry{{Fields: []screenField{{Label: "名前", After: strings.Repeat("長", 200)}, {Label: "期日", After: "2027-01-02"}}}}}
	if got := headsOf(i18n.Ja, long); len(got) != 1 || !strings.HasSuffix(got[0], "… / 期日: 2027-01-02") {
		t.Errorf("a long value hides the next: %q", got)
	}
	for range 10 {
		sc.Entries = append(sc.Entries, screenEntry{Kind: string(outbox.KindAddTag)})
	}
	if got := headsOf(i18n.Ja, sc); len(got) != maxHeads+1 || got[maxHeads] != "ほか 8 件の変更" {
		t.Errorf("heads = %q", got)
	}
}

// What a request says stays on its one line of the log, and is cut.
func TestRefusedLogIsOneShortLine(t *testing.T) {
	log := &lockedBuf{}
	g := newGate(1, i18n.Ja, "test", log, nil, func(string) bool { return false })
	r := httptest.NewRequest(http.MethodGet, "http://localhost:1/", nil)
	r.URL = &url.URL{Path: "/a\r\nasagao web: sent\x1b[2J\u2028" + strings.Repeat("x", 100_000)}
	r.Method = strings.Repeat("M", 5000)
	g.refuse(httptest.NewRecorder(), r, http.StatusForbidden, tWhyNoCookie)
	g.logf("%s", "one\ntwo"+strings.Repeat("y", 100_000))
	got := log.b.String()
	if strings.Count(got, "\n") != 2 || strings.ContainsAny(got, "\r\x1b\u2028") {
		t.Errorf("log = %.300q", got)
	}
	first, second, _ := strings.Cut(got, "\n")
	if n := utf8.RuneCountInString(first); n > 400 || !strings.Contains(first, tWhyNoCookie.In(i18n.Ja)) {
		t.Errorf("the refusal takes %d characters: %.300q", n, first)
	}
	if n := utf8.RuneCountInString(second); n > maxLogLine+2 {
		t.Errorf("a line takes %d characters", n)
	}
}
