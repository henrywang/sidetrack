package store

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Repo bool   `json:"repo"`
}

type Folders struct {
	Path    string   `json:"path"`
	Parent  string   `json:"parent"` // empty at the top
	Folders []Folder `json:"folders"`
}

// macOS asks for permission when a program looks inside these, so wait until the person opens one.
var private = []string{"Desktop", "Documents", "Downloads", "Library", "Movies", "Music", "Pictures"}

func isRepo(folder string) bool {
	_, err := os.Stat(filepath.Join(folder, ".git"))
	return err == nil
}

// expandHome turns ~/ at the start into the person's own folder.
func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[1:])
		}
	}
	return path
}

// ListFolders shows the folders inside path, for choosing a project's repo.
// Without a usable path it starts at home, and for a repo it shows the folder around it.
func ListFolders(path string) (*Folders, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	path = filepath.Clean(expandHome(strings.TrimSpace(path)))
	if info, err := os.Stat(path); err != nil || !info.IsDir() || !filepath.IsAbs(path) {
		path = home
	} else if isRepo(path) {
		path = filepath.Dir(path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, problem("Sidetrack isn't allowed to look in %s. Type the repo's path instead.", path)
	}
	out := &Folders{Path: path, Folders: []Folder{}}
	if parent := filepath.Dir(path); parent != path {
		out.Parent = parent
	}
	for _, e := range entries {
		full := filepath.Join(path, e.Name())
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if e.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(full); err != nil || !info.IsDir() {
				continue
			}
		} else if !e.IsDir() {
			continue
		}
		ask := runtime.GOOS == "darwin" && path == home && slices.Contains(private, e.Name())
		out.Folders = append(out.Folders, Folder{Name: e.Name(), Path: full, Repo: !ask && isRepo(full)})
	}
	slices.SortFunc(out.Folders, func(a, b Folder) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}
