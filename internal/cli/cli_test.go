package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCommands(t *testing.T) {
	t.Setenv("SIDETRACK_HOME", t.TempDir())
	t.Setenv("SIDETRACK_KEY", "") // an agent may be running this test
	st := func(want int, args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if got := Main(args, &out, &errOut, "test"); got != want {
			t.Fatalf("st %v: exit %d, want %d\n%s%s", args, got, want, out.String(), errOut.String())
		}
		return out.String() + errOut.String()
	}
	has := func(got, want string) {
		t.Helper()
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	has(st(0), "Nothing needs you")
	has(st(0, "add", "Call", "dentist", "today", "#life"), "Added 1: Call dentist")
	st(0, "label", "add", "auth")
	st(0, "sprint", "add", "Sprint 1")
	has(st(0, "task", "add", "Fix login", "--issue", "--priority=high", "--label", "auth", "--sprint", "current", "--blocked-by", "1"), "Added 2")
	has(st(0, "task", "list"), "waits for 1")
	has(st(0, "task", "list", "--label", "auth"), "[issue] Fix login")
	has(st(2, "task", "list", "--stauts", "todo"), "no --stauts option")
	has(st(1, "task", "add", "X", "--project", "nope"), "You have: life")
	has(st(2, "task", "edit", "2"), "Say what to change")
	st(0, "task", "edit", "2", "--due", "tomorrow", "--blocked-by", "none")

	var made struct{ Key string }
	if err := json.Unmarshal([]byte(st(0, "agent", "add", "Codex", "--json")), &made); err != nil || made.Key == "" {
		t.Fatal(err)
	}
	t.Setenv("SIDETRACK_KEY", made.Key)
	st(0, "task", "start", "2")
	st(0, "task", "ask", "2", "Is 30 seconds right?")
	has(st(1, "task", "done", "2", "all good"), "st task review 2")
	if strings.Contains(st(0, "task", "show", "2"), "all good") {
		t.Fatal("a refused command left its comment behind")
	}
	has(st(0, "task", "list", "--mine"), "Fix login")
	has(st(1, "export"), "can't export")
	st(0, "task", "review", "2", "Moved it to the config")
	t.Setenv("SIDETRACK_KEY", "wrong")
	has(st(1, "task", "list"), "doesn't match any agent")
	t.Setenv("SIDETRACK_KEY", "")
	got := st(0)
	has(got, "Codex asks: Is 30 seconds right?")
	has(got, "Today")
	st(0, "sprint", "add", "Old", "--from", "2020-01-01", "--to", "2020-01-14")
	has(st(0), "Old ended on 2020-01-14")
	has(st(0, "now", "--json"), `"Ended sprints": [`)
	st(0, "sprint", "finish", "Old")
	if strings.Contains(st(0), "Old ended") {
		t.Fatal("a finished sprint still needs you")
	}
	st(0, "task", "done", "2", "Login works on slow connections")
	got = st(0, "report", "--from", "2020-01-01")
	has(got, "Done by: Codex")
	has(got, "Login works on slow connections")
	has(st(0, "sprint", "finish", "Sprint 1"), "Finished")
	has(st(2, "task", "explode", "2"), "no \"st task explode\"")
	has(st(1, "task", "show", "99"), "no task 99")
	if !json.Valid([]byte(st(0, "export"))) {
		t.Fatal("export isn't JSON")
	}
}
