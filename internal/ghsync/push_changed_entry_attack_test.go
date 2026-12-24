package ghsync

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// (field id or base of the user's own change, rewritten while GitHub's values are read)
func TestAttackGitHubFieldRewrittenWhileRead(t *testing.T) {
	const item1 = "PVTI_PVT_1_1"
	for _, tc := range []struct {
		name, on, set string
		// after the next send: how often item0 is set in all, and the state of its entry
		// ("" when it is gone).
		sets  int
		state outbox.State
	}{
		{"base, GitHub has the value", "o_done", `base = json_set(base, '$.value', 'o_x')`, 0, ""},
		{"base, to be sent", "o_todo", `base = json_set(base, '$.value', 'o_x')`, 0, outbox.StateConflict},
		// (the other field has no value: not the before, so a conflict)
		{"field, GitHub has the value", "o_done", `payload = json_set(payload, '$.field', 'F_other')`, 0, outbox.StateConflict},
		{"field, to be sent", "o_todo", `payload = json_set(payload, '$.field', 'F_other')`, 0, outbox.StateConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := &apvEnv{pushEnv: newPushEnv(t, 2)}
			id := e.queue(t, "PVT_1", item0, "o_done", "U_me")
			e.queue(t, "PVT_1", item1, "o_done", "U_me")
			e.setFake("PVT_1", item0, tc.on)
			e.p.c = &whileRead{fakeClient: e.f, do: func() {
				e.exec(t, "UPDATE outbox SET "+tc.set+" WHERE id = ?", id)
			}}
			setsOf := func() (n int) {
				e.f.mu.Lock()
				defer e.f.mu.Unlock()
				for _, req := range e.f.sets {
					for _, s := range req {
						if s.Item == item0 {
							n++
						}
					}
				}
				return n
			}
			res := e.push(t)
			ops := e.ops(t)
			if res.Sent != 1 || res.Remaining != 1 || len(ops) != 1 || ops[0].ID != id ||
				ops[0].State != outbox.StatePending || ops[0].Attempts != 0 || ops[0].SentAt != "" || setsOf() != 0 {
				t.Fatalf("first: %+v, ops %+v, set %d times", res, ops, setsOf())
			}
			e.now = e.now.Add(time.Minute)
			e.push(t)
			ops = e.ops(t)
			var state outbox.State
			if len(ops) == 1 {
				state = ops[0].State
			}
			if setsOf() != tc.sets || state != tc.state {
				t.Errorf("second: set %d times, state %q; ops %+v", setsOf(), state, ops)
			}
		})
	}
}

// A draft or an issue of an approval whose answer was lost, looked for over more than one
// send (server_at, cursor and seen are in its payload by then): it is found, or made again,
// once, and the approval is done.
func TestAttackApprovedGitHubCreateLostLookedOverSends(t *testing.T) {
	ctx := context.Background()
	for _, repo := range []string{"", "amasok/asagao"} {
		op := "draft"
		if repo != "" {
			op = "issue"
		}
		for _, wasMade := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s made=%v", op, wasMade), func(t *testing.T) {
				e := newApvEnv(t)
				e.queueSend(t, apvX, "a", repo)
				e.approve(t, apvX)
				s := e.f.sends()
				if wasMade {
					s.lose[op] = 1
				} else {
					s.fail[op] = []error{lostErr}
				}
				_, _ = e.p.Push(ctx)
				// others, made after it: more than one send looks at
				e.now = e.now.Add(time.Second)
				e.f.mu.Lock()
				for i := range 1500 {
					m := fakeMade{id: "X" + strconv.Itoa(i), body: "y", creator: "U_me", at: s.clock()}
					if repo == "" {
						s.drafts["PVT_1"] = append(s.drafts["PVT_1"], m)
					} else {
						m.number = 1000 + i
						s.issues[repo] = append(s.issues[repo], m)
					}
				}
				e.f.mu.Unlock()
				resumed := false
				for range 8 {
					e.now = e.now.Add(2 * time.Minute)
					e.pushLoose()
					ops, err := e.st.ApprovalOps(ctx, apvX)
					if err != nil {
						t.Fatal(err)
					}
					for _, o := range ops {
						if c, _ := o.Payload["cursor"].(string); c != "" && o.Payload["server_at"] != "" {
							resumed = true
						}
					}
				}
				var mine int
				for _, body := range e.made() {
					if strings.Contains(body, "メモ") {
						mine++
					}
				}
				if !wasMade && !resumed {
					t.Error("the look never went over two sends: the test does not reach it")
				}
				if st, why := e.state(t, apvX); mine != 1 || st != approval.StateDone || len(e.ops(t)) != 0 {
					t.Errorf("made %d times, state %s (%s), left %+v", mine, st, why, e.ops(t))
				}
			})
		}
	}
}

