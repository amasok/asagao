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

var (
	tAtkTwo   = i18n.New("%w と %w", "%w and %w")
	tAtkPlain = i18n.New("失敗しました", "it failed")
)

// A multi-%w error keeps both errors visible through the localized wrapper.
func TestLocalizeMultiErrorKeepsBoth(t *testing.T) {
	other := errors.New("other")
	err := localize(i18n.En, i18n.Errorf(tAtkTwo, fs.ErrNotExist, other))
	if !errors.Is(err, fs.ErrNotExist) || !errors.Is(err, other) {
		t.Error("errors.Is lost one of the wrapped errors")
	}
	if err.Error() != "file does not exist and other" {
		t.Errorf("Error() = %q", err.Error())
	}
	// and the original pair is still reachable
	var lz i18n.Localizer
	if !errors.As(err, &lz) {
		t.Error("errors.As to the Localizer failed")
	}
	if got := lz.Localize(i18n.Ja); got != "file does not exist と other" {
		t.Errorf("Localize(Ja) = %q", got)
	}
}

// A sentinel made by Errorf (no %w) keeps its identity after localize.
func TestLocalizeSentinel(t *testing.T) {
	sentinel := i18n.Errorf(tAtkPlain)
	err := localize(i18n.En, fmt.Errorf("ctx: %w", sentinel))
	if err.Error() != "ctx: 失敗しました" { // outer fmt.Errorf is not dug (design: outer only)
		t.Errorf("Error() = %q", err.Error())
	}
	err = localize(i18n.En, sentinel)
	if !errors.Is(err, sentinel) || err.Error() != "it failed" {
		t.Errorf("err = %v", err)
	}
}

// The tool result of a handler that returns a result AND an error keeps the error text
// in the server's language, on the wire, for several tools and several languages.
func TestAddToolLanguagePerServer(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		ctx := context.Background()
		s := &Server{Lang: lang}
		srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil)
		addTool(s, srv, readSpec("a"), &mcp.Tool{}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return nil, nil, i18n.Errorf(tAtkPlain)
		})
		addTool(s, srv, readSpec("ok"), &mcp.Tool{}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return nil, map[string]string{"k": "v"}, nil
		})
		ct, st := mcp.NewInMemoryTransports()
		go func() { _ = srv.Run(ctx, st) }()
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "a", Arguments: map[string]any{}})
		if err != nil {
			t.Fatal(err)
		}
		want := map[i18n.Lang]string{i18n.Ja: "失敗しました", i18n.En: "it failed"}[lang]
		if got := toolError(res); got != want {
			t.Errorf("lang %v: error = %q, want %q", lang, got, want)
		}
		res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "ok", Arguments: map[string]any{}})
		if err != nil || res.IsError {
			t.Errorf("success call failed: %v %v", err, res)
		}
		cs.Close()
	}
}
