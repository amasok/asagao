package commitref

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestParseText(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []Ref
	}{
		{"none", "Fix the login (#30)", nil},
		{"a gid, closing keywords complete nothing", "fixes #" + a, []Ref{{TaskGID: a}}},
		{"a custom ID", "asana#ENG-42", []Ref{{CustomID: "ENG-42"}}},
		{"old URL", "see https://app.asana.com/0/1200000000000001/" + a, []Ref{{TaskGID: a}}},
		{"old URL with /f", "https://app.asana.com/0/1/" + a + "/f", []Ref{{TaskGID: a}}},
		{"new URL", "https://app.asana.com/1/111/project/222/task/" + a + "?focus=true", []Ref{{TaskGID: a}}},
		{"new URL without a project", "https://app.asana.com/1/111/task/" + b + "#c", []Ref{{TaskGID: b}}},
		{"another host", "https://app.asana.com.evil.example/0/1/" + a + " https://evil.example/app.asana.com/0/1/2", nil},
		{"http", "http://app.asana.com/0/1/" + a, nil},
		{"runs on", "https://app.asana.com/0/1/" + a + "x", nil},
		{"order and once", "https://app.asana.com/0/1/" + b + " #" + a + " #" + b, []Ref{{TaskGID: b}, {TaskGID: a}}},
		{"custom ID in any case once", "asana#eng-1 asana#ENG-1", []Ref{{CustomID: "eng-1"}}},
	} {
		if got := ParseText(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: ParseText(%q) = %+v, want %+v", tc.name, tc.text, got, tc.want)
		}
	}
}

// The body is read up to 64 KiB, and at most 50 references are kept.
func TestParseTextBounds(t *testing.T) {
	late := strings.Repeat("x", MaxTextBytes) + " #" + a
	if got := ParseText(late); got != nil {
		t.Errorf("a reference past 64 KiB was read: %+v", got)
	}
	var b strings.Builder
	for i := range 80 {
		fmt.Fprintf(&b, "#%d ", 1000000000+i)
	}
	if got := ParseText(b.String()); len(got) != MaxPullRefs || got[0].TaskGID != "1000000000" {
		t.Errorf("%d refs", len(got))
	}
	// a cut inside a character keeps valid UTF-8
	if s := cutUTF8("ああ", 4); s != "あ" {
		t.Errorf("cutUTF8 = %q", s)
	}
}

func TestParseBranch(t *testing.T) {
	for _, tc := range []struct {
		branch string
		want   []Ref
	}{
		{"main", nil},
		{"feature/" + a + "-login", []Ref{{TaskGID: a}}},
		{"eng-42-login", []Ref{{CustomID: "eng-42", Candidate: true}}},
		{"kosuke/ENG-42_x", []Ref{{CustomID: "ENG-42", Candidate: true}}},
		{"fix-123456789", []Ref{{CustomID: "fix-123456789", Candidate: true}}}, // 9 digits: no gid
		{"v1.2.3", nil},
		{"eng_42", nil},                       // "_" is no custom ID's "-"
		{"42-eng", nil},                       // starts with a digit
		{"x/" + strings.Repeat("1", 33), nil}, // too long for a gid
		{a + "." + b, []Ref{{TaskGID: a}, {TaskGID: b}}},
	} {
		if got := ParseBranch(tc.branch); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ParseBranch(%q) = %+v, want %+v", tc.branch, got, tc.want)
		}
	}
}

// A custom ID written in the text wins over the same read from the branch; each task once.
func TestParsePull(t *testing.T) {
	got := ParsePull("Login (asana#ENG-42)", "Fixes https://app.asana.com/0/1/"+a, "eng-42/"+a)
	want := []Ref{{CustomID: "ENG-42"}, {TaskGID: a}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParsePull = %+v, want %+v", got, want)
	}
	got = ParsePull("", "", "eng-42")
	if len(got) != 1 || !got[0].Candidate {
		t.Errorf("a branch's candidate = %+v", got)
	}
	// Parse (commits) is unchanged: a candidate never comes from it
	for _, r := range Parse("eng-42 asana#ENG-1") {
		if r.Candidate {
			t.Errorf("Parse gave a candidate: %+v", r)
		}
	}
}
