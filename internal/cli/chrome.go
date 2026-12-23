package cli

import (
	"context"
	"errors"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/chromehost"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// asagao chrome (Issue #367, openspec/changes/chrome-extension-view): the Chrome extension
// that shows what is on the desk beside Asana. `chrome host` is what Chrome starts; it
// answers on its standard output, where nothing but the messages may be written, and reads
// the store only.

func (a *app) chromeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "chrome",
		Short: "The Chrome extension that shows the local-only data beside Asana",
	}
	cmd.AddCommand(a.chromeHostCmd())
	return cmd
}

func (a *app) chromeHostCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "host <origin>",
		Short:  "Answer the Chrome extension (Chrome starts this)",
		Hidden: true,
		// Chrome may add arguments of its own: none is a flag, nor too many.
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return chromehost.Serve(cmd.Context(), cmd.InOrStdin(), a.jsonOut, chromehost.Options{
				Open:    a.openChromeStore,
				Busy:    a.wiring.StoreBusy,
				Version: currentBuild().Version,
				Log:     cmd.ErrOrStderr(),
				Now:     time.Now,
			})
		},
	}
}

// isChromeHostCmd reports whether cmd is asagao chrome host.
func isChromeHostCmd(cmd *cobra.Command) bool {
	return cmd.Name() == "host" && cmd.HasParent() && commandWords(cmd) == "chrome host"
}

// errChromeOrigin is a caller that is not the extension. Like all the host says on stderr,
// it names only the kind.
var errChromeOrigin = errors.New("bad_origin")

// prepareChromeHost is what the root does before asagao chrome host, in place of what it
// does before the other commands: it refuses any caller but the extension (exit code 2)
// before the settings or the store are read, moves no folder and keeps no record. Settings
// that cannot be read are told to the extension, not here (openChromeStore).
func (a *app) prepareChromeHost(cmd *cobra.Command, args []string) error {
	if len(args) == 0 || args[0] != chromehost.Origin {
		return &exitError{code: 2, err: errChromeOrigin}
	}
	a.jsonOut = cmd.OutOrStdout() // (termsafe's writer would break the lengths of the messages)
	cmd.SetOut(termsafe.Writer(cmd.OutOrStdout()))
	cmd.SetErr(termsafe.Writer(cmd.ErrOrStderr()))
	return nil
}

// openChromeStore reads the settings and opens the store for the host. It is called again
// after it failed, so that settings put right are followed.
func (a *app) openChromeStore(ctx context.Context) (*chromehost.Store, error) {
	cfg, err := a.wiring.LoadSettings()
	if err != nil {
		return nil, chromehost.CodeBadConfig
	}
	a.cfg = cfg
	st, err := a.openReadOnly(ctx)
	if err != nil {
		return nil, err
	}
	return &chromehost.Store{Reader: chromeReader{st}, ApproveIn: a.chromeApproveIn, Close: st.Close}, nil
}

// chromeApproveIn is where the user approves, by the settings read again.
func (a *app) chromeApproveIn() (string, error) {
	cfg, err := a.wiring.LoadSettings()
	if err != nil {
		return "", chromehost.CodeBadConfig
	}
	if on := a.wiring.WebApprovalEnabled; on != nil && on(cfg, nil) {
		return chromehost.ApproveInWeb, nil
	}
	return chromehost.ApproveInTUI, nil
}

// chromeReader is the host's reads over the use cases.
type chromeReader struct{ st *Local }

func (r chromeReader) SchemaChanged(ctx context.Context) (bool, error) {
	return r.st.SchemaChanged(ctx)
}

func (r chromeReader) Stats(ctx context.Context) (readmodel.Stats, error) {
	return r.st.App.Query().Stats(ctx)
}

func (r chromeReader) Revs(ctx context.Context) (readmodel.Revs, error) {
	return r.st.App.Query().Revs(ctx)
}

func (r chromeReader) AwaitingReplies(ctx context.Context) ([]readmodel.AwaitingReply, error) {
	return r.st.App.Query().AwaitingReplies(ctx)
}

func (r chromeReader) ApprovalList(ctx context.Context) (readmodel.ApprovalList, error) {
	return r.st.App.ApprovalReads(time.Now).ListView(ctx, false, "")
}

func (r chromeReader) AgentRequests(ctx context.Context) ([]agentwatch.Request, error) {
	return r.st.App.AgentRequests(time.Now).List(ctx)
}