// An approved comment whose answer was lost is found, or sent again, once.
func TestAttackApprovedGitHubCommentLost(t *testing.T) {
	ctx := context.Background()
	for _, wasMade := range []bool{true, false} {
		t.Run(fmt.Sprintf("made=%v", wasMade), func(t *testing.T) {
			e := newApvEnv(t)
			e.comment(t, e.agent(apvX), item0, "メモ", "mcp:x")
			if err := e.st.SealApproval(ctx, apvX, e.now); err != nil {
				t.Fatal(err)
			}
			e.approve(t, apvX)
			s := e.f.sends()
			if wasMade {
				s.lose["comment"] = 1
			} else {
				s.fail["comment"] = []error{lostErr}
			}
			for range 4 {
				e.pushLoose()
				e.now = e.now.Add(2 * time.Minute)
			}
			if st, why := e.state(t, apvX); len(e.comments(issue0)) != 1 || st != approval.StateDone || len(e.ops(t)) != 0 {
				t.Errorf("%d comments, state %s (%s), left %+v", len(e.comments(issue0)), st, why, e.ops(t))
			}
		})
	}
}

// The first of two comments on an issue changes just before it is taken: the second does
// not pass it, and both go, in order, once each, with the next send.
func TestAttackGitHubCommentChangedJustBeforeSendKeepsOrder(t *testing.T) {
	ctx := context.Background()
	for _, verify := range []bool{false, true} {
		t.Run(fmt.Sprintf("verify=%v", verify), func(t *testing.T) {
			e := &apvEnv{pushEnv: newSendEnv(t, 0)}
			e.comment(t, ctx, item0, "first", desk.ByTUI)
			e.comment(t, ctx, item0, "second", desk.ByTUI)
			first := e.ops(t)[0].ID
			if verify { // looked for, not there, sent again
				e.f.sends().fail["comment"] = []error{lostErr}
				_, _ = e.p.Push(ctx)
				e.now = e.now.Add(2 * time.Minute)
			}
			changed := e.beforeNextWrite(t, func() {
				e.exec(t, "UPDATE outbox SET payload = json_set(payload, '$.body', replace(payload ->> '$.body', 'first', 'FIRST')) WHERE id = ?", first)
			})
			e.push(t)
			if got := e.comments(issue0); !*changed || len(got) != 0 {
				t.Fatalf("changed %v, first send: %q", *changed, got)
			}
			e.now = e.now.Add(2 * time.Minute)
			e.push(t)
			got := e.comments(issue0)
			if len(got) != 2 || !strings.HasPrefix(got[0], "FIRST") || !strings.HasPrefix(got[1], "second") || len(e.ops(t)) != 0 {
				t.Errorf("comments %q, left %+v", got, e.ops(t))
			}
		})
	}
}

// An approval of a comment is stopped just before it is taken: it is not sent; the user's
// comment after it waits for that send only.
func TestAttackApprovedGitHubCommentHeldJustBeforeSend(t *testing.T) {
	ctx := context.Background()
	e := newApvEnv(t)
	e.comment(t, e.agent(apvX), item0, "agent", "mcp:x")
	if err := e.st.SealApproval(ctx, apvX, e.now); err != nil {
		t.Fatal(err)
	}
	e.approve(t, apvX)
	e.comment(t, ctx, item0, "mine", desk.ByTUI)
	held := e.beforeNextWrite(t, func() {
		if err := e.st.HoldApproval(ctx, apvX, "stop"); err != nil {
			t.Fatal(err)
		}
	})
	e.push(t)
	if got := e.comments(issue0); !*held || len(got) != 0 {
		t.Fatalf("held %v, first send: %q", *held, got)
	}
	e.now = e.now.Add(2 * time.Minute)
	e.push(t)
	if got := e.comments(issue0); len(got) != 1 || !strings.HasPrefix(got[0], "mine") {
		t.Errorf("second send: %q", got)
	}
	if st, _ := e.state(t, apvX); st != approval.StateHeld {
		t.Errorf("state %s", st)
	}
}

// An issue of an approval, its place in the project and its field go in one send: the
// entries re-pointed from the placeholder are not taken for changed.
func TestAttackApprovedGitHubIssueAndFieldInOneSend(t *testing.T) {
	e := newApvEnv(t)
	e.queueSend(t, apvX, "a", "amasok/asagao")
	e.approve(t, apvX)
	e.push(t)
	if st, why := e.state(t, apvX); st != approval.StateDone || e.sets() != 1 || len(e.ops(t)) != 0 {
		t.Errorf("state %s (%s), set %d, left %+v", st, why, e.sets(), e.ops(t))
	}
}
