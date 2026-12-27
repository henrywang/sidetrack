#!/bin/sh
# Opens and quits the Mac app for real: first install, quit, open again, update.
# It changes the home folder and uses port 4747, so it only runs in CI.
set -eu

if [ "${CI:-}" != true ]; then
    echo "This installs Sidetrack for real, so it only runs in CI." >&2
    exit 1
fi

app="$PWD/bin/Sidetrack.app/Contents/MacOS/Sidetrack"
st="$HOME/.local/bin/st"
service="gui/$(id -u)/local.sidetrack"
pid=

fail() {
    echo "FAIL: $1" >&2
    launchctl print "$service" >&2 || true
    exit 1
}
trap '[ -z "$pid" ] || kill -9 "$pid" 2>/dev/null || true' EXIT

page_answers() { curl --silent --max-time 2 http://localhost:4747/ | grep -q '<title>Sidetrack'; }
page_gone() { ! curl --silent --max-time 2 http://localhost:4747/ >/dev/null; }
app_closed() { ! kill -0 "$pid" 2>/dev/null; }

within_30s() {
    tries=0
    until "$@"; do
        tries=$((tries + 1))
        [ "$tries" -lt 60 ] || return 1
        sleep 0.5
    done
}

open_app() { "$app" & pid=$!; }
quit_app() {
    osascript -l JavaScript -e "ObjC.import('AppKit'); \$.NSRunningApplication.runningApplicationWithProcessIdentifier($pid).terminate" >/dev/null
    within_30s app_closed || fail "the app doesn't quit"
}

server_pid() { launchctl print "$service" | awk '$1 == "pid" { print $3 }'; }
has_version() { [ "$("$st" version | cut -d ' ' -f 2)" = "$1" ]; }

page_gone || fail "something already uses port 4747"

open_app
within_30s page_answers || fail "the first launch doesn't start the server"
[ -x "$st" ] || fail "the first launch doesn't install st"
"$st" add "Survive quitting"
# The welcome message waits for a click, so this copy can't be asked to quit.
kill -9 "$pid"
within_30s app_closed || fail "the first copy is still open"

open_app
sleep 3
page_answers || fail "opening the app again breaks the running server"
quit_app
within_30s page_gone || fail "quitting doesn't stop the server"
"$st" task list | grep -q "Survive quitting" || fail "st doesn't work after quitting"

open_app
within_30s page_answers || fail "opening the app doesn't start the server"
quit_app
within_30s page_gone || fail "quitting a second time doesn't stop the server"

bin/sidetrack-0.9.0 install
within_30s page_answers || fail "the older server doesn't start"
has_version 0.9.0 || fail "the older version isn't installed"
old_server=$(server_pid)
open_app
within_30s has_version 0.10.0 || fail "a newer app doesn't update the installed version"
within_30s page_answers || fail "the server doesn't start after the update"
[ "$(server_pid)" != "$old_server" ] || fail "the old server is still running after the update"
"$st" task list | grep -q "Survive quitting" || fail "the update lost a task"
quit_app
within_30s page_gone || fail "quitting after an update doesn't stop the server"

# An update takes a split second. Slow it down, so quitting always lands in the middle.
bin/sidetrack-0.9.0 install
helper="$PWD/bin/Sidetrack.app/Contents/Helpers/sidetrack"
real="$PWD/bin/sidetrack-0.10.0"
updating="$PWD/bin/updating"
rm -f "$updating"
mv "$helper" "$real"
cat > "$helper" <<END
#!/bin/sh
if [ "\$1" = install ]; then touch "$updating"; sleep 3; fi
exec "$real" "\$@"
END
chmod +x "$helper"
open_app
within_30s test -e "$updating" || fail "the update never starts"
quit_app
sleep 5
has_version 0.10.0 || fail "quitting cuts an update short"
page_gone || fail "quitting during an update leaves the server running"
mv "$real" "$helper"

bin/sidetrack-0.11.0 install
within_30s page_answers || fail "the newer server doesn't start"
newer_server=$(server_pid)
open_app
sleep 5
has_version 0.11.0 || fail "an older app replaces a newer version"
[ "$(server_pid)" = "$newer_server" ] || fail "an older app restarts a newer server"
quit_app
within_30s page_gone || fail "quitting doesn't stop a newer server"
pid=
"$st" uninstall
echo "The Mac app works."
