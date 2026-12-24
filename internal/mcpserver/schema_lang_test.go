package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/i18n"
)

var tTestNoTask = i18n.New("タスクがありません: %w", "no such task: %w")

// The errors a tool returns are written in the server's language by addTool (#184);
// errors without a pair stay as they are.
func TestAddToolLocalizesErrors(t *testing.T) {
	for _, c := range []struct {
		name string
		lang i18n.Lang
		err  error
		want string
	}{
		{"English", i18n.En, i18n.Errorf(tTestNoTask, fs.ErrNotExist), "no such task: file does not exist"},
		{"Japanese", i18n.Ja, i18n.Errorf(tTestNoTask, fs.ErrNotExist), "タスクがありません: file does not exist"},
		{"plain error", i18n.En, errors.New("plain"), "plain"},
		{"plain wrapping a pair is not dug into", i18n.En, fmt.Errorf("outer: %w", i18n.Errorf(tTestNoTask, fs.ErrNotExist)), "outer: タスクがありません: file does not exist"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			s := &Server{Lang: c.lang}
			srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil)
			addTool(s, srv, readSpec("fail"), &mcp.Tool{}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
				return nil, nil, c.err
			})
			ct, st := mcp.NewInMemoryTransports()
			go func() { _ = srv.Run(ctx, st) }()
			cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(ctx, ct, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer cs.Close()
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "fail", Arguments: map[string]any{}})
			if err != nil {
				t.Fatal(err)
			}
			if got := toolError(res); got != c.want {
				t.Errorf("error = %q, want %q", got, c.want)
			}
		})
	}
}

// localize keeps the error underneath for errors.Is.
func TestLocalizeKeepsTheError(t *testing.T) {
	err := localize(i18n.En, i18n.Errorf(tTestNoTask, fs.ErrNotExist))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Error("errors.Is through the localized error failed")
	}
	if err.Error() != "no such task: file does not exist" {
		t.Errorf("Error() = %q", err.Error())
	}
	if localize(i18n.En, nil) != nil {
		t.Error("nil should stay nil")
	}
}
