package format

import (
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The line of a PR field's mismatch (Issue #167): each side in the short form, "ほか n 件"
// for more_linked, nothing when there is no mismatch.
func TestPRFieldMismatchLine(t *testing.T) {
	for _, c := range []struct {
		m    *readmodel.PRFieldMismatch
		want string
	}{
		{nil, ""},
		{&readmodel.PRFieldMismatch{Field: "PR"}, ""},
		{&readmodel.PRFieldMismatch{Field: "PR", OnlyLinked: []string{"https://github.com/owner/repo/pull/12"},
			OnlyInField: []string{"https://github.com/owner/repo/pull/13"}},
			"! PR 欄と食い違い: 結び付きだけ owner/repo#12 / PR 欄だけ owner/repo#13"},
		{&readmodel.PRFieldMismatch{Field: "PR", OnlyInField: []string{"https://github.com/Owner/Repo/pull/13", "https://github.com/o/r/pull/2"}},
			"! PR 欄と食い違い: PR 欄だけ Owner/Repo#13 o/r#2"},
		{&readmodel.PRFieldMismatch{Field: "PR", OnlyLinked: []string{"https://github.com/o/r/pull/1"}, MoreLinked: 3},
			"! PR 欄と食い違い: 結び付きだけ o/r#1 ほか 3 件"},
		// Not a URL of a pull request: shown on one line, without control characters.
		{&readmodel.PRFieldMismatch{Field: "PR", OnlyLinked: []string{"x\x1b[31m\ny"}},
			"! PR 欄と食い違い: 結び付きだけ x[31m y"},
	} {
		if got := PRFieldMismatch(i18n.Ja, c.m); got != c.want {
			t.Errorf("%+v: %q, want %q", c.m, got, c.want)
		}
	}
}
