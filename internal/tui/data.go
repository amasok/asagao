package tui

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// queryRows loads the tasks for the list pane and groups them:
//   - search: one group with all hits (across every project)
//   - My Tasks: by due date (期限切れ / 今日 / 7日以内 / それ以降 / 期日なし)
//   - project: by section, in Asana's section order, or by what g says (grouping.go)
//
// found are the tasks Asana found for query (remotesearch.go): they are listed after the
// cache's matches, when they pass the filter.
func queryRows(ctx context.Context, l i18n.Lang, st *app.UseCases, sc scope, g grouping, query string, filter filterMode, tag string, field fieldFilter, now time.Time, found []string) ([]row, error) {
	f := readmodel.TaskFilter{Query: query, Tags: tagFilters(tag), Fields: field.matches()}
	today := now.Format(time.DateOnly)
	f.Completed = boolPtr(false)
	switch filter {
	case filterDueWeek:
		f.DueBefore = now.AddDate(0, 0, 7).Format(time.DateOnly)
	case filterOverdue:
		f.DueBefore = now.AddDate(0, 0, -1).Format(time.DateOnly)
	case filterCompleted:
		f.Completed = boolPtr(true)
	case filterAll:
		f.Completed = nil
	}

	if query != "" {
		if filter == filterOpen {
			f.Completed = nil // search includes completed tasks unless a filter says otherwise
		}
		// A search finds the local-only tasks too (marked ⌂ in the list), and the items of
		// GitHub's Projects of the settings (their Project after the name, ghprojects.go).
		tasks, err := st.Query().ListTasksWhere(ctx, app.TaskList{Filter: f, Where: app.SearchWhere})
		if err != nil {
			return nil, err
		}
		label := tSearchResults.F(l, len(tasks))
		if found != nil {
			if tasks, err = app.WithFound(ctx, st.Query(), f, tasks, found); err != nil {
				return nil, err
			}
			label = tSearchResultsAsana.F(l, len(tasks))
		}
		return group(tasks, []string{label}, func(readmodel.TaskSummary) int { return 0 }), nil
	}

	switch sc.kind {
	case scopeDeskActivity:
		return deskActivityRows(ctx, l, st)
	case scopeDeskProgress, scopeDeskMissing:
		return anchorRows(ctx, l, st, sc.kind == scopeDeskMissing, filter)
	case scopeInbox:
		return inboxRows(ctx, l, st, now, sc.notice)
	case scopeRecent:
		f.ModifiedAfter = app.RecentSince(now)
		f.SortByModified = true
		if filter == filterOpen {
			f.Completed = nil // recent changes include completions
		}
		tasks, err := st.Query().ListTasks(ctx, f)
		if err != nil {
			return nil, err
		}
		var labels []string
		index := map[string]int{}
		for _, t := range tasks {
			day := modifiedDay(l, t.ModifiedAt, now)
			if _, ok := index[day]; !ok {
				index[day] = len(labels)
				labels = append(labels, day)
			}
		}
		rows := groupKeyed(tasks, labels, labels, func(t readmodel.TaskSummary) int { return index[modifiedDay(l, t.ModifiedAt, now)] })
		if sc.notice != "" { // why this is shown instead of the inbox
			rows = append([]row{{header: sc.notice, note: true}}, rows...)
		}
		return rows, nil
	case scopeProject:
		if sc.gh != nil { // a Project of GitHub (ghprojects.go)
			return githubRows(ctx, l, st, sc, g, f)
		}
		f.ProjectGID = sc.project
		// An Asana project's tasks, then the local-only ones placed in it (Issue #151 段 2);
		// a local project's: the desk's.
		tasks, err := st.Query().ListTasksWhere(ctx, app.TaskList{Filter: f, Where: app.WhereWritable})
		if err != nil {
			return nil, err
		}
		groups, bucket := projectGroups(l, sc, g, tasks)
		names := make([]string, len(groups))
		keys := make([]string, len(groups))
		for i, gr := range groups {
			names[i], keys[i] = gr.Name, gr.Key
		}
		rows := groupKeyedKeep(tasks, names, keys, bucket, func(b int) bool { return groups[b].KeepList })
		color := map[string]string{}
		for _, gr := range groups {
			color[gr.Key] = gr.Color
		}
		for i := range rows {
			if rows[i].isHeader() {
				rows[i].color = color[rows[i].key]
			}
		}
		if !sc.fetched { // only the tasks cached otherwise (e.g. mine) are listed
			rows = append([]row{{header: unfetchedNote(l), note: true}}, rows...)
		}
		return rows, nil

	default: // My Tasks
		me, err := st.Query().MeGID(ctx)
		if err != nil {
			return nil, err
		}
		f.AssigneeGIDs = []string{me}
		tasks, err := st.Query().ListTasks(ctx, f)
		if err != nil {
			return nil, err
		}
		if filter == filterCompleted {
			return groupKeyed(tasks, []string{tFilterCompleted.In(l)}, []string{tFilterCompleted.In(i18n.Ja)},
				func(readmodel.TaskSummary) int { return 0 }), nil
		}
		// By the sections of My Tasks when they are known (as in Asana), else by due date.
		if secs, err := st.Sections(func() time.Time { return now }).MySections(ctx, ""); err == nil && len(secs) > 0 {
			return groupByMySection(l, tasks, secs), nil
		}
		week := now.AddDate(0, 0, 7).Format(time.DateOnly)
		// (the keys, which remember the groups collapsed, are the Japanese headers they were)
		dueGroups := []i18n.Text{tFilterOverdue, tGroupToday, tGroupWeek, tGroupLater, tDueNone}
		headers, keys := make([]string, len(dueGroups)), make([]string, len(dueGroups))
		for i, t := range dueGroups {
			headers[i], keys[i] = t.In(l), t.In(i18n.Ja)
		}
		return groupKeyed(tasks, headers, keys, func(t readmodel.TaskSummary) int {
			switch {
			case t.DueOn == "":
				return 4
			case t.DueOn < today && !t.Completed:
				return 0
			case t.DueOn == today:
				return 1
			case t.DueOn <= week:
				return 2
			}
			return 3
		}), nil
	}
}

