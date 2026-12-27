# Sidetrack

Your tasks, issues and sprints in one private app that runs on your own computer. Coding agents work with it through the `st` command. There's no account, no server and no internet connection needed.

## Install

Everything is on the [releases page](https://github.com/henrywang/sidetrack/releases).

**Mac with Apple Silicon** (macOS 14 or newer)

1. Download `sidetrack-mac-app-arm64.zip`.
2. Open the zip, then drag **Sidetrack** to your **Applications** folder.
3. Open Sidetrack from Applications. If macOS asks whether you're sure, choose **Open**.
4. Click the Sidetrack icon in the menu bar and choose **Open Sidetrack**. Your tasks open in the browser.

The first time, it also installs the `st` command and shows a message if your terminal needs a setting to find it. Sidetrack starts when you log in. Quitting it from the menu bar stops it.

To update, click the menu bar icon and choose **Check for Updates…**. Sidetrack only goes online when you choose this. Version 0.1.0 can't update itself: quit it, replace the app in Applications with the new one and open it. Your tasks stay.

On other computers, download the program and run `install` once, in the folder you downloaded it to.

**Mac with Intel**

```sh
chmod +x sidetrack-mac-intel
./sidetrack-mac-intel install
```

If macOS says it can't check the app, open **System Settings → Privacy & Security** and choose **Open Anyway**.

**Linux** (on ARM, use `sidetrack-linux-arm64`)

```sh
chmod +x sidetrack-linux-amd64
./sidetrack-linux-amd64 install
```

**Windows** (PowerShell). If SmartScreen appears, choose **More info → Run anyway**.

```powershell
.\sidetrack-windows-amd64.exe install
```

Then open <http://localhost:4747>. Sidetrack starts by itself when you log in. To have it in its own window, use **File → Add to Dock** in Safari, or **Install page as app** in Chrome or Edge.

To try it without installing, run the program with `serve --open`.

## Everyday use

Type into the box at the top, or use `st add`:

```sh
st add "Call dentist tomorrow #life"
st add "Water plants every week"
st add "Fix login #my-app !high"
st                                   # what needs you now
```

Sidetrack reads days, repeats, `#project`, `#label` and `!high` only at the end of the line. In the app, press `C` for a new task and `/` to jump to the box. `st help` lists every command.

## Agents

Add an agent in the app or with `st agent add Codex`. You get a key, shown once. Set it where the agent runs:

```sh
export SIDETRACK_KEY=st_...
```

Then put this in the repo's `AGENTS.md` or `CLAUDE.md`:

```
Track your work with the st command.
- See your tasks: st task list --mine
- Before starting: st task show <id>, then st task start <id>
- After each step: st task comment <id> "what changed"
- If you need a decision: st task ask <id> "question"
- When finished: st task review <id> "what you did"
```

Agents can't delete things, change sprints or finish tasks (unless you add them with `--can-finish`). The key tells Sidetrack who did what. It isn't a lock: an agent that runs as you could leave the key out, or open your files directly.

For a review of your work, give an agent this:

```sh
st report --from 2026-10-01 --to 2026-12-31
```

## Your data

| System | Folder |
|---|---|
| Mac | `~/Library/Application Support/Sidetrack` |
| Linux | `~/.local/share/sidetrack` |
| Windows | `%LocalAppData%\Sidetrack` |

Everything is in one SQLite file, `sidetrack.db`. Git repos are never changed. Make a copy with `st backup my-copy.db`, or get plain JSON with `st export`. Don't keep the folder in iCloud, Dropbox or OneDrive: two computers writing to one database can damage it.

The app listens only on this computer, and only its own page can use it. `st uninstall` stops it from starting at login and leaves your data alone.

## Build it yourself

You need Go 1.26+, Node 22+ and [just](https://just.systems) (`brew install just`).

```sh
just setup    # once, to download the web packages
just build    # builds bin/sidetrack
just run      # builds it and runs it in this terminal
just test
just e2e      # uses the whole app in Chrome (needs uv)
just mac-app  # builds the Mac menu bar app, bin/Sidetrack.app (needs Xcode and Apple Silicon)
just version=0.2.0 release  # programs for every system
```

- `internal/store` has all the rules and the database
- `internal/cli` is the `st` command, `internal/server` the local web server
- `internal/service` starts it at login on each system
- `web` has the pages. Its built files in `web/dist` are kept in git, so Go alone can build the program.

MIT license. The fonts and libraries inside Sidetrack have their own licenses, listed in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).
