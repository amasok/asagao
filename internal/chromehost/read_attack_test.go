package chromehost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #367 stage 3, attacks on the commands that read (design.md 3.2-3.5).

// failingReader fails one read only, the others are the sample store's.
type failingReader struct {
	*fakeStore
	fail string
}

var errSecret = errors.New("SELECT secret FROM /Users/someone/store.db")

func (f failingReader) err(name string) error {
	if f.fail == name {
		return errSecret
	}
	return nil
}

func (f failingReader) Revs(ctx context.Context) (readmodel.Revs, error) {
	v, err := f.fakeStore.Revs(ctx)
	return v, errors.Join(err, f.err("Revs"))
}
func (f failingReader) AwaitingReplies(ctx context.Context) ([]readmodel.AwaitingReply, error) {
	v, err := f.fakeStore.AwaitingReplies(ctx)
	return v, errors.Join(err, f.err("AwaitingReplies"))
}
func (f failingReader) ApprovalList(ctx context.Context) (readmodel.ApprovalList, error) {
	v, err := f.fakeStore.ApprovalList(ctx)
	return v, errors.Join(err, f.err("ApprovalList"))
}
func (f failingReader) AgentRequests(ctx context.Context) ([]agentwatch.Request, error) {
	v, err := f.fakeStore.AgentRequests(ctx)
	return v, errors.Join(err, f.err("AgentRequests"))
}
func (f failingReader) AgentChat(ctx context.Context, id string) (readmodel.AgentChat, error) {
	if err := f.err("AgentChat"); err != nil {
		return readmodel.AgentChat{}, err
	}
	return f.fakeStore.AgentChat(ctx, id)
}
func (f failingReader) Task(ctx context.Context, g string) (app.TaskRead, error) {
	if err := f.err("Task"); err != nil {
		return app.TaskRead{}, err
	}
	return f.fakeStore.Task(ctx, g)
}
func (f failingReader) Tasks(ctx context.Context, in app.TaskList) ([]readmodel.TaskSummary, error) {
	v, err := f.fakeStore.Tasks(ctx, in)
	if e := f.err("Tasks:" + fmt.Sprint(in.Where == app.WhereAsana)); e != nil {
		return v, e
	}
	return v, errors.Join(err, f.err("Tasks"))
}
func (f failingReader) Anchored(ctx context.Context, g string, n int) (readmodel.DeskAnchored, error) {
	v, err := f.fakeStore.Anchored(ctx, g, n)
	return v, errors.Join(err, f.err("Anchored"))
}
func (f failingReader) AnchorSummaries(ctx context.Context) ([]readmodel.DeskAnchorSummary, error) {
	v, err := f.fakeStore.AnchorSummaries(ctx)
	return v, errors.Join(err, f.err("AnchorSummaries"))
}
func (f failingReader) Pulls(ctx context.Context, g string) (app.TaskPullsView, error) {
	v, err := f.fakeStore.Pulls(ctx, g)
	return v, errors.Join(err, f.err("Pulls"))
}
func (f failingReader) Project(ctx context.Context, g string) (*readmodel.ProjectOverview, error) {
	if err := f.err("Project"); err != nil {
		return nil, err
	}
	return f.fakeStore.Project(ctx, g)
}
func (f failingReader) ProjectSections(ctx context.Context, g string) ([]readmodel.SectionView, error) {
	v, err := f.fakeStore.ProjectSections(ctx, g)
	return v, errors.Join(err, f.err("ProjectSections"))
}
func (f failingReader) DeskProjects(ctx context.Context) ([]readmodel.ProjectView, error) {
	v, err := f.fakeStore.DeskProjects(ctx)
	return v, errors.Join(err, f.err("DeskProjects"))
}
func (f failingReader) DeskActivity(ctx context.Context, n int) ([]readmodel.DeskActivity, error) {
	v, err := f.fakeStore.DeskActivity(ctx, n)
	return v, errors.Join(err, f.err("DeskActivity"))
}

// A read that fails after others succeeded fails the whole command, with no part of the
// answer nor a word of the error.
func TestAttackOneReadFails(t *testing.T) {
	for _, c := range []struct {
		sample string
		reads  []string
	}{
		{"page-task", []string{"Task", "Anchored", "Pulls"}},
		{"page-project", []string{"Project", "ProjectSections", "Tasks:false", "AnchorSummaries", "Tasks:true"}},
		{"local", []string{"DeskProjects", "DeskActivity"}},
		{"project", []string{"DeskProjects", "Tasks"}},
		{"task", []string{"Task", "Pulls"}},
		{"queue", []string{"Revs", "ApprovalList", "AgentRequests", "AwaitingReplies", "Tasks"}},
		{"answer-answered", []string{"AgentRequests", "AgentChat"}},
		{"poll", []string{"Revs", "ApprovalList", "AgentRequests", "AwaitingReplies"}},
	} {
		m, ok := samples[c.sample]
		if !ok {
			t.Fatalf("no sample %s", c.sample)
		}
		for _, read := range c.reads {
			f := sampleStore()
			opt := f.options()
			open := opt.Open
			opt.Open = func(ctx context.Context) (*Store, error) {
				st, err := open(ctx)
				if st != nil {
					st.Reader = failingReader{f, read}
				}
				return st, err
			}
			got := serve(t, opt, frame(`{"v":1,"id":1,"lang":"ja",`+m+`}`))
			if len(got) != 1 || got[0] != fails(1, "internal") {
				t.Errorf("%s with %s failing: %s", c.sample, read, got)
			}
		}
	}
}

