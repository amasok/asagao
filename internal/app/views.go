package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// ViewFile is where the projects' named views are kept (views.toml, next to config.toml;
// Issue #242). config.ViewFile satisfies it. Like the saved searches, it is not the cache.
type ViewFile interface {
	// LoadViews reads every view, in the file's order (none when there is no file). A file
	// that cannot be read as views, or is larger than readmodel.MaxViewsFileSize, is an
	// error.
	LoadViews() ([]readmodel.SavedView, error)
	// UpdateViews replaces the views with what change makes of them, at once, one change at
	// a time (also across processes). An error from change saves nothing; so does a file
	// that would be too large (readmodel.ErrViewsTooLarge).
	UpdateViews(change func([]readmodel.SavedView) ([]readmodel.SavedView, error)) error
}

// The limits of the views (design.md 1.1): the name's length in characters, the views of
// a project and of the file, and one view's size as written.
const (
	MaxViewNameLen     = 40
	MaxViewsPerProject = 20
	MaxViews           = 500
	MaxViewSize        = 16 << 10
)

// The limits of a view's columns (Issue #271, design-views.md 1 章): at most
// MaxViewColumns of them (the three words and MaxViewColumnFields fields, as many as the
// TUI's card settings keep), each at most MaxViewColumnLen bytes.
const (
	MaxViewColumns      = 33
	MaxViewColumnFields = 30
	MaxViewColumnLen    = 120
	viewColumnField     = "field:"
	viewColumnNone      = "none"
)

// The errors of the views, in a ViewError.
var (
	ErrViewNotFound  = i18n.Errorf(tViewNotFound)
	ErrViewExists    = i18n.Errorf(tViewExists)
	ErrTooManyViews  = i18n.Errorf(tTooManyViews, MaxViewsPerProject, MaxViews)
	ErrViewsTooLarge = readmodel.ErrViewsTooLarge
	// ErrViewOnGitHub: a view is of an Asana project or a local-only project (Issue #284),
	// not of a GitHub Project.
	ErrViewOnGitHub = i18n.Errorf(tViewOnGitHub)
)

var (
	tViewNotFound  = i18n.New("そのビューはありません", "no such view")
	tViewExists    = i18n.New("同じ名前のビューがあります", "a view with this name exists")
	tTooManyViews  = i18n.New("ビューは 1 つのプロジェクトに %d 個、全部で %d 個までです", "at most %d views per project and %d in all")
	tViewOnGitHub  = i18n.New("GitHub の Project にはビューを作れません (ビューは Asana のプロジェクトとローカルのプロジェクトに作れます)", "a GitHub Project cannot have views (views are for Asana projects and local projects)")
	tViewDeskOnly  = i18n.New("ローカルのプロジェクトのビューには書けません (使えるのは mode・status・columns の due と none)", "cannot be set in a local project's view (it takes mode, status, and columns due or none)")
	tViewDeskWhere = i18n.New("ローカルのプロジェクトのビューの where は local (ローカルのタスク) か asana (参照で並べた Asana のタスク) です。書かなければ両方です", "a local project's view takes where local (its local tasks) or asana (the Asana tasks listed in it by reference); none shows both")
	tViewDeskGone  = i18n.New("そのローカルのプロジェクトはありません (消したか、Asana に上げました)", "no such local project (deleted, or sent to Asana)")
	tViewNameRule  = i18n.New("空にしたり、前後に空白を付けたりできません", "must not be empty or start or end with a space")
	tViewControl   = i18n.New("制御文字や見えない文字を含められません", "must not contain control or invisible characters")
	tViewNameLong  = i18n.New("%d 文字までです", "must be at most %d characters")
	tViewProject   = i18n.New("Asana のプロジェクトの gid (数字) か、ローカルのプロジェクトの desk:… (16 桁の 16 進数) にしてください", "must be an Asana project's gid (digits) or a local project's desk:… (16 hex digits)")
	tViewOneOf     = i18n.New("%s のどれかにしてください (%q)", "must be one of %s (got %q)")
	tViewTooLarge  = i18n.New("1 つのビューは %d バイトまでです", "a view is at most %d bytes")
	tViewNameTwice = i18n.New("同じプロジェクトに同じ名前が 2 つあります", "the name is used twice in the project")
	tViewAmbiguous = i18n.New("%q という名前が %d 個あります。gid で指定してください (%s)", "%[2]d have the name %[1]q; give the gid of one (%[3]s)")
	tGroupByForm   = i18n.New("%q は section・assignee・field:<gid> のどれかを , で 2 つまで並べてください (セクションだけなら空)", "%q: give up to two of section, assignee and field:<gid>, joined by , (empty for sections alone)")
	tGroupByRepeat = i18n.New("%q は同じものを 2 回書いています", "%q names the same grouping twice")
	tViewWhere     = i18n.New("all・local・asana のどれかにしてください (%q)", "must be all, local or asana (got %q)")

	tViewColumnsMany    = i18n.New("列は %d 個まで (フィールドは %d 個まで) です", "at most %d columns (%d fields)")
	tViewColumnLong     = i18n.New("列の名前は %d バイトまでです", "a column is at most %d bytes")
	tViewColumnForm     = i18n.New("列は assignee・due・tags・none・field:<名前か gid> のどれかにしてください (%q)", "a column is assignee, due, tags, none or field:<name or gid> (got %q)")
	tViewColumnNone     = i18n.New("none はほかの列と一緒に書けません", "none cannot be given with other columns")
	tViewColumnTwice    = i18n.New("列 %q を 2 回書いています", "the column %q is given twice")
	tViewColumnNoFields = i18n.New("このプロジェクトのフィールドはまだ取れていないので、列にフィールドを指定できません", "this project's fields are not fetched, so a column cannot name a field")
)

