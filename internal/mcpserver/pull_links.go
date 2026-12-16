package mcpserver

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// list_pull_request_links (Issue #266, design 3 章): every pair of a pull request and a task
// in the cache at once, as `pr links --json`. Read only (also with --read-only); it asks
// neither GitHub nor Asana.

// maxPullLinksOutput bounds list_pull_request_links's result in the conversation (out has
// no bound).
const maxPullLinksOutput = maxReviewsOutput

type PullLinksInput struct {
	Repos []string `json:"repos,omitempty" jsonschema:"only the pull requests of these repositories, owner/name (case ignored, at most 100); all when left out"`
	Out   string   `json:"out,omitempty" jsonschema:"write every pair to this file name (letters, digits, . _ -, ending in .json) in the folder asagao mcp --out-dir named, and return only total and path"`
}

type PullLinksOutput struct {
	// Links is nil only with out (then path says where they are).
	Links     *[]readmodel.PullLinkPair `json:"links,omitempty"`
	Total     int                       `json:"total"`
	Truncated bool                      `json:"truncated,omitempty"`
	Note      string                    `json:"note,omitempty"`
	Path      string                    `json:"path,omitempty"`
}

func (s *Server) addPullLinkIndexTool(srv *mcp.Server) {
	ann := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
	outNote := ""
	if s.OutDir != nil { // (out writes a file: as list_tasks)
		ann = &mcp.ToolAnnotations{}
		outNote = " out writes every pair as JSON to that file name in " + s.OutDir.Path() +
			" (the folder asagao mcp --out-dir named; created 0600, replacing only a file written there before) and returns only total and path."
	}
	addTool(s, srv, &mcp.Tool{Name: "list_pull_request_links", Annotations: ann,
		Description: "List every pair of a GitHub pull request and a task in the cache at once (Asana tasks, and local-only tasks desk:…), " +
			"for an index of which pull request is linked to which task. Each pair: pull (id, repo, number, title, url, state, author, external, missing, " +
			"pending when the pull request is not fetched yet), task (its gid), link (\"text\": read from the pull request; \"manual\": linked by hand), " +
			"actor (who linked or removed it by hand) and removed (true: removed by hand; get_task does not show it). " +
			"repos narrows it to those repositories (owner/name; pairs of a pull request not fetched are then left out). " +
			"Read from the cache only (never GitHub or Asana); none when GitHub is not in use. Ordered by repo, number and task. " +
			"Without out, a result over 512KB is cut after the pairs that fit, with truncated: true, total and a note. " +
			pullTextCaution + outNote}, s.listPullRequestLinks)
}

func (s *Server) listPullRequestLinks(ctx context.Context, _ *mcp.CallToolRequest, in PullLinksInput) (*mcp.CallToolResult, PullLinksOutput, error) {
	if in.Out != "" {
		if err := s.checkOut(in.Out); err != nil {
			return nil, PullLinksOutput{}, err
		}
	}
	pairs, err := s.query().PullLinkIndex(ctx, in.Repos)
	if errors.Is(err, app.ErrPullLinkRepoForm) || errors.Is(err, app.ErrPullLinkRepoCount) {
		return nil, PullLinksOutput{}, i18n.Errorf(tPullLinksRepos, app.MaxPullLinkRepos)
	}
	if err != nil {
		return nil, PullLinksOutput{}, err
	}
	if in.Out != "" {
		path, err := s.writeOut(in.Out, pairs)
		if err != nil {
			return nil, PullLinksOutput{}, err
		}
		return nil, PullLinksOutput{Total: len(pairs), Path: path}, nil
	}
	out := PullLinksOutput{Total: len(pairs)}
	if n := fitPullLinks(pairs, maxPullLinksOutput); n < len(pairs) {
		pairs = pairs[:n]
		out.Truncated = true
		out.Note = tPullLinksMore.F(s.Lang, n, out.Total)
	}
	out.Links = &pairs
	return nil, out, nil
}

// fitPullLinks is how many of pairs, from the first, fit in max bytes of JSON (with room
// for the rest of the result).
func fitPullLinks(pairs []readmodel.PullLinkPair, max int) int {
	budget := max - 1024 // (total, truncated, the note)
	size := 2
	for i, p := range pairs {
		b, err := json.Marshal(p)
		if err != nil {
			return i
		}
		if size += len(b) + 1; size > budget {
			return i
		}
	}
	return len(pairs)
}
