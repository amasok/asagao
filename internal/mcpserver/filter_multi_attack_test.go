package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// repeated is n copies of v.
func repeated(n int, v string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = v
	}
	return out
}

// distinct is n different values (of one letter and a number).
func distinct(n int, prefix string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = prefix + strings.Repeat("x", i+1)
	}
	return out
}

// Too long a list or value is refused before the cache is read (Issue #240): the store is
// closed after the connection is made, so a read would say the database is closed, and not
// the filter's own mistake. The error names the single key.
func TestFilterListSizeBeforeCacheAttack(t *testing.T) {
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st), Now: func() time.Time { return testNow }})
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("a", readmodel.MaxFilterValueLen+1)
	threeByte := strings.Repeat("あ", 342) // 1026 bytes, 342 runes
	for _, tc := range []struct {
		name string
		args map[string]any
		want string // the key the error names
	}{
		{"101 tags", map[string]any{"tags": repeated(101, "急ぎ")}, "tag"},
		{"101 empty tags", map[string]any{"tags": repeated(101, "")}, "tag"},
		{"tag and 100 tags", map[string]any{"tag": "a", "tags": repeated(100, "a")}, "tag"},
		{"101 fields", map[string]any{"fields": repeated(101, "優先度=高")}, "field"},
		{"101 empty fields", map[string]any{"fields": repeated(101, "")}, "field"},
		{"field and 100 fields", map[string]any{"field": "a", "fields": repeated(100, "a")}, "field"},
		{"101 assignees", map[string]any{"assignees": repeated(101, "me")}, "assignee"},
		{"101 empty assignees", map[string]any{"assignees": repeated(101, "")}, "assignee"},
		{"assignee and 100 assignees", map[string]any{"assignee": "me", "assignees": repeated(100, "me")}, "assignee"},
		{"a tag over 1KB", map[string]any{"tag": long}, "tag"},
		{"a tags value over 1KB", map[string]any{"tags": []string{"a", long}}, "tag"},
		{"a tag of 1026 bytes (342 runes)", map[string]any{"tags": []string{threeByte}}, "tag"},
		{"a field over 1KB", map[string]any{"field": long}, "field"},
		{"a fields value over 1KB", map[string]any{"fields": []string{long}}, "field"},
		{"an assignee over 1KB", map[string]any{"assignee": long}, "assignee"},
		{"an assignees value over 1KB", map[string]any{"assignees": []string{long}}, "assignee"},
		{"a tag_match over 1KB", map[string]any{"tag_match": long}, "tag_match"},
	} {
		for _, tool := range []string{"list_tasks", "search_tasks"} {
			args := map[string]any{"assignee": "any"}
			if tool == "search_tasks" {
				args["query"] = "の"
			}
			for k, v := range tc.args {
				args[k] = v
			}
			msg := toolError(call(t, cs, tool, args, nil))
			if msg == "" {
				t.Errorf("%s %s: no error", tool, tc.name)
				continue
			}
			if strings.Contains(msg, "closed") {
				t.Errorf("%s %s: the cache was read first: %s", tool, tc.name, msg)
			}
			if !strings.Contains(msg, tc.want) {
				t.Errorf("%s %s: %q does not name %s", tool, tc.name, msg, tc.want)
			}
			if len(msg) > 4096 {
				t.Errorf("%s %s: the error repeats the long value (%d bytes)", tool, tc.name, len(msg))
			}
		}
	}
}

