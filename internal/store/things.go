package store

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Project struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	Repo string `json:"repo"` // folder of its git repo, or empty
}

type Sprint struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Start    string `json:"start"`
	End      string `json:"end"`
	Finished bool   `json:"finished"`
}

type Label struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type Agent struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CanFinish bool   `json:"can_finish"`
	Seen      string `json:"seen"`
}

// ---- projects ----

func (s *Store) Projects() ([]Project, error) {
	list := []Project{}
	err := each(s.db, "SELECT id,name,slug,repo FROM projects ORDER BY repo='', name COLLATE NOCASE", nil, func(r *sql.Rows) error {
		var p Project
		err := r.Scan(&p.ID, &p.Name, &p.Slug, &p.Repo)
		list = append(list, p)
		return err
	})
	return list, err
}

// Slug turns a name into the word used after #.
func Slug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// SaveProject adds a project when id is 0, and changes it otherwise.
func (s *Store) SaveProject(who Actor, id int64, name, repo string) (*Project, error) {
	if err := who.onlyYou("change projects"); err != nil {
		return nil, err
	}
	repo = strings.TrimSpace(repo)
	if repo != "" {
		if repo == "~" || strings.HasPrefix(repo, "~/") || strings.HasPrefix(repo, `~\`) {
			if home, err := os.UserHomeDir(); err == nil {
				repo = filepath.Join(home, repo[1:])
			}
		}
		if !filepath.IsAbs(repo) {
			return nil, problem("Use the repo's full folder path, or start it with ~/")
		}
		repo = filepath.Clean(repo)
		if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
			return nil, problem("%s isn't a git repo. Check the path, or run git init there first.", repo)
		}
	}
	name = strings.TrimSpace(name)
	if name == "" && repo != "" {
		name = filepath.Base(repo)
	}
	p := &Project{ID: id, Name: name, Slug: Slug(name), Repo: repo}
	if p.Slug == "" {
		return nil, problem("Give the project a name with letters or numbers.")
	}
	err := s.write(func(tx *sql.Tx) error {
		taken, err := exists(tx, "SELECT 1 FROM projects WHERE slug=? AND id<>?", p.Slug, id)
		if err != nil {
			return err
		}
		if taken {
			return problem("You already have a project called %s.", name)
		}
		if id == 0 {
			r, err := tx.Exec("INSERT INTO projects(name,slug,repo,created) VALUES(?,?,?,?)", p.Name, p.Slug, p.Repo, s.stamp())
			if err != nil {
				return err
			}
			p.ID, err = r.LastInsertId()
			return err
		}
		r, err := tx.Exec("UPDATE projects SET name=?,slug=?,repo=? WHERE id=?", p.Name, p.Slug, p.Repo, id)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return notFound("That project doesn't exist any more.")
		}
		return nil
	})
	return p, err
}

// DeleteProject removes an empty project. It never touches the repo.
func (s *Store) DeleteProject(who Actor, id int64) error {
	if err := who.onlyYou("delete projects"); err != nil {
		return err
	}
	return s.write(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM tasks WHERE project_id=?", id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return problem("It still has %s, counting finished ones. Move or delete them first.", plural(n, "task"))
		}
		if err := tx.QueryRow("SELECT COUNT(*) FROM projects").Scan(&n); err != nil {
			return err
		}
		if n == 1 {
			return problem("Keep at least one project.")
		}
		return deleteOne(tx, "projects", id, "There's no project %d.")
	})
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// ---- sprints ----

func (s *Store) Sprints() ([]Sprint, error) { return sprints(s.db) }

func sprints(q querier) ([]Sprint, error) {
	list := []Sprint{}
	err := each(q, "SELECT id,name,start,end,finished<>'' FROM sprints ORDER BY start", nil, func(r *sql.Rows) error {
		var x Sprint
		err := r.Scan(&x.ID, &x.Name, &x.Start, &x.End, &x.Finished)
		list = append(list, x)
		return err
	})
	return list, err
}

var trailingNumber = regexp.MustCompile(`^(.*?)(\d+)$`)

func (s *Store) EndedSprints() ([]Sprint, error) {
	all, err := s.Sprints()
	ended := []Sprint{}
	for _, x := range all {
		if !x.Finished && x.End < s.Today() {
			ended = append(ended, x)
		}
	}
	return ended, err
}

// following suggests the sprint after the last one: next name, next day, same length.
func (s *Store) following(list []Sprint) Sprint {
	if len(list) == 0 {
		return Sprint{Name: "Sprint 1", Start: s.Today(), End: s.Now().AddDate(0, 0, 13).Format(time.DateOnly)}
	}
	last := list[len(list)-1]
	a, _ := date(last.Start)
	b, _ := date(last.End)
	days := int(b.Sub(a).Hours()/24 + 0.5)
	start := b.AddDate(0, 0, 1)
	if today, _ := date(s.Today()); start.Before(today) {
		start = today
	}
	name := "New sprint"
	if m := trailingNumber.FindStringSubmatch(last.Name); m != nil {
		n, _ := strconv.Atoi(m[2])
		name = m[1] + strconv.Itoa(n+1)
	}
	return Sprint{Name: name, Start: start.Format(time.DateOnly), End: start.AddDate(0, 0, days).Format(time.DateOnly)}
}

func (s *Store) NextSprint() (Sprint, error) {
	list, err := s.Sprints()
	return s.following(list), err
}

func (s *Store) SaveSprint(who Actor, x Sprint) (*Sprint, error) {
	if err := who.onlyYou("change sprints"); err != nil {
		return nil, err
	}
	err := s.write(func(tx *sql.Tx) error { return saveSprint(tx, &x) })
	return &x, err
}

func saveSprint(tx *sql.Tx, x *Sprint) error {
	if x.Name = strings.TrimSpace(x.Name); x.Name == "" {
		return problem("Give the sprint a name.")
	}
	a, ok1 := date(x.Start)
	b, ok2 := date(x.End)
	if !ok1 || !ok2 {
		return problem("Choose both dates.")
	}
	if b.Before(a) {
		return problem("The end is before the start.")
	}
	var other string
	err := tx.QueryRow("SELECT name FROM sprints WHERE id<>? AND start<=? AND end>=? LIMIT 1", x.ID, x.End, x.Start).Scan(&other)
	if err == nil {
		return problem("Those dates overlap %s.", other)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if x.ID == 0 {
		r, err := tx.Exec("INSERT INTO sprints(name,start,end) VALUES(?,?,?)", x.Name, x.Start, x.End)
		if err != nil {
			return err
		}
		x.ID, err = r.LastInsertId()
		return err
	}
	r, err := tx.Exec("UPDATE sprints SET name=?,start=?,end=? WHERE id=?", x.Name, x.Start, x.End, x.ID)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return notFound("That sprint doesn't exist any more.")
	}
	return nil
}

// DeleteSprint keeps the sprint's tasks; they just have no sprint.
func (s *Store) DeleteSprint(who Actor, id int64) error {
	if err := who.onlyYou("delete sprints"); err != nil {
		return err
	}
	return s.write(func(tx *sql.Tx) error { return deleteOne(tx, "sprints", id, "There's no sprint %d.") })
}

// FinishSprint closes a sprint. moves says where each unfinished task goes:
// a sprint's id, 0 for no sprint, or -1 for a new sprint made to follow this one.
// Tasks left out go to the next open sprint, or a new one.
func (s *Store) FinishSprint(who Actor, id int64, moves map[int64]int64) (next int64, err error) {
	if err := who.onlyYou("finish sprints"); err != nil {
		return 0, err
	}
	err = s.write(func(tx *sql.Tx) error {
		list, err := sprints(tx)
		if err != nil {
			return err
		}
		var this *Sprint
		open := map[int64]bool{}
		for i, x := range list {
			if x.ID == id {
				this = &list[i]
			} else if !x.Finished {
				open[x.ID] = true
				if next == 0 && this != nil {
					next = x.ID
				}
			}
		}
		if this == nil {
			return notFound("There's no sprint %d.", id)
		}
		if this.Finished {
			return problem("%s is already finished.", this.Name)
		}
		left := []int64{}
		if err := each(tx, "SELECT id FROM tasks WHERE sprint_id=? AND status<>'done'", []any{id}, func(r *sql.Rows) error {
			var i int64
			err := r.Scan(&i)
			left = append(left, i)
			return err
		}); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE sprints SET finished=? WHERE id=?", s.stamp(), id); err != nil {
			return err
		}
		var fresh int64
		for _, t := range left {
			to, given := moves[t]
			if !given {
				if to = next; to == 0 {
					to = -1
				}
			}
			if to == -1 {
				if fresh == 0 {
					x := s.following(list)
					if err := saveSprint(tx, &x); err != nil {
						return err
					}
					fresh = x.ID
				}
				to = fresh
			} else if to != 0 && !open[to] {
				return problem("Choose an open sprint for every task.")
			}
			if _, err := tx.Exec("UPDATE tasks SET sprint_id=? WHERE id=?", null(to), t); err != nil {
				return err
			}
		}
		if next == 0 {
			next = fresh
		}
		return nil
	})
	return next, err
}

// ---- labels ----

func (s *Store) Labels() ([]Label, error) {
	list := []Label{}
	err := each(s.db, "SELECT id,name FROM labels ORDER BY name COLLATE NOCASE", nil, func(r *sql.Rows) error {
		var l Label
		err := r.Scan(&l.ID, &l.Name)
		list = append(list, l)
		return err
	})
	return list, err
}

func (s *Store) SaveLabel(who Actor, id int64, name string) (*Label, error) {
	if id != 0 {
		if err := who.onlyYou("rename labels"); err != nil {
			return nil, err
		}
	}
	l := &Label{ID: id, Name: strings.Join(strings.Fields(name), " ")}
	if l.Name == "" {
		return nil, problem("Give the label a name.")
	}
	err := s.write(func(tx *sql.Tx) error {
		taken, err := exists(tx, "SELECT 1 FROM labels WHERE name=? AND id<>?", l.Name, id)
		if err != nil {
			return err
		}
		if taken {
			return problem("You already have a label called %s.", l.Name)
		}
		if id == 0 {
			r, err := tx.Exec("INSERT INTO labels(name) VALUES(?)", l.Name)
			if err != nil {
				return err
			}
			l.ID, err = r.LastInsertId()
			return err
		}
		r, err := tx.Exec("UPDATE labels SET name=? WHERE id=?", l.Name, id)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return notFound("That label doesn't exist any more.")
		}
		return nil
	})
	return l, err
}

func (s *Store) DeleteLabel(who Actor, id int64) error {
	if err := who.onlyYou("delete labels"); err != nil {
		return err
	}
	return s.write(func(tx *sql.Tx) error { return deleteOne(tx, "labels", id, "There's no label %d.") })
}

// ---- agents ----

func (s *Store) Agents() ([]Agent, error) {
	list := []Agent{}
	err := each(s.db, "SELECT id,name,can_finish,seen FROM agents ORDER BY name COLLATE NOCASE", nil, func(r *sql.Rows) error {
		var a Agent
		err := r.Scan(&a.ID, &a.Name, &a.CanFinish, &a.Seen)
		list = append(list, a)
		return err
	})
	return list, err
}

// AddAgent returns the agent's key. Only a hash of it is kept, so it can't be shown again.
func (s *Store) AddAgent(who Actor, name string, canFinish bool) (*Agent, string, error) {
	if err := who.onlyYou("add agents"); err != nil {
		return nil, "", err
	}
	a := &Agent{Name: strings.Join(strings.Fields(name), " "), CanFinish: canFinish}
	if a.Name == "" {
		return nil, "", problem("Give the agent a name, like Codex.")
	}
	if strings.EqualFold(a.Name, "you") {
		return nil, "", problem("That name means you. Choose another one.")
	}
	key := "st_" + rand.Text()
	err := s.write(func(tx *sql.Tx) error {
		taken, err := exists(tx, "SELECT 1 FROM agents WHERE name=?", a.Name)
		if err != nil {
			return err
		}
		if taken {
			return problem("You already have an agent called %s.", a.Name)
		}
		r, err := tx.Exec("INSERT INTO agents(name,key_hash,can_finish,created) VALUES(?,?,?,?)", a.Name, hashKey(key), canFinish, s.stamp())
		if err != nil {
			return err
		}
		a.ID, err = r.LastInsertId()
		return err
	})
	return a, key, err
}

func (s *Store) DeleteAgent(who Actor, id int64) error {
	if err := who.onlyYou("remove agents"); err != nil {
		return err
	}
	return s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE tasks SET assignee='' WHERE status<>'done' AND assignee=(SELECT name FROM agents WHERE id=?)", id); err != nil {
			return err
		}
		return deleteOne(tx, "agents", id, "There's no agent %d.")
	})
}

// Identify turns a key into the agent it belongs to. An empty key means you.
func (s *Store) Identify(key string) (Actor, error) {
	if key == "" {
		return You, nil
	}
	a := Actor{Agent: true}
	err := s.write(func(tx *sql.Tx) error {
		err := tx.QueryRow("UPDATE agents SET seen=? WHERE key_hash=? RETURNING name,can_finish", s.stamp(), hashKey(key)).Scan(&a.Name, &a.CanFinish)
		if errors.Is(err, sql.ErrNoRows) {
			return forbidden("SIDETRACK_KEY doesn't match any agent. Ask for a new key: st agent add <name>")
		}
		return err
	})
	return a, err
}
