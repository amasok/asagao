package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"

	"github.com/charmbracelet/x/ansi"
)

// [local] send_warn_words in the confirmations of the sends (Issue #328): a red line, no
// other choice, and nothing without the words.

func warnWordsSet(t *testing.T, words ...string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if len(words) == 0 {
		return
	}
	b, err := json.Marshal(words) // (a TOML array of strings too)
	if err != nil {
		t.Fatal(err)
	}
	path := config.FilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[local]\nsend_warn_words = "+string(b)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// wantRed checks that line is on the screen, all of it, as the theme's danger color has it.
func (h *harness) wantRed(line string) {
	h.t.Helper()
	if !strings.Contains(h.m.render(), strings.TrimSuffix(h.m.st.overdue.Render(line), "\x1b[m")) { // (a window's own reset)
		h.t.Errorf("no red line %q:\n%s", line, h.screen())
	}
}

// dumpWarn writes the screen beside TestDumpBoardScreens' (ASAGAO_DUMP_SCREENS).
func (h *harness) dumpWarn(name string) {
	h.t.Helper()
	if dir := os.Getenv("ASAGAO_DUMP_SCREENS"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(ansi.Strip(h.m.render())+"\n"), 0o600); err != nil {
			h.t.Fatal(err)
		}
	}
}

func TestSendWarnWordsTask(t *testing.T) {
	open := boardScreens()["5-2-send"]
	for _, size := range [][2]int{{160, 40}, {90, 30}, {60, 24}} {
		warnWordsSet(t)
		h := openBoard(t, "5-2-send", open, i18n.Ja, size[0], size[1])
		if len(h.m.picker.warn) != 0 || strings.Contains(h.screen(), "! 「") {
			t.Errorf("%v: a warning without words:\n%s", size, h.screen())
		}
		before := h.m.picker

		warnWordsSet(t, "古い ＡＰＩ", "分けますか", "使っている")
		h = openBoard(t, "5-2-send", open, i18n.Ja, size[0], size[1])
		h.dumpWarn("5-2-send-warn-ja-" + strconv.Itoa(size[0]))
		h.wantRed("! 「古い ＡＰＩ」が説明にあります。ほか 1 語")
		h.wantRed("! コメントも上げると「分けますか」が入ります")
		p := h.m.picker
		if p.cursor != 0 || len(p.items) != len(before.items) || p.items[0].label != "やめる" {
			t.Errorf("%v: the answers changed: %+v", size, p.items)
		}
		s := h.screen() // (under what goes and stays, over the answers)
		if a, b, c := strings.Index(s, "ローカルに残ります"), strings.Index(s, "! 「古い"), strings.Index(s, "直してから上げる"); a < 0 || b < a || c < b {
			t.Errorf("%v: the line is at %d, %d, %d:\n%s", size, a, b, c, s)
		}

		h = openBoard(t, "5-2-send", open, i18n.En, size[0], size[1])
		h.dumpWarn("5-2-send-warn-en-" + strconv.Itoa(size[0]))
		if len(h.m.picker.warn) != 2 || !strings.HasPrefix(h.m.picker.warn[1], `! With its comments, `) {
			t.Errorf("%q", h.m.picker.warn)
		}
	}
}

// It tells, and stops nothing: 上げる sends.
func TestSendWarnWordsSends(t *testing.T) {
	warnWordsSet(t, "移行案")
	h := verbsOver(t, verbStore(t), Deps{})
	boardScreens()["5-2-send"](h)
	h.wantRed("! 「移行案」が名前にあります")
	h.choose("上げる")
	if h.m.picker != nil || len(h.opsOf(outbox.KindCreateTask)) == 0 {
		t.Errorf("not sent: %q %v", h.m.status, h.ops())
	}
}

// Changed with e, the text is looked at again.
func TestSendWarnWordsEdited(t *testing.T) {
	warnWordsSet(t, "移行案")
	h := verbsOver(t, verbStore(t), Deps{RunEditor: fakeEditor(t, func(s string) string {
		return strings.Replace(s, "API の移行案", "API を移す案", 1)
	})})
	boardScreens()["5-2-send"](h)
	h.wantRed("! 「移行案」が名前にあります")
	h.key("e")
	if p := h.m.picker; p == nil || len(p.warn) != 0 {
		t.Errorf("after the editor: %+v (%s)", p, h.m.status)
	}
}