// The limits are on their edge: 100 values in a list, 20 after merging, 1KB a value pass
// the size checks (what follows is the names', unknown here), one more does not.
func TestFilterListSizeEdgesAttack(t *testing.T) {
	cs := connectEn(t, multiFilterServer(t))
	long := strings.Repeat("a", readmodel.MaxFilterValueLen)
	for _, tc := range []struct {
		name    string
		args    map[string]any
		tooMany bool   // "20" in the error
		want    string // the error says (when not too many): an unknown name; "" for no error
	}{
		{"100 same tags merge to one", map[string]any{"tags": repeated(100, "急ぎ")}, false, ""},
		{"100 empty tags: no filter", map[string]any{"tags": repeated(100, "")}, false, ""},
		{"100 empty tags and one real", map[string]any{"tags": append(repeated(99, ""), "急ぎ")}, false, ""},
		{"20 distinct unknown tags: the names are checked", map[string]any{"tags": distinct(20, "t")}, false, "tag"},
		{"21 distinct tags", map[string]any{"tags": distinct(21, "t")}, true, "tag"},
		{"20 tags and 100 empties", map[string]any{"tags": append(distinct(20, "t"), repeated(80, "")...)}, false, "tag"},
		{"21 tags and 79 empties (100 in all)", map[string]any{"tags": append(distinct(21, "t"), repeated(79, "")...)}, true, "tag"},
		{"21 distinct fields", map[string]any{"fields": distinct(21, "f")}, true, "field"},
		{"21 pairs of one field", map[string]any{"fields": func() []string {
			var out []string
			for i := range 21 {
				out = append(out, "優先度="+strings.Repeat("v", i+1))
			}
			return out
		}()}, true, "field"},
		{"21 distinct assignees", map[string]any{"assignees": distinct(21, "u")}, true, "assignee"},
		{"a tag of exactly 1KB: the name is checked", map[string]any{"tag": long}, false, "tag"},
		{"100 values that differ only by the field's case merge", map[string]any{"fields": repeated(100, "優先度")}, false, ""},
	} {
		var out TasksOutput
		msg := toolError(call(t, cs, "list_tasks", mergeArgs(map[string]any{"assignee": "any"}, tc.args), &out))
		switch {
		case tc.tooMany:
			if !strings.Contains(msg, "20") || !strings.Contains(msg, tc.want) {
				t.Errorf("%s: %q", tc.name, msg)
			}
		case tc.want == "":
			if msg != "" {
				t.Errorf("%s: %q", tc.name, msg)
			}
		default:
			if msg == "" || strings.Contains(msg, "20") || !strings.Contains(msg, tc.want) {
				t.Errorf("%s: want the %s name's error, got %q", tc.name, tc.want, msg)
			}
		}
	}
}

func mergeArgs(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

// The same values written in the single argument and in the list are one condition, and a
// list of the same values or of empties neither narrows nor widens the answer.
func TestFilterListMergeAttack(t *testing.T) {
	cs := connectEn(t, multiFilterServer(t))
	for _, tc := range []struct {
		name string
		args map[string]any
		want []string
	}{
		{"a tag written twice", map[string]any{"tag": "急ぎ", "tags": []string{"急ぎ"}}, []string{"m1", "m2"}},
		{"a tag_match all with the same tag twice is the tag", map[string]any{"tags": []string{"急ぎ", "急ぎ"}, "tag_match": "all"}, []string{"m1", "m2"}},
		{"tag_match any is the default", map[string]any{"tags": []string{"急ぎ", "確認待ち"}, "tag_match": "any"}, []string{"m1", "m2", "m3"}},
		{"tag_match all with no tag", map[string]any{"tag_match": "all"}, []string{"m1", "m2", "m3"}},
		{"empty tags are no condition", map[string]any{"tags": []string{"", ""}}, []string{"m1", "m2", "m3"}},
		{"a tag by gid and by name is one tag", map[string]any{"tags": []string{"g1", "急ぎ"}, "tag_match": "all"}, []string{"m1", "m2"}},
		{"a field by case is one field", map[string]any{"fields": []string{"優先度=高", "優先度=高"}}, []string{"m1"}},
		{"a field by gid and by name: two fields, both needed", map[string]any{"fields": []string{"cf=高", "優先度=高"}}, []string{"m1"}},
		{"a field by gid and by name with different values: none", map[string]any{"fields": []string{"cf=高", "優先度=中"}}, nil},
		{"a field with any value and one of its values", map[string]any{"fields": []string{"優先度", "優先度=高"}}, []string{"m1", "m2", "m3"}},
		{"assignee me and assignees me", map[string]any{"assignee": "me", "assignees": []string{"me", "u2", "田中"}}, []string{"m1", "m2"}},
	} {
		var out TasksOutput
		args := mergeArgs(map[string]any{"assignee": "any"}, tc.args)
		if _, ok := tc.args["assignee"]; ok {
			args["assignee"] = tc.args["assignee"]
		}
		if res := call(t, cs, "list_tasks", args, &out); res.IsError {
			t.Errorf("%s: %s", tc.name, toolError(res))
			continue
		}
		if got := mOnly(gids(out.Tasks)); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The single argument comes first: of two unknown values, its name is the one the error says.
func TestFilterSingleFirstInErrorAttack(t *testing.T) {
	cs := connectEn(t, multiFilterServer(t))
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"tag": "firstbad", "tags": []string{"secondbad"}}, "firstbad"},
		{map[string]any{"assignee": "firstbad", "assignees": []string{"secondbad"}}, "firstbad"},
		{map[string]any{"field": "firstbad=1", "fields": []string{"secondbad=1"}}, "firstbad"},
	} {
		msg := toolError(call(t, cs, "list_tasks", tc.args, nil))
		if !strings.Contains(msg, tc.want) || strings.Contains(msg, "secondbad") {
			t.Errorf("%v: %q", tc.args, msg)
		}
	}
}

