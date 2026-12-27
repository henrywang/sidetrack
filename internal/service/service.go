// Package service makes Sidetrack start when you log in.
package service

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Result says what was set up and what's left for the person to do.
type Result struct {
	Program string
	Short   string // where st is, or empty if another st was found
	Notes   []string
}

func binDir(home string) string {
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LocalAppData"); d != "" {
			return filepath.Join(d, "Programs", "Sidetrack")
		}
		return filepath.Join(home, "AppData", "Local", "Programs", "Sidetrack")
	}
	return filepath.Join(home, ".local", "bin")
}

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// Install copies this program into place, adds the short st command and starts it at login.
func Install(port int) (*Result, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return nil, err
	}
	dir := binDir(home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	r := &Result{Program: filepath.Join(dir, exe("sidetrack"))}
	stop() // Windows can't replace a program that's running
	if self != r.Program {
		if err := copyFile(self, r.Program); err != nil {
			return nil, err
		}
	}
	short := filepath.Join(dir, exe("st"))
	if other, err := exec.LookPath("st"); err == nil && !ours(other, r.Program, short) {
		r.Notes = append(r.Notes, fmt.Sprintf("This computer already has another st command (%s), so it was left alone. Use sidetrack instead.", other))
	} else if _, err := os.Lstat(short); err == nil && !ours(short, r.Program, "") {
		r.Notes = append(r.Notes, fmt.Sprintf("%s already exists and isn't Sidetrack, so it was left alone. Use sidetrack instead.", short))
	} else if err := link(r.Program, short); err != nil {
		return nil, err
	} else {
		r.Short = short
	}
	if !onPath(dir) {
		if runtime.GOOS == "windows" {
			r.Notes = append(r.Notes, "To use st in a terminal, add this folder to your Path in Windows settings: "+dir)
		} else {
			shell := "~/.bashrc"
			if strings.HasSuffix(os.Getenv("SHELL"), "zsh") {
				shell = "~/.zshrc"
			}
			r.Notes = append(r.Notes, fmt.Sprintf("To use st in a terminal, run this once and open a new terminal:\n  echo 'export PATH=\"$HOME/.local/bin:$PATH\"' >> %s", shell))
		}
	}
	return r, start(home, r.Program, port)
}

// Uninstall stops Sidetrack from starting at login. Data is never touched.
func Uninstall() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	stop()
	path := loginFile(home)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if runtime.GOOS == "linux" {
		run("systemctl", "--user", "daemon-reload")
	}
	return nil
}

// ours reports whether path is the st that Sidetrack made.
func ours(path, program, short string) bool {
	if short != "" && path == short {
		return ours(path, program, "")
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		if p, err := filepath.EvalSymlinks(program); err == nil && real == p {
			return true
		}
	}
	if runtime.GOOS != "windows" {
		return false
	}
	// Windows gets a copy, not a link. Ask it who it is.
	out, err := exec.Command(path, "version").Output()
	return err == nil && bytes.HasPrefix(out, []byte("sidetrack "))
}

func link(program, short string) error {
	if runtime.GOOS == "windows" { // links need special rights there
		return copyFile(program, short)
	}
	if err := os.Remove(short); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Symlink(program, short)
}

// copyFile writes beside the target and swaps it in, so a half copy never runs.
func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	tmp := to + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

func onPath(dir string) bool {
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.Clean(p) == dir {
			return true
		}
	}
	return false
}

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %s", name, strings.TrimSpace(string(out)+" "+err.Error()))
	}
	return nil
}

const macLabel = "local.sidetrack"

func loginFile(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "LaunchAgents", macLabel+".plist")
	case "windows":
		return filepath.Join(os.Getenv("AppData"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "Sidetrack.vbs")
	default:
		return filepath.Join(home, ".config", "systemd", "user", "sidetrack.service")
	}
}

// LoginText is the file that starts Sidetrack at login on each system.
func LoginText(goos, program string, port int) string {
	switch goos {
	case "darwin":
		var p bytes.Buffer
		xml.EscapeText(&p, []byte(program))
		return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>serve</string><string>--port</string><string>%d</string></array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
<key>ProcessType</key><string>Background</string>
</dict></plist>
`, macLabel, p.String(), port)
	case "windows":
		// Run hidden, so no black window stays open.
		return fmt.Sprintf("CreateObject(\"WScript.Shell\").Run \"\"\"%s\"\" serve --port %d\", 0, False\r\n", program, port)
	default:
		quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "$", "$$").Replace(program)
		return fmt.Sprintf(`[Unit]
Description=Sidetrack

[Service]
ExecStart="%s" serve --port %d
Restart=on-failure
RestartSec=2

[Install]
WantedBy=default.target
`, quoted, port)
	}
}

func start(home, program string, port int) error {
	path := loginFile(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(LoginText(runtime.GOOS, program, port)), 0o644); err != nil {
		return err
	}
	switch runtime.GOOS {
	case "darwin":
		// After a reinstall, macOS can need a moment to let go of the old copy.
		var err error
		for range 10 {
			if err = run("launchctl", "bootstrap", fmt.Sprintf("gui/%d", os.Getuid()), path); err == nil {
				return nil
			}
			time.Sleep(400 * time.Millisecond)
		}
		return fmt.Errorf("the program is installed, but macOS didn't start it (%w). Run st serve yourself instead", err)
	case "windows":
		return run("wscript.exe", path)
	default:
		if err := run("systemctl", "--user", "daemon-reload"); err != nil {
			return fmt.Errorf("the program is installed, but it can't start at login here (%w). Run st serve yourself instead", err)
		}
		return run("systemctl", "--user", "enable", "--now", "sidetrack.service")
	}
}

func stop() {
	switch runtime.GOOS {
	case "darwin":
		run("launchctl", "bootout", fmt.Sprintf("gui/%d/%s", os.Getuid(), macLabel))
	case "windows":
		// Only stop the installed copy, never this running program.
		run("powershell.exe", "-NoProfile", "-Command", fmt.Sprintf(
			"Get-Process sidetrack -ErrorAction SilentlyContinue | Where-Object { $_.Id -ne %d -and $_.Path -like \"$env:LocalAppData\\Programs\\Sidetrack\\*\" } | Stop-Process -Force; Start-Sleep -Milliseconds 400", os.Getpid()))
	default:
		run("systemctl", "--user", "disable", "--now", "sidetrack.service")
	}
}