// maxViewWhereEcho is the most of a where given (by the CLI or MCP) that an error repeats.
const maxViewWhereEcho = 64

// ViewError is a view that cannot be used or saved: Project and Name are the view's (as
// written; Error removes control characters), Field the key in views.toml ("" for the view
// itself).
type ViewError struct {
	Project string
	Name    string
	Field   string
	Err     error
}

func (e *ViewError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l (the error inside it too).
func (e *ViewError) Localize(l i18n.Lang) string {
	// (the project as given may be long: a gid is at most 64 bytes)
	name, project := termsafe.String(e.Name), termsafe.String(cutBytes(e.Project, maxViewWhereEcho))
	if e.Field == "" {
		return fmt.Sprintf("view %q of project %q: %s", name, project, i18n.Message(l, e.Err))
	}
	return fmt.Sprintf("view %q of project %q: %s: %s", name, project, e.Field, i18n.Message(l, e.Err))
}

func (e *ViewError) Unwrap() error { return e.Err }

// Views are the named views' use cases: list, find, save and remove them. Every change
// checks the whole file first (validateViews): a file with one view that is not valid is
// an error, and is not rewritten.
type Views struct {
	File ViewFile
	// Keep, when set, keeps a view before Save (overwrite) or Replace replaces it
	// (ViewKeptOverwritten) or Remove deletes it (ViewKeptDeleted), while the file is
	// locked (Issue #255). An error from it changes nothing. The CLI and the MCP server
	// set it (Desk.KeepView); nil keeps nothing.
	Keep func(kind string, before readmodel.SavedView) error
}

// The kinds of Views.Keep.
const (
	ViewKeptOverwritten = "overwritten"
	ViewKeptDeleted     = "deleted"
)

// ViewChange is what a save, a new name or a removal did to one view: Before is the view
// replaced, renamed or deleted (nil: there was none), After the view saved (nil: deleted).
type ViewChange struct {
	Before, After *readmodel.SavedView
}

// Record is c's line in the record of the writes (Issue #190, #255): place "local" (a file
// on this computer), target the view (gid its project, name its name: a renamed view's new
// one), and the change. Who writes, the tool and the call are the context's
// (audit.Log.Write). Both the CLI (views save, rename and rm) and the MCP server
// (save_view, rename_view, delete_view) write it.
func (c ViewChange) Record() audit.Record {
	var v readmodel.SavedView
	var change audit.Field
	switch {
	case c.Before == nil && c.After != nil:
		v, change = *c.After, audit.Created("view", *c.After)
	case c.After == nil && c.Before != nil:
		v, change = *c.Before, audit.Removed("view", *c.Before)
	case c.Before != nil:
		v, change = *c.After, audit.Changed("view", *c.Before, *c.After)
	}
	return audit.Record{Event: audit.EventResult, Result: audit.ResultSent, Place: "local",
		Target: &audit.Target{Kind: "view", GID: v.Project, Name: v.Name}, Changes: []audit.Field{change}}
}

func (s Views) keep(kind string, before readmodel.SavedView) error {
	if s.Keep == nil {
		return nil
	}
	return s.Keep(kind, before)
}

// List returns the views of project (a gid; "" for all of them) in the file's order. Any
// view that is not valid makes it an error, so that nothing is dropped.
func (s Views) List(project string) ([]readmodel.SavedView, error) {
	if s.File == nil {
		return nil, nil
	}
	vs, err := s.File.LoadViews()
	if err != nil {
		return nil, err
	}
	if err := validateViews(vs); err != nil {
		return nil, err
	}
	if project == "" {
		return vs, nil
	}
	return slices.DeleteFunc(vs, func(v readmodel.SavedView) bool { return v.Project != project }), nil
}

// Get returns project's view named name (exactly).
func (s Views) Get(project, name string) (readmodel.SavedView, error) {
	if !viewNameShape(project, name) { // (no such view can be saved: the file is not read)
		return readmodel.SavedView{}, &ViewError{Project: project, Name: name, Err: ErrViewNotFound}
	}
	vs, err := s.List(project)
	if err != nil {
		return readmodel.SavedView{}, err
	}
	if i := slices.IndexFunc(vs, func(v readmodel.SavedView) bool { return v.Name == name }); i >= 0 {
		return vs[i], nil
	}
	return readmodel.SavedView{}, &ViewError{Project: project, Name: name, Err: ErrViewNotFound}
}

// Save adds v (Compact: the defaults are not written) after the project's other views, or
// replaces the view of the same project and name when overwrite is set (in its place).
// Without overwrite a taken name is ErrViewExists; past MaxViewsPerProject or MaxViews,
// ErrTooManyViews.
func (s Views) Save(v readmodel.SavedView, overwrite bool) error {
	_, err := s.SaveChange(v, overwrite)
	return err
}

// SaveChange is Save, returning what it did: the view replaced (kept with Keep first) and
// the view saved.
func (s Views) SaveChange(v readmodel.SavedView, overwrite bool) (ViewChange, error) {
	v = v.Compact()
	if err := ValidateView(v); err != nil {
		return ViewChange{}, err
	}
	var before *readmodel.SavedView
	err := s.update(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		before = nil
		if i := indexView(vs, v.Project, v.Name); i >= 0 {
			if !overwrite {
				return nil, &ViewError{Project: v.Project, Name: v.Name, Err: ErrViewExists}
			}
			if err := s.keep(ViewKeptOverwritten, vs[i]); err != nil {
				return nil, err
			}
			b := vs[i]
			before = &b
			vs[i] = v
			return vs, nil
		}
		vs = append(vs, v)
		if err := checkViewCounts(vs); err != nil {
			return nil, &ViewError{Project: v.Project, Name: v.Name, Err: ErrTooManyViews}
		}
		return vs, nil
	})
	if err != nil {
		return ViewChange{}, err
	}
	return ViewChange{Before: before, After: &v}, nil
}