// "any" (everyone) is the default of search_tasks and of an assignees that is only empty,
// and cannot be with another person, in either argument.
func TestFilterAssigneesAnyMixedAttack(t *testing.T) {
	cs := connectEn(t, multiFilterServer(t))
	for _, args := range []map[string]any{
		{"assignees": []string{"any", "田中"}},
		{"assignees": []string{"田中", "any"}},
		{"assignee": "田中", "assignees": []string{"any"}},
		{"assignees": []string{"all", "me"}},
		{"assignees": []string{"none", "any"}},
		{"assignee": "none", "assignees": []string{"any"}},
	} {
		if msg := toolError(call(t, cs, "list_tasks", args, nil)); msg == "" || !strings.Contains(msg, "assignee") {
			t.Errorf("%v: %q", args, msg)
		}
	}
	var out TasksOutput
	call(t, cs, "list_tasks", map[string]any{"assignees": []string{"any", "any"}}, &out)
	if got := mOnly(gids(out.Tasks)); !slices.Equal(got, []string{"m1", "m2", "m3"}) {
		t.Errorf("any twice: %v", got)
	}
	call(t, cs, "search_tasks", map[string]any{"query": "の", "assignees": []string{"", ""}}, &out)
	if got := mOnly(gids(out.Tasks)); !slices.Equal(got, []string{"m1", "m2", "m3"}) {
		t.Errorf("search with empty assignees: %v", got)
	}
}

// A saved search with the list keys, run and listed: its lists are the file's keys as they
// are; a single and a list key are one condition; too many values are an error before the
// cache is read, naming the single key.
func TestSavedSearchListKeysAttack(t *testing.T) {
	f := searchFile(t,
		readmodel.SavedSearch{Name: "両方", Tags: []string{"急ぎ", "確認待ち"}, TagMatch: "all", Assignees: []string{"me", "田中"}},
		readmodel.SavedSearch{Name: "合わせる", Tag: "急ぎ", Tags: []string{"確認待ち"}, TagMatch: "all", Assignee: "any"},
		readmodel.SavedSearch{Name: "項目", Fields: []string{"優先度=高", "優先度=低"}, Assignee: "any"},
		readmodel.SavedSearch{Name: "空だけ", Tags: []string{""}, Assignee: "any"},
	)
	srv := multiFilterServer(t)
	srv.Searches = f
	cs := connectEn(t, srv)

	var list SavedSearchesOutput
	if res := call(t, cs, "list_saved_searches", nil, &list); res.IsError {
		// the file's own check may refuse the bad ones: then no tool can list them, and
		// the good ones have to be tested without them below
		t.Logf("list_saved_searches: %s", toolError(res))
	} else {
		for _, x := range list.Searches {
			if x.Name == "両方" && (!slices.Equal(x.Tags, []string{"急ぎ", "確認待ち"}) || x.TagMatch != "all" || !slices.Equal(x.Assignees, []string{"me", "田中"})) {
				t.Errorf("listed: %+v", x)
			}
		}
	}

	for _, tc := range []struct {
		name string
		want []string
		err  string
	}{
		{"両方", []string{"m2"}, ""}, // (me or 田中) and both tags: 田中's m2
		{"合わせる", []string{"m2"}, ""},
		{"項目", []string{"m1", "m3"}, ""},
		{"空だけ", []string{"m1", "m2", "m3"}, ""},
	} {
		var out RunSavedSearchOutput
		res := call(t, cs, "run_saved_search", map[string]any{"name": tc.name}, &out)
		msg := toolError(res)
		if tc.err != "" {
			if msg == "" || !strings.Contains(msg, tc.err) {
				t.Errorf("run %s: want an error naming %s, got %q", tc.name, tc.err, msg)
			}
			continue
		}
		if msg != "" {
			t.Errorf("run %s: %s", tc.name, msg)
			continue
		}
		if got := mOnly(gids(out.Tasks)); !slices.Equal(got, tc.want) {
			t.Errorf("run %s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A bad saved search (one file each, as a bad one fails the whole file) is an error naming
// the single key, from both tools.
func TestSavedSearchBadListKeysAttack(t *testing.T) {
	for _, tc := range []struct {
		x    readmodel.SavedSearch
		want string
	}{
		{readmodel.SavedSearch{Name: "x", Tags: distinct(21, "t")}, "tag"},
		{readmodel.SavedSearch{Name: "x", Tag: "a", Tags: distinct(20, "t")}, "tag"},
		{readmodel.SavedSearch{Name: "x", Fields: repeated(101, "優先度")}, "field"},
		{readmodel.SavedSearch{Name: "x", Assignees: []string{"any", "me"}}, "assignee"},
		{readmodel.SavedSearch{Name: "x", Assignee: "any", Assignees: []string{"me"}}, "assignee"},
		{readmodel.SavedSearch{Name: "x", Tags: []string{"急ぎ"}, TagMatch: "both"}, "tag_match"},
	} {
		srv := multiFilterServer(t)
		srv.Searches = searchFile(t, tc.x)
		cs := connectEn(t, srv)
		for _, tool := range []struct {
			name string
			args map[string]any
		}{{"list_saved_searches", nil}, {"run_saved_search", map[string]any{"name": "x"}}} {
			if msg := toolError(call(t, cs, tool.name, tool.args, nil)); !strings.Contains(msg, tc.want) {
				t.Errorf("%s %+v: %q does not name %s", tool.name, tc.x, msg, tc.want)
			}
		}
	}
}

// A saved search too long is refused before the cache is read, whichever tool runs it.
func TestSavedSearchSizeBeforeCacheAttack(t *testing.T) {
	st := seed(t)
	f := searchFile(t,
		readmodel.SavedSearch{Name: "多い", Assignees: repeated(101, "")},
		readmodel.SavedSearch{Name: "長い", Tags: []string{strings.Repeat("a", readmodel.MaxFilterValueLen+1)}},
	)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st), Searches: f, Now: func() time.Time { return testNow }})
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"多い", "長い"} {
		msg := toolError(call(t, cs, "run_saved_search", map[string]any{"name": name}, nil))
		if msg == "" || strings.Contains(msg, "closed") {
			t.Errorf("%s: %q", name, msg)
		}
	}
}

