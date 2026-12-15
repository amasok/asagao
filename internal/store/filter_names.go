package store

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
)

// The names a task filter looks for among the cache's (Issue #237): a tag or a custom field
// the cache does not have keeps no task, so it is an error that names the near ones, as an
// unknown assignee or project is.
var (
	tFilterTagUnknown       = i18n.New("タグ %q はありません: %w", "no tag %q: %w")
	tFilterTagUnknownNear   = i18n.New("タグ %q はありません（近い名前: %s）: %w", "no tag %q (near: %s): %w")
	tFilterFieldUnknown     = i18n.New("カスタムフィールド %q はありません: %w", "no custom field %q: %w")
	tFilterFieldUnknownNear = i18n.New("カスタムフィールド %q はありません（近い名前: %s）: %w", "no custom field %q (near: %s): %w")
)

// maxNearNames is how many near names an unknown name's error lists.
const maxNearNames = 5

// maxNearLen is the longest name (in runes) spelled-alike names are looked for: a longer one
// is only compared by part, so that a huge input costs no more than reading the names.
const maxNearLen = 64

// checkFilterTag reports an error when no tag of the cache has gid or name arg (the filter's
// condition: read.go's ListTasks).
func (s *Store) checkFilterTag(ctx context.Context, arg string) error {
	return s.checkFilterName(ctx, `SELECT gid, name FROM tags`, arg, false, tFilterTagUnknown, tFilterTagUnknownNear)
}

// checkFilterField reports an error when no custom field of the cache has gid or name arg
// (ignoring case, as fieldCondition does).
func (s *Store) checkFilterField(ctx context.Context, arg string) error {
	return s.checkFilterName(ctx, `SELECT gid, name FROM custom_fields`, arg, true, tFilterFieldUnknown, tFilterFieldUnknownNear)
}

func (s *Store) checkFilterName(ctx context.Context, query, arg string, fold bool, unknown, unknownNear i18n.Text) error {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var g, n string
		if err := rows.Scan(&g, &n); err != nil {
			return err
		}
		if g == arg || n == arg || fold && asciiEqualFold(n, arg) {
			return nil
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if near := nearNames(arg, names); len(near) > 0 {
		return i18n.Errorf(unknownNear, arg, strings.Join(near, ", "), ErrNoSuchName)
	}
	return i18n.Errorf(unknown, arg, ErrNoSuchName)
}

// asciiEqualFold is a == b ignoring the case of ASCII letters only, as SQLite's COLLATE
// NOCASE (fieldCondition) compares: "ＭＥＭＯ" is not "ｍｅｍｏ" there.
func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// nearNames are the names (at most maxNearNames, nearest first) that hold arg or are held
// in it, ignoring case, or are spelled almost like it (a few runes apart).
func nearNames(arg string, names []string) []string {
	a := strings.ToLower(arg)
	ar := []rune(a)
	type near struct {
		name string
		d    int
	}
	var out []near
	seen := map[string]bool{}
	for _, n := range names {
		if n == "" || seen[n] {
			continue
		}
		l := strings.ToLower(n)
		ln := utf8.RuneCountInString(l)
		d := -1
		switch {
		// a name held in arg is near only when it is not a small piece of it ("a" in "status")
		case strings.Contains(l, a) || ln >= 2 && 2*ln >= len(ar) && strings.Contains(a, l):
			d = 0
		case len(ar) <= maxNearLen && ln <= maxNearLen:
			if e := editDistance(ar, []rune(l)); e <= max(1, len(ar)/3) {
				d = e
			}
		}
		if d >= 0 {
			seen[n] = true
			out = append(out, near{n, d})
		}
	}
	slices.SortStableFunc(out, func(x, y near) int {
		if x.d != y.d {
			return x.d - y.d
		}
		return strings.Compare(x.name, y.name)
	})
	var res []string
	for _, n := range out[:min(len(out), maxNearNames)] {
		res = append(res, n.name)
	}
	return res
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