// The warning never keeps a confirmation from opening (verbs do not open one that cannot be
// read): at every size, and with a name of any length, it opens with the words set where it
// opens without, and the first line of the warning and the answers' first are read.
func TestSendWarnWordsLowScreens(t *testing.T) {
	const line = "! 「極秘」が説明にあります"
	warnWordsSet(t, "極秘", "社内")
	st := fixtureStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, testNow)
	memo := me.project("作業メモ")
	tasks := map[int]string{}
	for _, n := range []int{1, 10, 40, 60} {
		tasks[n] = me.task(desk.NewTask{ProjectGID: memo, Name: strings.Repeat("長い名前", n), NotesMD: "極秘"})
		if _, err := me.d.AddComment(context.Background(), tasks[n], "社内"); err != nil {
			t.Fatal(err)
		}
	}
	tight := 0 // sizes where not all of the warning fits
	for _, keymap := range []string{settings.KeymapVerbs, settings.KeymapClassic} {
		for _, w := range []int{60, 80, 160} {
			for height := 12; height <= 26; height += 2 {
				h := deskHarness(t, st, w, height)
				h.m.deps.Keymap = keymap
				for n, g := range tasks {
					read, err := h.m.deps.App.Query().ReadTask(context.Background(), g)
					if err != nil {
						t.Fatal(err)
					}
					c := deskChoice{kind: deskChoiceSend, task: read.Task.TaskSummary, project: "p1", projectName: "新居"}
					preview := h.m.readDeskPreview(c)().(deskPreviewMsg)
					if preview.err != nil || len(preview.preview.WarnWords) != 1 || len(preview.preview.CommentWarnWords) != 1 {
						t.Fatalf("%+v", preview)
					}
					with := preview
					without := *preview.preview
					without.WarnWords, without.CommentWarnWords = nil, nil
					preview.preview = &without
					h.send(preview)
					opens := h.m.picker != nil
					h.m.picker = nil
					h.send(with)
					if (h.m.picker != nil) != opens {
						t.Errorf("%s %dx%d, name %d: opens %v, with the words %v (%s)", keymap, w, height, n, opens, !opens, h.m.status)
						continue
					}
					if !opens {
						continue
					}
					s := h.screen()
					if !strings.Contains(s, line) || !strings.Contains(s, "やめる") {
						t.Errorf("%s %dx%d, name %d: the warning or the answers are not shown:\n%s", keymap, w, height, n, s)
					}
					if !strings.Contains(s, "! コメントも上げると") {
						tight++
						if !strings.Contains(s, line+"…") {
							t.Errorf("%s %dx%d, name %d: cut without …:\n%s", keymap, w, height, n, s)
						}
					}
					h.m.picker = nil
				}
			}
		}
	}
	if tight == 0 {
		t.Error("no size was too low for all of the warning")
	}
}

func TestSendWarnWordsProject(t *testing.T) {
	warnWordsSet(t, "作業", "再現", "調べた")
	h, _, _, _, _ := projectSendHarness(t)
	h.key("m", "u")
	h.choose("開発")
	h.wantRed("! 「作業」が名前にあります。ほか 1 語")
	h.wantRed("! コメントも上げると「調べた」が入ります")
	if p := h.m.picker; p.cursor != 0 || len(p.items) != 3 {
		t.Errorf("%+v", p.items)
	}
}

func TestSendWarnWordsGitHub(t *testing.T) {
	warnWordsSet(t, "再現", "調べた", "asagao")
	h, _ := githubDeskHarness(t, true)
	h.key("m", "g")
	h.choose(markGitHub + " amasok/1 asagao")
	h.choose("Issue  amasok/asagao")
	h.choose("Todo")
	h.wantRed("! 「再現」が「再現テストを書く」の名前にあります")
	if p := h.m.picker; len(p.warn) != 1 {
		t.Errorf("%q", p.warn)
	}
}

func TestSendWarnWordsComment(t *testing.T) {
	warnWordsSet(t, "期限", "ソファ")
	h, _ := anchoredHarness(t)
	h.selectTaskNamed("ソファを買う")
	h.openLocal()
	h.key("G", "m")
	h.wantRed("! 「期限」がコメントにあります")
}