// Replace overwrites the saved view of v's project and name with v (the TUI's 上書き,
// design.md 3.4). Unlike Save with overwrite, a view that is no longer saved (another
// asagao removed it meanwhile) is ErrViewNotFound, not made again.
func (s Views) Replace(v readmodel.SavedView) error {
	v = v.Compact()
	if err := ValidateView(v); err != nil {
		return err
	}
	return s.update(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		i := indexView(vs, v.Project, v.Name)
		if i < 0 {
			return nil, &ViewError{Project: v.Project, Name: v.Name, Err: ErrViewNotFound}
		}
		if err := s.keep(ViewKeptOverwritten, vs[i]); err != nil {
			return nil, err
		}
		vs[i] = v
		return vs, nil
	})
}

// Rename gives project's view named name the name to, in its place in the file; the rest of
// it stays as it is. The new name is checked as Save's: a name another view of the project
// has is ErrViewExists. A view that is not saved is ErrViewNotFound. An error changes
// nothing.
func (s Views) Rename(project, name, to string) error {
	_, err := s.RenameChange(project, name, to)
	return err
}

// RenameChange is Rename, returning the view under its old name (Before) and its new one
// (After). Nothing is kept with Keep: only the name is gone, and Before has it.
func (s Views) RenameChange(project, name, to string) (ViewChange, error) {
	if !viewNameShape(project, name) {
		return ViewChange{}, &ViewError{Project: project, Name: name, Err: ErrViewNotFound}
	}
	// (before the file is opened, as Save. Only the name is new: what the rest of a
	// hand-written view has is not in question)
	if err := ValidateView(readmodel.SavedView{Project: project, Name: to}); err != nil {
		return ViewChange{}, err
	}
	var before, after readmodel.SavedView
	err := s.update(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		i := indexView(vs, project, name)
		if i < 0 {
			return nil, &ViewError{Project: project, Name: name, Err: ErrViewNotFound}
		}
		if to != name && indexView(vs, project, to) >= 0 {
			return nil, &ViewError{Project: project, Name: to, Err: ErrViewExists}
		}
		before, after = vs[i], vs[i]
		after.Name = to
		if err := validateView(after, true); err != nil { // (its size, with the longer name)
			return nil, err
		}
		vs[i] = after
		return vs, nil
	})
	if err != nil {
		return ViewChange{}, err
	}
	return ViewChange{Before: &before, After: &after}, nil
}

// Remove deletes project's view named name. A view that is not saved is ErrViewNotFound
// (the file is left as it is).
func (s Views) Remove(project, name string) error {
	_, err := s.RemoveChange(project, name)
	return err
}

// RemoveChange is Remove, returning the view deleted (kept with Keep first) as Before.
func (s Views) RemoveChange(project, name string) (ViewChange, error) {
	if !viewNameShape(project, name) {
		return ViewChange{}, &ViewError{Project: project, Name: name, Err: ErrViewNotFound}
	}
	var before readmodel.SavedView
	err := s.update(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		i := indexView(vs, project, name)
		if i < 0 {
			return nil, &ViewError{Project: project, Name: name, Err: ErrViewNotFound}
		}
		if err := s.keep(ViewKeptDeleted, vs[i]); err != nil {
			return nil, err
		}
		before = vs[i]
		return slices.Delete(vs, i, i+1), nil
	})
	if err != nil {
		return ViewChange{}, err
	}
	return ViewChange{Before: &before}, nil
}

// update changes the file's views with change, after checking them as List does.
func (s Views) update(change func([]readmodel.SavedView) ([]readmodel.SavedView, error)) error {
	if s.File == nil {
		return errors.New("views are not available")
	}
	return s.File.UpdateViews(func(vs []readmodel.SavedView) ([]readmodel.SavedView, error) {
		if err := validateViews(vs); err != nil {
			return nil, err
		}
		return change(vs)
	})
}

// viewNameShape reports whether a view of project and name could be in the file (as a kept
// view: a name with invisible format characters saved before Issue #276 is looked for, to
// be removed): a name or project that could not is not looked for.
func viewNameShape(project, name string) bool {
	return validateView(readmodel.SavedView{Project: project, Name: name}, true) == nil
}

func indexView(vs []readmodel.SavedView, project, name string) int {
	return slices.IndexFunc(vs, func(v readmodel.SavedView) bool { return v.Project == project && v.Name == name })
}

// validateViews checks every view, that no name is used twice in a project, and the
// counts.
func validateViews(vs []readmodel.SavedView) error {
	type key struct{ project, name string }
	seen := map[key]bool{}
	for _, v := range vs {
		if err := validateView(v, true); err != nil {
			return err
		}
		k := key{v.Project, v.Name}
		if seen[k] {
			return &ViewError{Project: v.Project, Name: v.Name, Field: "name", Err: i18n.Errorf(tViewNameTwice)}
		}
		seen[k] = true
	}
	return checkViewCounts(vs)
}

// checkViewCounts refuses more than MaxViewsPerProject views of a project (a ViewError of
// the project and its first view past the limit) or MaxViews in all (ErrTooManyViews).
func checkViewCounts(vs []readmodel.SavedView) error {
	if len(vs) > MaxViews {
		return ErrTooManyViews
	}
	per := map[string]int{}
	for _, v := range vs {
		if per[v.Project]++; per[v.Project] > MaxViewsPerProject {
			return &ViewError{Project: v.Project, Name: v.Name, Err: ErrTooManyViews}
		}
	}
	return nil
}

