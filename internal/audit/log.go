package audit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/settings"
)

// Log appends the lines of one process to the file of [audit] (design.md 1, 2.6). It reads
// [audit] again for each line (a running TUI or MCP server follows the settings), and
// knows the process's entry point (tui, cli, cli:agent, mcp:<name>): the By of a line
// whose context carries no Who. A nil *Log records nothing.
type Log struct {
	load func() (settings.AuditConfig, error)
	pid  int
	now  func() time.Time
	home func() (string, error)

	mu    sync.Mutex
	entry string
	last  *settings.AuditConfig
}

// New is the Log of a process whose entry point is entry, reading [audit] with load (the
// wiring's: config.toml read again).
func New(entry string, load func() (settings.AuditConfig, error)) *Log {
	return &Log{load: load, pid: os.Getpid(), now: time.Now, home: os.UserHomeDir, entry: entry}
}

// SetEntry changes the process's entry point (the MCP server, once its client has named
// itself).
func (l *Log) SetEntry(by string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entry = by
}

// Entry is the process's entry point.
func (l *Log) Entry() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.entry
}

// Write appends the line of r, the version, the time and the process filled in, and By,
// Tool and (for queued and refused lines) Call from ctx where r leaves them empty: By is
// the Who's, else the process's entry point; Tool the Who's, else ToolUnknown. A queued or
// result line counts for ctx's call (CallLines), whether [audit] is on or not.
//
// The error is what to tell (design.md 5): the line could not be written, [audit] is
// wrong, or the settings could not be read (the [audit] last read was used). nil when the
// line was written, or [audit] file is empty.
//
// The error is also told to ctx's WithNotify.
func (l *Log) Write(ctx context.Context, r Record) error {
	if r.Event != EventRefused {
		countLine(ctx)
	}
	if l == nil {
		return nil
	}
	err := l.write(ctx, r)
	notify(ctx, err)
	return err
}

func (l *Log) write(ctx context.Context, r Record) error {
	path, text, warn := l.target()
	if path == "" {
		return warn
	}
	l.fill(ctx, &r)
	b, err := encode(r, text, l.now(), l.pid)
	if err == nil {
		err = privfile.AppendLine(path, b)
	}
	if err != nil {
		return errors.Join(warn, i18n.Errorf(tAuditWriteFailed, path, err))
	}
	return warn
}

// Check says whether a line could be written now, without writing one (what the entry
// points tell when they start, design.md 5): nil when [audit] file is empty, or is a path
// whose folder is there and whose file, if there, may be appended to.
func (l *Log) Check() error {
	if l == nil {
		return nil
	}
	path, _, warn := l.target()
	if path == "" {
		return warn
	}
	if err := privfile.CheckAppend(path); err != nil {
		return errors.Join(warn, i18n.Errorf(tAuditWriteFailed, path, err))
	}
	return warn
}

// target is the file to write to ("" when none) and [audit] text, and what to tell:
// [audit] is wrong or refused, or the settings could not be read (the [audit] last read
// is used).
func (l *Log) target() (string, string, error) {
	cfg, warn := l.config()
	if cfg.OthersCanWrite {
		return "", "", errors.Join(warn, i18n.Errorf(tOthersCanWrite))
	}
	if cfg.File == "" {
		return "", "", warn
	}
	path, err := l.path(cfg)
	if err != nil {
		return "", "", errors.Join(warn, err)
	}
	return path, cfg.Text, warn
}

// config reads [audit]: when the settings cannot be read, the [audit] last read, and why.
func (l *Log) config() (settings.AuditConfig, error) {
	cfg, err := l.load()
	l.mu.Lock()
	defer l.mu.Unlock()
	if err == nil {
		l.last = &cfg
		return cfg, nil
	}
	if l.last == nil {
		return settings.AuditConfig{}, i18n.Errorf(tConfigNever, err)
	}
	return *l.last, i18n.Errorf(tConfigUnreadable, err)
}

// path is [audit] file to write, with [audit] text checked too: absolute, or "~/" and the
// home folder. A relative path, ~user and environment variables are refused (design.md 1).
func (l *Log) path(cfg settings.AuditConfig) (string, error) {
	switch cfg.Text {
	case "", settings.AuditTextCut, settings.AuditTextHide, settings.AuditTextFull:
	default:
		return "", i18n.Errorf(tBadText, cfg.Text)
	}
	f := cfg.File
	if rest, ok := strings.CutPrefix(f, "~/"); ok {
		home, err := l.home()
		if err == nil && !filepath.IsAbs(home) {
			err = errors.New(home)
		}
		if err != nil {
			return "", i18n.Errorf(tNoHome, err)
		}
		f = filepath.Join(home, rest)
	} else if !filepath.IsAbs(f) {
		return "", i18n.Errorf(tBadFile, cfg.File)
	}
	f = filepath.Clean(f)
	if strings.HasSuffix(cfg.File, "/") || f == filepath.Dir(f) {
		return "", i18n.Errorf(tBadFile, cfg.File)
	}
	return f, nil
}

func (l *Log) fill(ctx context.Context, r *Record) {
	w, ok := WhoFrom(ctx)
	if r.By == "" {
		if ok && w.By != "" {
			r.By = w.By
		} else {
			r.By = l.Entry()
		}
	}
	if r.Tool == "" {
		if ok && w.Tool != "" {
			r.Tool = w.Tool
		} else {
			r.Tool = ToolUnknown
		}
	}
	if r.Call == "" && (r.Event == EventQueued || r.Event == EventRefused) {
		r.Call = CallID(ctx)
	}
}
