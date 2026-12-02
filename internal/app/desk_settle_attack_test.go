package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

func markMaybe(e *sendEnv, target string, gs ...string) {
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for _, g := range gs {
		e.sql(`UPDATE desk_tasks SET maybe_in_asana_since = ?, send_target = ? WHERE gid = ?`, since, target, g)
	}
}

// Three desk tasks of one name that may be in Asana, and Asana has two of that name: two
// are settled as different Asana tasks, never as one (Issue #118).
func TestAttackSettleThreeSameName(t *testing.T) {
	e := newSendEnv(t)
	var gs []string
	for range 3 {
		gs = append(gs, e.task(desk.NewTask{Name: "同名"}))
	}
	markMaybe(e, `{"project":"p1"}`, gs...)
	_, err := e.desk().Settle(e.ctx, &takenChecker{asana: []string{"777", "888"}})
	e.must(err)
	seen := map[string]int{}
	for _, g := range gs {
		if s := e.record(g).SentTo; s != "" {
			seen[s]++
		}
	}
	if len(seen) != 2 || seen["777"] != 1 || seen["888"] != 1 {
		t.Fatalf("settled as %v", seen)
	}
}

// One Asana task of the name, three desk tasks: only one gets it.
func TestAttackSettleOneForThree(t *testing.T) {
	e := newSendEnv(t)
	var gs []string
	for range 3 {
		gs = append(gs, e.task(desk.NewTask{Name: "同名"}))
	}
	markMaybe(e, `{"project":"p1"}`, gs...)
	_, err := e.desk().Settle(e.ctx, &takenChecker{asana: []string{"777"}})
	e.must(err)
	n := 0
	for _, g := range gs {
		if e.record(g).SentTo == "777" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d desk tasks got one Asana task", n)
	}
}

// Parents of one name, each with a child of one name: the children are looked for under
// their own parent's Asana task, and no Asana task is two desk tasks'.
func TestAttackSettleParentsAndChildren(t *testing.T) {
	e := newSendEnv(t)
	pa := e.task(desk.NewTask{Name: "親"})
	pb := e.task(desk.NewTask{Name: "親"})
	ca := e.task(desk.NewTask{ParentGID: pa, Name: "子"})
	cb := e.task(desk.NewTask{ParentGID: pb, Name: "子"})
	markMaybe(e, `{"project":"p1"}`, pa, pb)
	markMaybe(e, `{"parent_desk":"`+pa+`"}`, ca)
	markMaybe(e, `{"parent_desk":"`+pb+`"}`, cb)
	chk := &treeChecker{top: []string{"701", "702"}, kids: map[string][]string{"701": {"7011"}, "702": {"7021"}}}
	_, err := e.desk().Settle(e.ctx, chk)
	e.must(err)
	seen := map[string]string{}
	for _, g := range []string{pa, pb, ca, cb} {
		s := e.record(g).SentTo
		if s == "" {
			t.Errorf("%s not settled", g)
			continue
		}
		if o, dup := seen[s]; dup {
			t.Errorf("Asana %s is %s's and %s's", s, o, g)
		}
		seen[s] = g
	}
	for c, p := range map[string]string{ca: pa, cb: pb} {
		if !strings.HasPrefix(e.record(c).SentTo, e.record(p).SentTo) {
			t.Errorf("child %s (Asana %s) not under its parent's (%s)", c, e.record(c).SentTo, e.record(p).SentTo)
		}
	}
}

type treeChecker struct {
	top  []string
	kids map[string][]string
}

func (c *treeChecker) FindSentTask(_ context.Context, q readmodel.SentTaskQuery) (readmodel.SentTask, error) {
	list := c.top
	if q.Parent != "" {
		list = c.kids[q.Parent]
	}
	for _, g := range list {
		if !slices.Contains(q.Taken, g) {
			return readmodel.SentTask{GID: g}, nil
		}
	}
	return readmodel.SentTask{}, nil
}

// The store refuses an Asana task another desk task is sent as by its outbox result (a
// local gid recorded as sent_to, whose Asana gid is in sync_state), not only by gid.
func TestAttackSettleTakenByOutboxResult(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "同名"})
	b := e.task(desk.NewTask{Name: "同名"})
	e.sql(`UPDATE desk_tasks SET sent_to = 'local:zz1' WHERE gid = ?`, a)
	e.sql(`INSERT INTO sync_state(key, value) VALUES ('gid:local:zz1', '555')`)
	markMaybe(e, `{"project":"p1"}`, b)
	err := e.st.DeskSettleMaybe(e.ctx, b, readmodel.SentTask{GID: "555"}, desk.BySystem, time.Now())
	if err == nil {
		t.Fatalf("settled as the Asana task of a's send: %+v", e.record(b))
	}
	if e.record(b).MaybeInAsanaSince == "" {
		t.Fatal("the mark was dropped")
	}
	e.must(e.st.DeskSettleMaybe(e.ctx, b, readmodel.SentTask{GID: "556"}, desk.BySystem, time.Now()))
	if e.record(b).SentTo != "556" {
		t.Fatalf("%+v", e.record(b))
	}
}
