// Package cli is the st command, for you and for your agents.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/henrywang/sidetrack/internal/server"
	"github.com/henrywang/sidetrack/internal/service"
	"github.com/henrywang/sidetrack/internal/store"
)

const help = `Sidetrack: your tasks, on this computer only.

  st                              What needs you now
  st open                         Open the app in your browser
  st add "Call dentist tomorrow #life"

Tasks
  st task list                    Open tasks. Filters: --mine --status --project --sprint --label --assignee
  st task show 12                 One task with its comments
  st task add "Title"             Options: --issue --details --project --priority --due --repeat --sprint --label --assign --blocked-by
  st task edit 12 --due friday    Same options, plus --title
  st task start 12                Start work on it
  st task comment 12 "Text"       Add a comment
  st task ask 12 "Question?"      Ask, and show it under "needs you"
  st task review 12 "What I did"  Hand it over for review
  st task done 12                 Finish it
  st task delete 12

Everything else
  st project list | add NAME [--repo FOLDER] | delete NAME
  st sprint list | add NAME --from DATE --to DATE | finish NAME
  st label list | add NAME | delete NAME
  st agent list | add NAME [--can-finish] | delete NAME
  st report --from DATE --to DATE  Finished work with its comments (or --sprint NAME)
  st export                       All data as JSON
  st backup FILE                  A copy of the database
  st install | uninstall          Start at login, or stop doing that
  st serve [--port 4747]          Run the app in this terminal
  st version

Add --json to any list, show or report for output that programs can read.
Agents set SIDETRACK_KEY, so Sidetrack knows who did what.
`

type usage string

func (u usage) Error() string { return string(u) }

type args struct {
	words []string
	flags map[string][]string
}

var switches = map[string]bool{"json": true, "mine": true, "issue": true, "can-finish": true, "open": true, "help": true}

// parse allows options before, between or after the other words.
func parse(in []string) (args, error) {
	a := args{flags: map[string][]string{}}
	for i := 0; i < len(in); i++ {
		w := in[i]
		if w == "--" {
			a.words = append(a.words, in[i+1:]...)
			break
		}
		if !strings.HasPrefix(w, "--") {
			if w == "-h" {
				w = "--help"
			} else {
				a.words = append(a.words, w)
				continue
			}
		}
		name, value, has := strings.Cut(w[2:], "=")
		if switches[name] {
			value = "true"
		} else if !has {
			if i++; i >= len(in) {
				return a, usage("--" + name + " needs a value.")
			}
			value = in[i]
		}
		a.flags[name] = append(a.flags[name], value)
	}
	return a, nil
}

func (a args) has(name string) bool { return len(a.flags[name]) > 0 }
func (a args) get(name string) string {
	if v := a.flags[name]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}

// only refuses options a command doesn't know, so a typo is never ignored.
func (a args) only(names ...string) error {
	for f := range a.flags {
		ok := f == "json"
		for _, n := range names {
			ok = ok || n == f
		}
		if !ok {
			return usage(fmt.Sprintf("This command has no --%s option. See: st help", f))
		}
	}
	return nil
}

type app struct {
	*store.Store
	who     store.Actor
	out     io.Writer
	version string
	args
}

func Main(argv []string, out, errOut io.Writer, version string) int {
	err := run(argv, out, version)
	if err == nil {
		return 0
	}
	fmt.Fprintln(errOut, err)
	var u usage
	if errors.As(err, &u) {
		return 2
	}
	return 1
}

