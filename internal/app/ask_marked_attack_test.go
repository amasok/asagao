package app_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// The limit of 20 counts tasks, not how often one is given, and the order of the marks
// makes no other conversation.
func TestAskMarkedSameTaskOften(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	gids := slices.Repeat([]string{"1003", "", "1001"}, 30)
	res, err := e.uc.Query().AskText(e.ctx, i18n.Ja, markedAsk(gids...))
	e.must(err)
	if !slices.Equal(res.Material.Tasks, []string{"1003", "1001"}) || res.Target != "marked:1001,1003" {
		t.Errorf("material %v, target %q", res.Material.Tasks, res.Target)
	}
	if _, err := e.uc.Query().AskText(e.ctx, i18n.Ja, markedAsk("", "")); err == nil {
		t.Error("no task: not refused")
	}
}

// The agent cannot name the conversation's own target, or a task it was not given, as the
// place; nothing is made there.
func TestMarkedProposalsForgedPlace(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	id := e.markedTurn(proposalBlock(
		`{"kind":"subtask","parent":"marked:1001,1003","name":"偽の置き先"}`,
		`{"kind":"memo","target":"marked:1001,1003","text":"偽の置き先のメモ"}`,
		`{"kind":"memo","text":"置き先なしのメモ"}`,
	), "1001", "1003")
	before := e.count("SELECT count(*) FROM desk_tasks") + e.count("SELECT count(*) FROM desk_comments")
	// (the parser takes only the last: a place that is no gid is not read)
	res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1}, Again: true,
		Bodies: map[int]string{1: "書き直し", 99: "無い番号"}})
	e.must(err)
	if len(res.Made) != 0 || len(res.NotMade) != 1 {
		t.Fatalf("made %+v, not %+v", res.Made, res.NotMade)
	}
	if n := e.count("SELECT count(*) FROM desk_tasks") + e.count("SELECT count(*) FROM desk_comments"); n != before {
		t.Errorf("%d rows, were %d", n, before)
	}
}

// A note written again is made once however it is written the next time, and carries no
// control or bidirectional characters.
func TestApplyBodiesMemoOnce(t *testing.T) {
	e := newDeskEnv(t)
	e.numeric()
	child := e.task(desk.NewTask{ParentGID: "1001", Name: "手元の子"})
	id := e.chatTurn(app.AskScopeTree, "1001", proposalBlock(`{"kind":"memo","target":"`+child+`","text":"元のメモ"}`))
	apply := func(body string) app.ApplyResult {
		res, err := e.proposals().Apply(e.ctx, app.ApplyInput{Chat: id, Pick: []int{1},
			Names: map[int]string{1: "メモでは見ない名前"}, Bodies: map[int]string{1: body}})
		e.must(err)
		return res
	}
	if res := apply("直した\u202e\x1b]52;c;aGk=\x07\n二行目"); len(res.Made) != 1 {
		t.Fatalf("not made: %+v", res.NotMade)
	}
	before := e.count("SELECT count(*) FROM desk_comments")
	if res := apply("別の本文"); len(res.Made) != 0 {
		t.Errorf("made twice: %+v", res.Made)
	}
	if n := e.count("SELECT count(*) FROM desk_comments"); n != before {
		t.Errorf("%d comments, were %d", n, before)
	}
	d := e.detail(child)
	var all strings.Builder
	for _, s := range d.Stories {
		all.WriteString(s.Text)
	}
	if got := all.String(); !strings.Contains(got, "二行目") || strings.ContainsAny(got, "\u202e\x1b\x07") ||
		strings.Contains(got, "メモでは見ない名前") || strings.Contains(got, "元のメモ") {
		t.Errorf("kept %q", got)
	}
}
