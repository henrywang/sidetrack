package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func (s *Store) CountFinished() (n int, err error) {
	err = s.db.QueryRow("SELECT COUNT(*) FROM tasks WHERE status='done'").Scan(&n)
	return
}

// Export returns everything as plain data, so you're never locked in.
func (s *Store) Export() (map[string]any, error) {
	out := map[string]any{"app": "sidetrack", "format": 1, "exported": s.stamp()}
	var err error
	if out["projects"], err = s.Projects(); err != nil {
		return nil, err
	}
	if out["sprints"], err = s.Sprints(); err != nil {
		return nil, err
	}
	if out["labels"], err = s.Labels(); err != nil {
		return nil, err
	}
	if out["tasks"], err = load(s.db, "1 ORDER BY id"); err != nil {
		return nil, err
	}
	log := []Entry{}
	err = each(s.db, "SELECT id,task_id,author,agent,kind,text,created,edited,answered FROM activity ORDER BY id", nil, func(r *sql.Rows) error {
		var e Entry
		err := r.Scan(&e.ID, &e.TaskID, &e.Author, &e.Agent, &e.Kind, &e.Text, &e.Created, &e.Edited, &e.Answered)
		log = append(log, e)
		return err
	})
	out["activity"] = log
	return out, err
}

// ReportItem is one finished task with everything said about it.
type ReportItem struct {
	Task
	Project  string   `json:"project"`
	Sprint   string   `json:"sprint"`
	LabelSet []string `json:"label_names"`
	Comments []Entry  `json:"comments"`
}

type Report struct {
	From  string       `json:"from"`
	To    string       `json:"to"`
	Tasks []ReportItem `json:"tasks"`
}

func (s *Store) Report(from, to string) (*Report, error) {
	tasks, err := s.Finished(from, to)
	if err != nil {
		return nil, err
	}
	projects, sprintNames, labels := map[int64]string{}, map[int64]string{}, map[int64]string{}
	ps, err := s.Projects()
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		projects[p.ID] = p.Name
	}
	ss, err := s.Sprints()
	if err != nil {
		return nil, err
	}
	for _, x := range ss {
		sprintNames[x.ID] = x.Name
	}
	ls, err := s.Labels()
	if err != nil {
		return nil, err
	}
	for _, l := range ls {
		labels[l.ID] = l.Name
	}
	r := &Report{From: from, To: to, Tasks: []ReportItem{}}
	for _, t := range tasks {
		item := ReportItem{Task: *t, Project: projects[t.ProjectID], Sprint: sprintNames[t.SprintID], LabelSet: []string{}, Comments: []Entry{}}
		for _, l := range t.Labels {
			item.LabelSet = append(item.LabelSet, labels[l])
		}
		log, err := s.Activity(t.ID)
		if err != nil {
			return nil, err
		}
		for _, e := range log {
			if e.Kind != "event" {
				item.Comments = append(item.Comments, e)
			}
		}
		r.Tasks = append(r.Tasks, item)
	}
	return r, nil
}

// Markdown writes the report for a person or an agent to read.
func (r *Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Finished work, %s to %s\n\n%s\n", r.From, r.To, plural(len(r.Tasks), "task"))
	seen := map[string]bool{}
	for _, first := range r.Tasks {
		if seen[first.Project] {
			continue
		}
		seen[first.Project] = true
		fmt.Fprintf(&b, "\n## %s\n", first.Project)
		for _, t := range r.Tasks {
			if t.Project != first.Project {
				continue
			}
			who := t.Assignee
			if who == "" {
				who = "you"
			}
			fmt.Fprintf(&b, "\n### %d. %s\n\n- Type: %s\n- Finished: %s\n- Done by: %s\n", t.ID, t.Title, t.Kind, localDay(t.Done), who)
			if t.Priority != "" {
				fmt.Fprintf(&b, "- Priority: %s\n", t.Priority)
			}
			if t.Sprint != "" {
				fmt.Fprintf(&b, "- Sprint: %s\n", t.Sprint)
			}
			if len(t.LabelSet) > 0 {
				fmt.Fprintf(&b, "- Labels: %s\n", strings.Join(t.LabelSet, ", "))
			}
			if t.Details != "" {
				fmt.Fprintf(&b, "\n%s\n", t.Details)
			}
			for _, c := range t.Comments {
				fmt.Fprintf(&b, "\n> **%s, %s:** %s\n", c.Author, localDay(c.Created), strings.ReplaceAll(c.Text, "\n", "\n> "))
			}
		}
	}
	return b.String()
}

func localDay(stamp string) string {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return stamp
	}
	return t.Local().Format(time.DateOnly)
}
