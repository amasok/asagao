package agentwatch

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
)

var now = time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return now.Add(-d) }

func wid(c string) string { return "w:" + strings.Repeat(c, 32) }

// Every line of the table of states (design-wait.md 5.2).
func TestStateOf(t *testing.T) {
	const s, m = time.Second, time.Minute
	for name, c := range map[string]struct {
		w    Watcher
		want State
	}{
		"mcp waits":                           {Watcher{Via: ViaMCP, Waiting: 1, SeenAt: ago(30 * s)}, Watching},
		"mcp not heard of":                    {Watcher{Via: ViaMCP, Waiting: 1, SeenAt: ago(31 * s)}, Gone},
		"mcp not heard of, took":              {Watcher{Via: ViaMCP, SeenAt: ago(31 * s), EndedAt: ago(31 * s), TakenAt: ago(m)}, Gone},
		"mcp just ended":                      {Watcher{Via: ViaMCP, SeenAt: now, EndedAt: ago(2 * m)}, Busy},
		"mcp ended":                           {Watcher{Via: ViaMCP, SeenAt: now, EndedAt: ago(2*m + s)}, Gone},
		"mcp ended, took":                     {Watcher{Via: ViaMCP, SeenAt: now, EndedAt: ago(10 * m), TakenAt: ago(30 * m)}, Busy},
		"mcp ended, took long ago":            {Watcher{Via: ViaMCP, SeenAt: now, EndedAt: ago(40 * m), TakenAt: ago(30*m + s)}, Gone},
		"mcp never waited":                    {Watcher{Via: ViaMCP, SeenAt: now}, Gone},
		"cli waits":                           {Watcher{Via: ViaCLI, Waiting: 1, SeenAt: ago(9 * s)}, Watching},
		"cli stopped while it waited":         {Watcher{Via: ViaCLI, Waiting: 1, SeenAt: ago(2 * m)}, Busy},
		"cli stopped, an older end":           {Watcher{Via: ViaCLI, Waiting: 1, SeenAt: ago(2*m + s), EndedAt: ago(m)}, Gone},
		"cli ended":                           {Watcher{Via: ViaCLI, SeenAt: ago(m), EndedAt: ago(m)}, Busy},
		"cli ended long ago":                  {Watcher{Via: ViaCLI, SeenAt: ago(3 * m), EndedAt: ago(3 * m)}, Gone},
		"cli took":                            {Watcher{Via: ViaCLI, SeenAt: ago(20 * m), EndedAt: ago(20 * m), TakenAt: ago(20 * m)}, Busy},
		"cli took long ago":                   {Watcher{Via: ViaCLI, SeenAt: ago(31 * m), EndedAt: ago(31 * m), TakenAt: ago(31 * m)}, Gone},
		"cli put away":                        {Watcher{Via: ViaCLI, SeenAt: ago(31 * s)}, Gone},
		"cli put away, took":                  {Watcher{Via: ViaCLI, SeenAt: ago(31 * s), TakenAt: ago(m)}, Gone},
		"cli waits, never ended":              {Watcher{Via: ViaCLI, Waiting: 1, SeenAt: ago(m), TakenAt: ago(m)}, Busy},
		"mcp never ended a wait, took":        {Watcher{Via: ViaMCP, SeenAt: now, TakenAt: ago(m)}, Busy},
		"the clock went back a little":        {Watcher{Via: ViaMCP, Waiting: 1, SeenAt: ago(-29 * s)}, Watching},
		"the clock went back":                 {Watcher{Via: ViaMCP, Waiting: 1, SeenAt: ago(-30 * s)}, Gone},
		"the clock went back, cli":            {Watcher{Via: ViaCLI, SeenAt: ago(-time.Hour), EndedAt: ago(-time.Hour)}, Gone},
		"the clock went back, then it beat":   {Watcher{Via: ViaMCP, SeenAt: now, EndedAt: ago(-time.Hour)}, Gone},
		"the clock went back, took, it waits": {Watcher{Via: ViaMCP, Waiting: 2, SeenAt: now, TakenAt: ago(-time.Hour)}, Watching},
	} {
		if got := StateOf(c.w, now); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

func TestLost(t *testing.T) {
	const s, m = time.Second, time.Minute
	mcp := func(seen time.Time) Watcher {
		return Watcher{ID: "w", Via: ViaMCP, SeenAt: seen, EndedAt: ago(time.Hour)}
	}
	cli := Watcher{ID: "w", Via: ViaCLI, SeenAt: ago(5 * m), EndedAt: ago(5 * m)}
	for name, c := range map[string]struct {
		w    Watcher
		st   RequestState
		want bool
	}{
		"connected, waits no more":  {mcp(now), Waiting, false},
		"connected, took it":        {mcp(ago(30 * s)), Taken, false},
		"not heard of":              {mcp(ago(31 * s)), Waiting, true},
		"not heard of, took it":     {mcp(ago(31 * s)), Taken, true},
		"not recorded":              {Watcher{}, Taken, true},
		"cli gone":                  {cli, Waiting, true},
		"cli works, says nothing":   {cli, Taken, false},
		"ended, and not heard of":   {mcp(ago(time.Hour)), Answered, false},
		"cancelled, not recorded":   {Watcher{}, Cancelled, false},
		"cli just ended, may still": {Watcher{ID: "w", Via: ViaCLI, SeenAt: ago(m), EndedAt: ago(m)}, Waiting, false},
	} {
		if got := Lost(c.w, Request{State: c.st}, now); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestClean(t *testing.T) {
	ok := Watcher{ID: wid("a"), By: "mcp:claude\x1b]0;x\x07\u202e\ncode", Lane: "app", Folder: "/home/someone/secret/asagao/\x1b[2J", Via: ViaMCP}
	w, err := ok.Clean()
	if err != nil || w.By != "mcp:claude]0;x code" || w.Folder != "[2J" {
		t.Errorf("%+v, %v", w, err)
	}
	ok.Folder = `/home/someone/asagao/`
	ok.By = "mcp:" + strings.Repeat("長", 100)
	if w, err = ok.Clean(); err != nil || w.Folder != "asagao" || len([]rune(w.By)) != MaxLabel {
		t.Errorf("%+v, %v", w, err)
	}
	// a client named tui is still an MCP client; no way in may say it is the user
	for _, c := range []struct {
		by  string
		via Via
		ok  bool
	}{
		{"mcp:tui", ViaMCP, true}, {"mcp", ViaMCP, true}, {"cli", ViaCLI, true}, {"cli:agent", ViaCLI, true},
		{"tui", ViaMCP, false}, {"tui", ViaCLI, false}, {"web", ViaMCP, false}, {"cli", ViaMCP, false}, {"mcp:x", ViaCLI, false},
		{"mcpx", ViaMCP, false}, {"", ViaCLI, false}, {"cli", "", false},
	} {
		if _, err := (Watcher{ID: wid("a"), By: c.by, Via: c.via}).Clean(); (err == nil) != c.ok {
			t.Errorf("%s via %q: %v", c.by, c.via, err)
		}
	}
	bad := func(change func(*Watcher)) error {
		w := Watcher{ID: wid("a"), By: "cli", Via: ViaCLI}
		change(&w)
		_, err := w.Clean()
		return err
	}
	for name, err := range map[string]error{
		"id":            bad(func(w *Watcher) { w.ID = "w:1" }),
		"upper case id": bad(func(w *Watcher) { w.ID = wid("A") }),
		"projects":      bad(func(w *Watcher) { w.Projects = make([]string, MaxProjects+1) }),
		"a project":     bad(func(w *Watcher) { w.Projects = []string{"1\x1b"} }),
	} {
		if !errors.Is(err, ErrBadWatcher) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := bad(func(w *Watcher) { w.Lane = "a b" }); !errors.Is(err, approval.ErrBadLane) {
		t.Errorf("lane: %v", err)
	}
}

// The watcher's id is what lets it answer: no JSON holds it.
func TestIDsStayOutOfJSON(t *testing.T) {
	b, err := json.Marshal([]any{Watcher{ID: wid("a")}, Request{ID: "req:1", Watcher: wid("a")}})
	if err != nil || strings.Contains(string(b), wid("a")) {
		t.Errorf("%s, %v", b, err)
	}
}

// Every arrow of the picture of a request's steps, and every one that is not there.
func TestCheck(t *testing.T) {
	const me = "w:me"
	all := []Step{StepTake, StepTakeAgain, StepEnd, StepCancel}
	for st, want := range map[RequestState][4]Why{
		Waiting:   {"", NotTaken, NotTaken, ""},
		Taken:     {AlreadyTaken, "", "", ""},
		Answered:  {Closed, Closed, Closed, Closed},
		Returned:  {Closed, Closed, Closed, Closed},
		Expired:   {WasExpired, WasExpired, WasExpired, WasExpired},
		Cancelled: {WasCancelled, WasCancelled, WasCancelled, WasCancelled},
	} {
		r := Request{Watcher: me, State: st, ExpiresAt: now.Add(time.Second)}
		late := r
		late.ExpiresAt = now
		for i, step := range all {
			if err := Check(r, step, me, now); WhyOf(err) != want[i] || (err == nil) != (want[i] == "") {
				t.Errorf("%s, step %d: %v, want %q", st, step, err, want[i])
			}
			wantLate := want[i]
			if st.Open() {
				wantLate = WasExpired
			}
			if err := Check(late, step, me, now); WhyOf(err) != wantLate {
				t.Errorf("%s past its time, step %d: %v, want %q", st, step, err, wantLate)
			}
			if step == StepCancel {
				continue
			}
			for _, other := range []string{"w:other", ""} {
				if err := Check(r, step, other, now); WhyOf(err) != NotFound {
					t.Errorf("%s, step %d by %q: %v", st, step, other, err)
				}
			}
		}
	}
	if err := Check(Request{State: Waiting, ExpiresAt: now.Add(time.Hour)}, StepTake, "", now); WhyOf(err) != NotFound {
		t.Errorf("no watcher at all: %v", err)
	}
}

func TestReason(t *testing.T) {
	if s, err := Reason(" 別の\x1b[31m\r\nリポジトリ\u202e "); err != nil || s != "別の[31m\nリポジトリ" {
		t.Errorf("%q, %v", s, err)
	}
	if _, err := Reason(" \x1b\n "); !errors.Is(err, ErrNoReason) {
		t.Error(err)
	}
	if _, err := Reason(strings.Repeat("あ", MaxReason)); err != nil {
		t.Error(err)
	}
	if _, err := Reason(strings.Repeat("あ", MaxReason+1)); !errors.Is(err, ErrLongReason) {
		t.Error(err)
	}
}

func TestUnseen(t *testing.T) {
	for _, s := range []RequestState{Waiting, Taken, Cancelled} {
		if Unseen(Request{State: s}) {
			t.Errorf("%s", s)
		}
	}
	for _, s := range []RequestState{Answered, Returned, Expired} {
		if !Unseen(Request{State: s}) || Unseen(Request{State: s, SeenAt: now}) {
			t.Errorf("%s", s)
		}
	}
}

func TestParseRequestID(t *testing.T) {
	if id, ok := ParseRequestID(" REQ:00112233445566FF "); !ok || id != "req:00112233445566ff" {
		t.Errorf("%q, %v", id, ok)
	}
	for _, s := range []string{"", "req:", "00112233445566ff", "req:00112233445566f", "req:00112233445566fg", "chat:00112233445566ff"} {
		if _, ok := ParseRequestID(s); ok {
			t.Errorf("%q", s)
		}
	}
}

// Each refusal says something in both languages, and is found by its mark when wrapped.
func TestRefused(t *testing.T) {
	seen := map[string]bool{}
	for _, y := range []Why{NotFound, AlreadyTaken, WasCancelled, WasExpired, NotTaken, Closed} {
		err := error(&Refused{y})
		ja, en := i18n.Message(i18n.Ja, err), i18n.Message(i18n.En, err)
		if ja == "" || en == "" || i18n.HasJapanese(en) || seen[ja] {
			t.Errorf("%s: %q, %q", y, ja, en)
		}
		seen[ja] = true
		if WhyOf(errors.Join(errors.New("x"), err)) != y {
			t.Errorf("%s: not found by its mark", y)
		}
	}
	if WhyOf(ErrTooMany) != "" || WhyOf(nil) != "" {
		t.Error("a mark for what is no refusal")
	}
}

// Whom a question goes to, each rule in its order (design-ask.md 6 章).
func TestDefault(t *testing.T) {
	const m = time.Minute
	waits := func(c, lane string, since time.Duration, projects ...string) Watcher {
		return Watcher{ID: wid(c), Via: ViaMCP, Lane: lane, Projects: projects, Takes: true, Waiting: 1, Since: ago(since), SeenAt: now}
	}
	busy := func(w Watcher, end time.Duration) Watcher {
		w.Waiting, w.EndedAt, w.TakenAt = 0, ago(end), ago(end)
		return w
	}
	readOnly := func(w Watcher) Watcher { w.Takes = false; return w }
	gone := func(w Watcher) Watcher { w.SeenAt = ago(m); return w }
	a, b, c := waits("a", "app", 5*m), waits("b", "infra", 3*m), waits("c", "", 1*m)
	for name, tc := range map[string]struct {
		ws   []Watcher
		a    Asking
		to   To
		want string
	}{
		"nobody":                     {nil, Asking{}, ToNobody, ""},
		"the command":                {nil, Asking{HasAgent: true}, ToAgent, ""},
		"only gone":                  {[]Watcher{gone(a)}, Asking{}, ToNobody, ""},
		"one, before the command":    {[]Watcher{a}, Asking{HasAgent: true}, ToWatcher, "a"},
		"a TUI without a lane":       {[]Watcher{b}, Asking{}, ToWatcher, "b"},
		"the TUI's lane":             {[]Watcher{b, a, c}, Asking{Lane: "app"}, ToWatcher, "a"},
		"another lane":               {[]Watcher{b}, Asking{Lane: "app", HasAgent: true}, ToAgent, ""},
		"another lane, no command":   {[]Watcher{b}, Asking{Lane: "app"}, ToChoose, ""},
		"no lane does not fit one":   {[]Watcher{c}, Asking{Lane: "app"}, ToChoose, ""},
		"the project":                {[]Watcher{waits("d", "", m, "p1", "p2")}, Asking{Projects: []string{"p0", "p2"}}, ToWatcher, "d"},
		"another project":            {[]Watcher{waits("d", "", m, "p1")}, Asking{Projects: []string{"p2"}, HasAgent: true}, ToAgent, ""},
		"no project":                 {[]Watcher{waits("d", "", m, "p1")}, Asking{HasAgent: true}, ToAgent, ""},
		"takes none":                 {[]Watcher{readOnly(a)}, Asking{HasAgent: true}, ToAgent, ""},
		"just ended":                 {[]Watcher{busy(a, 2*m)}, Asking{HasAgent: true}, ToWatcher, "a"},
		"busy for long":              {[]Watcher{busy(a, 3*m)}, Asking{HasAgent: true}, ToAgent, ""},
		"busy for long, no command":  {[]Watcher{busy(a, 3*m)}, Asking{}, ToChoose, ""},
		"the newest":                 {[]Watcher{a, c, b}, Asking{}, ToWatcher, "c"},
		"waiting before busy":        {[]Watcher{busy(c, m), a}, Asking{}, ToWatcher, "a"},
		"the last asked":             {[]Watcher{c, busy(a, m), b}, Asking{Last: wid("a")}, ToWatcher, "a"},
		"the last asked, gone":       {[]Watcher{gone(a), b}, Asking{Last: wid("a")}, ToWatcher, "b"},
		"the previous":               {[]Watcher{c, b, a}, Asking{Previous: wid("a"), Last: wid("b")}, ToWatcher, "a"},
		"the previous, another lane": {[]Watcher{b, a}, Asking{Previous: wid("b"), Lane: "app"}, ToWatcher, "b"},
		"the previous, another project": {[]Watcher{c, waits("d", "", m, "p1")},
			Asking{Previous: wid("d"), Projects: []string{"p2"}}, ToWatcher, "d"},
		"the previous, busy for long": {[]Watcher{busy(a, 3*m), b}, Asking{Previous: wid("a")}, ToWatcher, "b"},
		"the previous, takes none":    {[]Watcher{readOnly(a), b}, Asking{Previous: wid("a")}, ToWatcher, "b"},
	} {
		to, w := Default(tc.ws, tc.a, now)
		want := ""
		if tc.want != "" {
			want = wid(tc.want)
		}
		if to != tc.to || w.ID != want {
			t.Errorf("%s: %d %q, want %d %q", name, to, w.ID, tc.to, want)
		}
	}
}

func TestPreviousOf(t *testing.T) {
	rs := []Request{
		{State: Cancelled, ChatID: "chat:1", Watcher: "w:x"},
		{State: Answered, ChatID: "chat:1", TurnSeq: 1, Watcher: "w:a"},
		{State: Answered, ChatID: "chat:1", TurnSeq: 3, Watcher: "w:b"},
	}
	for seq, want := range map[int]string{0: "", 1: "w:a", 2: "", 3: "w:b"} { // (turn 2: the command's)
		if got := PreviousOf(rs, "chat:1", seq); got != want {
			t.Errorf("turn %d: %q", seq, got)
		}
	}
	if got := PreviousOf([]Request{{State: Answered, Watcher: "w:a"}}, "", 0); got != "" {
		t.Errorf("no conversation: %q", got)
	}
}