func run(argv []string, out io.Writer, version string) error {
	a, err := parse(argv)
	if err != nil {
		return err
	}
	word := func(i int) string {
		if i < len(a.words) {
			return a.words[i]
		}
		return ""
	}
	if a.has("help") || word(0) == "help" {
		fmt.Fprint(out, help)
		return nil
	}
	switch word(0) {
	case "version":
		fmt.Fprintf(out, "sidetrack %s (%s, %s)\n", version, runtime.GOOS, runtime.GOARCH)
		return nil
	case "install", "uninstall", "open":
		return setup(word(0), a, out)
	}
	dir, err := store.DefaultDir()
	if err != nil {
		return err
	}
	s, err := store.Open(dir)
	if err != nil {
		return err
	}
	defer s.Close()
	if word(0) == "serve" {
		return serve(s, a, out, version)
	}
	who, err := s.Identify(os.Getenv("SIDETRACK_KEY"))
	if err != nil {
		return err
	}
	x := &app{Store: s, who: who, out: out, version: version, args: a}
	rest := func(n int) { x.words = a.words[min(n, len(a.words)):] }
	switch word(0) {
	case "", "now":
		return x.now()
	case "add":
		rest(1)
		return x.add()
	case "task", "tasks":
		rest(2)
		return x.task(word(1))
	case "project", "sprint", "label", "agent":
		rest(2)
		return x.thing(word(0), word(1))
	case "report":
		return x.report()
	case "export":
		if who.Agent {
			return errors.New("Agents can't export everything. Use st task list --json or st report --json")
		}
		data, err := s.Export()
		return x.json(data, err)
	case "backup":
		if word(1) == "" {
			return usage(`Say where to save it: st backup sidetrack-copy.db`)
		}
		if who.Agent {
			return errors.New("Agents can't make backups.")
		}
		if err := s.Backup(word(1)); err != nil {
			return err
		}
		fmt.Fprintf(out, "Saved a copy to %s\n", word(1))
		return nil
	}
	return usage(fmt.Sprintf("There's no %q command. See: st help", word(0)))
}

func port(a args) (int, error) {
	if !a.has("port") {
		return 4747, nil
	}
	n, err := strconv.Atoi(a.get("port"))
	if err != nil || n < 1024 || n > 65535 {
		return 0, usage("Use a port from 1024 to 65535.")
	}
	return n, nil
}

func serve(s *store.Store, a args, out io.Writer, version string) error {
	if err := a.only("port", "open"); err != nil {
		return err
	}
	p, err := port(a)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx, s, p, version, func(url string) {
		fmt.Fprintf(out, "Sidetrack is running at %s\nYour data is in %s\nPress Ctrl+C to stop.\n", url, s.Dir)
		if a.has("open") {
			browse(url)
		}
	})
}

