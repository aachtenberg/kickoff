#!/bin/bash
# Tests for container/. Builds the image, runs tests/run.sh inside it, then
# proves the schedule path end to end with a fake `claude`: a kickoff due today
# is added through the host wrapper, the container's own scheduler starts it,
# and the schedule is still there after the container is made again.
#   tests/container.sh
# Needs docker with compose. Without it, it says so and passes. It takes about
# three minutes, most of it waiting for the clock. Everything it makes (image,
# container, volume, network) has a name unique to this run and is removed at
# the end. No real agent, crontab or login is touched.
# shellcheck disable=SC2034,SC2317  # out and rc are read inside the strings check() evaluates
set -u
HERE="$(cd "$(dirname "$0")" && pwd)"; REPO="$(cd "$HERE/.." && pwd)"
skip() { echo "container tests skipped: $1"; echo "0 passed, 0 failed (skipped)"; exit 0; }
command -v docker >/dev/null 2>&1 || skip "docker is not installed."
docker compose version >/dev/null 2>&1 || skip "docker has no compose command."
docker info >/dev/null 2>&1 || skip "docker is installed but its daemon cannot be reached by $(id -un)."

ID="kickoff-test-$$-$(date +%s)"
T="$(mktemp -d)"; chmod 755 "$T"
pass=0; fail=0
ok()   { pass=$((pass+1)); echo "  ok   $1"; }
bad()  { fail=$((fail+1)); echo "  FAIL $1"; [ -n "${2:-}" ] && echo "       $2"; }
check(){ if eval "$2"; then ok "$1"; else bad "$1" "$2"; fi; }
dc()   { docker compose -f "$T/compose.yml" "$@"; }
inside() { dc exec -T kickoff "$@"; }
cleanup() {
  [ -e "$T/compose.yml" ] && dc down -v --remove-orphans >/dev/null 2>&1
  docker image rm "$ID:test" >/dev/null 2>&1
  rm -rf "$T"
}
trap cleanup EXIT
# Wait until a command inside the container succeeds. $1 = seconds at most.
wait_for() { local n=$1; shift; while [ "$n" -gt 0 ]; do inside "$@" >/dev/null 2>&1 && return 0; sleep 2; n=$((n-2)); done; return 1; }

uid=$(id -u); gid=$(id -g); [ "$uid" = 0 ] && { uid=1000; gid=1000; }
mkdir -p "$T/fake" "$T/repo"; printf 'Brief: build the thing.\n' > "$T/brief.md"
cat > "$T/fake/claude" <<'F'
#!/bin/bash
# Stands in for Claude Code: records the call and answers like `claude --bg`.
echo "launch $PWD $1" >> /data/fake-claude.log
printf '%s\n' "$@" > /data/fake-claude.args
echo "backgrounded · 1a2b3c4d · $3"
F
chmod 755 "$T/fake" "$T/fake/claude" "$T/repo"
cat > "$T/compose.yml" <<F
name: $ID
services:
  kickoff:
    build:
      context: $REPO
      dockerfile: container/Dockerfile
      args: { UID: "$uid", GID: "$gid" }
    image: $ID:test
    environment:
      TZ: America/Toronto
    volumes:
      - data:/data
      - $T/fake:/home/kickoff/.local/bin:ro
      - $T/repo:/work/repo:ro
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
volumes:
  data:
F
export KICKOFF_COMPOSE_FILE="$T/compose.yml"
W="$REPO/container/kickoff"

echo "image"
if ! dc build > "$T/build.log" 2>&1; then
  tail -30 "$T/build.log"; bad "the image builds"; echo; echo "$pass passed, $fail failed"; exit 1
fi
ok "the image builds"
check "it has bash, curl, git, python3 and tini, and kickoff on the PATH" 'docker run --rm --network none "$ID:test" sh -c "command -v bash curl git python3 tini kickoff crontab >/dev/null && kickoff help | grep -q \"kickoff add\""'
check "it runs as a plain user, not root" '[ "$(docker run --rm --network none "$ID:test" id -u)" = "$uid" ]'
check "no agent is baked in unless asked for" '! docker run --rm --network none "$ID:test" sh -c "command -v claude || command -v opencode" >/dev/null'
out=$(docker run --rm --network none -e KICKOFF_BIN=/opt/kickoff/bin/kickoff -v "$REPO/tests:/opt/kickoff/tests:ro" "$ID:test" /opt/kickoff/tests/run.sh 2>&1)
echo "$out" | tail -1 | sed 's/^/       tests\/run.sh inside: /'
check "tests/run.sh passes inside the image" 'echo "$out" | tail -1 | grep -qE "^[1-9][0-9]* passed, 0 failed$"'
out=$(docker run --rm --network none --user 12345:12345 "$ID:test" 2>&1); rc=$?
check "a volume the user cannot write to is said plainly, and it stops" '[ $rc = 1 ] && echo "$out" | grep -q "cannot write to /data"'