// Arguments made to break the reading of them: each is answered, and the host goes on.
func TestAttackHostileArguments(t *testing.T) {
	deep := `{"url":` + strings.Repeat("[", 3000) + strings.Repeat("]", 3000) + `}`
	var in strings.Builder
	cases := [][2]string{
		{"page", deep}, {"page", `"x"`}, {"page", `1`}, {"page", `true`}, {"page", `null`},
		{"page", `{"url":"https://app.asana.com/0/1/2","url":5}`},
		{"project", `{"gid":"desk:00000000000000a1\u0000"}`},
		{"project", `{"gid":"desk:００００００００００００００a1"}`},
		{"task", `{"gid":null}`}, {"task", `{"gid":1}`}, {"task", `{"gid":"desk:00000000000000a1","x":1}`},
		{"queue", `{"answers":"req:00000000000000c1"}`}, {"queue", `{"answers":[1]}`}, {"queue", `{"answers":[null]}`},
		{"queue", `{"answers":[["req:00000000000000c1"]]}`}, {"queue", `{"answers":[""]}`},
		// the same id 101 times is more than may be asked for at once
		{"queue", `{"answers":[` + strings.TrimSuffix(strings.Repeat(`"req:00000000000000c1",`, maxAsked+1), ",") + `]}`},
		{"answer", `{}`}, {"answer", `{"id":["req:00000000000000c1"]}`}, {"answer", `{"id":"req:00000000000000c1\u0000"}`},
		{"answer", `{"id":"w:0123456789abcdef0123456789abcdef"}`}, {"answer", `{"id":"apv_00000000000000000000"}`},
	}
	for _, c := range cases {
		in.WriteString(frame(msg(c[0], c[1])))
	}
	in.WriteString(frame(msg("poll", "")))
	got := serve(t, sampleStore().options(), in.String())
	if len(got) != len(cases)+1 {
		t.Fatalf("%d answers to %d messages", len(got), len(cases)+1)
	}
	for i, c := range cases {
		if got[i] != fails(7, "bad_request") {
			t.Errorf("%s %.80s: %.200s", c[0], c[1], got[i])
		}
	}
	if !strings.Contains(got[len(cases)], `"ok":true`) {
		t.Errorf("after them: %s", got[len(cases)])
	}
}

// A URL with what no URL has is a page of none, and nothing is read for it.
func TestAttackOddURLs(t *testing.T) {
	for _, url := range []string{`https://app.asana.com/0/1/2\u0000`, `\ud800`, `https://app.asana.com/0/1/２`} {
		f := sampleStore()
		f.err = errors.New("read")
		got := serve(t, f.options(), frame(msg("page", `{"url":"`+url+`"}`)))
		if want := `{"v":1,"id":7,"ok":true,"data":{"kind":"none"}}`; got[0] != want {
			t.Errorf("%s: %s", url, got[0])
		}
	}
}

