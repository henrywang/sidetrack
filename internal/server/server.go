// Package server shows Sidetrack's pages on this computer only.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/henrywang/sidetrack/internal/store"
	"github.com/henrywang/sidetrack/web"
)

type Server struct {
	store   *store.Store
	token   string
	hosts   map[string]bool
	version string
	index   string
	files   http.Handler
	names   fs.FS
}

func New(s *store.Store, port int, version string) (*Server, error) {
	token, err := pageToken(s.Dir)
	if err != nil {
		return nil, err
	}
	files, err := fs.Sub(web.Files, "dist")
	if err != nil {
		return nil, err
	}
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil, errors.New("the web pages are missing from this build. Run: just build")
	}
	hosts := map[string]bool{}
	for _, h := range []string{"localhost", "127.0.0.1"} {
		hosts[fmt.Sprintf("%s:%d", h, port)] = true
	}
	return &Server{store: s, token: token, hosts: hosts, version: version, names: files,
		index: strings.Replace(string(index), "__TOKEN__", token, 1), files: http.FileServerFS(files)}, nil
}

// pageToken is a secret that only our own page knows. It is kept, so open
// pages still work after a restart.
func pageToken(dir string) (string, error) {
	path := filepath.Join(dir, "page-token")
	if b, err := os.ReadFile(path); err == nil && len(b) >= 20 {
		return string(b), nil
	}
	token := rand.Text()
	return token, os.WriteFile(path, []byte(token), 0o600)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; "+
		"img-src 'self'; connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	// Another website could point its own name at this computer; refuse any name but ours.
	if !s.hosts[r.Host] {
		http.Error(w, "Open Sidetrack at http://localhost", http.StatusForbidden)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Sidetrack")), []byte(s.token)) != 1 {
			reply(w, 403, map[string]string{"error": "Reload this page."})
			return
		}
		h.Set("Cache-Control", "no-store")
		s.api(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" || name == "index.html" {
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, s.index)
		return
	}
	if info, err := fs.Stat(s.names, name); err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(name, "assets/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	s.files.ServeHTTP(w, r)
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	out, err := s.route(r)
	var p *store.Problem
	switch {
	case errors.As(err, &p):
		reply(w, p.Code, map[string]string{"error": p.Text})
	case err != nil:
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		reply(w, 500, map[string]string{"error": "Something went wrong in Sidetrack: " + err.Error()})
	case out == nil:
		reply(w, 200, map[string]bool{"ok": true})
	default:
		reply(w, 200, out)
	}
}

func bad(text string) error { return &store.Problem{Text: text, Code: 400} }