func browse(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

func setup(what string, a args, out io.Writer) error {
	if os.Getenv("SIDETRACK_KEY") != "" {
		return errors.New("Agents can't install or open Sidetrack.")
	}
	if err := a.only("port"); err != nil {
		return err
	}
	p, err := port(a)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("http://localhost:%d", p)
	switch what {
	case "open":
		return browse(url)
	case "uninstall":
		if err := service.Uninstall(); err != nil {
			return err
		}
		fmt.Fprintln(out, "Sidetrack won't start at login any more. Your data is still there.")
		return nil
	}
	r, err := service.Install(p)
	if r != nil {
		fmt.Fprintf(out, "Installed %s\n", r.Program)
		for _, n := range r.Notes {
			fmt.Fprintln(out, "\n"+n)
		}
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "\nSidetrack is running at %s and starts when you log in.\n", url)
	return nil
}

// ---- output ----

func (x *app) json(v any, err error) error {
	if err != nil {
		return err
	}
	e := json.NewEncoder(x.out)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

func (x *app) table(rows [][]string) {
	w := tabwriter.NewWriter(x.out, 0, 4, 2, ' ', 0)
	for _, r := range rows {
		fmt.Fprintln(w, strings.TrimRight(strings.Join(r, "\t"), "\t"))
	}
	w.Flush()
}

type names struct {
	projects []store.Project
	sprints  []store.Sprint
	labels   []store.Label
}

func (x *app) names() (n names, err error) {
	if n.projects, err = x.Projects(); err != nil {
		return
	}
	if n.sprints, err = x.Sprints(); err != nil {
		return
	}
	n.labels, err = x.Labels()
	return
}

func (n names) project(id int64) string {
	for _, p := range n.projects {
		if p.ID == id {
			return p.Slug
		}
	}
	return ""
}

func (n names) findProject(name string) (int64, error) {
	for _, p := range n.projects {
		if p.Slug == store.Slug(name) {
			return p.ID, nil
		}
	}
	list := []string{}
	for _, p := range n.projects {
		list = append(list, p.Slug)
	}
	return 0, fmt.Errorf("There's no project called %s. You have: %s", name, strings.Join(list, ", "))
}

func (n names) findSprint(name, today string) (int64, error) {
	if strings.EqualFold(name, "none") {
		return 0, nil
	}
	for _, s := range n.sprints {
		if strings.EqualFold(s.Name, name) || strings.EqualFold(name, "current") && !s.Finished && s.Start <= today {
			return s.ID, nil
		}
	}
	return 0, fmt.Errorf("There's no sprint called %s. See: st sprint list", name)
}

func (n names) findLabel(name string) (int64, error) {
	for _, l := range n.labels {
		if strings.EqualFold(l.Name, name) {
			return l.ID, nil
		}
	}
	return 0, fmt.Errorf("There's no label called %s. Add it with: st label add %q", name, name)
}

func (x *app) list(tasks []*store.Task, n names) {
	rows := [][]string{}
	for _, t := range tasks {
		note := t.Assignee
		switch {
		case t.Needs == "question":
			note += " asks: " + t.Question
		case t.Needs == "review":
			note += " needs a review"
		case len(t.BlockedBy) > 0:
			note = "waits for " + ids(t.BlockedBy)
		}
		title := t.Title
		if t.Kind == "issue" {
			title = "[issue] " + title
		}
		rows = append(rows, []string{strconv.FormatInt(t.ID, 10), t.Status, title, n.project(t.ProjectID), t.Priority, t.Due, strings.TrimSpace(note)})
	}
	x.table(rows)
}

func ids(in []int64) string {
	out := []string{}
	for _, i := range in {
		out = append(out, strconv.FormatInt(i, 10))
	}
	return strings.Join(out, ", ")
}

func (x *app) now() error {
	if err := x.only(); err != nil {
		return err
	}
	tasks, err := x.Tasks(0)
	if err != nil {
		return err
	}
	n, err := x.names()
	if err != nil {
		return err
	}
	groups := []struct {
		title string
		keep  func(t *store.Task) bool
	}{
		{"Needs you", func(t *store.Task) bool { return t.Needs != "" }},
		{"Late", func(t *store.Task) bool { return t.Due != "" && t.Due < x.Today() }},
		{"Today", func(t *store.Task) bool { return t.Due == x.Today() }},
		{"In progress", func(t *store.Task) bool { return t.Status == "doing" }},
	}
	if x.who.Agent {
		groups = groups[:0]
		groups = append(groups, struct {
			title string
			keep  func(t *store.Task) bool
		}{"Assigned to you", func(t *store.Task) bool { return strings.EqualFold(t.Assignee, x.who.Name) }})
	}
	ended := []store.Sprint{}
	if !x.who.Agent {
		if ended, err = x.EndedSprints(); err != nil {
			return err
		}
	}
	used, out := map[int64]bool{}, map[string][]*store.Task{}
	for _, g := range groups {
		out[g.title] = []*store.Task{}
		for _, t := range tasks {
			if !used[t.ID] && g.keep(t) {
				used[t.ID] = true
				out[g.title] = append(out[g.title], t)
			}
		}
	}
	if x.has("json") {
		all := map[string]any{"Ended sprints": ended}
		for title, list := range out {
			all[title] = list
		}
		return x.json(all, nil)
	}
	if len(ended) > 0 {
		fmt.Fprintln(x.out, "Ended sprints")
		for _, s := range ended {
			fmt.Fprintf(x.out, "%s ended on %s. Finish it: st sprint finish %q\n", s.Name, s.End, s.Name)
		}
		fmt.Fprintln(x.out)
	}
	for _, g := range groups {
		if list := out[g.title]; len(list) > 0 {
			fmt.Fprintln(x.out, g.title)
			x.list(list, n)
			fmt.Fprintln(x.out)
		}
	}
	if len(used) == 0 && len(ended) == 0 {
		fmt.Fprintln(x.out, "Nothing needs you now. Add a task: st add \"Call dentist tomorrow\"")
	}
	return nil
}

func (x *app) saved(verb string, t *store.Task, rolled *store.Rolled, err error) error {
	if err != nil {
		return err
	}
	if x.has("json") {
		return x.json(t, nil)
	}
	fmt.Fprintf(x.out, "%s %d: %s\n", verb, t.ID, t.Title)
	if rolled != nil {
		fmt.Fprintf(x.out, "Next one: %s\n", rolled.Next)
	}
	return nil
}

func (x *app) add() error {
	if err := x.only(); err != nil {
		return err
	}
	if len(x.words) == 0 {
		return usage(`Say what to add: st add "Call dentist tomorrow #life"`)
	}
	q, err := x.ParseQuick(strings.Join(x.words, " "))
	if err != nil {
		return err
	}
	t, err := x.CreateTask(x.who, q.Patch())
	return x.saved("Added", t, nil, err)
}

// patch turns options into changes.
func (x *app) patch() (p store.Patch, err error) {
	n, err := x.names()
	if err != nil {
		return p, err
	}
	str := func(name string) *string {
		if !x.has(name) {
			return nil
		}
		v := x.get(name)
		if v == "none" {
			v = ""
		}
		return &v
	}
	p.Title, p.Details, p.Priority, p.Repeat, p.Assignee = str("title"), str("details"), str("priority"), str("repeat"), str("assign")
	if x.has("details") && x.get("details") == "-" {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			return p, err
		}
		v := string(b)
		p.Details = &v
	}
	if x.has("issue") || x.has("type") {
		v := "issue"
		if x.has("type") {
			v = x.get("type")
		}
		p.Kind = &v
	}
	if p.Due = str("due"); p.Due != nil && *p.Due != "" {
		d, ok := x.ParseDay(*p.Due)
		if !ok {
			return p, fmt.Errorf("Use today, tomorrow, a weekday or a date like 2027-01-31, not %q.", *p.Due)
		}
		p.Due = &d
	}
	if x.has("project") {
		id, err := n.findProject(x.get("project"))
		if err != nil {
			return p, err
		}
		p.ProjectID = &id
	}
	if x.has("sprint") {
		id, err := n.findSprint(x.get("sprint"), x.Today())
		if err != nil {
			return p, err
		}
		p.SprintID = &id
	}
	if x.has("label") {
		list := []int64{}
		for _, v := range split(x.flags["label"]) {
			id, err := n.findLabel(v)
			if err != nil {
				return p, err
			}
			list = append(list, id)
		}
		p.Labels = &list
	}
	if x.has("blocked-by") {
		list := []int64{}
		for _, v := range split(x.flags["blocked-by"]) {
			id, err := number(v)
			if err != nil {
				return p, err
			}
			list = append(list, id)
		}
		p.BlockedBy = &list
	}
	return p, nil
}

func split(in []string) []string {
	out := []string{}
	for _, v := range strings.Split(strings.Join(in, ","), ",") {
		if v = strings.TrimSpace(v); v != "" && v != "none" {
			out = append(out, v)
		}
	}
	return out
}

func number(v string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimPrefix(v, "#"), 10, 64)
	if err != nil || n < 1 {
		return 0, usage(fmt.Sprintf("%q isn't a task number. See: st task list", v))
	}
	return n, nil
}