// Local-only tasks have their own assignee (me, agent or none; Issue #296) and no tag: a
// person or a tag leaves none, as a single one did; me lists the user's.
func TestFilterListLocalAssigneesAndTagsAttack(t *testing.T) {
	s, st := projectsServer(t, &ghProvider{})
	cs := connectEn(t, s)
	newDeskTask(t, st, "手元の一")
	newDeskTask(t, st, "手元の二")
	shown := func(args map[string]any) []string {
		var out TasksOutput
		if res := call(t, cs, "list_tasks", mergeArgs(map[string]any{"where": "local"}, args), fresh(&out)); res.IsError {
			t.Fatalf("%v: %s", args, toolError(res))
		}
		var got []string
		for _, tk := range out.Tasks {
			got = append(got, tk.Name)
		}
		slices.Sort(got)
		return got
	}
	both := []string{"手元の一", "手元の二"}
	if got := shown(nil); !slices.Equal(got, both) {
		t.Fatalf("where local: %v", got)
	}
	// both were made in the TUI: the user's (me)
	for _, args := range []map[string]any{
		{"assignees": []string{"me"}},
		{"assignees": []string{"me", "u2"}},
		{"assignee": "me", "assignees": []string{"u2"}},
		{"assignees": []string{"me", "agent", "none"}},
	} {
		if got := shown(args); !slices.Equal(got, both) {
			t.Errorf("where local %v: %v", args, got)
		}
	}
	for _, args := range []map[string]any{
		{"assignees": []string{"u2"}},
		{"assignee": "agent"},
		{"assignees": []string{"none", "agent"}},
		{"tags": []string{"日用品"}},
		{"tags": []string{"日用品", "日用品"}, "tag_match": "all"},
		{"tag": "日用品", "tags": []string{"日用品"}},
	} {
		if got := shown(args); len(got) != 0 {
			t.Errorf("where local %v: %v", args, got)
		}
	}
	// "any" and empties are no condition on the assignee
	for _, args := range []map[string]any{
		{"assignees": []string{"any"}},
		{"assignees": []string{"", ""}},
		{"tags": []string{"", ""}},
		{"tag_match": "all"},
	} {
		if got := shown(args); !slices.Equal(got, both) {
			t.Errorf("where local %v: %v", args, got)
		}
	}
}

