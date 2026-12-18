package webui

import (
	"net/http"
	"sync"
	"testing"
	"time"
)

// Attack tests of Issue #300: the limits of edit previews and option reads.

func (e *webEnv) optsURL(screen string) string {
	return "/api/edit/options?screen=" + screen + "&seq=1&field=project&kind=add_project"
}

// The two limits are separate from each other and from the screens' one: using up one
// leaves the others open.
func TestAttackEditRateSeparateCounts(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sc := e.screen(b, apvA) // one screen made
	opts := e.optsURL(sc.Screen)

	for range 2 {
		if code, _, body := e.editPreview(b, dueChange(sc.Screen)); code != 200 {
			t.Fatalf("preview = %d %s", code, body)
		}
	}
	if code, _, _ := e.editPreview(b, dueChange(sc.Screen)); code != http.StatusTooManyRequests {
		t.Errorf("third preview = %d", code)
	}
	// previews used up: options and a second screen are still open
	for i := range 2 {
		if code, body, _ := b.do("GET", opts, nil); code != 200 {
			t.Errorf("options %d after previews used up = %d %s", i, code, body)
		}
	}
	if code, _, _ := b.do("POST", "/api/screens", screenRequest{Approval: apvA}); code != 200 {
		t.Errorf("second screen = %d (the screens' count changed?)", code)
	}
	// and the screens' limit is still two (e.screen moved the clock on after the first)
	if code, _, _ := b.do("POST", "/api/screens", screenRequest{Approval: apvA}); code != 200 {
		t.Errorf("third screen = %d", code)
	}
	if code, _, _ := b.do("POST", "/api/screens", screenRequest{Approval: apvA}); code != http.StatusTooManyRequests {
		t.Errorf("fourth screen = %d", code)
	}
	if code, _, _ := b.do("GET", opts, nil); code != http.StatusTooManyRequests {
		t.Errorf("third options = %d", code)
	}
}

// Requests refused with 400 before any work (a screen not opened, a bad query, a bad body)
// are not counted.
func TestAttackEditRateBadRequestsNotCounted(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sc := e.screen(b, apvA)
	for range 6 {
		if code, _, _ := e.editPreview(b, dueChange("no-such-screen")); code != http.StatusBadRequest {
			t.Fatalf("unopened preview = %d", code)
		}
		if code, _, _ := b.do("POST", "/api/edit/preview", map[string]any{"screen": sc.Screen, "nope": 1}); code != http.StatusBadRequest {
			t.Fatalf("unknown key preview = %d", code)
		}
		if code, _, _ := b.do("GET", "/api/edit/options?screen=x&seq=1&field=project", nil); code != http.StatusBadRequest {
			t.Fatalf("unopened options = %d", code)
		}
		if code, _, _ := b.do("GET", "/api/edit/options?screen="+sc.Screen+"&seq=zero&field=project", nil); code != http.StatusBadRequest {
			t.Fatalf("bad seq options = %d", code)
		}
	}
	for i := range 2 {
		if code, _, body := e.editPreview(b, dueChange(sc.Screen)); code != 200 {
			t.Errorf("preview %d after bad ones = %d %s", i, code, body)
		}
		if code, body, _ := b.do("GET", e.optsURL(sc.Screen), nil); code != 200 {
			t.Errorf("options %d after bad ones = %d %s", i, code, body)
		}
	}
}

// The clock going back (a time change) must not panic nor lock the person out for good:
// once it is past the old entries again the limit is two a second as before.
func TestAttackEditRateClockBack(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sc := e.screen(b, apvA)
	opts := e.optsURL(sc.Screen)
	for range 2 {
		if code, _, _ := b.do("GET", opts, nil); code != 200 {
			t.Fatalf("options = %d", code)
		}
	}
	e.clock.add(-time.Hour)
	for i := range 3 { // no panic; whether these pass is the screens' behaviour too
		if code, _, _ := b.do("GET", opts, nil); code != 200 && code != http.StatusTooManyRequests {
			t.Errorf("options %d with the clock back = %d", i, code)
		}
	}
	e.clock.add(2 * time.Hour)
	ok, limited := 0, 0
	for range 4 {
		switch code, _, _ := b.do("GET", opts, nil); code {
		case 200:
			ok++
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Fatalf("options = %d", code)
		}
	}
	if ok != 2 || limited != 2 {
		t.Errorf("after the clock came back: %d ok, %d limited; want 2 and 2", ok, limited)
	}
}

// Many at once: exactly two get through in one second, whatever the number.
func TestAttackEditRateConcurrent(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sc := e.screen(b, apvA)
	opts := e.optsURL(sc.Screen)
	for name, do := range map[string]func() int{
		"options": func() int { code, _, _ := b.do("GET", opts, nil); return code },
		"preview": func() int { code, _, _ := e.editPreview(b, dueChange(sc.Screen)); return code },
	} {
		var mu sync.Mutex
		counts := map[int]int{}
		var wg sync.WaitGroup
		for range 24 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c := do()
				mu.Lock()
				counts[c]++
				mu.Unlock()
			}()
		}
		wg.Wait()
		if counts[200] != 2 || counts[http.StatusTooManyRequests] != 22 {
			t.Errorf("%s: %v; want 2 x 200 and 22 x 429", name, counts)
		}
		e.clock.add(time.Second)
	}
}

// allow itself: the list never grows past n, and a refusal adds nothing.
func TestAttackAllowBounded(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	s := &Server{}
	s.opt.Now = func() time.Time { return now }
	var made []time.Time
	for i := range 1000 {
		now = now.Add(300 * time.Millisecond)
		s.allow(&made, 2)
		if len(made) > 2 {
			t.Fatalf("list grew to %d at %d", len(made), i)
		}
	}
	// 300ms apart: of every window of 1 s, at most 2 allowed.
	var granted []time.Time
	made = nil
	for range 100 {
		now = now.Add(100 * time.Millisecond)
		if s.allow(&made, 2) {
			granted = append(granted, now)
		}
	}
	for i := 2; i < len(granted); i++ {
		if granted[i].Sub(granted[i-2]) < time.Second {
			t.Fatalf("3 allowed within %v", granted[i].Sub(granted[i-2]))
		}
	}
}