var editFlags = []string{"details", "priority", "repeat", "assign", "issue", "type", "due", "project", "sprint", "label", "blocked-by"}

func (x *app) task(verb string) error {
	switch verb {
	case "", "list":
		return x.taskList()
	case "add":
		if err := x.only(editFlags...); err != nil {
			return err
		}
		if len(x.words) == 0 {
			return usage(`Give it a title: st task add "Fix login timeout" --issue`)
		}
		p, err := x.patch()
		if err != nil {
			return err
		}
		title := strings.Join(x.words, " ")
		p.Title = &title
		t, err := x.CreateTask(x.who, p)
		return x.saved("Added", t, nil, err)
	}
	known := map[string]string{"show": "", "edit": "", "start": "Started", "review": "Ready for review:", "done": "Finished", "reopen": "Reopened", "comment": "", "ask": "", "delete": ""}
	word, ok := known[verb]
	if !ok {
		return usage(fmt.Sprintf("There's no \"st task %s\". See: st help", verb))
	}
	if len(x.words) == 0 {
		return usage(fmt.Sprintf("Say which task: st task %s 12", verb))
	}
	id, err := number(x.words[0])
	if err != nil {
		return err
	}
	text := strings.TrimSpace(strings.Join(x.words[1:], " "))
	if text == "-" {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			return err
		}
		text = strings.TrimSpace(string(b))
	}
	if verb == "edit" {
		if err := x.only(append([]string{"title"}, editFlags...)...); err != nil {
			return err
		}
		if text != "" {
			return usage(`Put the new title in quotes: st task edit 12 --title "New title"`)
		}
		p, err := x.patch()
		if err != nil {
			return err
		}
		if p == (store.Patch{}) {
			return usage("Say what to change, for example: st task edit 12 --due friday")
		}
		t, _, err := x.UpdateTask(x.who, id, p)
		return x.saved("Saved", t, nil, err)
	}
	if err := x.only(); err != nil {
		return err
	}
	status := map[string]string{"start": "doing", "review": "review", "done": "done", "reopen": "todo"}[verb]
	switch verb {
	case "show":
		return x.show(id)
	case "comment", "ask":
		if text == "" {
			return usage(fmt.Sprintf(`Say it in quotes: st task %s 12 "..."`, verb))
		}
		if err := x.Comment(x.who, id, text, verb == "ask"); err != nil {
			return err
		}
		if verb == "ask" {
			fmt.Fprintf(x.out, "Asked on task %d. Check for an answer with: st task show %d\n", id, id)
		} else {
			fmt.Fprintf(x.out, "Added a comment to task %d\n", id)
		}
		return nil
	case "delete":
		if err := x.DeleteTask(x.who, id); err != nil {
			return err
		}
		fmt.Fprintf(x.out, "Deleted task %d\n", id)
		return nil
	}
	// The status goes first: if it isn't allowed, no comment is left behind.
	t, rolled, err := x.UpdateTask(x.who, id, store.Patch{Status: &status})
	if err == nil && text != "" {
		note := id
		if rolled != nil {
			note = rolled.CopyID
		}
		err = x.Comment(x.who, note, text, false)
	}
	return x.saved(word, t, rolled, err)
}