// ValidateView checks what can be checked of a view without the cache (design.md 1.1):
// the name (as ValidateSearch's, at most MaxViewNameLen characters), the project's gid,
// the mode, the status, the where, the conditions' shape and limits (Issue #240), the grouping's form
// (CheckStoredGroupBy) and the view's size. Names of tags, fields and people are allowed
// (a hand-written file); they are resolved when the view is used.
func ValidateView(v readmodel.SavedView) error { return validateView(v, false) }

// validateView is ValidateView; kept (a view already in the file, or a name looked for in
// it) lets a name with invisible format characters through, which views saved before
// Issue #276 may have: the file stays usable and such a view can still be removed.
func validateView(v readmodel.SavedView, kept bool) error {
	bad := func(field string, err error) error {
		return &ViewError{Project: v.Project, Name: v.Name, Field: field, Err: err}
	}
	unsafe := func(s string) bool {
		// (the invisible characters are viewTextUnsafe's to say)
		return !utf8.ValidString(s) || !safeInFile(s) || strings.ContainsAny(s, "\t\n\r")
	}
	switch {
	case v.Name == "" || strings.TrimSpace(v.Name) != v.Name:
		return bad("name", i18n.Errorf(tViewNameRule))
	case viewTextUnsafe(v.Name, unsafe, !kept):
		// (invisible characters too, as a column's: two names that look the same would
		// pick the wrong view by name, Issue #276)
		return bad("name", i18n.Errorf(tViewControl))
	case utf8.RuneCountInString(v.Name) > MaxViewNameLen:
		return bad("name", i18n.Errorf(tViewNameLong, MaxViewNameLen))
	case !isNumericGID(v.Project) && !isDeskViewGID(v.Project):
		return bad("project", i18n.Errorf(tViewProject))
	}
	if isDeskViewGID(v.Project) {
		if field, err := checkDeskView(v); err != nil {
			return bad(field, err)
		}
	}
	if err := checkViewColumns(v.Columns, unsafe); err != nil {
		return bad("columns", err)
	}
	if size := viewSize(v); size > MaxViewSize {
		return bad("", i18n.Errorf(tViewTooLarge, MaxViewSize))
	}
	if v.Mode != "" && !slices.Contains(readmodel.ViewModes, v.Mode) {
		return bad("mode", i18n.Errorf(tViewOneOf, strings.Join(readmodel.ViewModes, ", "), termsafe.String(v.Mode)))
	}
	if v.Status != "" && !slices.Contains(readmodel.ViewStatuses, v.Status) {
		return bad("status", i18n.Errorf(tViewOneOf, strings.Join(readmodel.ViewStatuses, ", "), termsafe.String(v.Status)))
	}
	if v.Where != "" && !slices.Contains(readmodel.ViewWheres, v.Where) {
		return bad("where", i18n.Errorf(tViewOneOf, strings.Join(readmodel.ViewWheres, ", "), termsafe.String(v.Where)))
	}
	for _, l := range []struct {
		key string
		vs  []string
	}{{"tags", v.Tags}, {"fields", v.Fields}, {"assignees", v.Assignees}, {"tag_match", []string{v.TagMatch}}, {"group_by", []string{v.GroupBy}}} {
		for _, s := range l.vs {
			if unsafe(s) {
				return bad(l.key, i18n.Errorf(tViewControl))
			}
		}
	}
	spec := readmodel.FilterSpec{Tags: v.Tags, TagMatch: v.TagMatch, Fields: v.Fields, Assignees: v.Assignees}
	if err := spec.CheckSize(); err != nil {
		return viewFilterError(v, err)
	}
	if err := spec.Normalize().CheckShape(); err != nil {
		return viewFilterError(v, err)
	}
	if err := readmodel.CheckAsanaAssignees(spec.Assignees); err != nil { // (a view is of an Asana project)
		return viewFilterError(v, err)
	}
	if err := CheckStoredGroupBy(v.GroupBy); err != nil {
		return bad("group_by", err)
	}
	return nil
}

// checkViewColumns checks a view's columns (design-views.md 2.1): at most MaxViewColumns
// (MaxViewColumnFields fields), each at most MaxViewColumnLen bytes, without control
// characters (unsafe), one of readmodel.ViewColumnWords or "field:" and a name or gid
// (not empty, no spaces around), "none" alone, none twice. A value an error repeats is
// cut to maxViewWhereEcho bytes, its control characters removed.
func checkViewColumns(cols []string, unsafe func(string) bool) error {
	fields := 0
	for _, c := range cols {
		if strings.HasPrefix(c, viewColumnField) {
			fields++
		}
	}
	if len(cols) > MaxViewColumns || fields > MaxViewColumnFields {
		return i18n.Errorf(tViewColumnsMany, MaxViewColumns, MaxViewColumnFields)
	}
	for i, c := range cols {
		switch {
		case len(c) > MaxViewColumnLen:
			return i18n.Errorf(tViewColumnLong, MaxViewColumnLen)
		case viewTextUnsafe(c, unsafe, true):
			return i18n.Errorf(tViewControl)
		case !viewColumnForm(c):
			return i18n.Errorf(tViewColumnForm, echoViewColumn(c))
		case c == viewColumnNone && len(cols) > 1:
			return i18n.Errorf(tViewColumnNone)
		case slices.Contains(cols[:i], c):
			return i18n.Errorf(tViewColumnTwice, echoViewColumn(c))
		}
	}
	return nil
}

// isFormatRune reports whether r is an invisible format character (Unicode Cf: zero-width
// space and joiners, BOM, ...), which termsafe lets through and a view's name or column has
// no use for outside an emoji.
func isFormatRune(r rune) bool { return unicode.Is(unicode.Cf, r) }

// The runes of an emoji that are invisible on their own (Issue #276).
const (
	emojiZWJ  = rune(0x200d) // joins two symbols (a family, a profession)
	emojiVS16 = rune(0xfe0f) // the emoji form of the symbol before
)

