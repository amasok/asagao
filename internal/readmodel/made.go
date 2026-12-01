package readmodel

// Made is what a template or a duplicate made in Asana (sync.Made).
type Made struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
	// Pending: Asana was still making it (subtasks, tasks) when asagao stopped waiting.
	// The rest is fetched by the next sync.
	Pending bool `json:"pending,omitempty"`
}

// ProjectInput is what a project made from a template is given (sync.ProjectInput).
type ProjectInput struct {
	Name    string
	TeamGID string // "" for the template's team
	Public  bool
	// Dates are values for the template's requested dates, keyed by the date's gid or
	// name; a date not given is today.
	Dates map[string]string
	// Roles are users (gids) for the template's requested roles, keyed by the role's gid
	// or name; a role not given is left empty.
	Roles map[string]string
}
