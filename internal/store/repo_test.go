package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func git(t *testing.T, folder string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", folder, "-c", "user.name=Ann", "-c", "user.email=ann@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestListFolders(t *testing.T) {
	top := t.TempDir()
	for _, d := range []string{"Plain/inside", "app/.git", ".hidden", "zebra"} {
		ok(t, os.MkdirAll(filepath.Join(top, filepath.FromSlash(d)), 0o755))
	}
	ok(t, os.WriteFile(filepath.Join(top, "file.txt"), nil, 0o644))
	f, err := ListFolders(top)
	ok(t, err)
	if f.Path != top || f.Parent != filepath.Dir(top) || len(f.Folders) != 3 {
		t.Fatalf("%+v", f)
	}
	for i, want := range []Folder{{"app", filepath.Join(top, "app"), true}, {"Plain", filepath.Join(top, "Plain"), false}, {"zebra", filepath.Join(top, "zebra"), false}} {
		if f.Folders[i] != want {
			t.Errorf("%+v, want %+v", f.Folders[i], want)
		}
	}
	if f, err = ListFolders(filepath.Join(top, "app")); err != nil || f.Path != top {
		t.Errorf("a repo should show the folder around it: %+v %v", f, err)
	}
	home, err := os.UserHomeDir()
	ok(t, err)
	for _, path := range []string{"", "~", "not/full", filepath.Join(top, "gone"), filepath.Join(top, "file.txt")} {
		if f, err = ListFolders(path); err != nil || f.Path != filepath.Clean(home) {
			t.Errorf("%q should start at home: %v", path, err)
		}
	}
}

func TestRepo(t *testing.T) {
	s := open(t)
	folder, far := t.TempDir(), t.TempDir()
	git(t, far, "init", "-q", "--bare")
	git(t, folder, "init", "-q", "-b", "main")
	p, err := s.SaveProject(You, 0, "App", folder)
	ok(t, err)
	look := func() *Repo {
		t.Helper()
		r, err := s.Repo(p.ID)
		ok(t, err)
		return r
	}
	if r := look(); r.Branch != "main" || len(r.Commits) != 0 || r.Upstream != "" || r.Web != "" {
		t.Fatalf("new repo: %+v", r)
	}
	git(t, folder, "commit", "-q", "--allow-empty", "-m", "First | step")
	git(t, folder, "remote", "add", "origin", far)
	git(t, folder, "push", "-q", "-u", "origin", "main")
	git(t, folder, "commit", "-q", "--allow-empty", "-m", "Second")
	ok(t, os.WriteFile(filepath.Join(folder, "new file.txt"), nil, 0o644))
	r := look()
	if r.Upstream != "origin/main" || r.Ahead != 1 || r.Behind != 0 || r.Changed != 1 || r.Web != "" {
		t.Fatalf("%+v", r)
	}
	if len(r.Commits) != 2 || r.Commits[0].Title != "Second" || r.Commits[1].Title != "First | step" || r.Commits[0].Author != "Ann" || r.Commits[0].When == "" {
		t.Fatalf("%+v", r.Commits)
	}
	git(t, folder, "checkout", "-q", "--detach")
	if r := look(); r.Branch != "" || len(r.Commits) != 2 {
		t.Fatalf("detached: %+v", r)
	}
	ok(t, os.Rename(filepath.Join(folder, ".git"), filepath.Join(folder, "moved")))
	_, err = s.Repo(p.ID)
	fails(t, err, "no git repo at")
	_, err = s.Repo(1)
	fails(t, err, "has no repo")
	_, err = s.Repo(99)
	fails(t, err, "doesn't exist")
}

func TestWebPage(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/ann/app.git":             "https://github.com/ann/app",
		"https://ann:secret@github.com/ann/app":      "https://github.com/ann/app",
		"git@github.com:ann/app.git":                 "https://github.com/ann/app",
		"ssh://git@git.example.com:2222/ann/app.git": "https://git.example.com/ann/app",
		"/Users/ann/app.git":                         "",
		"http://localhost/app":                       "",
		"javascript:alert(1)":                        "",
		"":                                           "",
	} {
		if got := webPage(remote); got != want {
			t.Errorf("%s: %q, want %q", remote, got, want)
		}
	}
}
