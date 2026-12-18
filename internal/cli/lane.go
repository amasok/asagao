package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
)

// The lane of the approvals the CLI and MCP queue (Issue #303, openspec/changes/approval-name
// design.md 2.2・2.3): ASAGAO_LANE by default (an agent's environment), --lane for one call
// (the flag wins). Only a label to filter the approvals by: it is not checked.

// envLaneName is the environment variable of the lane.
const envLaneName = "ASAGAO_LANE"

var (
	tLaneHuman = i18n.New("--lane は CLI と MCP の承認待ちに付ける目印です。TUI にはまだ付けられません",
		"--lane labels the approvals of the CLI and MCP; it cannot be given to the TUI yet")
	tLaneWeb = i18n.New("--lane は CLI と MCP の承認待ちに付ける目印です。asagao web は利用者の入口なので付けられません",
		"--lane labels the approvals of the CLI and MCP; asagao web is the user's own entry point, so it cannot be given")
	tLaneBad = i18n.New("%s %q はレーンではありません (英数字と - _ .、最初は英数字、64 文字まで)。何も書きませんでした",
		"%s %q is not a lane (letters, digits and - _ ., starting with a letter or a digit, at most 64); nothing was written")
	tLaneBadIgnored = i18n.New("%s %q はレーンではないので使いません (英数字と - _ .、最初は英数字、64 文字まで)",
		"%s %q is not a lane, so it is not used (letters, digits and - _ ., starting with a letter or a digit, at most 64)")
)

// laneQueues reports whether cmd may queue an approval, so that a lane not well formed
// stops it (nothing written): the commands that write to Asana or GitHub (batch run
// among them) and the MCP server.
func laneQueues(cmd *cobra.Command) bool {
	return cmd.Annotations[annWrite] == "remote" || commandWords(cmd) == "mcp"
}

// decideLane decides a.lane once, at the start of cmd (design.md 2.3). The TUI and asagao
// web (the user's own entry points) refuse --lane and never read ASAGAO_LANE. A value that
// is not a lane stops a command that may queue an approval (exit code 1); any other
// command says it on stderr in one line and goes on without it.
func (a *app) decideLane(cmd *cobra.Command) error {
	a.lane = ""
	// a command's own --lane (approval list's filter, which queues nothing) is not this
	own := cmd.LocalNonPersistentFlags().Lookup("lane") != nil
	flag := cmd.Flags().Lookup("lane")
	given := !own && flag != nil && flag.Changed
	words := commandWords(cmd)
	if words == "" || isWebCmd(cmd) {
		if !given {
			return nil
		}
		if words == "" {
			return i18n.Errorf(tLaneHuman)
		}
		return webRefused(tLaneWeb)
	}
	getenv := a.wiring.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	lane, from := getenv(envLaneName), envLaneName
	if given {
		lane, from = a.laneFlag, "--lane"
	}
	if lane == "" {
		return nil
	}
	if !approval.ValidLane(lane) {
		shown := lane
		if r := []rune(shown); len(r) > 70 {
			shown = string(r[:70])
		}
		if laneQueues(cmd) {
			return i18n.Errorf(tLaneBad, from, shown)
		}
		fmt.Fprintln(cmd.ErrOrStderr(), tLaneBadIgnored.F(a.lang, from, shown))
		return nil
	}
	a.lane = lane
	return nil
}
