package store

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "my data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.Now = func() time.Time { return time.Date(2026, 12, 26, 9, 0, 0, 0, time.Local) } // a Saturday
	return s
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fails(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got error %v, want one containing %q", err, want)
	}
}

func add(t *testing.T, s *Store, text string) *Task {
	t.Helper()
	q, err := s.ParseQuick(text)
	ok(t, err)
	task, err := s.CreateTask(You, q.Patch())
	ok(t, err)
	return task
}

func TestQuickAdd(t *testing.T) {
	s := open(t)
	_, err := s.SaveLabel(You, 0, "home")
	ok(t, err)
	for _, c := range []struct{ in, title, due, repeat, priority string }{
		{"Call dentist tomorrow #life", "Call dentist", "2026-12-27", "", ""},
		{"Water plants every week", "Water plants", "", "week", ""},
		{"Read the monday report", "Read the monday report", "", "", ""},
		{"Plan on friday !high", "Plan", "2027-01-01", "", "high"},
		{"Gym saturday", "Gym", "2027-01-02", "", ""}, // today is Saturday, so next week
		{"Fix #123", "Fix #123", "", "", ""},
		{"Ship 2027-02-30", "Ship 2027-02-30", "", "", ""},
		{"tomorrow", "tomorrow", "", "", ""},
	} {
		q, err := s.ParseQuick(c.in)
		ok(t, err)
		if q.Title != c.title || q.Due != c.due || q.Repeat != c.repeat || q.Priority != c.priority {
			t.Errorf("%q became %+v", c.in, q)
		}
	}
	q, _ := s.ParseQuick("Mop #home #life")
	if q.Title != "Mop" || q.ProjectID == 0 || len(q.Labels) != 1 {
		t.Errorf("tags: %+v", q)
	}
}

func TestRepeatsRollForward(t *testing.T) {
	s := open(t)
	task := add(t, s, "Pay rent monthly")
	_, _, err := s.UpdateTask(You, task.ID, Patch{Due: ptr("2026-10-31")})
	ok(t, err)
	got, rolled, err := s.UpdateTask(You, task.ID, Patch{Status: ptr("done")})
	ok(t, err)
	if got.Due != "2026-12-31" || got.Status != "todo" || rolled == nil {
		t.Fatalf("rolled to %s %s", got.Due, got.Status)
	}
	s.Now = func() time.Time { return time.Date(2027, 1, 31, 9, 0, 0, 0, time.Local) }
	got, _, err = s.UpdateTask(You, task.ID, Patch{Status: ptr("done")})
	ok(t, err)
	if got.Due != "2027-02-28" {
		t.Fatalf("February gave %s", got.Due)
	}
	s.Now = func() time.Time { return time.Date(2027, 2, 28, 9, 0, 0, 0, time.Local) }
	got, _, err = s.UpdateTask(You, task.ID, Patch{Status: ptr("done")})
	ok(t, err)
	if got.Due != "2027-03-31" {
		t.Fatalf("March should go back to the 31st, got %s", got.Due)
	}
	done, err := s.Finished("2026-12-01", "2027-02-28")
	ok(t, err)
	if len(done) != 3 {
		t.Fatalf("history has %d entries, want 3", len(done))
	}
}

