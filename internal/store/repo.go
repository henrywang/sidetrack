package store

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Commit struct {
	Hash   string `json:"hash"`
	Title  string `json:"title"`
	Author string `json:"author"`
	When   string `json:"when"`
}

// Repo is what git says about a project's folder. Ahead and Behind are as of the last fetch.
type Repo struct {
	Branch   string   `json:"branch"` // empty when no branch is checked out
	Upstream string   `json:"upstream"`
	Ahead    int      `json:"ahead"`
	Behind   int      `json:"behind"`
	Changed  int      `json:"changed"` // files with uncommitted changes
	Web      string   `json:"web"`     // the repo's web page, or empty
	Commits  []Commit `json:"commits"`
}

// Repo reads a project's git repo. It never changes the repo or uses the network.
func (s *Store) Repo(projectID int64) (*Repo, error) {
	projects, err := s.Projects()
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		if p.ID != projectID {
			continue
		}
		if p.Repo == "" {
			return nil, notFound("%s has no repo.", p.Name)
		}
		if !isRepo(p.Repo) {
			return nil, problem("There's no git repo at %s any more. Choose Edit project to set its new folder.", p.Repo)
		}
		return readRepo(p.Repo)
	}
	return nil, notFound("That project doesn't exist any more.")
}

func readRepo(folder string) (*Repo, error) {
	git, err := findGit()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run := func(args ...string) (string, error) {
		// No locks, so an agent's git command never fails because of this one.
		cmd := exec.CommandContext(ctx, git, append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-C", folder}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
		hideWindow(cmd)
		var problems bytes.Buffer
		cmd.Stderr = &problems
		out, err := cmd.Output()
		if ctx.Err() != nil {
			return "", problem("Git took too long to answer in %s.", folder)
		}
		if err != nil {
			return "", problem("Git couldn't read %s: %s", folder, strings.TrimSpace(problems.String()+" "+err.Error()))
		}
		return string(out), nil
	}

	status, err := run("status", "--porcelain=v2", "--branch")
	if err != nil {
		return nil, err
	}
	r := &Repo{Commits: []Commit{}}
	empty := false
	for line := range strings.Lines(status) {
		line = strings.TrimRight(line, "\r\n")
		head, isHeader := strings.CutPrefix(line, "# ")
		if !isHeader {
			r.Changed++
			continue
		}
		name, value, _ := strings.Cut(head, " ")
		switch name {
		case "branch.oid":
			empty = value == "(initial)"
		case "branch.head":
			if value != "(detached)" {
				r.Branch = value
			}
		case "branch.upstream":
			r.Upstream = value
		case "branch.ab":
			ahead, behind, _ := strings.Cut(value, " ")
			r.Ahead, _ = strconv.Atoi(strings.TrimPrefix(ahead, "+"))
			r.Behind, _ = strconv.Atoi(strings.TrimPrefix(behind, "-"))
		}
	}
	// A repo without a remote called origin is fine.
	if remote, err := run("config", "--get", "remote.origin.url"); err == nil {
		r.Web = webPage(strings.TrimSpace(remote))
	}
	if empty {
		return r, nil
	}
	log, err := run("log", "-5", "--no-show-signature", "--format=%h%x00%s%x00%an%x00%cI")
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(log) {
		if f := strings.Split(strings.TrimRight(line, "\r\n"), "\x00"); len(f) == 4 {
			r.Commits = append(r.Commits, Commit{Hash: f[0], Title: f[1], Author: f[2], When: f[3]})
		}
	}
	return r, nil
}

// findGit also looks where Homebrew puts git, because programs started at login don't have it in their path.
func findGit() (string, error) {
	if runtime.GOOS == "darwin" {
		for _, path := range []string{"/opt/homebrew/bin/git", "/usr/local/bin/git"} {
			if _, err := os.Stat(path); err == nil {
				return path, nil
			}
		}
		// Without the developer tools, Apple's git only opens a window that offers to install them.
		if exec.Command("/usr/bin/xcode-select", "-p").Run() != nil {
			return "", problem("Install git to see this repo here: xcode-select --install")
		}
	}
	path, err := exec.LookPath("git")
	if errors.Is(err, exec.ErrNotFound) {
		return "", problem("Install git to see this repo here.")
	}
	return path, err
}

var sshRemote = regexp.MustCompile(`^(?:ssh://)?[\w.-]+@([\w.-]+)(?::\d+/|[:/])(.+)$`)

// webPage turns a remote's address into a link. It leaves out any name or password in it.
func webPage(remote string) string {
	if m := sshRemote.FindStringSubmatch(remote); m != nil {
		remote = "https://" + m[1] + "/" + m[2]
	}
	u, err := url.Parse(remote)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return (&url.URL{Scheme: "https", Host: u.Host, Path: strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".git")}).String()
}
