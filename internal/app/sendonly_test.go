package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// answerPusher answers a send of some changes with res and err.
type answerPusher struct {
	asked [][]int64
	res   func(ids []int64) readmodel.SendOnly
	err   error
}

func (p *answerPusher) Push(context.Context) (readmodel.PushResult, error) {
	panic("sent everything")
}

func (p *answerPusher) PushOnly(_ context.Context, ids []int64) (readmodel.SendOnly, error) {
	p.asked = append(p.asked, ids)
	return p.res(ids), p.err
}

func sendTask(id int64, task string, state outbox.State) outbox.Op {
	return outbox.Op{ID: id, Kind: outbox.KindUpdateTask, TaskGID: task, TaskName: "T" + task, State: state, Payload: map[string]any{"name": "x"}}
}

func ghField(id int64) outbox.Op {
	return outbox.Op{ID: id, Kind: outbox.KindGitHubSetField, TaskGID: "gh:PVTI_a", Place: outbox.PlaceGitHub, State: outbox.StatePending, Payload: map[string]any{}}
}

// Each place is asked for its own, and one that fails does not stop the other.
func TestSendOnlyToEachPlace(t *testing.T) {
	st := &outboxStore{unsent: []outbox.Op{sendTask(1, "1", outbox.StatePending), sendTask(2, "1", outbox.StatePending),
		sendTask(3, "3", outbox.StatePending), ghField(4)}}
	asana := &answerPusher{err: errors.New("no route"), res: func([]int64) readmodel.SendOnly { return readmodel.SendOnly{} }}
	github := &answerPusher{res: func([]int64) readmodel.SendOnly {
		return readmodel.SendOnly{PushResult: readmodel.PushResult{Sent: 1}, Ops: []readmodel.SentOp{{Op: ghField(4), State: readmodel.SendSent}}}
	}}
	rep, err := (&Outbox{Store: st}).SendOnly(context.Background(), []int64{2, 4}, nil, PushNow{}, func(_ context.Context, p gid.Place) (Pusher, error) {
		if p == gid.PlaceGitHub {
			return github, nil
		}
		return asana, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(asana.asked) != 1 || len(asana.asked[0]) != 1 || asana.asked[0][0] != 2 || len(github.asked) != 1 || github.asked[0][0] != 4 {
		t.Errorf("asked %v and %v", asana.asked, github.asked)
	}
	if rep.AllSent() || len(rep.Changes) != 3 {
		t.Errorf("%+v", rep.Changes)
	}
	if s := rep.Summary(i18n.Ja); !strings.HasPrefix(s, "2 件のうち 1 件を送りました。残りは: ") || !strings.Contains(s, "no route") {
		t.Error(s)
	}
}

func TestSendOnlyRefusesWhatIsNotPending(t *testing.T) {
	checked := sendTask(3, "3", outbox.StatePending)
	checked.Verify = true
	st := &outboxStore{unsent: []outbox.Op{sendTask(1, "1", outbox.StateConflict), sendTask(2, "2", outbox.StateAwaitingApproval), checked}}
	o := &Outbox{Store: st}
	for id, want := range map[int64]string{1: "どうするかを決めて", 2: "選んで送れません", 3: "選んで送れません", 9: "未送信の変更にありません"} {
		_, err := o.PlanSend(context.Background(), []int64{id})
		var no *NotSendableError
		if !errors.As(err, &no) || !strings.Contains(no.Localize(i18n.Ja), want) {
			t.Errorf("#%d: %v", id, err)
		}
	}
	// one the user just put back may be looked for on GitHub first
	p := &answerPusher{res: func(ids []int64) readmodel.SendOnly {
		return readmodel.SendOnly{Ops: []readmodel.SentOp{{Op: checked, State: readmodel.SendSent}}}
	}}
	to := func(context.Context, gid.Place) (Pusher, error) { return p, nil }
	rep, err := o.SendOnly(context.Background(), nil, []int64{3}, PushNow{}, to)
	if err != nil || !rep.AllSent() {
		t.Errorf("%+v %v", rep, err)
	}
	// a send says so of what changed since it was chosen, and sends the others
	st.unsent = append(st.unsent, sendTask(4, "4", outbox.StatePending))
	p.res = func([]int64) readmodel.SendOnly {
		return readmodel.SendOnly{Ops: []readmodel.SentOp{{Op: st.unsent[3], State: readmodel.SendSent}}}
	}
	rep, err = o.SendOnly(context.Background(), []int64{1, 4}, []int64{9}, PushNow{}, to)
	if last := p.asked[len(p.asked)-1]; err != nil || len(last) != 1 || last[0] != 4 || rep.AllSent() || len(rep.Changes) != 3 {
		t.Fatalf("asked %v: %+v %v", p.asked, rep, err)
	}
	if s := rep.Summary(i18n.Ja); s != "3 件のうち 1 件を送りました。残りは: 競合" {
		t.Error(s)
	}
}

// 「送りました」 is said only of what arrived (design-331.md 4 章).
func TestSendSummary(t *testing.T) {
	one := func(id int64, s readmodel.SendState, chosen bool, why string) SentChange {
		c := SentChange{SentOp: readmodel.SentOp{Op: sendTask(id, "1", outbox.StatePending), State: s}, Chosen: chosen, push: &PushReport{}}
		if why != "" {
			c.Discards = []readmodel.Discard{{Kind: outbox.KindUpdateTask, Reason: why}}
		}
		return c
	}
	create := sendTask(1, "local:a", outbox.StateFailed)
	create.Kind = outbox.KindCreateTask
	busy := one(1, readmodel.SendWaiting, true, "")
	busy.push = &PushReport{Outcome: PushBusy}
	for _, c := range []struct {
		rep    SendReport
		ja, en string
	}{
		{SendReport{Changes: []SentChange{one(1, readmodel.SendSent, true, "")}}, "1 件を送りました", "1 change sent"},
		{SendReport{Changes: []SentChange{one(1, readmodel.SendSent, false, ""), one(2, readmodel.SendSent, true, "")}, Left: 1},
			"1 件と、先に要る 1 件を送りました。残り 1 件", "Sent 1, and 1 needed first; 1 left"},
		{SendReport{Changes: []SentChange{one(1, readmodel.SendConflict, true, "")}},
			"送れませんでした: Asana でも変わっていたので、競合になりました", "Not sent: it changed in Asana too: a conflict"},
		{SendReport{Changes: []SentChange{one(1, readmodel.SendDiscarded, true, "")}}, "送らずに捨てました: 取り消されたか、対象が消えていました", "Dropped without being sent: it was cancelled"},
		{SendReport{Changes: []SentChange{one(1, readmodel.SendGone, true, "")}}, "もう未送信にありません", "No longer unsent"},
		{SendReport{Changes: []SentChange{one(1, readmodel.SendGone, true, ""), one(2, readmodel.SendSent, true, "")}},
			"2 件のうち 1 件を送りました。残りは: もう未送信にありません", "Of 2 chosen, 1 sent. The rest: no longer unsent"},
		{SendReport{Changes: []SentChange{busy}}, "送れませんでした: ほかの asagao が送っています。少し待ってから、もう一度送ってください", "Not sent: another asagao is sending; try again in a moment"},
		{SendReport{Plan: SendPlan{Blocked: []outbox.Op{create}}}, "先に『", "Settle this first: "},
	} {
		if s := c.rep.Summary(i18n.Ja); !strings.HasPrefix(s, c.ja) {
			t.Errorf("ja: %q, want %q", s, c.ja)
		}
		if s := c.rep.Summary(i18n.En); !strings.HasPrefix(s, c.en) {
			t.Errorf("en: %q, want %q", s, c.en)
		}
	}
	// it arrived, but a part of it was dropped
	part := SendReport{Changes: []SentChange{one(1, readmodel.SendSent, true, "開始日")}}
	if s := part.Summary(i18n.Ja); !strings.HasPrefix(s, "1 件を送りました (一部は送れていません: ") || !part.AllSent() {
		t.Error(s)
	}
}