func TestAgentRules(t *testing.T) {
	s := open(t)
	task := add(t, s, "Fix login")
	_, key, err := s.AddAgent(You, "Codex", false)
	ok(t, err)
	codex, err := s.Identify(key)
	ok(t, err)
	_, err = s.Identify("st_wrong")
	fails(t, err, "doesn't match")

	got, _, err := s.UpdateTask(codex, task.ID, Patch{Status: ptr("doing")})
	ok(t, err)
	if got.Assignee != "Codex" || got.Track != "a" {
		t.Fatalf("starting should assign the agent: %+v", got)
	}
	_, _, err = s.UpdateTask(codex, task.ID, Patch{Status: ptr("done")})
	fails(t, err, "st task review")
	_, _, err = s.Move(codex, task.ID, "done", 0)
	fails(t, err, "st task review")
	fails(t, s.DeleteTask(codex, task.ID), "can't delete")
	_, err = s.FinishSprint(codex, 1, nil)
	fails(t, err, "can't finish")
	_, _, err = s.AddAgent(codex, "Evil", true)
	fails(t, err, "can't add")

	ok(t, s.Comment(codex, task.ID, "Is 30 seconds right?", true))
	got, _ = s.Task(task.ID)
	if got.Needs != "question" || got.Question == "" {
		t.Fatalf("a question should need you: %+v", got)
	}
	ok(t, s.Comment(You, task.ID, "Yes", false))
	got, _ = s.Task(task.ID)
	if got.Needs != "" || got.Track != "aay" {
		t.Fatalf("your comment should answer it: %+v", got)
	}
	log, _ := s.Activity(task.ID)
	mine := log[len(log)-1]
	fails(t, s.EditComment(codex, mine.ID, "No"), "your own")
	fails(t, s.DeleteComment(You, log[0].ID), "no comment") // events can't be deleted
	ok(t, s.EditComment(You, mine.ID, "Yes, 30"))

	got, _, err = s.UpdateTask(codex, task.ID, Patch{Status: ptr("review")})
	ok(t, err)
	if got.Needs != "review" {
		t.Fatal("review should need you")
	}
	_, _, err = s.UpdateTask(You, task.ID, Patch{Status: ptr("done")})
	ok(t, err)
	_, _, err = s.UpdateTask(codex, task.ID, Patch{Status: ptr("doing")})
	fails(t, err, "can't mark")

	agents, _ := s.Agents()
	other := add(t, s, "Other")
	_, _, err = s.UpdateTask(You, other.ID, Patch{Assignee: ptr("codex")})
	ok(t, err)
	ok(t, s.DeleteAgent(You, agents[0].ID))
	got, _ = s.Task(other.ID)
	if got.Assignee != "" {
		t.Fatal("removing an agent should free its open tasks")
	}
	_, err = s.Identify(key)
	fails(t, err, "doesn't match")
}

func TestSprints(t *testing.T) {
	s := open(t)
	next, _ := s.NextSprint()
	five, err := s.SaveSprint(You, Sprint{Name: "Sprint 5", Start: "2026-12-22", End: "2027-01-04"})
	ok(t, err)
	if next.Name != "Sprint 1" || next.Start != "2026-12-26" {
		t.Fatalf("first suggestion: %+v", next)
	}
	next, _ = s.NextSprint()
	if next != (Sprint{Name: "Sprint 6", Start: "2027-01-05", End: "2027-01-18"}) {
		t.Fatalf("next suggestion: %+v", next)
	}
	_, err = s.SaveSprint(You, Sprint{Name: "X", Start: "2027-01-04", End: "2027-01-09"})
	fails(t, err, "overlap Sprint 5")
	_, err = s.SaveSprint(You, Sprint{Name: "X", Start: "2027-02-04", End: "2027-01-09"})
	fails(t, err, "before the start")

	a, b, c := add(t, s, "A"), add(t, s, "B"), add(t, s, "C")
	for _, x := range []*Task{a, b, c} {
		_, _, err = s.UpdateTask(You, x.ID, Patch{SprintID: &five.ID})
		ok(t, err)
	}
	_, _, err = s.UpdateTask(You, c.ID, Patch{Status: ptr("done")})
	ok(t, err)
	id, err := s.FinishSprint(You, five.ID, map[int64]int64{a.ID: 0})
	ok(t, err)
	a, _ = s.Task(a.ID)
	b, _ = s.Task(b.ID)
	c, _ = s.Task(c.ID)
	if a.SprintID != 0 || b.SprintID != id || id == 0 || c.SprintID != five.ID {
		t.Fatalf("after finishing: %d %d %d, new %d", a.SprintID, b.SprintID, c.SprintID, id)
	}
	_, _, err = s.UpdateTask(You, a.ID, Patch{SprintID: &five.ID})
	fails(t, err, "finished")
	_, err = s.FinishSprint(You, five.ID, nil)
	fails(t, err, "already finished")
	ok(t, s.DeleteSprint(You, id))
	b, _ = s.Task(b.ID)
	if b.SprintID != 0 {
		t.Fatal("deleting a sprint should keep its tasks without one")
	}
}

