package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Searching Asana as well as the cache (Issue #36): space g, with a search typed. What
// Asana finds is cached and listed after the cache's matches, as long as the search stays
// the same.

// remoteFound is what Asana found for one search.
type remoteFound struct {
	query  string
	gids   []string
	byName bool // typeahead: the workspace's plan lacks the search API
}

// remoteSearchMsg is the answer of a search in Asana.
type remoteSearchMsg struct {
	query string
	res   readmodel.RemoteSearchResult
	err   error
}

// remoteTimeout bounds a search in Asana, and nameTimeout a name lookup (a quick add waits
// for it).
const (
	remoteTimeout = 30 * time.Second
	nameTimeout   = 10 * time.Second
)

// searchCompleted is which tasks a search lists with the filter: like the cache's search
// (queryRows), completed ones too unless the filter says otherwise.
func searchCompleted(filter filterMode) *bool {
	switch filter {
	case filterOpen, filterAll:
		return nil
	case filterCompleted:
		return boolPtr(true)
	}
	return boolPtr(false)
}

// searchAsana searches Asana for the current search.
func (m *Model) searchAsana() tea.Cmd {
	if m.search.query == "" {
		m.status = tRemoteNeedQuery.In(m.lang)
		return nil
	}
	if m.shownWhere() == whereLocal { // Asana's finds would not be shown (Issue #270)
		m.status = tRemoteLocalOnly.F(m.lang, m.actionKey("filter"))
		return nil
	}
	if m.asana() == nil && m.deps.Remote.NeverConnects() {
		m.status = tRemoteOffline.In(m.lang)
		return nil
	}
	query, completed := m.search.query, searchCompleted(m.list.filter)
	asana := m.deps.Remote.Asana() // connects when not online yet
	m.status = tRemoteSearching.F(m.lang, termsafe.String(query))
	return m.background(func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, remoteTimeout)
		defer cancel()
		msg := remoteSearchMsg{query: query}
		msg.res, msg.err = asana.SearchTasks(ctx, query, completed, app.RemoteSearchLimit)
		return msg
	})
}

func (m *Model) remoteSearchDone(msg remoteSearchMsg) tea.Cmd {
	if msg.query != m.search.query {
		// The search changed meanwhile: a late answer must not replace what Asana found
		// for the current search, nor its status (the found tasks are cached anyway).
		return nil
	}
	if msg.err != nil {
		m.status = tRemoteFailed.F(m.lang, termsafe.String(i18n.Message(m.lang, msg.err)))
		return nil
	}
	m.search.remote = remoteFound{query: msg.query, gids: msg.res.GIDs, byName: msg.res.ByName}
	m.status = tRemoteFound.N(m.lang, len(msg.res.GIDs), len(msg.res.GIDs))
	if msg.res.ByName {
		m.status += tRemoteTypeahead.In(m.lang)
	}
	return m.loadTasks()
}

// foundFor returns what Asana found for query (nil when it was not searched for it).
func (r remoteFound) foundFor(query string) []string {
	if query == "" || r.query != query {
		return nil
	}
	return r.gids
}

// nameFinder looks names the cache lacks up in Asana for quick add (nil: offline).
func (m *Model) nameFinder() app.NameFinder {
	a := m.asana()
	if a == nil {
		return nil // no connection must not become a non-nil NameFinder
	}
	return timedFinder{a}
}

// timedFinder bounds each lookup with nameTimeout.
type timedFinder struct{ s app.NameFinder }

func (f timedFinder) FindUsers(ctx context.Context, q string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, nameTimeout)
	defer cancel()
	return f.s.FindUsers(ctx, q)
}

func (f timedFinder) FindTags(ctx context.Context, q string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, nameTimeout)
	defer cancel()
	return f.s.FindTags(ctx, q)
}