func (x *app) taskList() error {
	if err := x.only("mine", "status", "project", "sprint", "label", "assignee"); err != nil {
		return err
	}
	n, err := x.names()
	if err != nil {
		return err
	}
	finished := 0
	if x.get("status") == "done" {
		finished = 100
	} else if st := x.get("status"); st != "" && st != "todo" && st != "doing" && st != "review" {
		return usage("Use --status todo, doing, review or done.")
	}
	var project, sprint, label int64
	if x.has("project") {
		if project, err = n.findProject(x.get("project")); err != nil {
			return err
		}
	}
	if x.has("sprint") {
		if sprint, err = n.findSprint(x.get("sprint"), x.Today()); err != nil {
			return err
		}
	}
	if x.has("label") {
		if label, err = n.findLabel(x.get("label")); err != nil {
			return err
		}
	}
	who := x.get("assignee")
	if x.has("mine") {
		who = x.who.Name
	}
	all, err := x.Tasks(finished)
	if err != nil {
		return err
	}
	out := []*store.Task{}
	for _, t := range all {
		match := !x.has("project") || t.ProjectID == project
		match = match && (!x.has("sprint") || t.SprintID == sprint)
		match = match && (x.get("status") == "" || t.Status == x.get("status"))
		match = match && (who == "" || strings.EqualFold(t.Assignee, who))
		if x.has("label") {
			found := false
			for _, l := range t.Labels {
				found = found || l == label
			}
			match = match && found
		}
		if match {
			out = append(out, t)
		}
	}
	if x.has("json") {
		return x.json(out, nil)
	}
	if len(out) == 0 {
		fmt.Fprintln(x.out, "No tasks.")
	}
	x.list(out, n)
	return nil
}