func TestMoveAndOrder(t *testing.T) {
	s := open(t)
	a, b, c := add(t, s, "A"), add(t, s, "B"), add(t, s, "C")
	order := func(status string) (out []int64) {
		list, err := s.Tasks(50)
		ok(t, err)
		for _, x := range list {
			if x.Status == status {
				out = append(out, x.ID)
			}
		}
		return
	}
	if !slices.Equal(order("todo"), []int64{c.ID, b.ID, a.ID}) {
		t.Fatal("new tasks should be first", order("todo"))
	}
	_, _, err := s.Move(You, c.ID, "todo", 0)
	ok(t, err)
	_, _, err = s.Move(You, a.ID, "todo", b.ID)
	ok(t, err)
	if !slices.Equal(order("todo"), []int64{a.ID, b.ID, c.ID}) {
		t.Fatal("reorder", order("todo"))
	}
	_, _, err = s.Move(You, a.ID, "doing", 0)
	ok(t, err)
	_, _, err = s.Move(You, c.ID, "doing", 0)
	ok(t, err)
	if !slices.Equal(order("doing"), []int64{a.ID, c.ID}) {
		t.Fatal("drop at the end", order("doing"))
	}
}

func TestBlockersProjectsAndLabels(t *testing.T) {
	s := open(t)
	a, b := add(t, s, "A"), add(t, s, "B")
	_, _, err := s.UpdateTask(You, a.ID, Patch{BlockedBy: &[]int64{b.ID}})
	ok(t, err)
	_, _, err = s.UpdateTask(You, b.ID, Patch{BlockedBy: &[]int64{a.ID}})
	fails(t, err, "already waiting")
	_, _, err = s.UpdateTask(You, a.ID, Patch{BlockedBy: &[]int64{a.ID}})
	fails(t, err, "already waiting")
	_, _, err = s.UpdateTask(You, b.ID, Patch{Status: ptr("done")})
	ok(t, err)
	a, _ = s.Task(a.ID)
	if len(a.BlockedBy) != 0 {
		t.Fatal("a finished blocker shouldn't block")
	}
	_, err = s.SaveProject(You, 0, "life", "")
	fails(t, err, "already have")
	_, err = s.SaveProject(You, 0, "App", "relative/path")
	fails(t, err, "full folder")
	_, err = s.SaveProject(You, 0, "App", t.TempDir())
	fails(t, err, "isn't a git repo")
	fails(t, s.DeleteProject(You, a.ProjectID), "2 tasks")
	l, err := s.SaveLabel(You, 0, "docs")
	ok(t, err)
	_, err = s.SaveLabel(You, 0, "Docs")
	fails(t, err, "already have")
	_, _, err = s.UpdateTask(You, a.ID, Patch{Labels: &[]int64{l.ID}})
	ok(t, err)
	ok(t, s.DeleteLabel(You, l.ID))
	a, err = s.Task(a.ID)
	ok(t, err)
	if len(a.Labels) != 0 {
		t.Fatal("deleting a label should take it off tasks")
	}
	_, _, err = s.UpdateTask(You, a.ID, Patch{Title: ptr("  ")})
	fails(t, err, "title")
	_, _, err = s.UpdateTask(You, a.ID, Patch{Due: ptr("2027-02-30")})
	fails(t, err, "date like")
}

func TestTwoProgramsAndBackup(t *testing.T) {
	s := open(t)
	other, err := Open(s.Dir) // the st command while the server is running
	ok(t, err)
	defer other.Close()
	before, _ := s.Rev()
	errs := make(chan error, 40)
	for i := range 40 {
		go func() {
			x := s
			if i%2 == 0 {
				x = other
			}
			_, err := x.CreateTask(You, Patch{Title: ptr("Parallel")})
			errs <- err
		}()
	}
	for range 40 {
		ok(t, <-errs)
	}
	after, _ := s.Rev()
	list, _ := s.Tasks(0)
	if len(list) != 40 || after != before+40 {
		t.Fatalf("%d tasks, rev %d to %d", len(list), before, after)
	}
	file := filepath.Join(t.TempDir(), "copy.db")
	ok(t, s.Backup(file))
	fails(t, s.Backup(file), "already exists")
}

func TestFileURI(t *testing.T) {
	for path, want := range map[string]string{
		"/home/a b/50%?#/sidetrack.db": "file:///home/a%20b/50%25%3F%23/sidetrack.db",
		"C:/Users/A B#1/sidetrack.db":  "file:C:/Users/A%20B%231/sidetrack.db",
	} {
		if got := fileURI(path); got != want {
			t.Errorf("fileURI(%q) = %q, want %q", path, got, want)
		}
	}
}

// Outside Windows, C: is an ordinary folder name, so this shows which path the
// driver really opens.
func TestDriveLetterReachesTheDriverUnchanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("every other test opens a real C: path here")
	}
	t.Chdir(t.TempDir())
	s, err := Open("C:/my data#1")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := os.Stat("C:/my data#1/sidetrack.db"); err != nil {
		t.Fatal(err)
	}
}
