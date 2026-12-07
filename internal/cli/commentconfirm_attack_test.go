package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
)

// Attacks on comment add/edit/delete's --dry-run and --confirm (Issue #191).

func TestAttackCommentEditDeleteConfirm(t *testing.T) {
	path := fieldsCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceStories(context.Background(), "t1", []asana.Story{
		{GID: "c-me", Type: "comment", Text: "自分", CreatedBy: &asana.Ref{GID: "me"}},
		{GID: "c-other", Type: "comment", Text: "人", CreatedBy: &asana.Ref{GID: "u2"}},
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	st.Close()
	before := storeState(t, path)

	// someone else's comment: no dry run, with or without --yes
	for _, args := range [][]string{
		{"comment", "edit", "c-other", "x", "--dry-run"},
		{"comment", "delete", "c-other", "--dry-run"},
		{"comment", "delete", "c-other", "--dry-run", "--json"},
		{"comment", "edit", "c-other", "x", "--confirm", "0123456789abcdef0123"},
		{"comment", "delete", "c-other", "--yes", "--confirm", "0123456789abcdef0123"},
		{"comment", "add", "gh:PVTI_x", "x", "--dry-run"},
		{"comment", "edit", "c-me", "x", "--dry-run", "--confirm", "0123456789abcdef0123"},
		{"comment", "edit", "c-me", "x", "--confirm", ""},
		{"comment", "delete", "c-me", "--yes", "--confirm", ""},
		{"comment", "delete", "c-me", "--yes", "--confirm", "   "},
		{"comment", "add", "t1", strings.Repeat("あ", 200000), "--dry-run"},
	} {
		if _, _, err := runCLISplit(t, args...); err == nil {
			t.Errorf("%v went through", args)
		}
	}
	if storeState(t, path) != before {
		t.Fatal("a refusal changed the store")
	}

	out, _, err := runCLISplit(t, "comment", "delete", "c-me", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	m := tokenRE.FindStringSubmatch(out)
	if m == nil || !strings.Contains(out, "消す本文:") {
		t.Fatalf("delete dry run:\n%s", out)
	}
	// --confirm alone is not --yes
	_, _, err = runCLISplit(t, "comment", "delete", "c-me", "--confirm", m[1])
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("delete --confirm without --yes: %v", err)
	}
	if storeState(t, path) != before {
		t.Fatal("delete without --yes changed the store")
	}
	// an edit's token does not delete
	eo, _, err := runCLISplit(t, "comment", "edit", "c-me", "直す", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	em := tokenRE.FindStringSubmatch(eo)
	if em == nil || em[1] == m[1] {
		t.Fatalf("edit token %v, delete token %v", em, m)
	}
	if _, _, err := runCLISplit(t, "comment", "delete", "c-me", "--yes", "--confirm", em[1]); err == nil {
		t.Error("an edit's token deleted")
	}
	if _, _, err := runCLISplit(t, "comment", "edit", "c-me", "別", "--confirm", em[1]); err == nil {
		t.Error("an edit's token wrote another text")
	}
	if storeState(t, path) != before {
		t.Fatal("a wrong token changed the store")
	}
	// the right ones write, once
	if _, _, err := runCLISplit(t, "comment", "delete", "c-me", "--yes", "--confirm", m[1]); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLISplit(t, "comment", "delete", "c-me", "--yes", "--confirm", m[1]); err == nil {
		t.Error("the same delete token went through twice")
	}
	if _, _, err := runCLISplit(t, "comment", "edit", "c-me", "直す", "--confirm", em[1]); err == nil {
		t.Error("edit of a deleted comment with a token went through")
	}
}