// Strings that are no UTF-8, control characters and characters HTML escapes are no way past
// the size of an answer, nor out of the JSON.
func TestAttackWorstOtherBytes(t *testing.T) {
	for name, unit := range map[string]string{"invalid utf-8": "\xff", "control": "\x01", "html": "<", "quote": `"`, "astral": "\U0001F600"} {
		f := worstStore()
		text := strings.Repeat(unit, 100_000)
		by := strings.Repeat(unit, 200)
		spoil := func(ts []readmodel.TaskSummary) {
			for i := range ts {
				ts[i].Name, ts[i].ParentName, ts[i].ProjectName = text, text, text
			}
		}
		spoil(f.local)
		spoil(f.asana)
		for i := range f.summaries {
			f.summaries[i].Name = text
		}
		for i := range f.projects {
			f.projects[i].Name = text
		}
		for i := range f.activity {
			f.activity[i].Name, f.activity[i].By, f.activity[i].Action = text, by, text
		}
		for i := range f.awaiting {
			f.awaiting[i].Text, f.awaiting[i].By = text, by
		}
		for i := range f.list {
			f.list[i].Target, f.list[i].Summary, f.list[i].CreatedBy = text, text, by
		}
		for i := range f.requests {
			f.requests[i].TargetName, f.requests[i].Question, f.requests[i].Reason = text, text, text
		}
		on := f.anchored[sampleTask]
		on.Name = text
		spoil(on.Subtasks)
		for i := range on.Comments {
			on.Comments[i].TextMD, on.Comments[i].CreatedBy = text, "mcp:"+by
		}
		f.anchored[sampleTask] = on
		d := f.reads[sampleDeskTask].Task
		d.Notes, d.Name = text, text
		spoil(d.Subtasks)
		for i := range d.Stories {
			d.Stories[i].Text = text
		}
		for i := range f.pulls.Pulls {
			f.pulls.Pulls[i].Title = text
		}
		f.project.Name = text
		f.chats["chat:00000000000000d1"] = readmodel.AgentChat{TurnList: []readmodel.AgentChatTurn{{Seq: 1, Answer: text}}}

		ids := make([]string, maxAsked)
		for i := range ids {
			ids[i] = fmt.Sprintf(`"req:%016x"`, i+2)
		}
		for _, c := range [][2]string{
			{"page", urlArgs("https://app.asana.com/0/0/" + sampleTask + "/f")},
			{"page", urlArgs("https://app.asana.com/0/" + sampleProject)},
			{"local", ""}, {"project", `{"gid":"` + sampleDesk + `"}`}, {"task", `{"gid":"` + sampleDeskTask + `"}`},
			{"queue", `{"answers":[` + strings.Join(ids, ",") + `]}`},
			{"answer", `{"id":"` + sampleAnswered + `"}`}, {"answer", `{"id":"` + sampleReturned + `"}`},
		} {
			got := serve(t, f.options(), frame(msg(c[0], c[1])))
			if len(got) != 1 || len(got[0]) > 1_000_000 || !utf8.ValidString(got[0]) || !json.Valid([]byte(got[0])) ||
				!strings.Contains(got[0], `"ok":true`) {
				t.Errorf("%s: %s: %d bytes: %.200s", name, c[0], len(got[0]), got[0])
			}
		}
	}
}

// Strings no one expects to be long: the gid of a parent, the name last known of a task that
// left the cache, a pull request's repository and its dates, a date of the store.
func TestAttackUnexpectedLongStrings(t *testing.T) {
	huge := strings.Repeat("x", 3_000_000)
	f := sampleStore()
	f.anchored["999"] = readmodel.DeskAnchored{Name: huge, Comments: []readmodel.DeskCommentRow{{TextMD: "a", CreatedBy: huge, CreatedAt: huge}}, CommentsTotal: 1}
	d := f.reads[sampleDeskTask].Task
	d.ParentGID, d.LocalAssignee = huge, huge
	f.pulls.Pulls = []readmodel.PullDetail{{PullSummary: readmodel.PullSummary{Repo: huge + "/r", Number: 3, URL: huge, State: huge, Author: huge, Branch: huge}}}
	f.pulls.GitHub.InUse = true
	for _, c := range [][2]string{{"page", urlArgs("https://app.asana.com/0/0/999")}, {"task", `{"gid":"` + sampleDeskTask + `"}`}} {
		got := serve(t, f.options(), frame(msg(c[0], c[1])))
		if len(got) != 1 || len(got[0]) > 20_000 || !strings.Contains(got[0], `"ok":true`) {
			t.Errorf("%s: %d bytes: %.300s", c[0], len(got[0]), got[0])
		}
	}
}