func (s *Server) route(r *http.Request) (any, error) {
	st, you := s.store, store.You
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/"), "/")
	var id int64
	if len(parts) > 1 {
		n, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || n < 1 {
			return nil, &store.Problem{Text: "Not found", Code: 404}
		}
		id = n
		parts[1] = "#"
	}
	var in struct {
		store.Patch
		Text      string           `json:"text"`
		Name      string           `json:"name"`
		Repo      string           `json:"repo"`
		Start     string           `json:"start"`
		End       string           `json:"end"`
		Before    int64            `json:"before"`
		CanFinish bool             `json:"can_finish"`
		Moves     map[string]int64 `json:"moves"`
	}
	if r.Method != http.MethodGet {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
		if err != nil {
			return nil, err
		}
		if len(body) > 1<<20 {
			return nil, bad("That's too long to save.")
		}
		if len(body) > 0 {
			if err := json.Unmarshal(body, &in); err != nil {
				return nil, bad("Sidetrack couldn't read that request.")
			}
		}
	}
	task := func(t *store.Task, rolled *store.Rolled, err error) (any, error) {
		if err != nil {
			return nil, err
		}
		return map[string]any{"task": t, "rolled": rolled}, nil
	}

	switch r.Method + " " + strings.Join(parts, "/") {
	case "GET rev":
		rev, err := st.Rev()
		return map[string]any{"rev": rev, "today": st.Today()}, err
	case "GET state":
		return s.state(r.URL.Query().Get("finished"))
	case "GET export":
		return st.Export()
	case "GET tasks/#":
		t, err := st.Task(id)
		if err != nil {
			return nil, err
		}
		log, err := st.Activity(id)
		return map[string]any{"task": t, "activity": log}, err
	case "GET next-sprint":
		return st.NextSprint()

	case "POST quick":
		return st.ParseQuick(in.Text)
	case "POST tasks":
		t, err := st.CreateTask(you, in.Patch)
		return task(t, nil, err)
	case "PATCH tasks/#":
		return task(st.UpdateTask(you, id, in.Patch))
	case "POST tasks/#/move":
		if in.Status == nil {
			return nil, bad("Say which column.")
		}
		return task(st.Move(you, id, *in.Status, in.Before))
	case "DELETE tasks/#":
		return nil, st.DeleteTask(you, id)
	case "POST tasks/#/comments":
		return nil, st.Comment(you, id, in.Text, false)
	case "PATCH comments/#":
		return nil, st.EditComment(you, id, in.Text)
	case "DELETE comments/#":
		return nil, st.DeleteComment(you, id)

	case "GET folders":
		return store.ListFolders(r.URL.Query().Get("path"))
	case "GET projects/#/repo":
		return st.Repo(id)
	case "POST projects", "PATCH projects/#":
		return st.SaveProject(you, id, in.Name, in.Repo)
	case "DELETE projects/#":
		return nil, st.DeleteProject(you, id)
	case "POST sprints", "PATCH sprints/#":
		return st.SaveSprint(you, store.Sprint{ID: id, Name: in.Name, Start: in.Start, End: in.End})
	case "DELETE sprints/#":
		return nil, st.DeleteSprint(you, id)
	case "POST sprints/#/finish":
		moves := map[int64]int64{}
		for k, v := range in.Moves {
			n, err := strconv.ParseInt(k, 10, 64)
			if err != nil {
				return nil, bad("Sidetrack couldn't read that request.")
			}
			moves[n] = v
		}
		next, err := st.FinishSprint(you, id, moves)
		return map[string]int64{"next": next}, err
	case "POST labels", "PATCH labels/#":
		return st.SaveLabel(you, id, in.Name)
	case "DELETE labels/#":
		return nil, st.DeleteLabel(you, id)
	case "POST agents":
		a, key, err := st.AddAgent(you, in.Name, in.CanFinish)
		return map[string]any{"agent": a, "key": key}, err
	case "DELETE agents/#":
		return nil, st.DeleteAgent(you, id)
	}
	return nil, &store.Problem{Text: "Not found", Code: 404}
}

func (s *Server) state(finished string) (any, error) {
	st := s.store
	n, err := strconv.Atoi(finished)
	if err != nil || n < 1 || n > 100000 {
		n = 60
	}
	// Read the change number first: anything newer is picked up on the next check.
	rev, err := st.Rev()
	if err != nil {
		return nil, err
	}
	out := map[string]any{"rev": rev, "today": st.Today(), "version": s.version}
	out["computer"], _ = os.Hostname()
	for name, load := range map[string]func() (any, error){
		"tasks":    func() (any, error) { return st.Tasks(n) },
		"projects": func() (any, error) { return st.Projects() },
		"sprints":  func() (any, error) { return st.Sprints() },
		"labels":   func() (any, error) { return st.Labels() },
		"agents":   func() (any, error) { return st.Agents() },
		"finished": func() (any, error) { return st.CountFinished() },
	} {
		if out[name], err = load(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Run serves until ctx ends. ready is called once pages can be opened.
func Run(ctx context.Context, s *store.Store, port int, version string, ready func(url string)) error {
	h, err := New(s, port, version)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("port %d is in use. Sidetrack may already be running at http://localhost:%d\nTo use another port: st serve --port %d", port, port, port+1)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	stop := context.AfterFunc(ctx, func() {
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(c)
	})
	defer stop()
	ready(fmt.Sprintf("http://localhost:%d", port))
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
