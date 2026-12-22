package tui

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// Attacks on what waits, the inbox's marks and the detail held on its task (Issue #326).

const attackApvID = "apv_attackaaaaaaaaaaaaaa"

// The rows of the approvals name what is in Asana, never what an agent's change awaiting
// approval gives it: a section's new name is not the name of the row.
func TestAttackApprovalRowNamesAsanasSection(t *testing.T) {
	t.Parallel()
	const real, fake = "本番の手順", "消してよい下書き"
	st := waitingStore(t)
	if err := st.ReplaceSections(context.Background(), seeWeb, []asana.Section{{GID: "88001", Name: real}}); err != nil {
		t.Fatal(err)
	}
	agentCall(t, st, attackApvID, func(ctx context.Context) error {
		return st.RenameSectionLocal(ctx, "88001", fake, boardNow)
	})
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Now: (&clock{at: boardNow}).now, Remote: boardRemote()})
	h.openTab(sectionApprovals)
	i := h.m.approvalIndex(attackApvID)
	if i < 0 {
		t.Fatalf("no row:\n%s", h.screen())
	}
	if got := h.m.approvalName(h.m.apv.items[i]); got != real {
		t.Errorf("the row is named with the agent's new name %q, not Asana's %q", got, real)
	}
}

// d, y, and a at once: the one the cursor went on to is not approved.
func TestAttackApproveRightAfterDiscard(t *testing.T) {
	t.Parallel()
	h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.openLogin()
	c.at = c.at.Add(time.Second)
	h.screen()
	c.at = c.at.Add(time.Second)
	h.key("d")
	if h.m.waiting.ask == nil {
		t.Fatalf("d asks nothing: %q\n%s", h.m.status, h.screen())
	}
	c.at = c.at.Add(time.Second)
	h.key("y")
	if s := approvalState(t, st, boardApvLogin); s != approval.StateDiscarded {
		t.Fatalf("not discarded: %s (%s)", s, h.m.status)
	}
	h.screen()
	h.key("a", "d", "a")
	if h.m.waiting.ask != nil {
		t.Errorf("d was taken at once")
	}
	for _, id := range []string{boardApvSpeed, boardApvHeader} {
		if s := approvalState(t, st, id); s != approval.StateAwaiting && s != approval.StateHeld {
			t.Errorf("%s: %s", id, s)
		}
	}
}

// Changed by another process while its table is shown: a (twice) sends nothing unseen.
func TestAttackApprovalTableAAfterOthersChange(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		h, st := waitingOn(t, i18n.Ja, keymap, 160, 40)
		h.openLogin()
		h.key("e")
		db, err := sql.Open("sqlite", st.Path())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(`UPDATE outbox SET payload = json_set(payload, '$.name', 'すり替え')
			WHERE approval_id = ? AND kind = 'update_task'`, boardApvLogin); err != nil {
			t.Fatal(err)
		}
		h.key("a")
		if approved(t, st, boardApvLogin) {
			t.Errorf("%s: approved what was not shown", keymap)
		}
	}
}

// Marked notifications, then each row of the space window: nothing is written to the tasks.
func TestAttackInboxMarksSpaceMenuWritesNoTask(t *testing.T) {
	t.Parallel()
	open := func() *harness {
		st := waitingStore(t)
		h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		h.openScopeKind(scopeInbox)
		h.key("*")
		if len(h.m.inboxMarks) == 0 {
			t.Fatal("no marks")
		}
		h.key("space")
		return h
	}
	var names []string
	for _, c := range open().m.moreColumns() {
		for i := range c.rows {
			names = append(names, fmt.Sprintf("%s/%d", c.group, i))
		}
	}
	if len(names) == 0 {
		t.Fatal("an empty space window")
	}
	for _, name := range names {
		h := open()
		st := mustStore(t, h)
		_, before := notifOps(t, st)
		for _, c := range h.m.moreColumns() {
			for i, r := range c.rows {
				if fmt.Sprintf("%s/%d", c.group, i) == name {
					h.run(r.act(h.m))
				}
			}
		}
		h.key("enter")
		h.key("enter")
		if _, after := notifOps(t, st); len(after) != len(before) {
			t.Errorf("%s wrote %+v", name, after[len(before):])
		}
	}
}

