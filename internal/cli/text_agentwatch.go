package cli

import "github.com/amasok/asagao/internal/i18n"

// The texts of the agent commands (agentwatch.go, Issue #361).
var (
	tAgentWatcherNone = i18n.New("だれとして受け取るかが要ります。前の agent wait の答えの watcher を、--watcher か ASAGAO_WATCHER で渡してください", "Say which watcher you are: pass the watcher of the last agent wait's answer as --watcher or ASAGAO_WATCHER")
	tAgentTake        = i18n.New("受け取る: %s", "Take it: %s")
	tAgentAnswered    = i18n.New("答えを会話に残しました: %s の %d 回目", "The answer is kept in the conversation: turn %[2]d of %[1]s")
	tAgentReturned    = i18n.New("理由を付けて戻しました", "Given back with the reason")
	tChatAnswerBy     = i18n.New("答え (%s):", "Answer (%s):")

	tAgentWaitRange      = i18n.New("--wait は 0〜%s です: %s", "--wait is 0 to %s: %s")
	tAgentWatcherBad     = i18n.New("--watcher (か ASAGAO_WATCHER) の形が違います。前の agent wait の答えの watcher をそのまま渡すか、省いてください", "--watcher (or ASAGAO_WATCHER) is not valid: pass the watcher of the last agent wait's answer as it is, or leave it out")
	tAgentStoreMoved     = i18n.New("store のファイルが入れ替わったので、待つのをやめました (もう一度待ってください): %s", "Stopped waiting: the store's file was replaced (wait again): %s")
	tMCPStoreMoved       = i18n.New("store のファイルが入れ替わったので、待てません (asagao mcp を起動し直してください): %s", "Cannot wait: the store's file was replaced (restart asagao mcp): %s")
	tAgentNotRecorded    = i18n.New("見張り中と記録できませんでした (待つのは続けます): %s", "Could not record that you watch (still waiting): %s")
	tAgentParentBad      = i18n.New("--parent はプロセスの番号 (10 進の数) か auto です。番号が分からなければ、--parent auto にしてください", "--parent is a process id (a decimal number) or auto: pass --parent auto if you do not know the id")
	tAgentParentNotFound = i18n.New("--parent auto で、待たせたエージェントのプロセスを見つけられないので、付けずに待ちます", "--parent auto cannot find the process of the agent here: waiting as without it")
	tAgentParentSelf     = i18n.New("--parent の pid %d は、この agent wait 自身です。待たせるエージェントの pid を渡すか、--parent を外してください", "--parent %d is this agent wait itself: pass the pid of the agent it is for, or leave --parent out")
	tAgentParentNone     = i18n.New("--parent のプロセス (pid %d) は動いていません。まだ動いているなら、--parent を外して待ち直してください", "The process of --parent (pid %d) does not run. If you still do, wait again without --parent")
	tAgentParentUnknown  = i18n.New("--parent の pid %d は見張れないので、付けずに待ちます", "The pid %d of --parent cannot be watched here: waiting as without it")
	tAgentParentGone     = i18n.New("--parent のプロセス (pid %d) が終わったので、待つのをやめました。まだ動いているなら、--parent を外して待ち直してください", "Stopped waiting: the process of --parent (pid %d) ended. If you still run, wait again without --parent")
	tAgentTimeout        = i18n.New("何も起きませんでした", "Nothing happened")
	tAgentRequest        = i18n.New("頼みごと %s  %s  %s", "request %s  %s  %s")
	tAgentMore           = i18n.New("まだ続きがあります", "There are more")
	tAgentNext           = i18n.New("次は: %s", "Next: %s")
	tAgentListNone       = i18n.New("見張り中のエージェントはいません", "No agent is watching")
	tAgentSince          = i18n.New("%sから", "since %s")
	tAgentBusy           = i18n.New("応対中", "busy")
	tAgentNoTakes        = i18n.New("頼みごとは受け取れない", "takes no requests")
	tAgentRequestWaiting = i18n.New("受け取られるのを待っている", "waiting to be taken")
	tAgentRequestTaken   = i18n.New("受け取られた", "taken")
)
