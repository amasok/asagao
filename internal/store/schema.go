package store

// migrations are applied in order; PRAGMA user_version records how many have run.
// Never edit an existing entry — append a new one.
var migrations = []string{
	`
CREATE TABLE workspaces (
	gid             TEXT PRIMARY KEY,
	name            TEXT NOT NULL,
	is_organization INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE users (
	gid   TEXT PRIMARY KEY,
	name  TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT ''
);

CREATE TABLE projects (
	gid           TEXT PRIMARY KEY,
	workspace_gid TEXT NOT NULL,
	name          TEXT NOT NULL,
	archived      INTEGER NOT NULL DEFAULT 0,
	color         TEXT NOT NULL DEFAULT '',
	notes         TEXT NOT NULL DEFAULT '',
	team_gid      TEXT NOT NULL DEFAULT '',
	team_name     TEXT NOT NULL DEFAULT '',
	is_member     INTEGER NOT NULL DEFAULT 0,
	permalink_url TEXT NOT NULL DEFAULT '',
	modified_at   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX projects_workspace ON projects(workspace_gid);

CREATE TABLE sections (
	gid         TEXT PRIMARY KEY,
	project_gid TEXT NOT NULL,
	name        TEXT NOT NULL,
	position    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX sections_project ON sections(project_gid, position);

CREATE TABLE tasks (
	gid              TEXT PRIMARY KEY,
	workspace_gid    TEXT NOT NULL DEFAULT '',
	name             TEXT NOT NULL,
	notes            TEXT NOT NULL DEFAULT '',
	resource_subtype TEXT NOT NULL DEFAULT 'default_task',
	completed        INTEGER NOT NULL DEFAULT 0,
	completed_at     TEXT,
	assignee_gid     TEXT NOT NULL DEFAULT '',
	due_on           TEXT NOT NULL DEFAULT '',
	due_at           TEXT,
	start_on         TEXT NOT NULL DEFAULT '',
	parent_gid       TEXT NOT NULL DEFAULT '',
	num_subtasks     INTEGER NOT NULL DEFAULT 0,
	permalink_url    TEXT NOT NULL DEFAULT '',
	created_at       TEXT NOT NULL DEFAULT '',
	modified_at      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX tasks_assignee ON tasks(assignee_gid, completed, due_on);
CREATE INDEX tasks_parent ON tasks(parent_gid);

CREATE TABLE task_memberships (
	task_gid    TEXT NOT NULL REFERENCES tasks(gid) ON DELETE CASCADE,
	project_gid TEXT NOT NULL,
	section_gid TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (task_gid, project_gid)
);
CREATE INDEX task_memberships_project ON task_memberships(project_gid, section_gid);

CREATE TABLE tags (
	gid  TEXT PRIMARY KEY,
	name TEXT NOT NULL
);

CREATE TABLE task_tags (
	task_gid TEXT NOT NULL REFERENCES tasks(gid) ON DELETE CASCADE,
	tag_gid  TEXT NOT NULL,
	PRIMARY KEY (task_gid, tag_gid)
);

CREATE TABLE sync_state (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`,
	`
CREATE TABLE stories (
	gid              TEXT PRIMARY KEY,
	task_gid         TEXT NOT NULL REFERENCES tasks(gid) ON DELETE CASCADE,
	type             TEXT NOT NULL DEFAULT '',
	resource_subtype TEXT NOT NULL DEFAULT '',
	text             TEXT NOT NULL DEFAULT '',
	created_by_gid   TEXT NOT NULL DEFAULT '',
	created_by_name  TEXT NOT NULL DEFAULT '',
	created_at       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX stories_task ON stories(task_gid, created_at);

-- When subtasks / stories of a task were last fetched from Asana.
CREATE TABLE task_details (
	task_gid   TEXT PRIMARY KEY REFERENCES tasks(gid) ON DELETE CASCADE,
	fetched_at TEXT NOT NULL
);

-- Full-text search. The trigram tokenizer matches substrings of 3+ characters, which works
-- for Japanese (no spaces between words). Shorter terms fall back to LIKE (see read.go).
CREATE VIRTUAL TABLE tasks_fts USING fts5(name, notes, content='tasks', content_rowid='rowid', tokenize='trigram');
CREATE TRIGGER tasks_fts_ai AFTER INSERT ON tasks BEGIN
	INSERT INTO tasks_fts(rowid, name, notes) VALUES (new.rowid, new.name, new.notes);
END;
CREATE TRIGGER tasks_fts_ad AFTER DELETE ON tasks BEGIN
	INSERT INTO tasks_fts(tasks_fts, rowid, name, notes) VALUES ('delete', old.rowid, old.name, old.notes);
END;
CREATE TRIGGER tasks_fts_au AFTER UPDATE OF name, notes ON tasks BEGIN
	INSERT INTO tasks_fts(tasks_fts, rowid, name, notes) VALUES ('delete', old.rowid, old.name, old.notes);
	INSERT INTO tasks_fts(rowid, name, notes) VALUES (new.rowid, new.name, new.notes);
END;
INSERT INTO tasks_fts(tasks_fts) VALUES ('rebuild');

CREATE VIRTUAL TABLE stories_fts USING fts5(text, content='stories', content_rowid='rowid', tokenize='trigram');
CREATE TRIGGER stories_fts_ai AFTER INSERT ON stories BEGIN
	INSERT INTO stories_fts(rowid, text) VALUES (new.rowid, new.text);
END;
CREATE TRIGGER stories_fts_ad AFTER DELETE ON stories BEGIN
	INSERT INTO stories_fts(stories_fts, rowid, text) VALUES ('delete', old.rowid, old.text);
END;
CREATE TRIGGER stories_fts_au AFTER UPDATE OF text ON stories BEGIN
	INSERT INTO stories_fts(stories_fts, rowid, text) VALUES ('delete', old.rowid, old.text);
	INSERT INTO stories_fts(rowid, text) VALUES (new.rowid, new.text);
END;
`,
	`
-- Local changes waiting to be sent to Asana (offline edits). See outbox.go.
CREATE TABLE outbox (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	kind             TEXT NOT NULL,              -- update_task | create_task | add_comment
	task_gid         TEXT NOT NULL,              -- real gid, or "local:..." for a task created offline
	payload          TEXT NOT NULL,              -- JSON
	base             TEXT NOT NULL DEFAULT '{}', -- JSON: field values before the local edit (conflict detection)
	base_modified_at TEXT NOT NULL DEFAULT '',
	state            TEXT NOT NULL DEFAULT 'pending', -- pending | conflict | failed
	conflict         TEXT NOT NULL DEFAULT '{}', -- JSON: server values of conflicting fields
	last_error       TEXT NOT NULL DEFAULT '',
	attempts         INTEGER NOT NULL DEFAULT 0,
	created_at       TEXT NOT NULL
);
CREATE INDEX outbox_task ON outbox(task_gid);
`,
	`
-- Attachments of tasks (metadata). Files are downloaded on demand into the cache dir;
-- local_path remembers where, so images can be viewed offline afterwards.
CREATE TABLE attachments (
	gid              TEXT PRIMARY KEY,
	parent_gid       TEXT NOT NULL REFERENCES tasks(gid) ON DELETE CASCADE,
	name             TEXT NOT NULL DEFAULT '',
	resource_subtype TEXT NOT NULL DEFAULT '',
	host             TEXT NOT NULL DEFAULT '',
	view_url         TEXT NOT NULL DEFAULT '',
	permanent_url    TEXT NOT NULL DEFAULT '',
	size             INTEGER NOT NULL DEFAULT 0,
	created_at       TEXT NOT NULL DEFAULT '',
	local_path       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX attachments_parent ON attachments(parent_gid, created_at);
`,
	`
-- Details fetched before attachments were supported did not include them; forget the
-- fetch times so every task is fetched again (with attachments) the next time it is opened.
DELETE FROM task_details;
`,
	`
-- Rich text (Asana's HTML subset) for Markdown rendering. Re-fetch details to fill them.
ALTER TABLE tasks ADD COLUMN html_notes TEXT NOT NULL DEFAULT '';
ALTER TABLE stories ADD COLUMN html_text TEXT NOT NULL DEFAULT '';
DELETE FROM task_details;
`,
	`
-- Likes and followers of tasks.
ALTER TABLE tasks ADD COLUMN liked INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN num_likes INTEGER NOT NULL DEFAULT 0;
CREATE TABLE task_followers (
	task_gid TEXT NOT NULL REFERENCES tasks(gid) ON DELETE CASCADE,
	user_gid TEXT NOT NULL,
	PRIMARY KEY (task_gid, user_gid)
);
`,
	`
-- Project members and status updates.
CREATE TABLE project_members (
	project_gid TEXT NOT NULL,
	user_gid    TEXT NOT NULL,
	PRIMARY KEY (project_gid, user_gid)
);
CREATE TABLE status_updates (
	gid         TEXT PRIMARY KEY,
	project_gid TEXT NOT NULL,
	status_type TEXT NOT NULL DEFAULT '',
	title       TEXT NOT NULL DEFAULT '',
	text        TEXT NOT NULL DEFAULT '',
	html_text   TEXT NOT NULL DEFAULT '',
	author_name TEXT NOT NULL DEFAULT '',
	created_at  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX status_updates_project ON status_updates(project_gid, created_at);
`,
	`
-- Outbox entries whose result is unknown (e.g. a create answered with 5xx): verify = 1 means
-- Push first looks in Asana for what the entry created since sent_at, before sending it again.
ALTER TABLE outbox ADD COLUMN sent_at TEXT NOT NULL DEFAULT '';
ALTER TABLE outbox ADD COLUMN verify INTEGER NOT NULL DEFAULT 0;
`,
	`
-- When the entry's latest request went out (sent_at is the first): Asana may still be
-- processing that one, so a missing result is trusted only some time after it.
ALTER TABLE outbox ADD COLUMN last_sent_at TEXT NOT NULL DEFAULT '';
`,
	`
-- Local changes dropped automatically because what they change was deleted in Asana
-- (see discard.go). notified = 1 once a front end has shown them.
CREATE TABLE discarded_changes (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    kind         TEXT NOT NULL,
    task_gid     TEXT NOT NULL DEFAULT '',
    task_name    TEXT NOT NULL DEFAULT '',
    summary      TEXT NOT NULL,
    reason       TEXT NOT NULL DEFAULT '',
    discarded_at TEXT NOT NULL,
    notified     INTEGER NOT NULL DEFAULT 0
);
`,
	`
-- The dropped change itself (outbox payload JSON), so what the user wrote can be recovered.
ALTER TABLE discarded_changes ADD COLUMN payload TEXT NOT NULL DEFAULT '{}';
`,
	`
-- The user's Asana inbox (notifications), newest first per workspace (see notifications.go).
CREATE TABLE notifications (
	gid           TEXT PRIMARY KEY,
	workspace_gid TEXT NOT NULL,
	is_read       INTEGER NOT NULL DEFAULT 0,
	created_at    TEXT NOT NULL DEFAULT '',
	actor_gid     TEXT NOT NULL DEFAULT '',
	actor_name    TEXT NOT NULL DEFAULT '',
	subtype       TEXT NOT NULL DEFAULT '',
	text          TEXT NOT NULL DEFAULT '',
	target_gid    TEXT NOT NULL DEFAULT '',
	target_type   TEXT NOT NULL DEFAULT '',
	target_name   TEXT NOT NULL DEFAULT '',
	position      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX notifications_created ON notifications(created_at);
`,
	`
-- Custom fields: definitions (from project settings and tasks), the fields of each project,
-- and the values of tasks. value is JSON in the form Asana accepts (enum option gid,
-- [option gids], number, text, "YYYY-MM-DD", [user gids]; null when empty); display is
-- the value as text. Forget the last full sync so the next sync fetches every task's values.
CREATE TABLE custom_fields (
	gid          TEXT PRIMARY KEY,
	name         TEXT NOT NULL DEFAULT '',
	type         TEXT NOT NULL DEFAULT '',
	precision    INTEGER NOT NULL DEFAULT 0,
	read_only    INTEGER NOT NULL DEFAULT 0,
	enum_options TEXT NOT NULL DEFAULT '' -- JSON [{gid, name, color, enabled}]; '' = not known
);
CREATE TABLE project_custom_fields (
	project_gid  TEXT NOT NULL,
	field_gid    TEXT NOT NULL,
	position     INTEGER NOT NULL DEFAULT 0,
	is_important INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (project_gid, field_gid)
);
CREATE TABLE task_custom_fields (
	task_gid  TEXT NOT NULL REFERENCES tasks(gid) ON DELETE CASCADE,
	field_gid TEXT NOT NULL,
	position  INTEGER NOT NULL DEFAULT 0,
	value     TEXT NOT NULL DEFAULT 'null',
	display   TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (task_gid, field_gid)
);
CREATE INDEX task_custom_fields_field ON task_custom_fields(field_gid);
DELETE FROM sync_state WHERE key = 'last_full_sync';
`,
	`
-- Dependencies between tasks (task_gid waits for dependency_gid), the approval status of
-- approval tasks, and the names of referenced tasks that are not cached (task_refs).
-- Forget the last full sync so the next sync fetches them for every task.
CREATE TABLE task_dependencies (
	task_gid       TEXT NOT NULL,
	dependency_gid TEXT NOT NULL,
	PRIMARY KEY (task_gid, dependency_gid)
);
CREATE INDEX task_dependencies_dependency ON task_dependencies(dependency_gid);
CREATE TABLE task_refs (
	gid              TEXT PRIMARY KEY,
	name             TEXT NOT NULL DEFAULT '',
	completed        INTEGER NOT NULL DEFAULT 0,
	resource_subtype TEXT NOT NULL DEFAULT ''
);
ALTER TABLE tasks ADD COLUMN approval_status TEXT NOT NULL DEFAULT '';
DELETE FROM sync_state WHERE key = 'last_full_sync';
`,
	`
-- Projects (#38, #39): a project's rich notes, owner and dates; the teams I am in and my
-- favorite projects (to group the project list); and a project's overview (task counts
-- and brief), fetched when it is opened. Counts are NULL until fetched; brief_state is ''
-- (not fetched), 'none' (no brief), 'unavailable' (not on this plan) or 'available'.
ALTER TABLE projects ADD COLUMN html_notes TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN owner_gid TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN start_on TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN due_on TEXT NOT NULL DEFAULT '';
CREATE TABLE teams (
	gid           TEXT PRIMARY KEY,
	workspace_gid TEXT NOT NULL,
	name          TEXT NOT NULL DEFAULT ''
);
CREATE INDEX teams_workspace ON teams(workspace_gid);
CREATE TABLE project_favorites (
	project_gid   TEXT PRIMARY KEY,
	workspace_gid TEXT NOT NULL,
	position      INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE project_overviews (
	project_gid              TEXT PRIMARY KEY,
	num_tasks                INTEGER,
	num_completed_tasks      INTEGER,
	num_milestones           INTEGER,
	num_completed_milestones INTEGER,
	brief_state              TEXT NOT NULL DEFAULT '',
	brief_title              TEXT NOT NULL DEFAULT '',
	brief_text               TEXT NOT NULL DEFAULT '',
	brief_html               TEXT NOT NULL DEFAULT '',
	fetched_at               TEXT NOT NULL DEFAULT ''
);
`,
	`
-- Tag colors (#33), and the sections of each user's My Tasks list (#35): the section a
-- task is in there, and the sections of the list per workspace. Forget the last full sync
-- so the next sync fetches them.
ALTER TABLE tags ADD COLUMN color TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN assignee_section_gid TEXT NOT NULL DEFAULT '';
CREATE TABLE my_task_sections (
	gid           TEXT PRIMARY KEY,
	workspace_gid TEXT NOT NULL,
	name          TEXT NOT NULL,
	position      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX my_task_sections_workspace ON my_task_sections(workspace_gid, position);
DELETE FROM sync_state WHERE key = 'last_full_sync';
`,
	`
-- The emoji reactions on a comment (#34): JSON [{emoji_base, variant, count, reacted}] as
-- Asana's reaction_summary; '' until the comments are fetched again.
ALTER TABLE stories ADD COLUMN reactions TEXT NOT NULL DEFAULT '';
`,
	`
-- Goals, portfolios and time periods (#7), fetched from Asana when they are shown. A
-- goal's metric and time period are JSON (readmodel.GoalMetric, TimePeriodView); what
-- supports a goal and what a portfolio holds are replaced whole with it. mine marks the
-- portfolios I own (the list); others are kept only to be shown as an item's detail.
CREATE TABLE goals (
	gid             TEXT PRIMARY KEY,
	workspace_gid   TEXT NOT NULL,
	position        INTEGER NOT NULL DEFAULT 0,
	name            TEXT NOT NULL DEFAULT '',
	notes           TEXT NOT NULL DEFAULT '',
	html_notes      TEXT NOT NULL DEFAULT '',
	status          TEXT NOT NULL DEFAULT '',
	owner_gid       TEXT NOT NULL DEFAULT '',
	owner_name      TEXT NOT NULL DEFAULT '',
	team_name       TEXT NOT NULL DEFAULT '',
	workspace_level INTEGER NOT NULL DEFAULT 0,
	start_on        TEXT NOT NULL DEFAULT '',
	due_on          TEXT NOT NULL DEFAULT '',
	time_period     TEXT NOT NULL DEFAULT '',
	metric          TEXT NOT NULL DEFAULT '',
	fetched_at      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX goals_workspace ON goals(workspace_gid, position);
CREATE TABLE goal_supports (
	goal_gid TEXT NOT NULL,
	position INTEGER NOT NULL,
	gid      TEXT NOT NULL,
	type     TEXT NOT NULL DEFAULT '',
	name     TEXT NOT NULL DEFAULT '',
	weight   REAL,
	PRIMARY KEY (goal_gid, position)
);
CREATE TABLE time_periods (
	gid           TEXT PRIMARY KEY,
	workspace_gid TEXT NOT NULL,
	display_name  TEXT NOT NULL DEFAULT '',
	period        TEXT NOT NULL DEFAULT '',
	start_on      TEXT NOT NULL DEFAULT '',
	end_on        TEXT NOT NULL DEFAULT ''
);
CREATE TABLE portfolios (
	gid           TEXT PRIMARY KEY,
	workspace_gid TEXT NOT NULL DEFAULT '',
	mine          INTEGER NOT NULL DEFAULT 0,
	position      INTEGER NOT NULL DEFAULT 0,
	name          TEXT NOT NULL DEFAULT '',
	color         TEXT NOT NULL DEFAULT '',
	owner_gid     TEXT NOT NULL DEFAULT '',
	owner_name    TEXT NOT NULL DEFAULT '',
	start_on      TEXT NOT NULL DEFAULT '',
	due_on        TEXT NOT NULL DEFAULT '',
	permalink_url TEXT NOT NULL DEFAULT '',
	status_type   TEXT NOT NULL DEFAULT '',
	status_title  TEXT NOT NULL DEFAULT '',
	fetched_at    TEXT NOT NULL DEFAULT ''
);
CREATE TABLE portfolio_items (
	portfolio_gid TEXT NOT NULL,
	position      INTEGER NOT NULL,
	gid           TEXT NOT NULL,
	type          TEXT NOT NULL DEFAULT '',
	name          TEXT NOT NULL DEFAULT '',
	color         TEXT NOT NULL DEFAULT '',
	archived      INTEGER NOT NULL DEFAULT 0,
	owner_gid     TEXT NOT NULL DEFAULT '',
	owner_name    TEXT NOT NULL DEFAULT '',
	start_on      TEXT NOT NULL DEFAULT '',
	due_on        TEXT NOT NULL DEFAULT '',
	permalink_url TEXT NOT NULL DEFAULT '',
	status_type   TEXT NOT NULL DEFAULT '',
	status_title  TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (portfolio_gid, position)
);
`,
	`
-- Time tracking entries of tasks (#6), read when asked for (not by the sync). categories
-- is a JSON array of names; added_at is when Asana created an entry recorded here (kept by a
-- refresh that read the list before it), '' for the ones read from Asana.
CREATE TABLE time_entries (
	gid              TEXT PRIMARY KEY,
	task_gid         TEXT NOT NULL REFERENCES tasks(gid) ON DELETE CASCADE,
	duration_minutes INTEGER NOT NULL,
	entered_on       TEXT NOT NULL DEFAULT '',
	assignee_gid     TEXT NOT NULL DEFAULT '',
	assignee_name    TEXT NOT NULL DEFAULT '',
	created_by_gid   TEXT NOT NULL DEFAULT '',
	created_by_name  TEXT NOT NULL DEFAULT '',
	project_name     TEXT NOT NULL DEFAULT '',
	categories       TEXT NOT NULL DEFAULT '',
	added_at         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX time_entries_task ON time_entries(task_gid, entered_on);
`,
	`
-- The custom fields of each workspace (#37), to add one to a project. Their definitions
-- are in custom_fields.
CREATE TABLE workspace_custom_fields (
	workspace_gid TEXT NOT NULL,
	field_gid     TEXT NOT NULL,
	position      INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (workspace_gid, field_gid)
);
`,
	`
-- Custom task types (#59): the type and status of a task whose resource_subtype is custom
-- ('' for the other tasks), the types (custom_types) and their statuses, as tasks and
-- projects name them, and the types each project offers (GET /custom_types?project=).
-- completion_state is Asana's (Incomplete / Complete); a status only a task named has ''.
ALTER TABLE tasks ADD COLUMN custom_type_gid TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN custom_type_status_gid TEXT NOT NULL DEFAULT '';
CREATE TABLE custom_types (
	gid  TEXT PRIMARY KEY,
	name TEXT NOT NULL DEFAULT ''
);
CREATE TABLE custom_type_status_options (
	gid              TEXT PRIMARY KEY,
	custom_type_gid  TEXT NOT NULL,
	position         INTEGER NOT NULL DEFAULT 0,
	name             TEXT NOT NULL DEFAULT '',
	color            TEXT NOT NULL DEFAULT '',
	enabled          INTEGER NOT NULL DEFAULT 1,
	completion_state TEXT NOT NULL DEFAULT ''
);
CREATE INDEX custom_type_status_options_type ON custom_type_status_options(custom_type_gid, position);
CREATE TABLE project_custom_types (
	project_gid     TEXT NOT NULL,
	custom_type_gid TEXT NOT NULL,
	position        INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (project_gid, custom_type_gid)
);
`,
	`
-- Custom task types (#59) were read as custom_type.name, which Asana answers without the
-- gid: a custom task was stored without its type and status. Forget the last full sync of
-- a store with such a task, so the next sync fetches every task again, with them.
DELETE FROM sync_state WHERE key = 'last_full_sync'
	AND EXISTS (SELECT 1 FROM tasks WHERE resource_subtype = 'custom' AND custom_type_gid = '');
`,
	`
-- The order of tasks as Asana has it (#51): task_memberships.position is a task's place in
-- its section, tasks.subtask_position its place among its parent's subtasks. NULL: not
-- known (stored before #51, or not in a listing yet); such tasks come after the known ones,
-- in the order used before, until the daily full sync fetches the listings that give it.
ALTER TABLE task_memberships ADD COLUMN position INTEGER;
ALTER TABLE tasks ADD COLUMN subtask_position INTEGER;
`,
	`
-- The workspace each tag belongs to (#68), so a 402 on a tag no task carries is recorded
-- (and checked) for its own workspace rather than the default one. Fill existing rows
-- from the tasks that carry them; unused tags get theirs on the next poll.
ALTER TABLE tags ADD COLUMN workspace_gid TEXT NOT NULL DEFAULT '';
UPDATE tags SET workspace_gid = COALESCE((
	SELECT COALESCE(NULLIF(t.workspace_gid, ''),
		(SELECT p.workspace_gid FROM task_memberships m JOIN projects p ON p.gid = m.project_gid
			WHERE m.task_gid = t.gid ORDER BY m.rowid LIMIT 1), '')
	FROM task_tags tt JOIN tasks t ON t.gid = tt.task_gid
	WHERE tt.tag_gid = tags.gid
		AND COALESCE(NULLIF(t.workspace_gid, ''),
			(SELECT p.workspace_gid FROM task_memberships m JOIN projects p ON p.gid = m.project_gid
				WHERE m.task_gid = t.gid ORDER BY m.rowid LIMIT 1), '') <> ''
	ORDER BY tt.task_gid LIMIT 1
), '') WHERE workspace_gid = '';
`,
	`
-- The reason recorded for an unsent change deleted by a reset is a code (Issue #82,
-- readmodel.DiscardReasonReset), no longer the Japanese text shown before, so rewording
-- the display does not make these records look like changes deleted in Asana.
UPDATE discarded_changes SET reason = 'reset'
	WHERE reason = 'ローカルのデータを初期化したため、送らずに破棄しました';
`,
	`
-- Local-only projects, sections, tasks and comments (Issue #99, "desk"): kept on this
-- computer and never sent to Asana, in tables of their own so that nothing that clears
-- the cache (full syncs, events, resets) reaches them. No foreign key actions: a REPLACE
-- or a delete must not take children with it without desk*.go writing them to the
-- backups first. The gids start with "desk:". Times are RFC 3339; *_md is Markdown.
-- sent_to: the Asana task / comment / project it was sent as ("local:..." while being
-- sent); send_target and sent_values are JSON (where it was sent, the values sent).
CREATE TABLE desk_projects (
	gid           TEXT PRIMARY KEY,
	name          TEXT NOT NULL DEFAULT '',
	notes_md      TEXT NOT NULL DEFAULT '',
	color         TEXT NOT NULL DEFAULT '',
	archived      INTEGER NOT NULL DEFAULT 0,
	position      INTEGER NOT NULL DEFAULT 0,
	created_at    TEXT NOT NULL DEFAULT '',
	created_by    TEXT NOT NULL DEFAULT '',
	changed_at    TEXT NOT NULL DEFAULT '',
	changed_by    TEXT NOT NULL DEFAULT '',
	sent_to       TEXT NOT NULL DEFAULT '',
	sending_since TEXT NOT NULL DEFAULT '',
	send_checks   INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE desk_sections (
	gid         TEXT PRIMARY KEY,
	project_gid TEXT NOT NULL,
	name        TEXT NOT NULL DEFAULT '',
	position    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX desk_sections_project ON desk_sections(project_gid, position);
CREATE TABLE desk_tasks (
	gid                  TEXT PRIMARY KEY,
	project_gid          TEXT NOT NULL DEFAULT '',
	section_gid          TEXT NOT NULL DEFAULT '',
	parent_gid           TEXT NOT NULL DEFAULT '',
	name                 TEXT NOT NULL DEFAULT '',
	notes_md             TEXT NOT NULL DEFAULT '',
	completed            INTEGER NOT NULL DEFAULT 0,
	completed_at         TEXT NOT NULL DEFAULT '',
	due_on               TEXT NOT NULL DEFAULT '',
	start_on             TEXT NOT NULL DEFAULT '',
	position             INTEGER NOT NULL DEFAULT 0,
	created_at           TEXT NOT NULL DEFAULT '',
	created_by           TEXT NOT NULL DEFAULT '',
	changed_at           TEXT NOT NULL DEFAULT '',
	changed_by           TEXT NOT NULL DEFAULT '',
	sent_to              TEXT NOT NULL DEFAULT '',
	sent_at              TEXT NOT NULL DEFAULT '',
	send_target          TEXT NOT NULL DEFAULT '',
	sent_values          TEXT NOT NULL DEFAULT '',
	maybe_in_asana_since TEXT NOT NULL DEFAULT '',
	returned_at          TEXT NOT NULL DEFAULT '',
	memo_for             TEXT NOT NULL DEFAULT ''
);
CREATE INDEX desk_tasks_place ON desk_tasks(project_gid, section_gid, position);
CREATE INDEX desk_tasks_parent ON desk_tasks(parent_gid, position);
CREATE INDEX desk_tasks_sent_to ON desk_tasks(sent_to);
CREATE TABLE desk_comments (
	gid        TEXT PRIMARY KEY,
	task_gid   TEXT NOT NULL,
	text_md    TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	changed_at TEXT NOT NULL DEFAULT '',
	sent_to    TEXT NOT NULL DEFAULT '',
	maybe_in_asana_since TEXT NOT NULL DEFAULT ''
);
CREATE INDEX desk_comments_task ON desk_comments(task_gid, created_at);
CREATE INDEX desk_comments_sent_to ON desk_comments(sent_to);
-- The newest changes to the desk (the newest 500 rows are kept), for the TUI's 手元の動き.
CREATE TABLE desk_activity (
	id          INTEGER PRIMARY KEY,
	at          TEXT NOT NULL DEFAULT '',
	by          TEXT NOT NULL DEFAULT '',
	action      TEXT NOT NULL DEFAULT '',
	target_gid  TEXT NOT NULL DEFAULT '',
	project_gid TEXT NOT NULL DEFAULT '',
	name        TEXT NOT NULL DEFAULT ''
);
-- rev: one more on every change to the desk (a running TUI reads it to see others'
-- changes); default_project: the gid of 作業メモ.
CREATE TABLE desk_meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL DEFAULT ''
);
INSERT INTO desk_meta(key, value) VALUES('rev', '0');
`,
	// 28: GitHub's pull requests and their links to Asana's tasks (Issue #104, design 5 章).
	// gh_state: the GitHub provider's state, by key (viewer_id, generation, paused_until, …).
	// gh_pulls: the pull requests fetched. item_links: the links across places; only the
	// 'ref' kind for now (#106 adds its columns with ALTER TABLE). No foreign keys, as for
	// the local-only tables.
	`
CREATE TABLE gh_state (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL DEFAULT ''
);
INSERT INTO gh_state(key, value) VALUES('generation', '0');
CREATE TABLE gh_pulls (
	id                 TEXT PRIMARY KEY,
	repo               TEXT NOT NULL,
	number             INTEGER NOT NULL,
	title              TEXT NOT NULL DEFAULT '',
	author             TEXT NOT NULL DEFAULT '',
	author_association TEXT NOT NULL DEFAULT '',
	head_ref           TEXT NOT NULL DEFAULT '',
	state              TEXT NOT NULL DEFAULT '',
	review_decision    TEXT NOT NULL DEFAULT '',
	reviews            TEXT NOT NULL DEFAULT '[]',
	requests           TEXT NOT NULL DEFAULT '[]',
	unresolved         INTEGER NOT NULL DEFAULT 0,
	ci                 TEXT NOT NULL DEFAULT '',
	refs               TEXT NOT NULL DEFAULT '[]',
	refs_open          INTEGER NOT NULL DEFAULT 0,
	refs_asked_at      TEXT NOT NULL DEFAULT '',
	threads            TEXT NOT NULL DEFAULT '',
	review_bodies      TEXT NOT NULL DEFAULT '',
	details_fetched_at TEXT NOT NULL DEFAULT '',
	missing            INTEGER NOT NULL DEFAULT 0,
	updated_at         TEXT NOT NULL DEFAULT '',
	fetched_at         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX gh_pulls_repo ON gh_pulls(repo, number);
CREATE TABLE item_links (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	kind       TEXT NOT NULL,
	src_place  TEXT NOT NULL,
	src_id     TEXT NOT NULL,
	dst_place  TEXT NOT NULL,
	dst_id     TEXT NOT NULL,
	state      TEXT NOT NULL,
	origin     TEXT NOT NULL DEFAULT '',
	actor      TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX item_links_ref ON item_links(src_place, src_id, dst_place, dst_id, origin) WHERE kind = 'ref';
CREATE INDEX item_links_dst ON item_links(dst_place, dst_id);
`,
	// 29: GitHub Projects (v2) and their items (Issue #105, design 4 章). gh_projects: the
	// projects of [github] projects, by their "owner/number" (spec); pass, pass_mark, cursor
	// and complete_at are the round of fetching their items. gh_project_items: the items,
	// with their content (an issue, a pull request, a draft) and their details once opened.
	`
CREATE TABLE gh_projects (
	spec        TEXT PRIMARY KEY,
	id          TEXT NOT NULL DEFAULT '',
	owner       TEXT NOT NULL DEFAULT '',
	owner_kind  TEXT NOT NULL DEFAULT '',
	number      INTEGER NOT NULL DEFAULT 0,
	title       TEXT NOT NULL DEFAULT '',
	closed      INTEGER NOT NULL DEFAULT 0,
	fields      TEXT NOT NULL DEFAULT '[]',
	hidden      INTEGER NOT NULL DEFAULT 0,
	missing     TEXT NOT NULL DEFAULT '',
	updated_at  TEXT NOT NULL DEFAULT '',
	pass        TEXT NOT NULL DEFAULT '',
	pass_mark   TEXT NOT NULL DEFAULT '',
	cursor      TEXT NOT NULL DEFAULT '',
	complete_at TEXT NOT NULL DEFAULT '',
	fetched_at  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX gh_projects_id ON gh_projects(id);
CREATE TABLE gh_project_items (
	id                 TEXT PRIMARY KEY,
	project_id         TEXT NOT NULL,
	position           INTEGER NOT NULL DEFAULT 0,
	type               TEXT NOT NULL,
	content_id         TEXT NOT NULL DEFAULT '',
	repo               TEXT NOT NULL DEFAULT '',
	number             INTEGER NOT NULL DEFAULT 0,
	title              TEXT NOT NULL DEFAULT '',
	state              TEXT NOT NULL DEFAULT '',
	state_reason       TEXT NOT NULL DEFAULT '',
	author             TEXT NOT NULL DEFAULT '',
	author_association TEXT NOT NULL DEFAULT '',
	assignees          TEXT NOT NULL DEFAULT '[]',
	labels             TEXT NOT NULL DEFAULT '[]',
	field_values       TEXT NOT NULL DEFAULT '{}',
	body               TEXT NOT NULL DEFAULT '',
	comments           TEXT NOT NULL DEFAULT '',
	linked_pulls       TEXT NOT NULL DEFAULT '',
	details_fetched_at TEXT NOT NULL DEFAULT '',
	updated_at         TEXT NOT NULL DEFAULT '',
	content_updated_at TEXT NOT NULL DEFAULT '',
	pass               TEXT NOT NULL DEFAULT '',
	fetched_at         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX gh_project_items_project ON gh_project_items(project_id, position);
CREATE INDEX gh_project_items_content ON gh_project_items(content_id);
`,
	// 30: GitHub's changes in the outbox (Issue #106, design 4 章). place: the service an
	// entry is sent to ('asana' or 'github'); Asana's sync, checks and reset touch 'asana'
	// rows only, GitHub's provider 'github' rows only. gh_projects.can_update: the viewer may
	// change the project (viewerCanUpdate).
	`
ALTER TABLE outbox ADD COLUMN place TEXT NOT NULL DEFAULT 'asana';
ALTER TABLE discarded_changes ADD COLUMN place TEXT NOT NULL DEFAULT 'asana';
CREATE INDEX outbox_place ON outbox(place, id);
ALTER TABLE gh_projects ADD COLUMN can_update INTEGER NOT NULL DEFAULT 0;
`,
	// 31: the desk's sends move to item_links (Issue #106 段 2, design 1 章 移行 31; place
	// design 1 章「今の手元の列から移すとき」). A 'sent' row per thing sent (item_links_sent:
	// once each), its state decided in this order: sending (sent_to "local:..."), done
	// (sent_to real), maybe (maybe_in_asana_since), returned (returned_at). The desk's own
	// columns go: an older process still running fails on them rather than sending a task
	// twice (docs/sync.md). The three tables are made again without them, with their rowids
	// (the desk's order) and indexes: 11 DROP COLUMNs made opening a new store 2.5 times
	// slower.
	`
ALTER TABLE item_links ADD COLUMN target      TEXT NOT NULL DEFAULT '';
ALTER TABLE item_links ADD COLUMN sent_values TEXT NOT NULL DEFAULT '';
ALTER TABLE item_links ADD COLUMN since       TEXT NOT NULL DEFAULT '';
ALTER TABLE item_links ADD COLUMN checks      INTEGER NOT NULL DEFAULT 0;
ALTER TABLE item_links ADD COLUMN sent_at     TEXT NOT NULL DEFAULT '';
ALTER TABLE item_links ADD COLUMN returned_at TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX item_links_sent ON item_links(src_place, src_id) WHERE kind = 'sent';
INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, target, sent_values, since, sent_at, returned_at, created_at, updated_at)
SELECT 'sent', 'desk', gid, 'asana', sent_to,
       CASE WHEN sent_to LIKE 'local:%' THEN 'sending' WHEN sent_to <> '' THEN 'done'
            WHEN maybe_in_asana_since <> '' THEN 'maybe' ELSE 'returned' END,
       send_target, sent_values,
       CASE WHEN sent_to LIKE 'local:%' THEN sent_at WHEN sent_to = '' AND maybe_in_asana_since <> '' THEN maybe_in_asana_since ELSE '' END,
       sent_at, returned_at, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM desk_tasks WHERE sent_to <> '' OR maybe_in_asana_since <> '' OR returned_at <> '';
INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, created_at, updated_at)
SELECT 'sent', 'desk', gid, 'asana', sent_to,
       CASE WHEN sent_to LIKE 'local:%' THEN 'sending' WHEN sent_to <> '' THEN 'done' ELSE 'maybe' END,
       CASE WHEN sent_to = '' THEN maybe_in_asana_since ELSE '' END,
       strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM desk_comments WHERE sent_to <> '' OR maybe_in_asana_since <> '';
INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, checks, created_at, updated_at)
SELECT 'sent', 'desk', gid, 'asana', sent_to,
       CASE WHEN sent_to <> '' THEN 'done' ELSE 'sending' END, sending_since, send_checks,
       strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM desk_projects WHERE sent_to <> '' OR sending_since <> '';
CREATE TABLE new_desk_projects (
	gid        TEXT PRIMARY KEY,
	name       TEXT NOT NULL DEFAULT '',
	notes_md   TEXT NOT NULL DEFAULT '',
	color      TEXT NOT NULL DEFAULT '',
	archived   INTEGER NOT NULL DEFAULT 0,
	position   INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	changed_at TEXT NOT NULL DEFAULT '',
	changed_by TEXT NOT NULL DEFAULT ''
);
INSERT INTO new_desk_projects(rowid, gid, name, notes_md, color, archived, position, created_at, created_by, changed_at, changed_by)
SELECT rowid, gid, name, notes_md, color, archived, position, created_at, created_by, changed_at, changed_by FROM desk_projects;
DROP TABLE desk_projects;
ALTER TABLE new_desk_projects RENAME TO desk_projects;
CREATE TABLE new_desk_tasks (
	gid          TEXT PRIMARY KEY,
	project_gid  TEXT NOT NULL DEFAULT '',
	section_gid  TEXT NOT NULL DEFAULT '',
	parent_gid   TEXT NOT NULL DEFAULT '',
	name         TEXT NOT NULL DEFAULT '',
	notes_md     TEXT NOT NULL DEFAULT '',
	completed    INTEGER NOT NULL DEFAULT 0,
	completed_at TEXT NOT NULL DEFAULT '',
	due_on       TEXT NOT NULL DEFAULT '',
	start_on     TEXT NOT NULL DEFAULT '',
	position     INTEGER NOT NULL DEFAULT 0,
	created_at   TEXT NOT NULL DEFAULT '',
	created_by   TEXT NOT NULL DEFAULT '',
	changed_at   TEXT NOT NULL DEFAULT '',
	changed_by   TEXT NOT NULL DEFAULT '',
	memo_for     TEXT NOT NULL DEFAULT ''
);
INSERT INTO new_desk_tasks(rowid, gid, project_gid, section_gid, parent_gid, name, notes_md, completed, completed_at, due_on,
	start_on, position, created_at, created_by, changed_at, changed_by, memo_for)
SELECT rowid, gid, project_gid, section_gid, parent_gid, name, notes_md, completed, completed_at, due_on,
	start_on, position, created_at, created_by, changed_at, changed_by, memo_for FROM desk_tasks;
DROP TABLE desk_tasks;
ALTER TABLE new_desk_tasks RENAME TO desk_tasks;
CREATE INDEX desk_tasks_place ON desk_tasks(project_gid, section_gid, position);
CREATE INDEX desk_tasks_parent ON desk_tasks(parent_gid, position);
CREATE TABLE new_desk_comments (
	gid        TEXT PRIMARY KEY,
	task_gid   TEXT NOT NULL,
	text_md    TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	changed_at TEXT NOT NULL DEFAULT ''
);
INSERT INTO new_desk_comments(rowid, gid, task_gid, text_md, created_at, created_by, changed_at)
SELECT rowid, gid, task_gid, text_md, created_at, created_by, changed_at FROM desk_comments;
DROP TABLE desk_comments;
ALTER TABLE new_desk_comments RENAME TO desk_comments;
CREATE INDEX desk_comments_task ON desk_comments(task_gid, created_at);
`,
	// 32: where local-only things are placed in Asana (Issue #151, design 2 章): one row per
	// Asana task (kind 'task'; later projects and sections) that has local-only subtasks
	// (desk_tasks.parent_gid) or a thread (desk_comments.task_gid), with its name as last
	// known, shown when the task is no longer in the cache. Kept when nothing is placed
	// there any more, so that a restore still has the name. No foreign keys, as for the
	// other desk tables; syncs and resets never touch it.
	`
CREATE TABLE desk_anchors (
	gid         TEXT PRIMARY KEY,
	kind        TEXT NOT NULL,
	name        TEXT NOT NULL DEFAULT '',
	project_gid TEXT NOT NULL DEFAULT '',
	created_at  TEXT NOT NULL DEFAULT '',
	changed_at  TEXT NOT NULL DEFAULT ''
);
`,
	// 33: the local values of Asana's custom fields on local-only tasks (Issue #151 段 3,
	// design 4 章): value in the form of task_custom_fields.value (what Asana takes), display
	// as written (shown when the definition is gone), field_type the field's type when it
	// was written (another type now: the value is detached). Never sent; syncs never touch it.
	`
CREATE TABLE desk_field_values (
	task_gid   TEXT NOT NULL,
	field_gid  TEXT NOT NULL,
	field_type TEXT NOT NULL DEFAULT '',
	value      TEXT NOT NULL DEFAULT 'null',
	display    TEXT NOT NULL DEFAULT '',
	changed_at TEXT NOT NULL DEFAULT '',
	changed_by TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (task_gid, field_gid)
);
`,
	// 34: the confirm tokens of comment writes already used (Issue #194): a token is
	// recorded in the transaction of the write it allows, with its target (the task of an
	// add, the comment of an edit or delete), and a write given a token recorded here is
	// refused, so that one token writes once even when what it was made from comes back (a
	// comment added with it, then deleted). How many tokens a target used is part of the
	// next token, so that a dry run after that gives a new one. Syncs and resets never
	// touch it.
	`
CREATE TABLE comment_confirms_used (
	token   TEXT PRIMARY KEY,
	target  TEXT NOT NULL DEFAULT '',
	used_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX comment_confirms_used_target ON comment_confirms_used(target);
`,
	// 35: who wrote the Asana comment a desk comment was copied from (copy_to_local, Issue
	// #183): the name at the start of its text, kept apart so that --redact can replace it.
	// '' for every other comment, and for those copied before.
	`
ALTER TABLE desk_comments ADD COLUMN source_by TEXT NOT NULL DEFAULT '';
`,
	// 36: the approvals of the agents' writes (Issue #246, design.md 3.2): one row per call
	// of an entry point whose writes wait for the user's approval, and on the outbox the
	// approval an entry belongs to, its number in it, the copy of what was approved and its
	// signature. approved_by has no CHECK: the store checks it (approval.ApprovedBy), so
	// that asagao web (#247) adds user:web without making the table again.
	`
CREATE TABLE approvals (
	id          TEXT PRIMARY KEY,
	scope       TEXT NOT NULL DEFAULT '',
	kind        TEXT NOT NULL DEFAULT '',
	summary     TEXT NOT NULL DEFAULT '',
	created_by  TEXT NOT NULL DEFAULT '',
	created_at  TEXT NOT NULL,
	sealed_at   TEXT NOT NULL DEFAULT '',
	op_count    INTEGER NOT NULL DEFAULT 0,
	state       TEXT NOT NULL DEFAULT 'awaiting_approval',
	account     TEXT NOT NULL DEFAULT '',
	fingerprint TEXT NOT NULL DEFAULT '',
	approved_by TEXT NOT NULL DEFAULT '',
	approved_at TEXT NOT NULL DEFAULT '',
	reason      TEXT NOT NULL DEFAULT '',
	result      TEXT NOT NULL DEFAULT '{}',
	mismatch    INTEGER NOT NULL DEFAULT 0,
	finished_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX approvals_state ON approvals(state, created_at);
ALTER TABLE outbox ADD COLUMN approval_id  TEXT NOT NULL DEFAULT '';
ALTER TABLE outbox ADD COLUMN approval_seq INTEGER NOT NULL DEFAULT 0;
ALTER TABLE outbox ADD COLUMN approved     TEXT NOT NULL DEFAULT '';
ALTER TABLE outbox ADD COLUMN signature    TEXT NOT NULL DEFAULT '';
CREATE INDEX outbox_approval ON outbox(approval_id) WHERE approval_id <> '';
`,
	// 37: the conversations with the agent of [agent] (Issue #262, openspec/changes/archive/2026-12-15-agent-chat
	// design.md 4 章): one row for each conversation (its scope and target, fixed when it
	// starts) and one for each turn whose answer came back. touched orders the conversations
	// by their last turn (one more than the largest, at each turn: updated_at has whole
	// seconds only). Only agentchat.go reads and
	// writes them; a reset deletes them all (the answers sum up the old account's tasks).
	`
CREATE TABLE agent_chats (
	id          TEXT PRIMARY KEY,
	scope       TEXT NOT NULL CHECK (scope IN ('task','tree','project')),
	target_gid  TEXT NOT NULL,
	target_name TEXT NOT NULL DEFAULT '',
	agent       TEXT NOT NULL DEFAULT '',
	created_by  TEXT NOT NULL,
	created_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL,
	touched     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX agent_chats_target ON agent_chats(target_gid, touched);
CREATE TABLE agent_chat_turns (
	chat_id   TEXT NOT NULL REFERENCES agent_chats(id) ON DELETE CASCADE,
	seq       INTEGER NOT NULL,
	question  TEXT NOT NULL,
	answer    TEXT NOT NULL,
	truncated INTEGER NOT NULL DEFAULT 0,
	asked_by  TEXT NOT NULL,
	asked_at  TEXT NOT NULL,
	took_ms   INTEGER NOT NULL DEFAULT 0,
	applied   TEXT NOT NULL DEFAULT '[]',
	PRIMARY KEY (chat_id, seq)
);
`,
	// 38: the changes the sync found to my Asana tasks and the Asana writes dropped (Issue
	// #279, openspec/changes/archive/2026-12-16-watch-jsonl design-asana.md 2 章), read by seq (id, never used
	// again: AUTOINCREMENT). A reset keeps them; another account empties them, which
	// asana_changes_meta.me tells (sync_state, where the account is, goes with a reset).
	// On tasks: when a send to the task was recorded (local_sent_at) and when a sync's pull
	// last wrote it (pulled_at), both by the local clock, to keep my own comment's echo out.
	`
CREATE TABLE asana_changes (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	at           TEXT NOT NULL,
	op           TEXT NOT NULL,
	task_gid     TEXT NOT NULL DEFAULT '',
	project_gids TEXT NOT NULL DEFAULT '[]',
	changed      TEXT NOT NULL DEFAULT '[]',
	modified_at  TEXT NOT NULL DEFAULT '',
	place        TEXT NOT NULL DEFAULT 'asana',
	write_kind   TEXT NOT NULL DEFAULT '',
	discard_id   INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE asana_changes_meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL DEFAULT ''
);
INSERT INTO asana_changes_meta(key, value) SELECT 'me', value FROM sync_state WHERE key = 'me_gid' AND value <> '';
ALTER TABLE tasks ADD COLUMN local_sent_at TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN pulled_at     TEXT NOT NULL DEFAULT '';
`,
	// 39: on the local activity, the projects a row is of (a JSON list, decided when it is
	// written), where a send went (sent_to) and the approval of an approval's row with its
	// kind (Issue #292, openspec/changes/archive/2026-12-18-approval-events design.md 3〜5 章). A row from before
	// keeps '[]' and is read as of its project_gid.
	`
ALTER TABLE desk_activity ADD COLUMN project_gids  TEXT NOT NULL DEFAULT '[]';
ALTER TABLE desk_activity ADD COLUMN sent_to       TEXT NOT NULL DEFAULT '';
ALTER TABLE desk_activity ADD COLUMN approval_id   TEXT NOT NULL DEFAULT '';
ALTER TABLE desk_activity ADD COLUMN approval_kind TEXT NOT NULL DEFAULT '';
`,
	// 40: a local task's kind (Issue #293, openspec/changes/archive/2026-12-18-desk-milestone design.md 3.1):
	// default_task or milestone. No CHECK (the domain and the store check it), so a later
	// kind needs no rebuild. The rows before it were all ordinary tasks.
	`
ALTER TABLE desk_tasks ADD COLUMN resource_subtype TEXT NOT NULL DEFAULT 'default_task';
`,
	// 41: a batch's approval and a person's edits of one (Issue #294,
	// openspec/changes/archive/2026-12-18-approval-edit-batch design-edit.md 4 章): the batch's reason
	// (rationale, never changed after it is written), who changed it last and when
	// (edited_by, edited_at), what was changed (edits: approval.Edits) and whether its
	// batch is still being built (building: approval.BuildDone, BuildBuilding,
	// BuildFailed). An approval's activity row says whether it was changed
	// (approval_edited). The approvals before it were never batches nor changed.
	`
ALTER TABLE approvals ADD COLUMN rationale TEXT NOT NULL DEFAULT '';
ALTER TABLE approvals ADD COLUMN edited_by TEXT NOT NULL DEFAULT '';
ALTER TABLE approvals ADD COLUMN edited_at TEXT NOT NULL DEFAULT '';
ALTER TABLE approvals ADD COLUMN edits     TEXT NOT NULL DEFAULT '{}';
ALTER TABLE approvals ADD COLUMN building  INTEGER NOT NULL DEFAULT 0;
ALTER TABLE desk_activity ADD COLUMN approval_edited INTEGER NOT NULL DEFAULT 0;
`,
	// 42: who does a local task (Issue #296, openspec/changes/archive/2026-12-18-desk-assignee design.md 2・3.2
	// 章): its assignee (me, agent, or '' for not decided, as every task from before),
	// who decided it and when; and the tasks a local task waits on (task_gid waits on
	// dependency_gid). No foreign keys (the desk's rows are deleted together by the store).
	`
ALTER TABLE desk_tasks ADD COLUMN assignee    TEXT NOT NULL DEFAULT '';
ALTER TABLE desk_tasks ADD COLUMN assignee_by TEXT NOT NULL DEFAULT '';
ALTER TABLE desk_tasks ADD COLUMN assignee_at TEXT NOT NULL DEFAULT '';
CREATE TABLE desk_task_deps (
	task_gid       TEXT NOT NULL,
	dependency_gid TEXT NOT NULL,
	created_at     TEXT NOT NULL DEFAULT '',
	created_by     TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (task_gid, dependency_gid)
);
CREATE INDEX desk_task_deps_dependency ON desk_task_deps(dependency_gid);
`,
	// 43: an approval's lane (Issue #303, openspec/changes/archive/2026-12-19-approval-name design.md 3.1): a
	// label the agent gave when it asked (approval.ValidLane), only to filter the approvals;
	// '' is no lane, as every approval from before. Not in the fingerprint. No index (the
	// list is filtered after it is read).
	`
ALTER TABLE approvals ADD COLUMN lane TEXT NOT NULL DEFAULT '';
`,
	// 44: Asana tasks listed in local projects by reference (Issue #313,
	// openspec/changes/archive/2026-12-21-local-link design.md 2.3): task_gid (an Asana task) shows in
	// project_gid's section_gid (desk: gids), after its local tasks, by position. One row
	// per task and local project. asana_projects are the task's Asana projects as last seen
	// (what the sync fetches for it), checked_at when a missing one was last fetched again.
	// No foreign keys (as the other desk_* tables); syncs, resets and logins leave it.
	`
CREATE TABLE desk_links (
	task_gid       TEXT NOT NULL,
	project_gid    TEXT NOT NULL,
	section_gid    TEXT NOT NULL,
	position       INTEGER NOT NULL DEFAULT 0,
	created_at     TEXT NOT NULL DEFAULT '',
	created_by     TEXT NOT NULL DEFAULT '',
	asana_projects TEXT NOT NULL DEFAULT '[]',
	checked_at     TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (task_gid, project_gid)
);
CREATE INDEX desk_links_place ON desk_links(project_gid, section_gid, position);
`,
	// 45: the lane of who wrote an activity row (Issue #315,
	// openspec/changes/archive/2026-12-22-activity-lane design.md 3 章): the TUI's, MCP server's or CLI's lane (approval.ValidLane), an
	// approval's row the approval's; '' is none, as every row from before, the system's and
	// the settling after a sync. An unchecked label. No index (nothing filters by it).
	`
ALTER TABLE desk_activity ADD COLUMN lane TEXT NOT NULL DEFAULT '';
`,
	// 46: the local projects listing a row's Asana task, or one above it, by reference
	// (Issue #319, openspec/changes/archive/2026-12-22-local-project-gids design.md 3 章), as they were when the
	// row was written: a JSON list of desk: gids, sorted; [] for none, as every row from
	// before. No index (the rows are filtered after they are read).
	`
ALTER TABLE asana_changes ADD COLUMN local_project_gids TEXT NOT NULL DEFAULT '[]';
ALTER TABLE desk_activity ADD COLUMN local_project_gids TEXT NOT NULL DEFAULT '[]';
`,
	// 47: the local comment (desk:) an activity row is about (Issue #324,
	// openspec/changes/archive/2026-12-22-desk-comment-author design.md 6 章): of the rows of a comment added,
	// changed, deleted or sent to Asana; '' for the others, and every row from before. No
	// index (nothing filters by it).
	`
ALTER TABLE desk_activity ADD COLUMN comment_gid TEXT NOT NULL DEFAULT '';
`,
	// 48: a local comment the user said needs no reply (Issue #326, openspec/changes/archive/2026-12-23-tui-verbs
	// design.md 7 章): when, '' for the others and every comment from before. Set only by a
	// person in the TUI, on an agent's last comment (desk_awaiting.go); '' again when its text
	// is edited. No index (read with the comment).
	`
ALTER TABLE desk_comments ADD COLUMN reply_waived_at TEXT NOT NULL DEFAULT '';
`,
	// 49: the tasks of a conversation about several marked ones (Issue #326,
	// openspec/changes/archive/2026-12-23-tui-verbs design-5.md 1 章): a JSON list of gids, sorted; [] for the
	// others, and every conversation from before. The scope of such a row is 'task' (the
	// CHECK takes no other name) and its target_gid domain/agentchat.MarkedTarget; the scope
	// read is readmodel.AgentChatMarked (agentchat.go).
	`
ALTER TABLE agent_chats ADD COLUMN marked_gids TEXT NOT NULL DEFAULT '[]';
`,
	// 50: what the fields a change to the desk replaced were (Issue #329,
	// openspec/changes/archive/2026-12-23-tui-leftovers/design-329.md 2 章): a JSON list (store/desk_undo.go), of
	// the changes of a local-only task and of the user's own comments; '' for the others, and
	// every row from before. At most desk.MaxBefore a row and desk.MaxBeforeTotal in all.
	// Read by the TUI alone, never listed.
	`
ALTER TABLE desk_activity ADD COLUMN before TEXT NOT NULL DEFAULT '';
`,
	// 51: the agents that wait for the user, and what the user asked them (Issue #361,
	// openspec/changes/archive/2026-12-23-agent-watch design.md 3 章; read and written by agentwatch.go).
	// agent_watchers.id is a secret: who knows it may take and answer the watcher's
	// requests. Its by, lane and folder are what the agent says it is. agent_requests has no
	// foreign key: a watcher's row may go before its requests; a reset empties it.
	// answered_by is the watcher that answered a turn, '' for the command of [agent] and
	// every turn from before.
	`
CREATE TABLE agent_watchers (
	id       TEXT PRIMARY KEY,
	by       TEXT NOT NULL,
	lane     TEXT NOT NULL DEFAULT '',
	folder   TEXT NOT NULL DEFAULT '',
	projects TEXT NOT NULL DEFAULT '[]',
	takes    INTEGER NOT NULL DEFAULT 0,
	via      TEXT NOT NULL,
	since    TEXT NOT NULL,
	waiting  INTEGER NOT NULL DEFAULT 0,
	ended_at TEXT NOT NULL DEFAULT '',
	seen_at  TEXT NOT NULL
);
CREATE TABLE agent_requests (
	id           TEXT PRIMARY KEY,
	watcher      TEXT NOT NULL,
	watcher_by   TEXT NOT NULL,
	watcher_lane TEXT NOT NULL DEFAULT '',
	state        TEXT NOT NULL CHECK (state IN ('waiting','taken','answered','returned','expired','cancelled')),
	scope        TEXT NOT NULL CHECK (scope IN ('task','tree','project','marked')),
	target_gid   TEXT NOT NULL,
	target_name  TEXT NOT NULL DEFAULT '',
	marked_gids  TEXT NOT NULL DEFAULT '[]',
	question     TEXT NOT NULL,
	stale        INTEGER NOT NULL DEFAULT 0,
	chat_id      TEXT NOT NULL DEFAULT '',
	turn_seq     INTEGER NOT NULL DEFAULT 0,
	asked_by     TEXT NOT NULL,
	asked_at     TEXT NOT NULL,
	expires_at   TEXT NOT NULL,
	taken_at     TEXT NOT NULL DEFAULT '',
	closed_at    TEXT NOT NULL DEFAULT '',
	reason       TEXT NOT NULL DEFAULT '',
	seen_at      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX agent_requests_watcher ON agent_requests(watcher, state);
ALTER TABLE agent_chat_turns ADD COLUMN answered_by TEXT NOT NULL DEFAULT '';
`,
	// 52: why a watcher takes no requests: its server is read-only (the @ window says so,
	// openspec/changes/archive/2026-12-23-agent-watch design-tui.md 2.3).
	`
ALTER TABLE agent_watchers ADD COLUMN read_only INTEGER NOT NULL DEFAULT 0;
`,
}
