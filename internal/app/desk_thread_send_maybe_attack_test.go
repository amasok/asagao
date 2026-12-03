package app_test

import (
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

func (e *sendEnv) story(g, by string, at time.Time) map[string]any {
	return map[string]any{"gid": g, "type": "comment", "text": "届いたかな", "html_text": "<body>届いたかな</body>",
		"created_at": at.UTC().Format(time.RFC3339), "created_by": map[string]any{"gid": by}}
}

func (e *sendEnv) graceOver() {
	e.sql(`UPDATE item_links SET returned_at = ? WHERE state = 'maybe'`, time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339Nano))
}

// Two maybes of the same text and two Asana comments of that text: each takes its own.
func TestAttackMaybeTwoTwo(t *testing.T) {
	e := newSendEnv(t)
	g1 := e.maybeComment(false)
	g2 := e.maybeComment(false)
	e.graceOver()
	e.fake.stories["t1"] = []map[string]any{e.story("s1", "me", time.Now()), e.story("s2", "me", time.Now())}
	e.push(true)
	e.push(true)
	c1, c2 := e.threadComment(g1), e.threadComment(g2)
	if c1.SendState() != readmodel.CommentSent || c2.SendState() != readmodel.CommentSent || c1.SentTo == c2.SentTo {
		t.Fatalf("two and two: %v %q, %v %q", c1.SendState(), c1.SentTo, c2.SendState(), c2.SentTo)
	}
}

// Two maybes, one Asana comment: one is sent, the other returned (not both to it).
func TestAttackMaybeTwoOne(t *testing.T) {
	e := newSendEnv(t)
	g1 := e.maybeComment(false)
	g2 := e.maybeComment(false)
	e.graceOver()
	e.fake.stories["t1"] = []map[string]any{e.story("s1", "me", time.Now())}
	e.push(true)
	e.push(true)
	c1, c2 := e.threadComment(g1), e.threadComment(g2)
	sent := 0
	for _, c := range []readmodel.DeskCommentRow{c1, c2} {
		if c.SendState() == readmodel.CommentSent {
			sent++
		}
	}
	if sent != 1 {
		t.Fatalf("one Asana comment settled %d: %v %q, %v %q", sent, c1.SendState(), c1.SentTo, c2.SendState(), c2.SentTo)
	}
	if c1.SentTo == c2.SentTo && c1.SentTo != "" {
		t.Fatalf("both are story %q", c1.SentTo)
	}
}

// The user's own comment made before the send (same text, minutes earlier) is not the
// result of the send.
func TestAttackMaybeCommentFromBefore(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(false)
	e.graceOver()
	e.fake.stories["t1"] = []map[string]any{e.story("before", "me", time.Now().Add(-10*time.Minute))}
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentReturned {
		t.Fatalf("a comment from before the send settled it: %v %q", c.SendState(), c.SentTo)
	}
}

// An Asana comment that an earlier send of the same text already made is not taken again by
// a maybe of that text.
func TestAttackMaybeStoryOfAnotherSend(t *testing.T) {
	e := newSendEnv(t)
	first := e.thread("t1", "届いたかな")
	_, err := e.sendComment(first, false)
	e.must(err)
	e.push(true)
	if c := e.threadComment(first); c.SendState() != readmodel.CommentSent {
		t.Fatalf("first: %v", c.SendState())
	}
	g := e.maybeComment(false)
	e.graceOver()
	e.push(true)
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentReturned {
		t.Fatalf("the first send's comment settled the maybe: %v %q", c.SendState(), c.SentTo)
	}
}

// The comment is by me but on another task: not it.
func TestAttackMaybeOtherTask(t *testing.T) {
	e := newSendEnv(t)
	g := e.maybeComment(false)
	e.graceOver()
	e.fake.stories["a1"] = []map[string]any{e.story("x1", "me", time.Now())}
	e.push(true)
	if c := e.threadComment(g); c.SendState() != readmodel.CommentReturned {
		t.Fatalf("another task's comment settled it: %v %q", c.SendState(), c.SentTo)
	}
}
