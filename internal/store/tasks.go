package store

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

type Task struct {
	ID        int64   `json:"id"`
	Title     string  `json:"title"`
	Details   string  `json:"details"`
	Kind      string  `json:"kind"`     // task, issue
	Status    string  `json:"status"`   // todo, doing, review, done
	Priority  string  `json:"priority"` // high, medium, low or empty
	Due       string  `json:"due"`
	Repeat    string  `json:"repeat"` // day, weekday, week, month or empty
	ProjectID int64   `json:"project_id"`
	SprintID  int64   `json:"sprint_id"` // 0 means none
	Assignee  string  `json:"assignee"`  // you, an agent's name, or empty
	Labels    []int64 `json:"labels"`
	BlockedBy []int64 `json:"blocked_by"` // only blockers that aren't done
	Created   string  `json:"created"`
	CreatedBy string  `json:"created_by"`
	Updated   string  `json:"updated"`
	Done      string  `json:"done"`
	Question  string  `json:"question"`   // an agent's unanswered question
	Needs     string  `json:"needs"`      // review, question or empty
	Track     string  `json:"track"`      // the last few steps: y for you, a for an agent
	AgentSeen string  `json:"agent_seen"` // when an agent last did something here
	repeatDay int
	pos       float64
}

type Entry struct {
	ID       int64  `json:"id"`
	TaskID   int64  `json:"task_id"`
	Author   string `json:"author"`
	Agent    bool   `json:"agent"`
	Kind     string `json:"kind"` // comment, question, event
	Text     string `json:"text"`
	Created  string `json:"created"`
	Edited   string `json:"edited"`
	Answered bool   `json:"answered"`
}

// Patch holds the fields to change. Nil means leave it alone.
type Patch struct {
	Title     *string  `json:"title"`
	Details   *string  `json:"details"`
	Kind      *string  `json:"kind"`
	Status    *string  `json:"status"`
	Priority  *string  `json:"priority"`
	Due       *string  `json:"due"`
	Repeat    *string  `json:"repeat"`
	ProjectID *int64   `json:"project_id"`
	SprintID  *int64   `json:"sprint_id"`
	Assignee  *string  `json:"assignee"`
	Labels    *[]int64 `json:"labels"`
	BlockedBy *[]int64 `json:"blocked_by"`
}

// Rolled says how to undo finishing a repeating task.
type Rolled struct {
	CopyID int64  `json:"copy_id"`
	Due    string `json:"due"`
	Status string `json:"status"`
	Next   string `json:"next"`
}

var (
	Statuses   = []string{"todo", "doing", "review", "done"}
	Kinds      = []string{"task", "issue"}
	Priorities = []string{"", "high", "medium", "low"}
	Repeats    = []string{"", "day", "weekday", "week", "month"}
)

const taskCols = `id,title,details,kind,status,priority,due,repeat,repeat_day,project_id,
 COALESCE(sprint_id,0),assignee,pos,created,created_by,updated,done`

func scanTask(r interface{ Scan(...any) error }) (*Task, error) {
	t := &Task{Labels: []int64{}, BlockedBy: []int64{}}
	err := r.Scan(&t.ID, &t.Title, &t.Details, &t.Kind, &t.Status, &t.Priority, &t.Due, &t.Repeat, &t.repeatDay,
		&t.ProjectID, &t.SprintID, &t.Assignee, &t.pos, &t.Created, &t.CreatedBy, &t.Updated, &t.Done)
	return t, err
}

