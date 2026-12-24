package mcpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/wire"
)

// With the server's language English, the notes and errors of the tools have no Japanese
// (#184 stage 12): the arguments of get_pull_request_reviews, its notes (offline, left
// out), and the limits and notes of GitHub.

func noJapaneseIn(t *testing.T, what, s string) {
	t.Helper()
	if i18n.HasJapanese(s) {
		t.Errorf("%s has Japanese: %q", what, s)
	}
}

func TestEnglishPullReviewsArguments(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(reviewsSeed(t)), Lang: i18n.En})
	for _, args := range []map[string]any{{}, {"task": prTask, "pull_request": "amasok/asagao#1"}, {"task": "abc"}} {
		msg := toolError(call(t, cs, "get_pull_request_reviews", args, nil))
		if msg == "" {
			t.Errorf("%v: no error", args)
		}
		noJapaneseIn(t, fmt.Sprint(args), msg)
	}
}

func TestEnglishPullReviewsNotes(t *testing.T) {
	body := strings.Repeat("x", 15000)
	st := keepPulls(t, 6, func(i int) (model.Pull, model.Details) {
		var th []model.Thread
		for j := range 30 {
			th = append(th, model.Thread{Path: "f.go", Line: j + 1, Comments: []model.Comment{{Author: "bob", Body: body, CreatedAt: testNow.Add(time.Duration(j) * time.Minute)}}})
		}
		return model.Pull{ID: fmt.Sprintf("PR_%d", 10+i), Repo: "amasok/asagao", Number: 10 + i, State: "open", UpdatedAt: testNow}, model.Details{Threads: th}
	})
	srv := &Server{app: wire.AgentUseCases(st), Remote: withGitHub(&ghProvider{err: errors.New("dial tcp: offline")}),
		Now: func() time.Time { return testNow.Add(2 * time.Hour) }, Lang: i18n.En}
	var out PullReviewsOutput
	res := call(t, connect(t, srv), "get_pull_request_reviews", map[string]any{"task": prTask, "include_resolved": true}, &out)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	if !strings.Contains(out.Note, "GitHub cannot be reached") || !strings.Contains(out.Note, "more were left out (see GitHub)") {
		t.Errorf("note %q", out.Note)
	}
	noJapaneseIn(t, "note", out.Note)
}

func TestEnglishGitHubItemNotes(t *testing.T) {
	gh := &ghProvider{}
	s, _ := projectsServer(t, gh)
	s.Lang = i18n.En
	cs := connect(t, s)
	for range itemFetchesPerHour {
		call(t, cs, "get_task", map[string]any{"gid": "gh:PVTI_2"}, nil)
	}
	var out GetTaskOutput
	call(t, cs, "get_task", map[string]any{"gid": "gh:PVTI_2"}, fresh(&out))
	if out.Note != "over the fetches of an hour, so this is the cache" {
		t.Errorf("note %q", out.Note)
	}

	// an item too big: older comments go, then the body is cut
	big := &GetTaskOutput{Task: &TaskOutput{TaskDetail: &readmodel.TaskDetail{TaskSummary: readmodel.TaskSummary{GitHub: &readmodel.GitHubItem{
		GitHubItemDetails: &readmodel.GitHubItemDetails{Body: strings.Repeat("b", 8000),
			Comments: []model.Comment{{Body: strings.Repeat("c", 4000)}}}}}}}}
	capItem(i18n.En, big, 2000)
	g := big.Task.GitHub
	if !strings.HasSuffix(g.Body, "…(the rest on GitHub)") || big.Note != "older comments were left out (see GitHub)" {
		t.Errorf("body ends %q, note %q", g.Body[max(0, len(g.Body)-30):], big.Note)
	}
}

func TestEnglishGitHubWritesOfAnHour(t *testing.T) {
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	items.Set("PVTI_1", "F_S", map[string]any{"optionId": "O_T"})
	s, _ := githubServerStore(t, f)
	s.Lang = i18n.En
	cs := connect(t, s)
	if !s.githubFieldWrites.takeN(s.Now(), githubFieldWritesPerHour, githubFieldWritesPerHour) {
		t.Fatal("the hour's writes")
	}
	res := call(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, nil)
	msg := toolError(res)
	if !strings.Contains(msg, "over the GitHub writes of an hour") {
		b, _ := json.Marshal(res)
		t.Fatalf("error %q (%s)", msg, b)
	}
	noJapaneseIn(t, "error", msg)
}

// Every pair of the package has its English (a missing one would show Japanese).
func TestEnglishTextsOfMCP(t *testing.T) {
	for _, tx := range []i18n.Text{tGitHubCommentsHour, tErrGitHubCommentConfirm, tGitHubWritesHour, tGitHubSendsHour, tGitHubFetchesHour, tGitHubOfflineNote, tGitHubAsOf,
		tGitHubNoDetails, tGitHubBodyMore, tGitHubOldComments, tPullReviewsMore, tPullReviewsPulls, tPullReviewsArgs, tPullReviewsTask, tLinkCalls,
		tCannotConnect, tCannotCreate, tCannotChange, tCannotFetch, tCannotDuplicate, tGiveUser, tSectionNameColor,
		tTimeDurationDate, tResetMenu} {
		noJapaneseIn(t, tx.In(i18n.Ja), tx.In(i18n.En))
	}
	for _, err := range []error{errPullReviewsArgs, errLinkCalls} {
		noJapaneseIn(t, err.Error(), i18n.Message(i18n.En, err))
	}
}
