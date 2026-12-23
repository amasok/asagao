package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/store"
)

// watcherID is the id of the made-up watcher (never shown).
const watcherID = "w:00000000000000000000000000000001"

// marker is the file next to the store db that says demodata made it, that one only.
func marker(db string) string { return db + ".demodata" }

// watch is an agent that watches asagao for d, on the store demodata made at path: it says
// it is there as an MCP server that waits does, and never takes a request. It refuses any
// other store, so that it cannot touch a real one.
func watch(ctx context.Context, path string, d time.Duration) error {
	for _, p := range []string{marker(path), path} { // (Open would make a store that is not there)
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("%s is not a store made by demodata", path)
		}
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return err
	}
	defer st.Close()
	now := time.Now()
	if err := startWatching(ctx, st, now); err != nil {
		return err
	}
	for end := now.Add(d); time.Now().Before(end); {
		time.Sleep(min(agentwatch.BeatEvery, time.Until(end)))
		if err := st.BeatWatcher(ctx, watcherID, 1, true, time.Now()); err != nil {
			return err
		}
	}
	return st.EndWatcher(ctx, watcherID, time.Now())
}

// startWatching records the watcher as watching since 3 minutes before now.
func startWatching(ctx context.Context, st *store.Store, now time.Time) error {
	w := agentwatch.Watcher{ID: watcherID, By: agent, Lane: "web", Folder: "website", Takes: true, Via: agentwatch.ViaMCP}
	for ago := 3 * time.Minute; ago >= 0; ago -= agentwatch.BeatEvery {
		if err := st.PutWatcher(ctx, w, now.Add(-ago)); err != nil {
			return err
		}
	}
	return nil
}