func (x *app) show(id int64) error {
	t, err := x.Task(id)
	if err != nil {
		return err
	}
	log, err := x.Activity(id)
	if err != nil {
		return err
	}
	n, err := x.names()
	if err != nil {
		return err
	}
	repo := ""
	for _, p := range n.projects {
		if p.ID == t.ProjectID {
			repo = p.Repo
		}
	}
	if x.has("json") {
		return x.json(map[string]any{"task": t, "project": n.project(t.ProjectID), "repo": repo, "activity": log}, nil)
	}
	fmt.Fprintf(x.out, "%d. %s\n\n", t.ID, t.Title)
	rows := [][]string{{"Type", t.Kind}, {"Status", t.Status}, {"Project", n.project(t.ProjectID)}}
	for _, r := range [][]string{{"Repo", repo}, {"Priority", t.Priority}, {"Due", t.Due}, {"Repeats", t.Repeat}, {"Assigned to", t.Assignee}, {"Waits for", ids(t.BlockedBy)}} {
		if r[1] != "" {
			rows = append(rows, r)
		}
	}
	for _, s := range n.sprints {
		if s.ID == t.SprintID {
			rows = append(rows, []string{"Sprint", s.Name})
		}
	}
	labels := []string{}
	for _, l := range n.labels {
		for _, i := range t.Labels {
			if i == l.ID {
				labels = append(labels, l.Name)
			}
		}
	}
	if len(labels) > 0 {
		rows = append(rows, []string{"Labels", strings.Join(labels, ", ")})
	}
	x.table(rows)
	if t.Details != "" {
		fmt.Fprintf(x.out, "\n%s\n", t.Details)
	}
	for _, e := range log {
		when := e.Created
		if at, err := time.Parse(time.RFC3339, e.Created); err == nil {
			when = at.Local().Format("2006-01-02 15:04")
		}
		kind := ""
		if e.Kind == "question" {
			kind = " asked"
			if !e.Answered {
				kind = " asked, not answered yet"
			}
		}
		fmt.Fprintf(x.out, "\n%s, %s%s\n  %s\n", e.Author, when, kind, strings.ReplaceAll(e.Text, "\n", "\n  "))
	}
	return nil
}