// viewTextUnsafe reports whether s (a view's name or column) has control characters
// (unsafe: the tag characters too, even in a flag, which would hide text that reaches an
// agent as it is and make flags look the same on the screens) or, with invisible,
// invisible format characters (isFormatRune) but a U+200D of an emoji: after a symbol (or
// U+FE0F) and before a symbol. A U+200D at the start or the end or two in a row is refused
// (Issue #276).
func viewTextUnsafe(s string, unsafe func(string) bool, invisible bool) bool {
	if unsafe(s) {
		return true
	}
	if !invisible {
		return false
	}
	rs := []rune(s)
	for i, r := range rs {
		if !isFormatRune(r) {
			continue
		}
		if r == emojiZWJ && i > 0 && i+1 < len(rs) &&
			(isEmojiSymbol(rs[i-1]) || rs[i-1] == emojiVS16) && unicode.Is(unicode.So, rs[i+1]) {
			continue
		}
		return true
	}
	return false
}

// isEmojiSymbol reports whether r is a symbol (So) or a modifier symbol (Sk: the skin
// tones), which a U+200D may follow.
func isEmojiSymbol(r rune) bool { return unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r) }

// viewColumnForm reports whether c is one of readmodel.ViewColumnWords or "field:" and a
// name or gid that is not empty and has no spaces around.
func viewColumnForm(c string) bool {
	if slices.Contains(readmodel.ViewColumnWords, c) {
		return true
	}
	name, ok := strings.CutPrefix(c, viewColumnField)
	return ok && name != "" && strings.TrimSpace(name) == name
}

// echoViewColumn is c as an error repeats it: at most maxViewWhereEcho bytes, without
// control characters.
func echoViewColumn(c string) string {
	return termsafe.String(cutBytes(c, maxViewWhereEcho))
}

// parseViewColumns is cols (the CLI's --column, MCP's columns) as ValidateView takes them:
// each without spaces around, its word ("assignee", "due", "tags", "none") and "field:"
// in lower case (ASCII); nil for none. The rest is checked by ValidateView.
func parseViewColumns(cols []string) []string {
	if len(cols) == 0 {
		return nil
	}
	out := make([]string, len(cols))
	for i, c := range cols {
		c = strings.TrimSpace(c)
		low := asciiFold(c)
		switch {
		case slices.Contains(readmodel.ViewColumnWords, low):
			c = low
		case strings.HasPrefix(low, viewColumnField):
			c = viewColumnField + c[len(viewColumnField):]
		}
		out[i] = c
	}
	return out
}

// viewColumnGIDs are cols (checked by ValidateView) with each "field:<name or gid>" as
// "field:<gid>" of project's fields (CardFieldChoices): the gid, else the one field of the
// name (ASCII case ignored). A name of several fields is an error naming their gids; a
// project whose fields are not known cannot have field columns; a field named twice (by
// its name and its gid) is an error.
func (q Query) viewColumnGIDs(ctx context.Context, project string, cols []string) ([]string, error) {
	if !slices.ContainsFunc(cols, func(c string) bool { return strings.HasPrefix(c, viewColumnField) }) {
		return cols, nil
	}
	choices, state, err := q.CardFieldChoices(ctx, project)
	if err != nil {
		return nil, err
	}
	if state != CardFieldsListed {
		return nil, i18n.Errorf(tViewColumnNoFields)
	}
	out := make([]string, 0, len(cols))
	for _, c := range cols {
		name, ok := strings.CutPrefix(c, viewColumnField)
		if ok {
			var byGID bool
			var named []string
			for _, f := range choices {
				if f.ID == name {
					byGID = true
				} else if asciiFold(f.Name) == asciiFold(name) && !slices.Contains(named, f.ID) {
					named = append(named, f.ID)
				}
			}
			g := name
			if !byGID { // (the name is in an error cut, as ValidateView's errors)
				var err error
				if g, err = pickGID(cutBytes(name, maxViewWhereEcho), false, named); err != nil {
					return nil, err
				}
			}
			c = viewColumnField + g
		}
		if slices.Contains(out, c) {
			return nil, i18n.Errorf(tViewColumnTwice, echoViewColumn(c))
		}
		out = append(out, c)
	}
	return out, nil
}

// viewFilterError is err (of a FilterSpec's check) as a ViewError of views.toml's key.
func viewFilterError(v readmodel.SavedView, err error) error {
	field := ""
	if fe := (*readmodel.FilterError)(nil); errors.As(err, &fe) {
		switch fe.Field {
		case "tag":
			field = "tags"
		case "field":
			field = "fields"
		case "assignee":
			field = "assignees"
		default:
			field = fe.Field
		}
		err = fe.Err
	}
	return &ViewError{Project: v.Project, Name: v.Name, Field: field, Err: err}
}

// viewSize is about the size of v as views.toml holds it (its JSON: the same strings,
// escaped alike, with a few bytes less of keys).
func viewSize(v readmodel.SavedView) int {
	b, _ := json.Marshal(v)
	return len(b)
}

// deskViewGIDLen is the hex digits of a local project's gid after "desk:" (the store's
// newDeskGID).
const deskViewGIDLen = 16

