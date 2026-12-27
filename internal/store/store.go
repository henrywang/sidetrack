// Package store keeps all of Sidetrack's data in one SQLite file.
//
// Every rule lives here, so the web page and the st command always agree.
package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
)

// Problem is an error the person (or agent) can act on. Its text is shown as is.
type Problem struct {
	Text string
	Code int // the matching HTTP status
}

func (p *Problem) Error() string { return p.Text }

func problem(format string, a ...any) error {
	return &Problem{Text: fmt.Sprintf(format, a...), Code: 400}
}
func notFound(format string, a ...any) error {
	return &Problem{Text: fmt.Sprintf(format, a...), Code: 404}
}
func forbidden(format string, a ...any) error {
	return &Problem{Text: fmt.Sprintf(format, a...), Code: 403}
}

// Actor is whoever is making a change: you, or one of your agents.
type Actor struct {
	Name      string
	Agent     bool
	CanFinish bool
}

// You is the person who owns this copy of Sidetrack.
var You = Actor{Name: "you", CanFinish: true}

func (a Actor) onlyYou(what string) error {
	if a.Agent {
		return forbidden("Agents can't %s. Leave a comment to ask for it instead.", what)
	}
	return nil
}

type Store struct {
	db  *sql.DB
	Dir string
	Now func() time.Time // replaced in tests
}

// DefaultDir is where data lives: next to other apps' data on each system.
func DefaultDir() (string, error) {
	if d := os.Getenv("SIDETRACK_HOME"); d != "" {
		return filepath.Abs(d)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Sidetrack"), nil
	case "windows":
		if d := os.Getenv("LocalAppData"); d != "" {
			return filepath.Join(d, "Sidetrack"), nil
		}
		return filepath.Join(home, "AppData", "Local", "Sidetrack"), nil
	default:
		if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
			return filepath.Join(d, "sidetrack"), nil
		}
		return filepath.Join(home, ".local", "share", "sidetrack"), nil
	}
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	dsn := fileURI(filepath.ToSlash(filepath.Join(dir, "sidetrack.db"))) +
		"?_txlock=immediate&_pragma=busy_timeout(8000)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, Dir: dir, Now: time.Now}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("couldn't open the data in %s: %w", dir, err)
	}
	return s, nil
}

// The usual file:///C:/... fails on Windows: the driver keeps the slash before
// the drive letter, and Windows rejects /C:/... as a path.
func fileURI(path string) string {
	if strings.HasPrefix(path, "/") {
		return (&url.URL{Scheme: "file", Path: path}).String()
	}
	return "file:" + (&url.URL{Path: path}).EscapedPath()
}

func (s *Store) Close() error { return s.db.Close() }

// Each entry runs once, in order. Never change an old one; add a new one.
var migrations = []string{`
CREATE TABLE meta(rev INTEGER NOT NULL);
INSERT INTO meta VALUES(1);
CREATE TABLE projects(
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, slug TEXT NOT NULL UNIQUE,
  repo TEXT NOT NULL DEFAULT '', created TEXT NOT NULL);
CREATE TABLE agents(
  id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE, key_hash TEXT NOT NULL UNIQUE,
  can_finish INTEGER NOT NULL DEFAULT 0, created TEXT NOT NULL, seen TEXT NOT NULL DEFAULT '');
CREATE TABLE sprints(
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, start TEXT NOT NULL, end TEXT NOT NULL,
  finished TEXT NOT NULL DEFAULT '');
CREATE TABLE labels(id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE);
CREATE TABLE tasks(
  id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, details TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'task', status TEXT NOT NULL DEFAULT 'todo',
  priority TEXT NOT NULL DEFAULT '', due TEXT NOT NULL DEFAULT '',
  repeat TEXT NOT NULL DEFAULT '', repeat_day INTEGER NOT NULL DEFAULT 0,
  project_id INTEGER NOT NULL REFERENCES projects(id),
  sprint_id INTEGER REFERENCES sprints(id) ON DELETE SET NULL,
  assignee TEXT NOT NULL DEFAULT '', pos REAL NOT NULL,
  created TEXT NOT NULL, created_by TEXT NOT NULL, updated TEXT NOT NULL, done TEXT NOT NULL DEFAULT '');
CREATE INDEX tasks_status ON tasks(status, pos);
CREATE TABLE task_labels(
  task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  label_id INTEGER NOT NULL REFERENCES labels(id) ON DELETE CASCADE, PRIMARY KEY(task_id, label_id));
CREATE TABLE task_blocks(
  task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  blocker_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, PRIMARY KEY(task_id, blocker_id));
CREATE TABLE activity(
  id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  author TEXT NOT NULL, agent INTEGER NOT NULL, kind TEXT NOT NULL, text TEXT NOT NULL,
  created TEXT NOT NULL, edited TEXT NOT NULL DEFAULT '', answered INTEGER NOT NULL DEFAULT 0);
CREATE INDEX activity_task ON activity(task_id, id);
`}

func (s *Store) migrate() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return errors.New("it was made by a newer version of Sidetrack. Update this copy first")
	}
	if version == len(migrations) {
		return nil
	}
	for _, m := range migrations[version:] {
		if _, err := tx.Exec(m); err != nil {
			return err
		}
	}
	if version == 0 {
		if _, err := tx.Exec("INSERT INTO projects(name,slug,created) VALUES('Life','life',?)", s.stamp()); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", len(migrations))); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) stamp() string { return s.Now().UTC().Format(time.RFC3339) }

// Today is the current date where the person is.
func (s *Store) Today() string { return s.Now().Format(time.DateOnly) }

// write runs fn in one transaction and tells open pages that something changed.
func (s *Store) write(fn func(tx *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE meta SET rev=rev+1"); err != nil {
		return err
	}
	return tx.Commit()
}

// Rev goes up with every change, whichever program made it.
func (s *Store) Rev() (rev int64, err error) {
	err = s.db.QueryRow("SELECT rev FROM meta").Scan(&rev)
	return
}

// Backup writes a complete, consistent copy of the data to a new file.
func (s *Store) Backup(path string) error {
	if _, err := os.Stat(path); err == nil {
		return problem("%s already exists. Choose another name.", path)
	}
	_, err := s.db.Exec("VACUUM INTO ?", path)
	if err == nil {
		err = os.Chmod(path, 0o600)
	}
	return err
}

type querier interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

func each(q querier, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := q.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func exists(q querier, query string, args ...any) (bool, error) {
	var n int
	err := q.QueryRow("SELECT EXISTS("+query+")", args...).Scan(&n)
	return n == 1, err
}

func hashKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

func date(v string) (time.Time, bool) {
	t, err := time.ParseInLocation(time.DateOnly, v, time.Local)
	return t, err == nil && t.Format(time.DateOnly) == v
}
