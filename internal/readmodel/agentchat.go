package readmodel

// The conversations with the agent of [agent] (Issue #262, openspec/changes/archive/2026-12-15-agent-chat
// design.md 4 章): the store keeps the questions and answers, the use cases (app.AgentChats)
// put them in the next question's text.

// The limits of the conversations.
const (
	// MaxAgentChatTurns is the most turns of one conversation.
	MaxAgentChatTurns = 30
	// MaxAgentChats is the most conversations kept: the oldest others go when one is added.
	MaxAgentChats = 200
	// AgentChatDays is how many days a conversation is kept after its last turn.
	AgentChatDays = 30
	// MaxAgentChatAnswer is the most bytes of an answer kept (agentask.MaxAnswer).
	MaxAgentChatAnswer = 64 << 10
	// MaxAgentChatQuestion is the most bytes of a question kept (2,000 characters).
	MaxAgentChatQuestion = 2000 * 4
)

// AgentChatMarked is the scope of a conversation about several marked tasks (Issue #326):
// only the TUI starts and goes on with one.
const AgentChatMarked = "marked"

// AgentChatTurnIn is a turn to add: to conversation ChatID ("" starts one), or to a new
// one with ID NewID of Scope and TargetGID when that one is gone or full.
type AgentChatTurnIn struct {
	ChatID, NewID string
	// Scope is task, tree, project or AgentChatMarked; TargetGID is then
	// domain/agentchat.MarkedTarget of MarkedGIDs.
	Scope      string
	TargetGID  string
	MarkedGIDs []string
	TargetName string
	// Agent is the command of [agent] that answered, AnsweredBy the watching agent that did
	// instead (Issue #361; Agent is not read then).
	Agent, AnsweredBy string

	By        string
	Question  string
	Answer    string
	Truncated bool
	TookMS    int64
	// MaxTurns is the most turns of a conversation (0: MaxAgentChatTurns).
	MaxTurns int
}

// Why a turn went to a new conversation, not the one it was asked in (AgentChatAdded.Moved).
const (
	AgentChatGone = "gone" // the conversation was deleted while the agent answered
	AgentChatFull = "full" // it got its last turn from another process meanwhile
)

// AgentChatAdded is where a turn went: its conversation and number (from 1). Moved says
// why it is not in the conversation it was asked in ("" when it is, or started one).
type AgentChatAdded struct {
	ChatID string
	Seq    int
	Moved  string
}

// AgentChatSummary is a conversation in the list.
type AgentChatSummary struct {
	ID        string `json:"id"`
	Scope     string `json:"scope"` // task, tree, project, or AgentChatMarked
	TargetGID string `json:"target_gid"`
	// MarkedGIDs are the tasks of AgentChatMarked, as they were when it started.
	MarkedGIDs []string `json:"marked_gids,omitempty"`
	TargetName string   `json:"target_name"`
	Agent      string   `json:"agent"`
	CreatedBy  string   `json:"created_by"`
	CreatedAt  string   `json:"created_at"`
	UpdatedAt  string   `json:"updated_at"`
	Turns      int      `json:"turns"`
	// FirstQuestion is the first turn's question (what the conversation is about).
	FirstQuestion string `json:"first_question"`
	// LastQuestion is the last turn's question (the TUI's list of conversations). Not in
	// the JSON of the CLI and MCP, which name a conversation by its first.
	LastQuestion string `json:"-"`
}

// AgentChatTurn is one question and its answer.
type AgentChatTurn struct {
	Seq       int    `json:"seq"`
	Question  string `json:"question"`
	Answer    string `json:"answer"`
	Truncated bool   `json:"truncated"`
	AskedBy   string `json:"asked_by"`
	// AnsweredBy is the watching agent that answered (Issue #361: "mcp:claude-code", as it
	// says it is); "" for the command of [agent].
	AnsweredBy string `json:"answered_by,omitempty"`
	AskedAt    string `json:"asked_at"`
	TookMS     int64  `json:"took_ms"`
	Applied    string `json:"applied"` // JSON (design.md 4 章); "[]" for none
}

// AgentChatApplied is a line of a turn's applied (design.md 4 章): proposal N (whose
// contents hash to Hash) was made as GID by By at At. GID "" is a reservation: it is
// being made (or the process making it stopped).
type AgentChatApplied struct {
	N    int    `json:"n"`
	Hash string `json:"hash"`
	GID  string `json:"gid"`
	By   string `json:"by,omitempty"`
	At   string `json:"at,omitempty"`
}

// AgentChat is a conversation with its turns, oldest first.
type AgentChat struct {
	AgentChatSummary
	TurnList []AgentChatTurn `json:"turn_list"`
}

// AgentChatFilter picks the conversations of the list: of one scope kind (Scopes; empty:
// all), or of one target (TargetGID; "": any). Limit 0 is no limit.
type AgentChatFilter struct {
	Scopes    []string
	TargetGID string
	Limit     int
}