// group buckets tasks (keeping their order) under headers, dropping empty groups.
func group(tasks []readmodel.TaskSummary, headers []string, bucket func(readmodel.TaskSummary) int) []row {
	return groupKeyed(tasks, headers, headers, bucket)
}

// groupKeyed is group with a stable key per header (section gid), used to remember
// which groups are collapsed.
func groupKeyed(tasks []readmodel.TaskSummary, headers, keys []string, bucket func(readmodel.TaskSummary) int) []row {
	return groupKeyedKeep(tasks, headers, keys, bucket, func(int) bool { return false })
}

// groupKeyedKeep is groupKeyed that keeps the empty groups keep says to keep.
func groupKeyedKeep(tasks []readmodel.TaskSummary, headers, keys []string, bucket func(readmodel.TaskSummary) int, keep func(b int) bool) []row {
	buckets := make([][]int, len(headers))
	for i, t := range tasks {
		b := bucket(t)
		buckets[b] = append(buckets[b], i)
	}
	var rows []row
	for b, idx := range buckets {
		if len(idx) == 0 && !keep(b) {
			continue
		}
		rows = append(rows, row{header: headers[b], key: keys[b], count: len(idx), empty: len(idx) == 0})
		for _, i := range idx {
			rows = append(rows, row{task: &tasks[i]})
		}
	}
	return rows
}

func boolPtr(b bool) *bool { return &b }

// modifiedDay labels a modification time in l: 今日 / 昨日 / 11/10(火).
func modifiedDay(l i18n.Lang, modifiedAt string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, modifiedAt)
	if err != nil {
		return tDayUnknown.In(l)
	}
	t = t.In(now.Location())
	switch d := t.Format(time.DateOnly); d {
	case now.Format(time.DateOnly):
		return tGroupToday.In(l)
	case now.AddDate(0, 0, -1).Format(time.DateOnly):
		return tDayYesterday.In(l)
	}
	return tDayWeekday.F(l, t.Format("1/2"), i18n.Weekday(l, t.Weekday()))
}

// groupByMySection groups my tasks by their section of My Tasks, in the list's order;
// tasks whose section is not known go last.
func groupByMySection(l i18n.Lang, tasks []readmodel.TaskSummary, secs []readmodel.SectionView) []row {
	names := make([]string, 0, len(secs)+1)
	keys := make([]string, 0, len(secs)+1)
	index := map[string]int{}
	for i, s := range secs {
		names = append(names, s.Name)
		keys = append(keys, "my:"+s.GID)
		index[s.GID] = i
	}
	other := len(names)
	names = append(names, tSectionUnknown.In(l))
	keys = append(keys, "my:other")
	return groupKeyed(tasks, names, keys, func(t readmodel.TaskSummary) int {
		if t.MySection != nil {
			if i, ok := index[t.MySection.GID]; ok {
				return i
			}
		}
		return other
	})
}