// isDeskViewGID reports whether s is a local project's gid as a view keeps it (Issue #284
// design.md 1.2): "desk:" and exactly 16 lower-case hex digits, as the store makes them.
func isDeskViewGID(s string) bool {
	hex, ok := strings.CutPrefix(s, gid.DeskPrefix)
	if !ok || len(hex) != deskViewGIDLen {
		return false
	}
	for i := 0; i < len(hex); i++ {
		if c := hex[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// checkDeskView checks what a local project's view may not have (Issue #284 design.md 1.3,
// 2 章): no tags, tag_match, assignees, fields or group_by (a local project's tasks have
// none), where "" (both), "local" (its local tasks) or "asana" (the Asana tasks listed in
// it by reference, Issue #313; "all" is written as ""), columns "due" or "none" only. It
// returns the key (as views.toml names it) and the error. Hand-written defaults
// (tag_match = "any", assignees = ["any"]) are refused too.
func checkDeskView(v readmodel.SavedView) (string, error) {
	switch {
	case len(v.Tags) > 0:
		return "tags", i18n.Errorf(tViewDeskOnly)
	case v.TagMatch != "":
		return "tag_match", i18n.Errorf(tViewDeskOnly)
	case len(v.Assignees) > 0:
		return "assignees", i18n.Errorf(tViewDeskOnly)
	case len(v.Fields) > 0:
		return "fields", i18n.Errorf(tViewDeskOnly)
	case v.GroupBy != "":
		return "group_by", i18n.Errorf(tViewDeskOnly)
	case v.Where != "" && v.Where != "local" && v.Where != "asana": // (Issue #313: asana is its references)
		return "where", i18n.Errorf(tViewDeskWhere)
	}
	for _, c := range v.Columns {
		if c != "due" && c != viewColumnNone {
			return "columns", i18n.Errorf(tViewDeskOnly)
		}
	}
	return "", nil
}

// isNumericGID reports whether s is an Asana gid: digits only (at most 64 of them).
func isNumericGID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// CheckStoredGroupBy checks the form of a view's group_by without the cache (design.md
// 1.1): "" (sections), or one or two of "section", "assignee" and "field:<gid>" joined by
// ",", not the same twice; sections alone are "", not "section". Names of fields are not
// allowed (asagao writes gids; StoredGroupings would drop what it cannot read).
func CheckStoredGroupBy(raw string) error {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	if len(parts) > 2 || len(parts) == 1 && parts[0] == GroupBySectionName {
		return i18n.Errorf(tGroupByForm, termsafe.String(raw))
	}
	for _, p := range parts {
		switch {
		case p == GroupBySectionName, p == GroupByAssigneeName:
		case strings.HasPrefix(p, groupByFieldPrefix) && isNumericGID(strings.TrimPrefix(p, groupByFieldPrefix)):
		default:
			return i18n.Errorf(tGroupByForm, termsafe.String(raw))
		}
	}
	if len(parts) == 2 && parts[0] == parts[1] {
		return i18n.Errorf(tGroupByRepeat, termsafe.String(raw))
	}
	return nil
}

// ResolveView is in (from the CLI or MCP: names allowed) as it is saved (design.md 4 章):
// its project an Asana project of the cache or a local project of the store (by gid or
// name; a GitHub Project is ErrViewOnGitHub; a local project's view is resolveDeskView's,
// Issue #284), its tags, custom fields and people by gid ("me" stays
// "me"; "any" or "all" is everyone, no condition), checked as a task list checks them
// (Issue #240: an unknown tag is an error naming the near ones), and groupBy (the CLI's
// --group-by, MCP's group_by; in.GroupBy is not read) read as ParseGroupings reads it and
// kept as Groupings.Stored, and its where read as ParseWhere reads it (Issue #270: spaces
// and capitals allowed; github is not) and kept by its name, and its columns (Issue #271)
// read as parseViewColumns reads them, with fields by gid (viewColumnGIDs). The result is
// Compact and passes ValidateView.
func (q Query) ResolveView(ctx context.Context, in readmodel.SavedView, groupBy string) (readmodel.SavedView, error) {
	bad := func(field string, err error) error {
		return &ViewError{Project: in.Project, Name: in.Name, Field: field, Err: err}
	}
	in.GroupBy = ""
	w, err := parseViewWhere(in.Where) // before ValidateView, which takes the names only
	if err != nil {
		return in, bad("where", err)
	}
	in.Where = w
	if len(in.Columns) > MaxViewColumns { // before reading them or the cache
		return in, bad("columns", i18n.Errorf(tViewColumnsMany, MaxViewColumns, MaxViewColumnFields))
	}
	in.Columns = parseViewColumns(in.Columns)
	shape := in
	shape.Project = "0" // (the project is resolved below)
	if err := ValidateView(shape.Compact()); err != nil {
		if ve := (*ViewError)(nil); errors.As(err, &ve) {
			ve.Project = in.Project
		}
		return in, err
	}
	if isDesk(in.Project) && !isDeskViewGID(in.Project) { // (not looked for)
		return in, bad("project", i18n.Errorf(tViewProject))
	}
	pg, place, err := q.ResolveProjectAny(ctx, in.Project)
	if err != nil {
		return in, bad("project", err)
	}
	if place == gid.PlaceDesk {
		return q.resolveDeskView(ctx, in, pg, groupBy)
	}
	if place != gid.PlaceAsana || isGitHubID(pg) || isDesk(pg) {
		return in, bad("project", ErrViewOnGitHub)
	}
	out := in.Compact()
	out.Project = pg
	bad = func(field string, err error) error {
		return &ViewError{Project: pg, Name: in.Name, Field: field, Err: err}
	}

	// The tags and fields as a list checks them (their near names), everyone's tasks.
	spec := readmodel.FilterSpec{Project: pg, Tags: out.Tags, TagMatch: out.TagMatch, Fields: out.Fields, Assignees: []string{"any"}}
	if _, err := q.BuildFilter(ctx, spec, time.Now()); err != nil {
		return in, viewFilterError(out, err)
	}
	if out.Tags, err = q.viewTagGIDs(ctx, out.Tags); err != nil {
		return in, bad("tags", err)
	}
	if out.Fields, err = q.viewFieldGIDs(ctx, out.Fields); err != nil {
		return in, bad("fields", err)
	}
	if out.Assignees, err = q.viewAssigneeGIDs(ctx, out.Assignees); err != nil {
		return in, bad("assignees", err)
	}
	if strings.TrimSpace(groupBy) != "" {
		gs, err := q.Groupings(ctx, pg, groupBy)
		if err != nil {
			return in, bad("group_by", err)
		}
		out.GroupBy = gs.Stored()
	}
	if out.Columns, err = q.viewColumnGIDs(ctx, pg, out.Columns); err != nil {
		return in, bad("columns", err)
	}
	out = out.Compact()
	return out, ValidateView(out)
}

// resolveDeskView is ResolveView of in (its where and columns read, checked as ValidateView
// checks them) for local project pg (Issue #284 design.md 4 章): pg must be in the store
// and not sent to Asana (tViewDeskGone: so that no view is saved for a project that is
// not there), and in must not have what a local project's view cannot (checkDeskView, with
// groupBy as its group_by: a grouping given is refused, not dropped). where is kept
// ("local", "asana"; "all" is not written: both is what no where shows, Issue #313). No
// tag, field or person is looked for.
func (q Query) resolveDeskView(ctx context.Context, in readmodel.SavedView, pg, groupBy string) (readmodel.SavedView, error) {
	bad := func(field string, err error) error {
		return &ViewError{Project: pg, Name: in.Name, Field: field, Err: err}
	}
	if !isDeskViewGID(pg) {
		return in, bad("project", i18n.Errorf(tViewProject))
	}
	if err := q.checkDeskViewProject(ctx, pg); err != nil {
		return in, bad("project", err)
	}
	if in.Where == "all" { // both, as with none (Issue #313)
		in.Where = ""
	}
	check := in
	check.GroupBy = strings.TrimSpace(groupBy)
	if field, err := checkDeskView(check); err != nil {
		return in, bad(field, err)
	}
	out := in.Compact()
	out.Project = pg
	out = out.Compact()
	return out, ValidateView(out)
}

// checkDeskViewProject reports whether local project g can have a view saved: it is in
// the store and not sent to Asana (else tViewDeskGone; other errors as they are).
func (q Query) checkDeskViewProject(ctx context.Context, g string) error {
	if q.Desk == nil {
		return i18n.Errorf(tViewDeskGone)
	}
	p, err := q.Desk.DeskProject(ctx, g)
	switch {
	case errors.Is(err, readmodel.ErrNotFound):
		return i18n.Errorf(tViewDeskGone)
	case err != nil:
		return err
	case p.Sent:
		return i18n.Errorf(tViewDeskGone)
	}
	return nil
}

// viewTagGIDs are tags (gids or exact names, checked by BuildFilter) as gids. A name that
// several tags have is an error naming their gids.
func (q Query) viewTagGIDs(ctx context.Context, tags []string) ([]string, error) {
	if len(tags) == 0 {
		return nil, nil
	}
	all, err := q.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		var byGID bool
		var named []string
		for _, x := range all {
			if x.GID == t {
				byGID = true
			} else if x.Name == t {
				named = append(named, x.GID)
			}
		}
		g, err := pickGID(t, byGID, named)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, nil
}

// viewFieldGIDs are custom field filters ("name=value" or "name"; the name a gid or a name,
// ASCII case ignored, checked by BuildFilter) with the field's gid for its name.
func (q Query) viewFieldGIDs(ctx context.Context, fields []string) ([]string, error) {
	if len(fields) == 0 {
		return nil, nil
	}
	all, err := q.CustomFieldNames(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		name, value := readmodel.ParseFieldFilter(f)
		var byGID bool
		var named []string
		for _, x := range all {
			if x.GID == name {
				byGID = true
			} else if asciiFold(x.Name) == asciiFold(name) && !slices.Contains(named, x.GID) {
				named = append(named, x.GID)
			}
		}
		g, err := pickGID(name, byGID, named)
		if err != nil {
			return nil, err
		}
		if _, _, hasValue := strings.Cut(f, "="); hasValue {
			g += "=" + value
		}
		out = append(out, g)
	}
	return out, nil
}

// pickGID is arg when it is a gid (byGID), else the one gid of named.
func pickGID(arg string, byGID bool, named []string) (string, error) {
	switch {
	case byGID:
		return arg, nil
	case len(named) == 1:
		return named[0], nil
	case len(named) > 1:
		return "", i18n.Errorf(tViewAmbiguous, termsafe.String(arg), len(named), strings.Join(named, ", "))
	}
	return "", fmt.Errorf("%q: %w", termsafe.String(arg), readmodel.ErrNotFound)
}

// viewAssigneeGIDs are people (each "me", a gid or a name) as gids, "me" kept; "any" or
// "all" is everyone: none.
func (q Query) viewAssigneeGIDs(ctx context.Context, as []string) ([]string, error) {
	if readmodel.Everyone(as) {
		return nil, nil
	}
	var out []string
	for _, a := range as {
		g := a
		if a != "me" {
			var err error
			if g, err = q.ResolveUser(ctx, a); err != nil {
				return nil, err
			}
		}
		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out, nil
}

// GroupByArg is a view's group_by (as Groupings.Stored keeps it: "assignee,field:<gid>")
// as the CLI's --group-by and MCP's group_by take it ("assignee,<gid>"), for Groupings:
// a field that is gone, or no longer groups, is then an error, not sections.
func GroupByArg(stored string) string {
	if stored == "" {
		return ""
	}
	parts := strings.Split(stored, ",")
	for i, p := range parts {
		parts[i] = strings.TrimPrefix(p, groupByFieldPrefix)
	}
	return strings.Join(parts, ",")
}

// ViewProject is the gid of the project arg names, as the views keep it (design.md 4 章):
// digits and a local project's gid ("desk:" and 16 hex digits, Issue #284) are taken as
// they are (a project the cache or the store no longer has too, so that its views can be
// listed and removed); another "desk:" is tViewProject, not looked for; anything else is
// the Asana project of the cache or the local project of the store it names (Asana's
// first, as ResolveProjectAny; a GitHub Project is ErrViewOnGitHub).
func (q Query) ViewProject(ctx context.Context, arg string) (string, error) {
	if isNumericGID(arg) || isDeskViewGID(arg) {
		return arg, nil
	}
	if isDesk(arg) {
		return "", i18n.Errorf(tViewProject)
	}
	pg, place, err := q.ResolveProjectAny(ctx, arg)
	if err != nil {
		return "", err
	}
	switch {
	case place == gid.PlaceDesk && isDeskViewGID(pg):
		return pg, nil
	case place == gid.PlaceDesk:
		return "", i18n.Errorf(tViewProject)
	case place != gid.PlaceAsana || isGitHubID(pg) || isDesk(pg):
		return "", ErrViewOnGitHub
	}
	return pg, nil
}

// ViewSpec is the task list of project's (a gid or a name) view named name, on the day
// today (design.md 4 章): its filter (SavedView.Spec; the mode is not used), whose tasks
// it reads (ViewWhere) and its grouping as --group-by and group_by take it (GroupByArg;
// "" for a flat list).
func (q Query) ViewSpec(ctx context.Context, views Views, project, name string, today time.Time) (readmodel.FilterSpec, Where, string, error) {
	pg, err := q.ViewProject(ctx, project)
	if err != nil {
		return readmodel.FilterSpec{}, Where{}, "", err
	}
	v, err := views.Get(pg, name)
	if err != nil {
		return readmodel.FilterSpec{}, Where{}, "", err
	}
	return v.Spec(today), ViewWhere(v), GroupByArg(v.GroupBy), nil
}

// ViewWhere is whose tasks view v shows (Issue #270 design.md 4.5): Asana's and the
// local-only ones (WhereWritable) for no where or "all", the local-only ones for "local",
// Asana's for "asana". v has passed ValidateView.
func ViewWhere(v readmodel.SavedView) Where {
	switch v.Where {
	case "local":
		return WhereLocal
	case "asana":
		return WhereAsana
	}
	return WhereWritable
}

// parseViewWhere is s (the CLI's --where, MCP's where) as a view keeps it: read as
// ParseWhere reads it (spaces around and capitals allowed), "" for none, an error for
// github and the unknown (repeating at most maxViewWhereEcho bytes of s).
func parseViewWhere(s string) (string, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "" || slices.Contains(readmodel.ViewWheres, t) {
		return t, nil
	}
	return "", i18n.Errorf(tViewWhere, termsafe.String(cutBytes(s, maxViewWhereEcho)))
}

// ViewListing is a view as list_views and `views list` show it: views.toml's keys, the
// project's name (empty, and Missing, when the cache does not have the project) and its
// number among the project's views (1 for the first: the TUI's key). Local is a local
// project's view (Issue #284); Sent, with Missing, one of a local project sent to Asana.
type ViewListing struct {
	readmodel.SavedView
	ProjectName string `json:"project_name"`
	Missing     bool   `json:"missing,omitempty"`
	Local       bool   `json:"local,omitempty"`
	Sent        bool   `json:"sent,omitempty"`
	Number      int    `json:"number"`
}

// ListViews lists the views of project (a gid; "" for all), in the file's order, with
// their project's name from the cache, or from the store for a local project's (Missing,
// and Sent, when it was sent to Asana; Missing when the store does not have it or cannot
// be read: the list is not an error).
func (q Query) ListViews(ctx context.Context, views Views, project string) ([]ViewListing, error) {
	vs, err := views.List(project)
	if err != nil {
		return nil, err
	}
	out := make([]ViewListing, 0, len(vs))
	if len(vs) == 0 {
		return out, nil
	}
	ps, err := q.ListProjects(ctx, false)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(ps))
	for _, p := range ps {
		if !isDesk(p.GID) {
			names[p.GID] = p.Name
		}
	}
	// An archived project is not listed, but is in the cache: its name, not missing.
	missing, sent := map[string]bool{}, map[string]bool{}
	for _, v := range vs {
		if _, ok := names[v.Project]; ok || missing[v.Project] {
			continue
		}
		if isDeskViewGID(v.Project) {
			name, gone, wasSent := q.deskViewProjectName(ctx, v.Project)
			if gone {
				missing[v.Project], sent[v.Project] = true, wasSent
			} else {
				names[v.Project] = name
			}
			continue
		}
		o, err := q.ProjectOverview(ctx, v.Project)
		switch {
		case errors.Is(err, readmodel.ErrNotFound):
			missing[v.Project] = true
		case err != nil:
			return nil, err
		default:
			names[v.Project] = o.Name
		}
	}
	count := map[string]int{}
	for _, v := range vs {
		count[v.Project]++
		out = append(out, ViewListing{SavedView: v, ProjectName: names[v.Project], Missing: missing[v.Project],
			Local: isDeskViewGID(v.Project), Sent: sent[v.Project], Number: count[v.Project]})
	}
	return out, nil
}

// deskViewProjectName is the name of local project g for ListViews; gone when the store
// does not have it, cannot be read (or there is no store), or it was sent to Asana (sent).
func (q Query) deskViewProjectName(ctx context.Context, g string) (name string, gone, sent bool) {
	if q.Desk == nil {
		return "", true, false
	}
	p, err := q.Desk.DeskProject(ctx, g)
	switch {
	case err != nil:
		return "", true, false
	case p.Sent:
		return "", true, true
	}
	return p.Name, false, false
}

// asciiFold is s with ASCII letters in lower case, as SQLite's COLLATE NOCASE compares.
func asciiFold(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