// Each limit: exactly it is whole and not told to be cut; one more is cut and told.
func TestAttackLimitsExactly(t *testing.T) {
	for _, over := range []int{0, 1} {
		f := sampleStore()
		a := func(n int) string { return strings.Repeat("あ", n) }
		d := f.reads[sampleDeskTask].Task
		d.Name, d.Notes = a(maxName+over), a(maxNotes+over)
		d.Stories = nil
		for range maxComments + over {
			d.Stories = append(d.Stories, readmodel.StoryView{Type: "comment", Text: a(maxComment + over)})
		}
		d.Subtasks = nil
		for i := range maxSubtasks + over {
			d.Subtasks = append(d.Subtasks, readmodel.TaskSummary{GID: fmt.Sprintf("desk:%016x", i), Completed: i >= maxSubtasks-1})
		}
		f.pulls.GitHub.InUse, f.pulls.Pulls = true, nil
		for range maxPulls + over {
			f.pulls.Pulls = append(f.pulls.Pulls, readmodel.PullDetail{})
		}
		var got taskData
		data(t, f, "task", `{"gid":"`+sampleDeskTask+`"}`, &got)
		x := got.Task
		cutWant := over == 1
		if x.NotesCut != cutWant || x.Comments[0].Cut != cutWant || utf8.RuneCountInString(x.Notes) != maxNotes ||
			utf8.RuneCountInString(x.Name) != maxName || strings.HasSuffix(x.Name, "…") != cutWant ||
			utf8.RuneCountInString(x.Comments[0].Text) != maxComment {
			t.Errorf("over %d: texts: cut %v %v, name %d", over, x.NotesCut, x.Comments[0].Cut, utf8.RuneCountInString(x.Name))
		}
		// what was left out counts in the totals
		if x.SubtasksTotal != maxSubtasks+over || x.SubtasksDone != 1+over || len(x.Subtasks) != maxSubtasks ||
			x.CommentsTotal != maxComments+over || len(x.Comments) != maxComments ||
			x.PullsTotal != maxPulls+over || len(*x.Pulls) != maxPulls {
			t.Errorf("over %d: subtasks %d done %d, comments %d, pulls %d", over, x.SubtasksTotal, x.SubtasksDone, x.CommentsTotal, x.PullsTotal)
		}

		c := f.chats["chat:00000000000000d1"]
		c.TurnList[1].Answer, c.TurnList[1].Truncated = a(maxAnswerText+over), false
		for i := range f.requests {
			if f.requests[i].ID == sampleAnswered {
				f.requests[i].Question = a(maxQuestionText + over)
			}
			if f.requests[i].ID == sampleReturned {
				f.requests[i].Reason = a(maxReasonText + over)
			}
		}
		var ans, ret answerData
		data(t, f, "answer", `{"id":"`+sampleAnswered+`"}`, &ans)
		data(t, f, "answer", `{"id":"`+sampleReturned+`"}`, &ret)
		if ans.AnswerCut != cutWant || ans.QuestionCut != cutWant || utf8.RuneCountInString(*ans.Answer) != maxAnswerText ||
			utf8.RuneCountInString(ans.Question) != maxQuestionText || utf8.RuneCountInString(ret.Reason) != maxReasonText {
			t.Errorf("over %d: answer %v, question %v, reason %d", over, ans.AnswerCut, ans.QuestionCut, utf8.RuneCountInString(ret.Reason))
		}
	}
}

// Ends are the newest first whatever order the store gives, those of one time by id; one that
// expired without being recorded ended at its time, and was taken or not.
func TestAttackEndsOrderAndExpired(t *testing.T) {
	at := func(min int) time.Time { return testNow.Add(time.Duration(min) * time.Minute) }
	f := &fakeStore{requests: []agentwatch.Request{
		{ID: "req:00000000000000b2", State: agentwatch.Returned, ClosedAt: at(-5)},
		{ID: "req:00000000000000a9", State: agentwatch.Expired, ExpiresAt: at(-1), TakenAt: at(-30)},
		{ID: "req:00000000000000b1", State: agentwatch.Answered, ClosedAt: at(-5)},
		{ID: "req:00000000000000a1", State: agentwatch.Expired, ExpiresAt: at(-60)},
		{ID: "req:00000000000000e1", State: agentwatch.Waiting, ExpiresAt: at(60)},
		{ID: "req:00000000000000e2", State: agentwatch.Taken, ExpiresAt: at(60)},
		{ID: "req:00000000000000e3", State: agentwatch.Answered, ClosedAt: at(-1), SeenAt: at(0)},
	}}
	var p pollData
	data(t, f, "poll", "", &p)
	var got []string
	for _, e := range p.Turn.Answers {
		got = append(got, e.ID[len(e.ID)-2:]+" "+e.End+" "+e.At[11:16])
	}
	if want := "a9 expired 08:59,b1 answered 08:55,b2 returned 08:55,a1 expired 08:00"; strings.Join(got, ",") != want {
		t.Errorf("got  %v\nwant %s", got, want)
	}
	var taken, not answerData
	data(t, f, "answer", `{"id":"req:00000000000000a9"}`, &taken)
	data(t, f, "answer", `{"id":"req:00000000000000a1"}`, &not)
	if !taken.Taken || not.Taken || taken.Answer != nil || taken.Reason != "" {
		t.Errorf("%+v %+v", taken, not)
	}
	// one still open has no answer, one seen in the TUI still has
	for _, id := range []string{"e1", "e2"} {
		if got := serve(t, f.options(), frame(msg("answer", `{"id":"req:00000000000000`+id+`"}`))); got[0] != fails(7, "not_found") {
			t.Errorf("%s: %s", id, got[0])
		}
	}
	var seen answerData
	data(t, f, "queue", `{"answers":["req:00000000000000e3","req:00000000000000e1"]}`, &struct{}{})
	var q queueData
	data(t, f, "queue", `{"answers":["req:00000000000000e3","req:00000000000000e1","req:00000000000000e3"]}`, &q)
	if len(q.Answers) != 1 || q.Answers[0].ID != "req:00000000000000e3" {
		t.Errorf("%+v %+v", q.Answers, seen)
	}
}
