#!/bin/sh
# Installs Sidetrack for real and checks its systemd user service.
# It changes the home folder and uses port 4747, so it only runs in CI.
set -eu

if [ "${CI:-}" != true ]; then
    echo "This installs Sidetrack for real, so it only runs in CI." >&2
    exit 1
fi

unit=sidetrack.service
file="$HOME/.config/systemd/user/$unit"
st="$HOME/.local/bin/st"

fail() {
    echo "FAIL: $1" >&2
    systemctl --user status "$unit" --no-pager >&2 || true
    journalctl --user -u "$unit" --no-pager -n 30 >&2 || true
    exit 1
}

page_answers() {
    curl --silent --fail --retry 20 --retry-delay 1 --retry-connrefused http://localhost:4747/ | grep -q '<title>Sidetrack'
}

main_pid() { systemctl --user show "$unit" --property MainPID --value; }

./bin/sidetrack install
systemctl --user is-enabled --quiet "$unit" || fail "it isn't set to start at login"
page_answers || fail "the page doesn't answer after installing"
"$st" add "Survive a restart"

./bin/sidetrack install
page_answers || fail "the page doesn't answer after installing again"

old=$(main_pid)
kill -9 "$old"
page_answers || fail "the page doesn't come back after a crash"
[ "$(main_pid)" != "$old" ] || fail "systemd didn't start a new copy after a crash"

# Starting the login target is what logging in does.
systemctl --user stop "$unit"
systemctl --user restart default.target
page_answers || fail "it doesn't start with the login target"

"$st" uninstall
[ ! -e "$file" ] || fail "uninstall left the service file behind"
if curl --silent --max-time 2 http://localhost:4747/ >/dev/null; then
    fail "it still runs after uninstall"
fi
"$st" task list | grep -q "Survive a restart" || fail "uninstall lost a task"
echo "The systemd service works."