// GitHub's items with assignees and the filters they cannot take.
func TestFilterListGitHubAssigneesAttack(t *testing.T) {
	s, st := projectsServer(t, &ghProvider{})
	if err := st.UpsertUsers(context.Background(), []asana.User{{GID: "u2", Name: "田中"}, {GID: "u3", Name: "佐藤"}}); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, s)
	items := func(args map[string]any) ([]string, string) {
		var out TasksOutput
		if res := call(t, cs, "list_tasks", mergeArgs(map[string]any{"where": "github"}, args), fresh(&out)); res.IsError {
			t.Fatalf("%v: %s", args, toolError(res))
		}
		return gids(out.Tasks), out.Note
	}
	for _, tc := range []struct {
		name      string
		args      map[string]any
		want      []string
		noteWords []string // the note says (empty: no note about a filter)
	}{
		{"me alone", map[string]any{"assignees": []string{"me"}}, []string{"gh:PVTI_1"}, nil},
		{"me among others", map[string]any{"assignees": []string{"u2", "me"}}, []string{"gh:PVTI_1"}, nil},
		{"me by gid among others", map[string]any{"assignee": "u2", "assignees": []string{"me"}}, []string{"gh:PVTI_1"}, nil},
		{"me written twice", map[string]any{"assignees": []string{"me", "me"}}, []string{"gh:PVTI_1"}, nil},
		{"others only", map[string]any{"assignees": []string{"u2", "u3"}}, nil, []string{"assignee"}},
		{"others only, one of each argument", map[string]any{"assignee": "u2", "assignees": []string{"u3"}}, nil, []string{"assignee"}},
		{"a tag besides me", map[string]any{"assignees": []string{"me", "u2"}, "tags": []string{"日用品", "日用品"}}, nil, []string{"tag"}},
	} {
		got, note := items(tc.args)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
		for _, w := range tc.noteWords {
			if !strings.Contains(note, w) {
				t.Errorf("%s: note %q lacks %q", tc.name, note, w)
			}
		}
		if len(tc.noteWords) == 0 && strings.Contains(note, "cannot apply") {
			t.Errorf("%s: a note on me: %q", tc.name, note)
		}
	}
	// where all: Asana's tasks of me or 田中 stay with my items, the others' items do not
	var out TasksOutput
	call(t, cs, "list_tasks", map[string]any{"where": "all", "assignees": []string{"me", "u2"}}, fresh(&out))
	var gh, asana []string
	for _, tk := range out.Tasks {
		if tk.GitHub != nil {
			gh = append(gh, tk.GID)
		} else {
			asana = append(asana, tk.GID)
		}
	}
	if !slices.Equal(gh, []string{"gh:PVTI_1"}) {
		t.Errorf("where all, me and u2: items %v", gh)
	}
	for _, g := range asana {
		if strings.HasPrefix(g, "gh:") {
			t.Errorf("an item without a github key: %s", g)
		}
	}
	// where all with only others': the Asana tasks stay, no item, and the note names the assignee
	call(t, cs, "list_tasks", map[string]any{"where": "all", "assignees": []string{"u2", "u3"}}, fresh(&out))
	for _, tk := range out.Tasks {
		if tk.GitHub != nil {
			t.Errorf("another's item: %s", tk.GID)
		}
	}
	if !strings.Contains(out.Note, "assignee") {
		t.Errorf("note %q", out.Note)
	}
	// the default assignee (me) over several tags: the tags cannot apply to items
	call(t, cs, "list_tasks", map[string]any{"where": "all", "tags": []string{"日用品", "日用品"}}, fresh(&out))
	if !strings.Contains(out.Note, "tag") {
		t.Errorf("tags: note %q", out.Note)
	}
	// search_tasks takes the lists too, and the items of me stay
	var found TasksOutput
	call(t, cs, "search_tasks", map[string]any{"query": "Projects", "where": "github", "assignees": []string{"me", "u2"}}, fresh(&found))
	if !slices.Equal(gids(found.Tasks), []string{"gh:PVTI_1"}) {
		t.Errorf("search_tasks: %v", gids(found.Tasks))
	}
}

// list_saved_searches shows the file's keys, and a saved search written by searches save
// for one value is the single key (no tags key to confuse an older reader).
func TestSavedSearchSingleKeyListedAttack(t *testing.T) {
	f := config.SearchFile{Path: t.TempDir() + "/searches.toml"}
	if err := f.SaveSearches([]readmodel.SavedSearch{{Name: "一つ", Tag: "急ぎ", Assignee: "me"}}); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seed(t)), Searches: f})
	var raw map[string]any
	call(t, cs, "list_saved_searches", nil, &raw)
	one := raw["searches"].([]any)[0].(map[string]any)
	for _, k := range []string{"tags", "fields", "assignees", "tag_match"} {
		if _, ok := one[k]; ok {
			t.Errorf("a %s key for a single value: %v", k, one)
		}
	}
	if one["tag"] != "急ぎ" || one["assignee"] != "me" {
		t.Errorf("single keys: %v", one)
	}
}