// load reads the tasks that match a condition, with everything the board shows.
func load(q querier, where string, args ...any) ([]*Task, error) {
	list, byID := []*Task{}, map[int64]*Task{}
	err := each(q, "SELECT "+taskCols+" FROM tasks WHERE "+where, args, func(r *sql.Rows) error {
		t, err := scanTask(r)
		if err == nil {
			list = append(list, t)
			byID[t.ID] = t
		}
		return err
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	pairs := func(query string, add func(t *Task, id int64)) error {
		return each(q, query, nil, func(r *sql.Rows) error {
			var a, b int64
			err := r.Scan(&a, &b)
			if t := byID[a]; err == nil && t != nil {
				add(t, b)
			}
			return err
		})
	}
	if err := pairs("SELECT task_id,label_id FROM task_labels ORDER BY label_id", func(t *Task, id int64) { t.Labels = append(t.Labels, id) }); err != nil {
		return nil, err
	}
	if err := pairs(`SELECT b.task_id,b.blocker_id FROM task_blocks b JOIN tasks t ON t.id=b.blocker_id
		WHERE t.status<>'done' ORDER BY b.blocker_id`, func(t *Task, id int64) { t.BlockedBy = append(t.BlockedBy, id) }); err != nil {
		return nil, err
	}
	filter, fargs := "", []any{}
	if len(list) == 1 {
		filter, fargs = "WHERE task_id=?", []any{list[0].ID}
	}
	err = each(q, "SELECT task_id,agent,kind,text,created,answered FROM activity "+filter+" ORDER BY id", fargs, func(r *sql.Rows) error {
		var id int64
		var agent, answered bool
		var kind, text, created string
		if err := r.Scan(&id, &agent, &kind, &text, &created, &answered); err != nil {
			return err
		}
		t := byID[id]
		if t == nil {
			return nil
		}
		if agent {
			t.AgentSeen = created
		}
		if kind == "question" && !answered {
			t.Question = text
		}
		if kind != "event" || text == "Started work" || text == "Asked for review" {
			t.Track += map[bool]string{true: "a", false: "y"}[agent]
		}
		return nil
	})
	for _, t := range list {
		if n := len(t.Track); n > 5 {
			t.Track = t.Track[n-5:]
		}
		if !strings.Contains(t.Track, "a") {
			t.Track = "" // the line is drawn only for work an agent has touched
		}
		switch {
		case t.Status == "done":
		case t.Question != "":
			t.Needs = "question"
		case t.Status == "review":
			t.Needs = "review"
		}
	}
	return list, err
}

func getTask(q querier, id int64) (*Task, error) {
	list, err := load(q, "id=?", id)
	if err == nil && len(list) == 0 {
		err = notFound("There's no task %d.", id)
	}
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

func (s *Store) Task(id int64) (*Task, error) { return getTask(s.db, id) }

// Tasks returns everything open, plus the most recently finished.
func (s *Store) Tasks(finished int) ([]*Task, error) {
	return load(s.db, `status<>'done' OR id IN (SELECT id FROM tasks WHERE status='done' ORDER BY done DESC, id DESC LIMIT ?)
		ORDER BY pos, id`, finished)
}

// Finished returns tasks finished between two dates, both included, oldest first.
func (s *Store) Finished(from, to string) ([]*Task, error) {
	a, ok1 := date(from)
	b, ok2 := date(to)
	if !ok1 || !ok2 || b.Before(a) {
		return nil, problem("Use two dates in order, like 2026-10-01 and 2026-12-31.")
	}
	return load(s.db, "status='done' AND done>=? AND done<? ORDER BY done, id",
		a.UTC().Format(time.RFC3339), b.AddDate(0, 0, 1).UTC().Format(time.RFC3339))
}

func (s *Store) Activity(taskID int64) ([]Entry, error) {
	list := []Entry{}
	err := each(s.db, `SELECT id,task_id,author,agent,kind,text,created,edited,answered FROM activity
		WHERE task_id=? ORDER BY id`, []any{taskID}, func(r *sql.Rows) error {
		var e Entry
		err := r.Scan(&e.ID, &e.TaskID, &e.Author, &e.Agent, &e.Kind, &e.Text, &e.Created, &e.Edited, &e.Answered)
		list = append(list, e)
		return err
	})
	return list, err
}

func (s *Store) log(tx *sql.Tx, taskID int64, who Actor, kind, text string) error {
	_, err := tx.Exec("INSERT INTO activity(task_id,author,agent,kind,text,created) VALUES(?,?,?,?,?,?)",
		taskID, who.Name, who.Agent, kind, text, s.stamp())
	return err
}

func (s *Store) CreateTask(who Actor, p Patch) (*Task, error) {
	var out *Task
	err := s.write(func(tx *sql.Tx) error {
		t := &Task{Kind: "task", Status: "todo"}
		if p.Status != nil && *p.Status != "todo" {
			return problem("New tasks start in To do.")
		}
		if p.ProjectID == nil {
			if err := tx.QueryRow("SELECT id FROM projects ORDER BY slug<>'life', id LIMIT 1").Scan(&t.ProjectID); err != nil {
				return problem("Add a project first.")
			}
		}
		if err := s.apply(tx, t, p); err != nil {
			return err
		}
		now := s.stamp()
		r, err := tx.Exec(`INSERT INTO tasks(title,details,kind,status,priority,due,repeat,repeat_day,project_id,sprint_id,assignee,pos,created,created_by,updated)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,(SELECT COALESCE(MIN(pos),0)-1 FROM tasks),?,?,?)`,
			t.Title, t.Details, t.Kind, t.Status, t.Priority, t.Due, t.Repeat, t.repeatDay, t.ProjectID, null(t.SprintID), t.Assignee, now, who.Name, now)
		if err != nil {
			return err
		}
		id, err := r.LastInsertId()
		if err != nil {
			return err
		}
		if err := setLinks(tx, id, p); err != nil {
			return err
		}
		if err := s.log(tx, id, who, "event", "Created this"); err != nil {
			return err
		}
		out, err = getTask(tx, id)
		return err
	})
	return out, err
}

func null(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// apply checks the plain fields of a patch and copies them onto the task.
func (s *Store) apply(tx *sql.Tx, t *Task, p Patch) error {
	if p.Title != nil {
		t.Title = strings.Join(strings.Fields(*p.Title), " ")
	}
	if t.Title == "" {
		return problem("Give it a title.")
	}
	if p.Details != nil {
		t.Details = strings.TrimSpace(*p.Details)
	}
	for _, f := range []struct {
		in   *string
		to   *string
		ok   []string
		what string
	}{{p.Kind, &t.Kind, Kinds, "type"}, {p.Priority, &t.Priority, Priorities, "priority"}, {p.Repeat, &t.Repeat, Repeats, "repeat"}} {
		if f.in != nil {
			if !slices.Contains(f.ok, *f.in) {
				return problem("%q isn't a %s. Use: %s.", *f.in, f.what, strings.Join(nonEmpty(f.ok), ", "))
			}
			*f.to = *f.in
		}
	}
	if p.Due != nil && *p.Due != t.Due {
		if *p.Due != "" {
			d, ok := date(*p.Due)
			if !ok {
				return problem("Use a date like 2027-01-31.")
			}
			t.repeatDay = d.Day()
		}
		t.Due = *p.Due
	}
	if t.Repeat != "" && t.Due == "" {
		t.Due, t.repeatDay = s.Today(), s.Now().Day()
	}
	if p.ProjectID != nil {
		ok, err := exists(tx, "SELECT 1 FROM projects WHERE id=?", *p.ProjectID)
		if err != nil {
			return err
		}
		if !ok {
			return notFound("That project doesn't exist any more.")
		}
		t.ProjectID = *p.ProjectID
	}
	if p.SprintID != nil && *p.SprintID != t.SprintID {
		if *p.SprintID != 0 {
			ok, err := exists(tx, "SELECT 1 FROM sprints WHERE id=? AND finished=''", *p.SprintID)
			if err != nil {
				return err
			}
			if !ok {
				return problem("That sprint is finished or was deleted. Choose another one.")
			}
		}
		t.SprintID = *p.SprintID
	}
	if p.Assignee != nil {
		name := strings.TrimSpace(*p.Assignee)
		if name != "" && !strings.EqualFold(name, "you") {
			err := tx.QueryRow("SELECT name FROM agents WHERE name=?", name).Scan(&name)
			if errors.Is(err, sql.ErrNoRows) {
				return problem("There's no agent called %s. Add it with: st agent add %s", name, name)
			} else if err != nil {
				return err
			}
		}
		if strings.EqualFold(name, "you") {
			name = "you"
		}
		t.Assignee = name
	}
	return nil
}

func nonEmpty(in []string) []string {
	return slices.DeleteFunc(slices.Clone(in), func(v string) bool { return v == "" })
}

func setLinks(tx *sql.Tx, id int64, p Patch) error {
	if p.Labels != nil {
		if _, err := tx.Exec("DELETE FROM task_labels WHERE task_id=?", id); err != nil {
			return err
		}
		for _, l := range *p.Labels {
			if _, err := tx.Exec("INSERT OR IGNORE INTO task_labels SELECT ?,id FROM labels WHERE id=?", id, l); err != nil {
				return err
			}
		}
	}
	if p.BlockedBy != nil {
		// Blockers that are already done aren't shown, so keep them.
		if _, err := tx.Exec(`DELETE FROM task_blocks WHERE task_id=? AND blocker_id IN (SELECT id FROM tasks WHERE status<>'done')`, id); err != nil {
			return err
		}
		for _, b := range *p.BlockedBy {
			ok, err := exists(tx, "SELECT 1 FROM tasks WHERE id=?", b)
			if err != nil {
				return err
			}
			if !ok {
				return notFound("There's no task %d to wait for.", b)
			}
			loop, err := exists(tx, `WITH RECURSIVE up(id) AS (SELECT ? UNION SELECT blocker_id FROM task_blocks JOIN up ON task_id=up.id)
				SELECT 1 FROM up WHERE id=?`, b, id)
			if err != nil {
				return err
			}
			if loop {
				return problem("Task %d is already waiting for this one.", b)
			}
			if _, err := tx.Exec("INSERT OR IGNORE INTO task_blocks VALUES(?,?)", id, b); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) UpdateTask(who Actor, id int64, p Patch) (t *Task, rolled *Rolled, err error) {
	err = s.write(func(tx *sql.Tx) error {
		if t, err = getTask(tx, id); err != nil {
			return err
		}
		before := *t
		if err := s.apply(tx, t, p); err != nil {
			return err
		}
		if err := s.save(tx, t); err != nil {
			return err
		}
		if err := setLinks(tx, id, p); err != nil {
			return err
		}
		if t.Assignee != before.Assignee {
			text := "Assigned this to " + t.Assignee
			if t.Assignee == "" {
				text = "Removed the assignee"
			}
			if err := s.log(tx, id, who, "event", text); err != nil {
				return err
			}
		}
		if p.Status != nil {
			if rolled, err = s.setStatus(tx, who, t, *p.Status); err != nil {
				return err
			}
		}
		t, err = getTask(tx, id)
		return err
	})
	return t, rolled, err
}

func (s *Store) save(tx *sql.Tx, t *Task) error {
	_, err := tx.Exec(`UPDATE tasks SET title=?,details=?,kind=?,status=?,priority=?,due=?,repeat=?,repeat_day=?,project_id=?,
		sprint_id=?,assignee=?,pos=?,updated=?,done=? WHERE id=?`, t.Title, t.Details, t.Kind, t.Status, t.Priority, t.Due, t.Repeat,
		t.repeatDay, t.ProjectID, null(t.SprintID), t.Assignee, t.pos, s.stamp(), t.Done, t.ID)
	return err
}

func (s *Store) setStatus(tx *sql.Tx, who Actor, t *Task, status string) (*Rolled, error) {
	if !slices.Contains(Statuses, status) {
		return nil, problem("%q isn't a status. Use: %s.", status, strings.Join(Statuses, ", "))
	}
	if status == t.Status {
		return nil, nil
	}
	if who.Agent && !who.CanFinish && (status == "done" || t.Status == "done") {
		return nil, forbidden("You can't mark tasks done or reopen them. When your work is ready, run: st task review %d \"what you did\"", t.ID)
	}
	text := map[string]string{"todo": "Moved this to To do", "doing": "Started work", "review": "Asked for review", "done": "Finished this"}[status]
	if t.Status == "review" && status == "doing" && !who.Agent {
		text = "Sent this back"
	}
	if t.Status == "done" {
		text = "Reopened this"
	}
	if err := s.log(tx, t.ID, who, "event", text); err != nil {
		return nil, err
	}
	if who.Agent && status == "doing" {
		t.Assignee = who.Name
	}
	if err := tx.QueryRow("SELECT COALESCE(MIN(pos),0)-1 FROM tasks").Scan(&t.pos); err != nil {
		return nil, err
	}
	var rolled *Rolled
	if status == "done" {
		if _, err := tx.Exec("UPDATE activity SET answered=1 WHERE task_id=? AND kind='question'", t.ID); err != nil {
			return nil, err
		}
		if t.Repeat != "" {
			// Keep a finished copy as history, and move the task to its next date.
			rolled = &Rolled{Due: t.Due, Status: t.Status, Next: s.nextDue(t)}
			r, err := tx.Exec(`INSERT INTO tasks(title,details,kind,status,priority,due,project_id,sprint_id,assignee,pos,created,created_by,updated,done)
				VALUES(?,?,?,'done',?,?,?,?,?,?,?,?,?,?)`, t.Title, t.Details, t.Kind, t.Priority, t.Due, t.ProjectID, null(t.SprintID),
				t.Assignee, t.pos-1, t.Created, t.CreatedBy, s.stamp(), s.stamp())
			if err != nil {
				return nil, err
			}
			if rolled.CopyID, err = r.LastInsertId(); err != nil {
				return nil, err
			}
			if _, err := tx.Exec("INSERT INTO task_labels SELECT ?,label_id FROM task_labels WHERE task_id=?", rolled.CopyID, t.ID); err != nil {
				return nil, err
			}
			t.Due, t.Status = rolled.Next, "todo"
			return rolled, s.save(tx, t)
		}
		t.Done = s.stamp()
	} else {
		t.Done = ""
	}
	t.Status = status
	return nil, s.save(tx, t)
}

func (s *Store) nextDue(t *Task) string {
	d, ok := date(t.Due)
	if !ok {
		d, _ = date(s.Today())
	}
	today := s.Today()
	for {
		switch t.Repeat {
		case "week":
			d = d.AddDate(0, 0, 7)
		case "month":
			first := time.Date(d.Year(), d.Month()+1, 1, 0, 0, 0, 0, d.Location())
			last := first.AddDate(0, 1, -1).Day()
			d = first.AddDate(0, 0, min(max(t.repeatDay, 1), last)-1)
		default:
			d = d.AddDate(0, 0, 1)
			for t.Repeat == "weekday" && (d.Weekday() == time.Saturday || d.Weekday() == time.Sunday) {
				d = d.AddDate(0, 0, 1)
			}
		}
		if v := d.Format(time.DateOnly); v > today {
			return v
		}
	}
}

// Move puts a task in a column, just before another task or at the end.
func (s *Store) Move(who Actor, id int64, status string, before int64) (t *Task, rolled *Rolled, err error) {
	err = s.write(func(tx *sql.Tx) error {
		if t, err = getTask(tx, id); err != nil {
			return err
		}
		if rolled, err = s.setStatus(tx, who, t, status); err != nil || rolled != nil {
			return err
		}
		ids := []int64{}
		if err := each(tx, "SELECT id FROM tasks WHERE status=? AND id<>? ORDER BY pos,id", []any{status, id}, func(r *sql.Rows) error {
			var i int64
			err := r.Scan(&i)
			ids = append(ids, i)
			return err
		}); err != nil {
			return err
		}
		at := slices.Index(ids, before)
		if at < 0 {
			at = len(ids)
		}
		for n, i := range slices.Insert(ids, at, id) {
			if _, err := tx.Exec("UPDATE tasks SET pos=? WHERE id=?", n, i); err != nil {
				return err
			}
		}
		t, err = getTask(tx, id)
		return err
	})
	return t, rolled, err
}

func (s *Store) DeleteTask(who Actor, id int64) error {
	if err := who.onlyYou("delete tasks"); err != nil {
		return err
	}
	return s.write(func(tx *sql.Tx) error {
		return deleteOne(tx, "tasks", id, "There's no task %d.")
	})
}

func deleteOne(tx *sql.Tx, table string, id int64, missing string) error {
	r, err := tx.Exec("DELETE FROM "+table+" WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return notFound(missing, id)
	}
	return nil
}

// Comment adds a note. When you comment, the agent's open question counts as answered.
func (s *Store) Comment(who Actor, taskID int64, text string, question bool) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return problem("Write something first.")
	}
	return s.write(func(tx *sql.Tx) error {
		t, err := getTask(tx, taskID)
		if err != nil {
			return err
		}
		kind := "comment"
		if question {
			if t.Status == "done" {
				return problem("Task %d is done, so nobody would see the question.", taskID)
			}
			kind = "question"
		}
		if question || !who.Agent {
			if _, err := tx.Exec("UPDATE activity SET answered=1 WHERE task_id=? AND kind='question'", taskID); err != nil {
				return err
			}
		}
		if err := s.log(tx, taskID, who, kind, text); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE tasks SET updated=? WHERE id=?", s.stamp(), taskID)
		return err
	})
}

func ownComment(tx *sql.Tx, who Actor, id int64) error {
	var author, kind string
	err := tx.QueryRow("SELECT author,kind FROM activity WHERE id=?", id).Scan(&author, &kind)
	if errors.Is(err, sql.ErrNoRows) || err == nil && kind == "event" {
		return notFound("There's no comment %d.", id)
	}
	if err == nil && author != who.Name {
		return forbidden("You can only change your own comments.")
	}
	return err
}

func (s *Store) EditComment(who Actor, id int64, text string) error {
	if text = strings.TrimSpace(text); text == "" {
		return problem("Write something first.")
	}
	return s.write(func(tx *sql.Tx) error {
		if err := ownComment(tx, who, id); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE activity SET text=?,edited=? WHERE id=?", text, s.stamp(), id)
		return err
	})
}

func (s *Store) DeleteComment(who Actor, id int64) error {
	return s.write(func(tx *sql.Tx) error {
		if err := ownComment(tx, who, id); err != nil {
			return err
		}
		return deleteOne(tx, "activity", id, "There's no comment %d.")
	})
}
