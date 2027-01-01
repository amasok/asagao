package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/auth/tokenstore"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/xdg"
)

// loggedInPAT logs in with a PAT, with the files of this computer in folders of the test.
func loggedInPAT(t *testing.T, config string) (tokenstore.Store, string) {
	t.Helper()
	ts := authTestEnv(t, config)
	srv := fakeAsanaMe(t, map[string]string{"good-pat": "42"})
	if out, err := runAuthCLI(t, srv.URL, "good-pat\n", "auth", "login", "--pat"); err != nil {
		t.Fatalf("login: %v\n%s", err, out)
	}
	return ts, filepath.Join(xdg.DataDir(), "store.db")
}

// A logout deletes the conversations with the agent, as a reset does, and nothing else of
// the local data; it says what stays, in the language shown.
func TestAuthLogoutDeletesConversations(t *testing.T) {
	for lang, want := range map[string]string{
		"ja": "タスクのキャッシュ・添付・控え（backups/）は、このコンピューターに残っています",
		"en": "The cached tasks, the attachments and the backups (backups/) stay on this computer",
	} {
		t.Run(lang, func(t *testing.T) {
			ctx := context.Background()
			t.Setenv("ASAGAO_LANG", lang)
			t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
			ts, path := loggedInPAT(t, "")
			st, err := openStore(t, ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "残るタスク"}}); err != nil {
				t.Fatal(err)
			}
			if _, err := st.AddAgentChatTurn(ctx, readmodel.AgentChatTurnIn{Scope: "task", TargetGID: "t1", TargetName: "残るタスク",
				Agent: "claude", By: "cli", Question: "q", Answer: "a"}, time.Now()); err != nil {
				t.Fatal(err)
			}
			st.Close()

			out, err := runCLI(t, "auth", "logout")
			if err != nil || !strings.Contains(out, want) || !strings.Contains(out, "asagao reset") {
				t.Fatalf("logout: %v\n%s", err, out)
			}
			if _, err := ts.Load(ctx); !errors.Is(err, tokenstore.ErrNotFound) {
				t.Errorf("the token is left: %v", err)
			}
			if st, err = openStore(t, ctx, path); err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if chats, err := st.AgentChats(ctx, readmodel.AgentChatFilter{}); err != nil || len(chats) != 0 {
				t.Errorf("conversations left: %+v, %v", chats, err)
			}
			if d, err := st.GetTask(ctx, "t1"); err != nil || d == nil {
				t.Errorf("the cached task: %+v, %v", d, err)
			}
		})
	}
}

// With no local data, a logout makes none.
func TestAuthLogoutMakesNoStore(t *testing.T) {
	ts, path := loggedInPAT(t, "")
	_ = os.Remove(path) // (had the login made one)
	if out, err := runCLI(t, "auth", "logout"); err != nil {
		t.Fatalf("logout: %v\n%s", err, out)
	}
	if _, err := ts.Load(context.Background()); !errors.Is(err, tokenstore.ErrNotFound) {
		t.Errorf("the token is left: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the logout made a store: %v", err)
	}
}

// A store that cannot be opened does not keep the user logged in; that the conversations
// are left is said.
func TestAuthLogoutWithBrokenStore(t *testing.T) {
	ts, path := loggedInPAT(t, "")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("not a database\n", 400)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, err := runCLISplit(t, "auth", "logout")
	if err != nil || !strings.Contains(stderr, "エージェントとの会話と頼みごとを消せませんでした") || !strings.Contains(stderr, "asagao chat delete") {
		t.Fatalf("logout: %v\n%s", err, stderr)
	}
	if _, err := ts.Load(context.Background()); !errors.Is(err, tokenstore.ErrNotFound) {
		t.Errorf("the token is left: %v", err)
	}
}