// A marked notification goes with a sync: x writes only those still listed.
func TestAttackInboxMarkedNotificationGoneBySync(t *testing.T) {
	t.Parallel()
	h, st := waitingJa(t, 160, 40)
	h.openScopeKind(scopeInbox)
	h.key("*")
	if len(h.m.inboxMarks) != 5 {
		t.Fatalf("%d marks", len(h.m.inboxMarks))
	}
	if err := st.ReplaceNotifications(context.Background(), "w1", []asana.Notification{
		{GID: "n2", CreatedAt: boardAt(22, 11, 2), StoryResourceSubtype: "assigned",
			WorkObjects: []asana.WorkRef{{GID: "top", ResourceType: "task", Name: "トップ"}}},
		{GID: "new", CreatedAt: boardAt(22, 15, 0), StoryResourceSubtype: "assigned",
			WorkObjects: []asana.WorkRef{{GID: "login", ResourceType: "task", Name: "ログイン"}}},
	}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.reloadShown())
	if len(h.m.inboxMarks) != 1 || !h.m.inboxMarks["n2"] {
		t.Fatalf("marks %v", h.m.inboxMarks)
	}
	h.key("x")
	read, others := notifOps(t, st)
	if _, ok := read["n2"]; !ok || len(read) != 1 {
		t.Errorf("queued %v", read)
	}
	for _, op := range others {
		if op.CreatedAt > boardNow.UTC().Format(time.RFC3339) {
			t.Errorf("wrote %+v", op)
		}
	}
}

// Hostile names and comments reach neither of the tabs of conversations raw.
func TestAttackWaitingTabsHostileText(t *testing.T) {
	t.Parallel()
	const bad = "a\x1b[2J\x1b]0;t\x07\u202e\u2066b\r\nc"
	for _, keymap := range bothKeymaps {
		h, st := waitingOn(t, i18n.Ja, keymap, 160, 40)
		ai := newDeskWriter(t, st, "mcp:claude\u202e", boardAt(22, 15, 4))
		if _, err := ai.d.AddComment(context.Background(), "login", bad+strings.Repeat("長", 3000)); err != nil {
			t.Fatal(err)
		}
		h.run(h.m.reloadShown())
		for _, section := range []int{sectionReplies, sectionAgents} {
			h.openTab(section)
			s := h.m.render()
			for _, raw := range []string{"\x1b[2J", "\x1b]0;", "\x07", "\u202e", "\u2066", "\r"} {
				if strings.Contains(s, raw) {
					t.Errorf("%s: tab %d shows %q raw", keymap, section, raw)
				}
			}
			if n := strings.Count(s, "\n"); n >= 40 {
				t.Errorf("%s: tab %d: %d lines", keymap, section, n+1)
			}
		}
	}
}

// Opened from the board, the timeline or the calendar, the detail stays on its task when
// the task leaves that view, and what is written goes to it.
func TestAttackDetailHeldFromOtherViews(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		for name, mode := range map[string]viewMode{"board": viewBoard, "timeline": viewTimeline, "calendar": viewCalendar, "search": viewList} {
			t.Run(keymap+"/"+name, func(t *testing.T) {
				h, st := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
				switch name {
				case "search":
					h.m.search.query = "ボタン"
					h.run(h.m.loadTasks())
					h.run(h.m.moveList(0))
					h.key("enter")
				case "calendar":
					h.run(h.m.showMode(mode))
					h.run(h.m.openTaskDetail("login"))
				default:
					h.run(h.m.showMode(mode))
					if mode == viewBoard {
						h.m.selectInBoard("login")
					} else {
						h.m.selectInList("login")
					}
					h.key("enter")
				}
				if !h.m.inDetail() || h.m.detail.task.GID != "login" {
					t.Skipf("not opened this way: %s", h.m.detailGID())
				}
				completeElsewhere(t, h, st)
				h.run(h.m.reloadShown())
				if !h.m.inDetail() || h.m.detail.task.GID != "login" {
					t.Fatalf("not held: %s\n%s", h.m.detailGID(), h.screen())
				}
				n := len(h.ops())
				h.key("x")
				if got := h.newOps(n); slices.ContainsFunc(got, func(g string) bool { return g != "login" }) {
					t.Errorf("x wrote to %v", got)
				}
			})
		}
	}
}

// Held, then asagao open of another task (and ctrl+o of an agent's): the detail moves.
func TestAttackDetailHeldGivesWayToOpen(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		for _, from := range []string{"cli", "mcp:claude-code"} {
			c := &clock{at: boardNow}
			h, st := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: c.now})
			h.key("enter")
			completeElsewhere(t, h, st)
			c.at = c.at.Add(time.Minute)
			if s := h.arrive(OpenRequest{From: from, StartAt: StartAt{Task: "speed"}}); s == OpenHeld {
				h.send(ctrlO())
			}
			if h.m.detailGID() != "speed" || h.m.detail.task == nil || h.m.detail.task.GID != "speed" {
				t.Errorf("%s, %s: still on %s", keymap, from, h.m.detailGID())
			}
		}
	}
}
