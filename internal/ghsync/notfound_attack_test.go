package ghsync

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/github"
)

// A clearing (no option id) answered with an unknown NOT_FOUND: the empty option id matches
// nothing, so the entry fails and the item stays.
func TestAttackNotFoundClearEmptyID(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "", "U_me")
	e.f.setFail[item0] = gqlErr{"NOT_FOUND", "Could not resolve to a node"}
	res := e.push(t)
	if len(res.Discarded) != 0 || res.Failed != 1 {
		t.Fatalf("result %+v", res)
	}
	if ids := itemIDs(t, e.st, "amasok/1"); len(ids) != 1 {
		t.Errorf("items kept %v", ids)
	}
}

// A whole request refused, naming the field: every entry drops as option gone, all items kept.
func TestAttackNotFoundWholeRequestNamesField(t *testing.T) {
	e := newPushEnv(t, 2)
	e.queue(t, "PVT_1", itemN(0), "o_done", "U_me")
	e.queue(t, "PVT_1", itemN(1), "o_done", "U_me")
	e.f.setsFail = []error{&github.APIError{Status: 200, Type: "NOT_FOUND", Refused: true,
		Message: "Could not resolve to a node with the global id of 'F_status'"}}
	res := e.push(t)
	if len(res.Discarded) != 2 || res.Failed != 0 || len(e.ops(t)) != 0 {
		t.Fatalf("result %+v ops %v", res, e.ops(t))
	}
	for _, d := range res.Discarded {
		if d.Reason != ReasonOptionGone {
			t.Errorf("reason %q", d.Reason)
		}
	}
	if ids := itemIDs(t, e.st, "amasok/1"); len(ids) != 2 {
		t.Errorf("items kept %v", ids)
	}
}

// A whole request refused with an empty text: no id is matched (an empty id must not match
// everything); every entry fails and the items stay.
func TestAttackNotFoundEmptyText(t *testing.T) {
	for _, msg := range []string{"", " "} {
		e := newPushEnv(t, 2)
		e.queue(t, "PVT_1", itemN(0), "o_done", "U_me")
		e.queue(t, "PVT_1", itemN(1), "o_done", "U_me")
		e.f.setsFail = []error{&github.APIError{Status: 200, Type: "NOT_FOUND", Refused: true, Message: msg}}
		res := e.push(t)
		if len(res.Discarded) != 0 || res.Failed != 2 {
			t.Fatalf("%q: result %+v", msg, res)
		}
		if ids := itemIDs(t, e.st, "amasok/1"); len(ids) != 2 {
			t.Errorf("%q: items kept %v", msg, ids)
		}
	}
}

// NOT_FOUND not marked as refused (an answer cut off): not read as an answer; the entries
// are marked to verify, nothing dropped, items kept.
func TestAttackNotFoundNotRefused(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.f.setsFail = []error{&github.APIError{Status: 200, Type: "NOT_FOUND", Message: "node " + item0}}
	res, _ := e.p.Push(context.Background())
	if len(res.Discarded) != 0 {
		t.Fatalf("dropped on an answer that was not whole: %+v", res)
	}
	if ids := itemIDs(t, e.st, "amasok/1"); len(ids) != 1 {
		t.Errorf("items kept %v", ids)
	}
	if len(e.ops(t)) != 1 {
		t.Errorf("entry lost: %v", e.ops(t))
	}
}

// Text with control characters and a very long text before the id: the failed entry's
// reason is clipped and safe; the id past the clip is not found, so the item stays.
func TestAttackNotFoundLongText(t *testing.T) {
	e := newPushEnv(t, 1)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.f.setFail[item0] = gqlErr{"NOT_FOUND", "\x1b[31m" + strings.Repeat("x", 5000) + item0}
	res := e.push(t)
	if res.Failed != 1 || len(res.Discarded) != 0 {
		t.Fatalf("result %+v", res)
	}
	ops := e.ops(t)
	if len(ops) != 1 || strings.Contains(ops[0].LastError, "\x1b") {
		t.Fatalf("ops %+v", ops)
	}
}

// The text of a NOT_FOUND names the item and the field: the item wins (it is gone).
func TestAttackNotFoundItemAndField(t *testing.T) {
	e := newPushEnv(t, 2)
	e.queue(t, "PVT_1", item0, "o_done", "U_me")
	e.f.setFail[item0] = gqlErr{"NOT_FOUND", "no " + item0 + " in F_status"}
	res := e.push(t)
	if len(res.Discarded) != 1 || res.Discarded[0].Reason != ReasonItemGone {
		t.Fatalf("result %+v", res)
	}
}
