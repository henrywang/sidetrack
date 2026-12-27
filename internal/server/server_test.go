package server

import (
	"io"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/henrywang/sidetrack/internal/store"
)

func TestOnlyOurPageGetsIn(t *testing.T) {
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	h, err := New(s, 4747, "test")
	if err != nil {
		t.Skip(err) // the pages haven't been built
	}
	call := func(method, host, path, token, body string) (int, string) {
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("X-Sidetrack", token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		b, _ := io.ReadAll(w.Body)
		return w.Code, string(b)
	}
	for _, c := range []struct {
		method, host, path, token, body string
		code                            int
	}{
		{"GET", "localhost:4747", "/", "", "", 200},
		{"GET", "evil.example:4747", "/", "", "", 403},
		{"GET", "localhost:4747", "/api/state", "", "", 403},
		{"POST", "localhost:4747", "/api/tasks", "guess", `{"title":"x"}`, 403},
		{"GET", "evil.example:4747", "/api/state", h.token, "", 403},
		{"GET", "localhost:4747", "/api/state", h.token, "", 200},
		{"POST", "localhost:4747", "/api/tasks", h.token, `{"title":"x"}`, 200},
		{"POST", "localhost:4747", "/api/tasks", h.token, `{"title":""}`, 400},
		{"POST", "localhost:4747", "/api/tasks", h.token, `{`, 400},
		{"GET", "localhost:4747", "/api/tasks/99", h.token, "", 404},
		{"GET", "localhost:4747", "/api/tasks/abc", h.token, "", 404},
		{"GET", "localhost:4747", "/api/folders", "", "", 403},
		{"GET", "localhost:4747", "/api/folders?path=" + url.QueryEscape(t.TempDir()), h.token, "", 200},
		{"GET", "localhost:4747", "/api/projects/1/repo", h.token, "", 404},
		{"GET", "localhost:4747", "/assets/", "", "", 404},
		{"GET", "localhost:4747", "/../server.go", "", "", 404},
	} {
		if code, body := call(c.method, c.host, c.path, c.token, c.body); code != c.code {
			t.Errorf("%s %s%s: %d, want %d: %.100s", c.method, c.host, c.path, code, c.code, body)
		}
	}
}
