package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
)

// The attack tests of Issue #173 stage 1 (design.md 7 章): the prompt ask_task.

func TestAskTaskAttackText(t *testing.T) {
	st := seed(t)
	cs := connect(t, deskServer(t, st))
	text, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "  t1\n", "question": " \x1b[31m何を決める？\x07\r\n続き "})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "## Question\n[31m何を決める？\n続き\n") || strings.ContainsRune(text, 0x1b) || strings.ContainsRune(text, 0x07) {
		t.Errorf("the question went in as it was:\n%.400s", text)
	}
	if !strings.Contains(text, "Do not call tools") || strings.Contains(text, "run commands") {
		t.Errorf("preface:\n%.600s", text)
	}
	// Offline: the cache is told.
	if !strings.Contains(text, "the task is the cache's") {
		t.Errorf("offline text does not say it is the cache's:\n%.600s", text)
	}
	if n, _ := st.UnsentCount(context.Background()); n != 0 {
		t.Errorf("%d outbox entries", n)
	}
	// Each call has its own marker.
	again, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "question": "x"})
	if err != nil {
		t.Fatal(err)
	}
	mark := func(s string) string {
		i := strings.Index(s, "<<<ASAGAO-TASK-")
		return s[i : i+len("<<<ASAGAO-TASK-")+16]
	}
	if mark(text) == mark(again) {
		t.Error("the same marker for two questions")
	}
}

func TestAskTaskAttackRefusals(t *testing.T) {
	cs := connect(t, deskServer(t, seed(t)))
	long := strings.Repeat("あ", 2001)
	for name, args := range map[string]map[string]string{
		"no arguments":   nil,
		"empty task":     {"task": "", "question": "x"},
		"blank task":     {"task": "  ", "question": "x"},
		"no question":    {"task": "t1"},
		"empty question": {"task": "t1", "question": ""},
		"controls only":  {"task": "t1", "question": "\x1b\x00\x07"},
		"blank question": {"task": "t1", "question": " \n\t"},
		"long question":  {"task": "t1", "question": long},
		"github item":    {"task": "gh:PVTI_x", "question": "x"},
		"unknown":        {"task": "9999", "question": "x"},
		"desk unknown":   {"task": "desk:nothere", "question": "x"},
	} {
		if text, err := getPrompt(t, cs, "ask_task", args); err == nil {
			t.Errorf("%s: no error, text %.80q", name, text)
		}
	}
	if _, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "question": strings.Repeat("あ", 2000)}); err != nil {
		t.Errorf("2000 characters: %v", err)
	}
}

// A local-only task is asked about without any request to Asana.
func TestAskTaskAttackDeskTask(t *testing.T) {
	st := seed(t)
	g, err := st.DeskCreateTask(context.Background(), desk.NewTask{Name: "手元の用事", NotesMD: "メモです"}, desk.ByTUI, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cs := connect(t, deskServer(t, st))
	text, err := getPrompt(t, cs, "ask_task", map[string]string{"task": g, "question": "どう？"})
	if err != nil || !strings.Contains(text, "手元の用事") || !strings.Contains(text, "メモです") {
		t.Fatalf("%v\n%.400s", err, text)
	}
	if strings.Contains(text, "the task is the cache's") {
		t.Error("a local-only task is said to be the cache's")
	}
}