echo "the wrapper"
out=$(KICKOFF_COMPOSE_FILE="$T/nope.yml" "$W" list 2>&1); rc=$?
check "with no compose.yml it says what to do" '[ $rc = 1 ] && echo "$out" | grep -q "Copy compose.example.yml"'
out=$("$W" list 2>&1); rc=$?
check "with the container stopped it says how to start it" '[ $rc = 1 ] && echo "$out" | grep -q "not running"'

echo "the schedule, end to end"
dc up -d > "$T/up.log" 2>&1 || { tail -20 "$T/up.log"; bad "the container starts"; }
check "the container starts and stays up" 'wait_for 30 test -e /data/cron.heartbeat && [ -n "$(dc ps -q --status running kickoff)" ]'
check "the scheduler says it started" 'dc logs kickoff 2>&1 | grep -q "scheduler started"'
check "doctor takes the container's scheduler for its cron" 'inside kickoff doctor | grep -q "^ok  *cron is running"'
check "the clock is in the time zone asked for" 'inside date +%Z | grep -qE "^E[SD]T$"'
check "inside is a plain user with no way to root" '[ "$(inside id -u)" = "$uid" ] && inside grep -q "^NoNewPrivs:.1$" /proc/self/status && inside grep -q "^CapEff:.0000000000000000$" /proc/self/status'
# A time one or two minutes ahead on the container's clock, never less than 20 seconds away.
today=$(inside date +%F)
at=$(inside sh -c 'if [ "$(date +%S)" -lt 40 ]; then date -d "+1 min" +%H:%M; else date -d "+2 min" +%H:%M; fi')
out=$("$W" add first "$today" /work/repo "$T/brief.md" --at "$at" --label "TEST-1" 2>&1); rc=$?
check "the host wrapper schedules a kickoff, with a brief that only exists on the host" '[ $rc = 0 ] && inside grep -q "Brief: build the thing" /data/kickoffs/tasks/first.md'
check "its line is in the crontab on the volume" 'inside crontab -l | grep -qE "kickoff run first$" && inside test -s /data/crontab'
"$W" add later 2099-01-01 /work/repo "$T/brief.md" >/dev/null 2>&1
inside sh -c '( crontab -l; echo "* * * * * date >> /data/tick" ) | crontab -'
check "the wrapper lists both as waiting" '[ "$("$W" list | grep -c "waiting")" = 2 ]'
echo "       waiting for $at on the container's clock (up to 150 s)"
check "the scheduler starts the kickoff at its time" 'wait_for 150 test -e /data/kickoffs/state/first.done'
check "the fake agent was called once, in the repo, as a background session" '[ "$(inside grep -c "^launch /work/repo --bg$" /data/fake-claude.log)" = 1 ] && [ "$(inside cat /data/fake-claude.log | wc -l)" = 1 ] && inside grep -q "Brief: build the thing" /data/fake-claude.args'
check "the state file is there and the log says started" 'inside test -s /data/kickoffs/state/first.done && inside grep -q "first: started" /data/kickoffs/kickoff.log'
check "the kickoff took its own line out and left the others" '! inside crontab -l | grep -q "run first$" && inside crontab -l | grep -q "run later$" && inside crontab -l | grep -q "/data/tick"'
check "the scheduler's log names what it started" 'inside grep -q "starting: .*kickoff run first" /data/cron.log'

echo "a restart"
dc down > "$T/down.log" 2>&1; dc up -d >> "$T/down.log" 2>&1
check "the container comes back, made anew" 'wait_for 30 test -e /data/cron.heartbeat && [ -n "$(dc ps -q --status running kickoff)" ]'
check "the crontab survived" 'inside crontab -l | grep -q "run later$" && inside crontab -l | grep -q "/data/tick"'
check "kickoff's files survived: one started, one waiting" '"$W" list | grep -q "first .*started 20" && "$W" list | grep -q "later .*waiting" && inside test -s /data/kickoffs/state/first.done'
inside rm -f /data/tick
echo "       waiting for the next minute (up to 80 s)"
check "a line that survived still runs" 'wait_for 80 test -s /data/tick'
check "and the started kickoff did not start again" '[ "$(inside cat /data/fake-claude.log | wc -l)" = 1 ]'
out=$("$W" remove later 2>&1)
check "the wrapper removes a kickoff" 'echo "$out" | grep -q "^Removed .later" && ! inside crontab -l | grep -q "run later$"'

echo; echo "$pass passed, $fail failed"; [ $fail = 0 ]