func (x *app) thing(kind, verb string) error {
	name := strings.TrimSpace(strings.Join(x.words, " "))
	need := func() error {
		if name == "" {
			return usage(fmt.Sprintf("Give a name: st %s %s NAME", kind, verb))
		}
		return nil
	}
	n, err := x.names()
	if err != nil {
		return err
	}
	done := func(text string, v any, err error) error {
		if err != nil {
			return err
		}
		if x.has("json") {
			return x.json(v, nil)
		}
		fmt.Fprintln(x.out, text)
		return nil
	}
	rows := [][]string{}
	switch kind + " " + verb {
	case "project ", "project list":
		if x.has("json") {
			return x.json(n.projects, nil)
		}
		for _, p := range n.projects {
			rows = append(rows, []string{p.Slug, p.Name, p.Repo})
		}
	case "project add":
		if err := x.only("repo"); err != nil {
			return err
		}
		repo := x.get("repo")
		if repo != "" && !strings.HasPrefix(repo, "~") {
			if repo, err = filepath.Abs(repo); err != nil {
				return err
			}
		}
		if repo == "" {
			if err := need(); err != nil {
				return err
			}
		}
		p, err := x.SaveProject(x.who, 0, name, repo)
		if err != nil {
			return err
		}
		return done(fmt.Sprintf("Added %s. Use #%s to put tasks in it.", p.Name, p.Slug), p, nil)
	case "project delete":
		if err := need(); err != nil {
			return err
		}
		id, err := n.findProject(name)
		if err != nil {
			return err
		}
		return done("Deleted "+name+". Its repo wasn't touched.", nil, x.DeleteProject(x.who, id))
	case "sprint ", "sprint list":
		if x.has("json") {
			return x.json(n.sprints, nil)
		}
		for _, s := range n.sprints {
			state := ""
			switch {
			case s.Finished:
				state = "finished"
			case s.End < x.Today():
				state = "ended, not finished"
			case s.Start <= x.Today():
				state = "current"
			}
			rows = append(rows, []string{s.Name, s.Start, s.End, state})
		}
	case "sprint add":
		if err := x.only("from", "to"); err != nil {
			return err
		}
		s, err := x.NextSprint()
		if err != nil {
			return err
		}
		if name != "" {
			s.Name = name
		}
		for flag, to := range map[string]*string{"from": &s.Start, "to": &s.End} {
			if x.has(flag) {
				d, ok := x.ParseDay(x.get(flag))
				if !ok {
					return usage("Use a date like 2027-01-31 for --" + flag)
				}
				*to = d
			}
		}
		saved, err := x.SaveSprint(x.who, s)
		return done(fmt.Sprintf("Added %s, %s to %s", s.Name, s.Start, s.End), saved, err)
	case "sprint finish":
		if err := need(); err != nil {
			return err
		}
		id, err := n.findSprint(name, x.Today())
		if err != nil {
			return err
		}
		_, err = x.FinishSprint(x.who, id, nil)
		return done("Finished "+name+". Unfinished tasks moved to the next sprint.", nil, err)
	case "label ", "label list":
		if x.has("json") {
			return x.json(n.labels, nil)
		}
		for _, l := range n.labels {
			rows = append(rows, []string{l.Name})
		}
	case "label add":
		if err := need(); err != nil {
			return err
		}
		l, err := x.SaveLabel(x.who, 0, name)
		return done("Added label "+name, l, err)
	case "label delete":
		if err := need(); err != nil {
			return err
		}
		id, err := n.findLabel(name)
		if err != nil {
			return err
		}
		return done("Deleted label "+name+". Its tasks are still there.", nil, x.DeleteLabel(x.who, id))
	case "agent ", "agent list", "agent delete":
		list, err := x.Agents()
		if err != nil {
			return err
		}
		if verb == "delete" {
			if err := need(); err != nil {
				return err
			}
			for _, a := range list {
				if strings.EqualFold(a.Name, name) {
					return done("Removed "+a.Name+". Its key no longer works.", nil, x.DeleteAgent(x.who, a.ID))
				}
			}
			return fmt.Errorf("There's no agent called %s. See: st agent list", name)
		}
		if x.has("json") {
			return x.json(list, nil)
		}
		for _, a := range list {
			can := ""
			if a.CanFinish {
				can = "can finish tasks"
			}
			rows = append(rows, []string{a.Name, can})
		}
	case "agent add":
		if err := x.only("can-finish"); err != nil {
			return err
		}
		if err := need(); err != nil {
			return err
		}
		a, key, err := x.AddAgent(x.who, name, x.has("can-finish"))
		return done(fmt.Sprintf("Added %s. Set this where it runs. The key is shown only once:\n\n  SIDETRACK_KEY=%s", name, key), map[string]any{"agent": a, "key": key}, err)
	default:
		return usage(fmt.Sprintf("There's no \"st %s %s\". See: st help", kind, verb))
	}
	if len(rows) == 0 {
		fmt.Fprintln(x.out, "None yet.")
	}
	x.table(rows)
	return nil
}

func (x *app) report() error {
	if err := x.only("from", "to", "sprint"); err != nil {
		return err
	}
	from, to := x.get("from"), x.get("to")
	if x.has("sprint") {
		n, err := x.names()
		if err != nil {
			return err
		}
		id, err := n.findSprint(x.get("sprint"), x.Today())
		if err != nil {
			return err
		}
		for _, s := range n.sprints {
			if s.ID == id {
				from, to = s.Start, s.End
			}
		}
	}
	if to == "" {
		to = x.Today()
	}
	if from == "" {
		return usage("Say which dates: st report --from 2026-10-01 --to 2026-12-31")
	}
	r, err := x.Report(from, to)
	if err != nil {
		return err
	}
	if x.has("json") {
		return x.json(r, nil)
	}
	fmt.Fprint(x.out, r.Markdown())
	return nil
}
