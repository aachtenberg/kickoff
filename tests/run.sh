#!/bin/bash
# Tests for bin/kickoff. Nothing real is touched: a scratch KICKOFF_HOME, a fake
# `claude`, `opencode` and `codex`, a fake `crontab` kept in a file, and local
# stand-ins for Slack and ntfy.
#   tests/run.sh
#   KICKOFF_BIN=build/kickoff tests/run.sh    the same tests against another build of kickoff
# shellcheck disable=SC2034  # out, rc and p are read inside the strings check() evaluates
set -u
HERE="$(cd "$(dirname "$0")" && pwd)"; K="$(readlink -f "${KICKOFF_BIN:-$HERE/../bin/kickoff}")"
[ -x "$K" ] || { echo "no kickoff to test at ${KICKOFF_BIN:-$HERE/../bin/kickoff}" >&2; exit 1; }
T="$(mktemp -d)"; trap 'kill $(jobs -p) 2>/dev/null; rm -rf "$T"' EXIT
pass=0; fail=0
ok()   { pass=$((pass+1)); echo "  ok   $1"; }
bad()  { fail=$((fail+1)); echo "  FAIL $1"; [ -n "${2:-}" ] && echo "       $2"; }
check(){ if eval "$2"; then ok "$1"; else bad "$1" "$2"; fi; }

# --- fakes -------------------------------------------------------------------
cat > "$T/crontab" <<'F'
#!/bin/bash
f="$FAKE_CRON"
case "${1:-}" in
  -l) [ -n "${FAKE_CRON_BROKEN:-}" ] && { echo "crontab: cannot open the spool" >&2; exit 1; }
      [ -e "$f" ] || { echo "no crontab for tester" >&2; exit 1; }
      cat "$f";;
  -)  [ -n "${FAKE_CRON_READONLY:-}" ] && { cat >/dev/null; exit 0; }
      cat > "$f";;
  *)  exit 2;;
esac
F
cat > "$T/claude" <<'F'
#!/bin/bash
echo "$PWD" >> "$FAKE_CLAUDE_LOG.cwd"
printf '%s\n' "$@" > "$FAKE_CLAUDE_LOG.args.$(date +%s%N)"
echo "launch" >> "$FAKE_CLAUDE_LOG"
[ -n "${FAKE_CLAUDE_FAIL:-}" ] && { echo "Error: not logged in" >&2; exit 1; }
sleep "${FAKE_CLAUDE_SLEEP:-0}"
echo "backgrounded · 1a2b3c4d · $3"
F
# One fake stands in for opencode and codex: it records how it was called, prints
# a line, optionally sends its own closing notice, and exits as told.
cat > "$T/agent" <<'F'
#!/bin/bash
d="$FAKE_AGENT_DIR"
basename "$0" > "$d/agent.who"; echo "$PWD" > "$d/agent.cwd"; printf '%s\n' "$@" > "$d/agent.args"
echo "OPENCODE_CONFIG=${OPENCODE_CONFIG:-} KICKOFF_GRANT_FILE=${KICKOFF_GRANT_FILE:-}" > "$d/agent.env"
echo "agent output line"
[ -n "${FAKE_AGENT_FINISH:-}" ] && "$FAKE_AGENT_K" finished "$FAKE_AGENT_FINISH" "all done" >/dev/null
exit "${FAKE_AGENT_RC:-0}"
F
chmod +x "$T/crontab" "$T/claude" "$T/agent"; ln -s agent "$T/opencode"; ln -s agent "$T/codex"
export KICKOFF_HOME="$T/home" KICKOFF_CLAUDE="$T/claude" KICKOFF_CRONTAB="$T/crontab" KICKOFF_TEST_ANY_WEBHOOK=1
export KICKOFF_OPENCODE="$T/opencode" KICKOFF_CODEX="$T/codex" FAKE_AGENT_DIR="$T" FAKE_AGENT_K="$K"
export FAKE_CRON="$T/cron.txt" FAKE_CLAUDE_LOG="$T/claude.log"
mkdir -p "$KICKOFF_HOME/profiles" "$T/repo" "$T/repo2"
launches() { [ -e "$T/claude.log" ] && grep -c launch "$T/claude.log" || echo 0; }
lastargs() { cat "$(ls -t "$T"/claude.log.args.* | head -1)"; }
reset()   { rm -rf "$KICKOFF_HOME"/{tasks,state,removed,logs,reports,kickoff.log,events.jsonl} "$T"/claude.log* "$T/cron.txt" "$T"/got.* "$T"/agent.*; }
# A supervised run goes on after `kickoff run` returns: wait (up to 30 s) for what it leaves.
wait_for() { local i; for i in $(seq 300); do eval "$1" && return 0; sleep 0.1; done; return 1; }
# ...and for its supervisor to be gone, so nothing of it lands in the next test. This reads /proc
# and not pgrep, which a small image does not have; without it the wait ended at once and the
# checks raced the supervisor. [_] keeps the grep from finding its own command line.
settled() { wait_for "! cat /proc/[0-9]*/cmdline 2>/dev/null | tr '\\0' ' ' | grep -q -- '[_]supervise $1 '"; }
ended()   { cat "$KICKOFF_HOME/state/$1.ended" 2>/dev/null | cut -d' ' -f2; }
events()  { python3 -c 'import json, sys; print(" ".join(e["event"] for e in map(json.loads, open(sys.argv[1])) if e["name"] == sys.argv[2]))' "$KICKOFF_HOME/events.jsonl" "$1"; }
ev()      { python3 -c 'import json, sys; print([e for e in map(json.loads, open(sys.argv[1])) if e["event"] == sys.argv[2]][-1].get(sys.argv[3], "<none>"))' "$KICKOFF_HOME/events.jsonl" "$@"; }

python3 "$HERE/mockhttp.py" 18801 200 "$T/got.slack" &   # Slack that accepts
python3 "$HERE/mockhttp.py" 18802 500 "$T/got.slack500" &  # Slack that refuses
python3 "$HERE/mockhttp.py" 18803 200 "$T/got.ntfy" &    # ntfy
sleep 0.8
echo "http://127.0.0.1:18801/services/T0/B0/secretsecret" > "$T/hook.ok"
echo "http://127.0.0.1:18802/services/T0/B0/secretsecret" > "$T/hook.refuses"
printf 'ntfy_url=http://127.0.0.1:18803\nntfy_topic=test-topic\n' > "$KICKOFF_HOME/config"
printf 'Brief: build the thing.\n' > "$T/brief.md"
printf 'How to work: ticket, branch, PR, review, merge, clean up.\n' > "$KICKOFF_HOME/methodology.md"
printf 'About this repo: merge is allowed.\n' > "$KICKOFF_HOME/profiles/acme.md"
printf 'title_prefix=Acme\nslack_webhook_file=%s\n' "$T/hook.ok" > "$KICKOFF_HOME/profiles/acme.conf"
USERLINE='* * * * * /usr/local/bin/someone-elses-job.sh'

echo "add"
reset; echo "$USERLINE" > "$T/cron.txt"
out=$("$K" add build-it 2027-01-04 "$T/repo" "$T/brief.md" --at 14:07 --profile acme --label "ACME-1" 2>&1)
check "adds one crontab line and keeps the line that was there" '[ "$(wc -l < "$T/cron.txt")" = 2 ] && [ "$(head -1 "$T/cron.txt")" = "$USERLINE" ]'
check "the line runs at the time asked, every day, by name" 'tail -1 "$T/cron.txt" | grep -qE "^7 14 \* \* \* KICKOFF_HOME=$KICKOFF_HOME .*kickoff run build-it$"'
check "records date, repo, profile and label" '[ "$("$K" list | awk "/build-it/{print \$2,\$3,\$4}")" = "2027-01-04 14:07 acme" ] && grep -q "^label=ACME-1$" "$KICKOFF_HOME/tasks/build-it.conf"'
check "refuses a second kickoff of the same name" '! "$K" add build-it 2027-01-04 "$T/repo" "$T/brief.md" 2>/dev/null && [ "$(wc -l < "$T/cron.txt")" = 2 ]'
check "refuses a bad date, time, name, repo, profile and empty brief" '! "$K" add x 2027-02-30 "$T/repo" "$T/brief.md" 2>/dev/null && ! "$K" add x 2027-01-04 "$T/repo" "$T/brief.md" --at 25:00 2>/dev/null && ! "$K" add "Bad Name" 2027-01-04 "$T/repo" "$T/brief.md" 2>/dev/null && ! "$K" add x 2027-01-04 "$T/nope" "$T/brief.md" 2>/dev/null && ! "$K" add x 2027-01-04 "$T/repo" "$T/brief.md" --profile nope 2>/dev/null && ! "$K" add x 2027-01-04 "$T/repo" /dev/null 2>/dev/null && [ "$(wc -l < "$T/cron.txt")" = 2 ] && [ ! -e "$KICKOFF_HOME/tasks/x.conf" ]'
check "refuses a label with a line break, which could add settings or headers" '! "$K" add x 2027-01-04 "$T/repo" "$T/brief.md" --label "$(printf "A\nrepo=/tmp")" 2>/dev/null && [ ! -e "$KICKOFF_HOME/tasks/x.conf" ]'
check "refuses a home directory that a shell would read as code" '! KICKOFF_HOME="$T/ho;me" "$K" add x 2027-01-04 "$T/repo" "$T/brief.md" 2>/dev/null && ! grep -q "ho;me" "$T/cron.txt"'
reset
"$K" add first 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null 2>&1
check "works when there is no crontab yet" '[ "$(wc -l < "$T/cron.txt")" = 1 ]'
reset; echo "$USERLINE" > "$T/cron.txt"
FAKE_CRON_BROKEN=1 "$K" add nope 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null 2>&1
check "an unreadable crontab is never written over" '[ "$(cat "$T/cron.txt")" = "$USERLINE" ] && [ ! -e "$KICKOFF_HOME/tasks/nope.conf" ]'
FAKE_CRON_READONLY=1 "$K" add nope 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null 2>&1
check "a crontab that does not take the change leaves nothing scheduled" '[ "$(cat "$T/cron.txt")" = "$USERLINE" ] && [ ! -e "$KICKOFF_HOME/tasks/nope.conf" ]'

echo "the prompt"
reset; "$K" add build-it 2027-01-04 "$T/repo" "$T/brief.md" --profile acme --label "ACME-1" >/dev/null
p=$("$K" show build-it)
check "brief, then profile, then methodology, then how to send notices" '[ "$(echo "$p" | grep -n "Brief: build\|About this repo\|How to work\|^Notices" | cut -d: -f2 | cut -c1-5 | tr "\n" " ")" = "Brief About How t Notic " ]'
check "names the label, the date and the repo" 'echo "$p" | head -1 | grep -q "Scheduled kickoff: ACME-1" && echo "$p" | head -1 | grep -q "on or after 2027-01-04" && echo "$p" | head -1 | grep -q "$T/repo"'
check "gives the session the exact commands for its closing notice" 'echo "$p" | grep -q "kickoff finished build-it " && echo "$p" | grep -q "kickoff blocked build-it "'

echo "run"
KICKOFF_TODAY=2027-01-03 "$K" run build-it
check "does nothing before the date" '[ "$(launches)" = 0 ] && [ ! -e "$KICKOFF_HOME/state/build-it.done" ] && [ "$(wc -l < "$T/cron.txt")" = 1 ]'
check "--dry-run says why" 'KICKOFF_TODAY=2027-01-03 "$K" run build-it --dry-run | grep -q "not before 2027-01-04"'
echo "$USERLINE" >> "$T/cron.txt"
KICKOFF_TODAY=2027-01-04 "$K" run build-it
check "starts one session on the date, in the repo" '[ "$(launches)" = 1 ] && [ "$(cat "$T/claude.log.cwd")" = "$T/repo" ]'
check "as a named background session with the whole prompt" '[ "$(lastargs | sed -n 1p)" = "--bg" ] && [ "$(lastargs | sed -n 3p)" = "Acme kickoff: build-it" ] && lastargs | grep -q "Brief: build the thing" && lastargs | grep -q "How to work"'
check "sends the started notice to Slack with the session id" 'grep -q "Acme kickoff started: ACME-1" "$T/got.slack" && grep -q "1a2b3c4d" "$T/got.slack"'
check "takes its own line out of the crontab and leaves the other" '[ "$(cat "$T/cron.txt")" = "$USERLINE" ]'
KICKOFF_TODAY=2027-01-05 "$K" run build-it
check "never starts a second time" '[ "$(launches)" = 1 ]'
check "list shows it as started" '"$K" list | grep -q "build-it.*started 20"'

reset; "$K" add late 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null
KICKOFF_TODAY=2027-01-09 "$K" run late
check "a missed day is caught up on the next run" '[ "$(launches)" = 1 ]'

reset; "$K" add flaky 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null
KICKOFF_TODAY=2027-01-04 FAKE_CLAUDE_FAIL=1 "$K" run flaky; rc=$?
check "a failed launch is reported, at high priority" '[ $rc = 1 ] && grep -q "could not start: flaky" "$T/got.ntfy" && grep -q "\"priority\": \"4\"" "$T/got.ntfy" && grep -q "not logged in" "$T/got.ntfy"'
check "and keeps its crontab line and no marker, so it retries" '[ "$(wc -l < "$T/cron.txt")" = 1 ] && [ ! -e "$KICKOFF_HOME/state/flaky.done" ]'
KICKOFF_TODAY=2027-01-05 "$K" run flaky
check "the retry starts it" '[ "$(launches)" = 2 ] && [ ! -s "$T/cron.txt" ]'

reset; "$K" add gone 2027-01-04 "$T/repo2" "$T/brief.md" >/dev/null; rmdir "$T/repo2"
KICKOFF_TODAY=2027-01-04 "$K" run gone; rc=$?; mkdir "$T/repo2"
check "a missing repo is reported and retried, not launched elsewhere" '[ $rc = 1 ] && [ "$(launches)" = 0 ] && grep -q "repo is missing" "$T/got.ntfy" && [ ! -e "$KICKOFF_HOME/state/gone.done" ]'

reset; "$K" add race 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null
( KICKOFF_TODAY=2027-01-04 FAKE_CLAUDE_SLEEP=0.4 "$K" run race & KICKOFF_TODAY=2027-01-04 FAKE_CLAUDE_SLEEP=0.4 "$K" run race & wait )
check "two runs at the same moment start one session" '[ "$(launches)" = 1 ]'

echo "remove"
reset; echo "$USERLINE" > "$T/cron.txt"; "$K" add a 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null; "$K" add ab 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null
"$K" remove a >/dev/null
check "removes only that kickoff's line (not one whose name merely starts the same)" '[ "$(wc -l < "$T/cron.txt")" = 2 ] && grep -q "run ab$" "$T/cron.txt" && grep -qF "$USERLINE" "$T/cron.txt"'
check "keeps the brief" 'ls "$KICKOFF_HOME"/removed/a-*/a.md >/dev/null 2>&1 && [ ! -e "$KICKOFF_HOME/tasks/a.conf" ]'

echo "notices"
reset; "$K" add n1 2027-01-04 "$T/repo" "$T/brief.md" --profile acme --label "ACME-2" >/dev/null
out=$("$K" finished n1 "Merged #1 & #2 <live>.")
check "finished goes to Slack, escaped, under the kickoff's title" '[ "$out" = "sent (Slack)" ] && grep -q "Acme kickoff finished: ACME-2" "$T/got.slack" && grep -q "Merged #1 &amp; #2 &lt;live&gt;" "$T/got.slack"'
"$K" blocked n1 "Which years?" >/dev/null
check "blocked is marked as needing attention" 'grep -q ":warning: \*Acme kickoff needs you: ACME-2" "$T/got.slack"'
sed -i "s|hook.ok|hook.refuses|" "$KICKOFF_HOME/profiles/acme.conf"
out=$("$K" finished n1 "fallback")
check "Slack refusing falls back to ntfy" '[ "$out" = "sent (ntfy)" ] && grep -q "\"body\": \"fallback\"" "$T/got.ntfy" && grep -q "/test-topic" "$T/got.ntfy"'
# A real slip: two commands pasted as one, so the file holds the URL and then more text.
echo "http://127.0.0.1:18801/services/T0/B0/secretsecret /home/someone/notify.sh pasted too much" > "$T/hook.junk"; sed -i "s|hook.refuses|hook.junk|" "$KICKOFF_HOME/profiles/acme.conf"
out=$("$K" finished n1 "junk tail")
check "only the first word of the webhook file is used" '[ "$out" = "sent (Slack)" ] && [ "$(tail -1 "$T/got.slack" | python3 -c "import json,sys; print(json.loads(sys.stdin.read())[\"path\"])")" = "/services/T0/B0/secretsecret" ]'
echo "not a url" > "$T/hook.junk"
out=$(KICKOFF_TEST_ANY_WEBHOOK='' "$K" finished n1 "not a url")
check "a file that is not a webhook URL is said so and ntfy is used" '[ "$out" = "sent (ntfy)" ] && grep -q "does not hold a webhook URL" "$KICKOFF_HOME/kickoff.log"'
check "the webhook URL never reaches the log" '! grep -q "secretsecret\|hooks.slack" "$KICKOFF_HOME/kickoff.log"'
# config may name the webhook file with a leading ~
mkdir -p "$T/fakehome"; cp "$T/hook.ok" "$T/fakehome/hook"; printf 'slack_webhook_file=~/hook\n' > "$KICKOFF_HOME/config"; rm -f "$KICKOFF_HOME/profiles/acme.conf"
out=$(HOME="$T/fakehome" "$K" notify "tilde" "path")
check "a webhook path starting with ~ is found" '[ "$out" = "sent (Slack)" ]'
: > "$KICKOFF_HOME/config"; rm -f "$KICKOFF_HOME/profiles/acme.conf"
out=$("$K" notify "t" "b"); rc=$?
check "with nothing configured it says so and still succeeds" '[ $rc = 0 ] && echo "$out" | grep -q "^not sent"'

# ---- v2 ----------------------------------------------------------------------
C="$KICKOFF_HOME/config"; NTFY='ntfy_url=http://127.0.0.1:18803\nntfy_topic=test-topic\n'
printf "$NTFY" > "$C"

echo "add, the short ways"
reset; printf 'title_prefix=Acme\nrepo=%s\n' "$T/repo" > "$KICKOFF_HOME/profiles/acme.conf"
"$K" add plain 2027-01-04 "$T/repo2" "$T/brief.md" >/dev/null
check "a plain add writes the same six settings as before" '[ "$(cut -d= -f1 "$KICKOFF_HOME/tasks/plain.conf" | tr "\n" " ")" = "date at repo profile label created " ]'
out=$(cd "$T/repo" && KICKOFF_TODAY=2027-01-04 "$K" add short +3d "$T/brief.md")
check "with no repo given, the repo is the directory you are in" 'grep -q "^repo=$T/repo$" "$KICKOFF_HOME/tasks/short.conf"'
check "+3d is three days from today" 'grep -q "^date=2027-01-07$" "$KICKOFF_HOME/tasks/short.conf"'
KICKOFF_TODAY=2027-01-04 "$K" add weeks +2w "$T/repo2" "$T/brief.md" >/dev/null
check "+2w is two weeks from today" 'grep -q "^date=2027-01-18$" "$KICKOFF_HOME/tasks/weeks.conf"'
check "the profile that names the repo is used, and said" 'grep -q "^profile=acme$" "$KICKOFF_HOME/tasks/short.conf" && echo "$out" | grep -q "profile .acme." && grep -q "^profile=$" "$KICKOFF_HOME/tasks/weeks.conf"'
printf 'repo=%s\n' "$T/repo" > "$KICKOFF_HOME/profiles/other.conf"
"$K" add two 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null; "$K" add told 2027-01-04 "$T/repo" "$T/brief.md" --profile other >/dev/null
check "two profiles naming the repo: none is guessed; --profile still decides" 'grep -q "^profile=$" "$KICKOFF_HOME/tasks/two.conf" && grep -q "^profile=other$" "$KICKOFF_HOME/tasks/told.conf"'
rm -f "$KICKOFF_HOME/profiles/other.conf"
"$K" add opts 2027-01-04 "$T/repo" "$T/brief.md" --ticket "ACME-7 https://t.example/ACME-7" --runner codex --no-methodology --report >/dev/null
check "records ticket, runner, no methodology and report" 'f="$KICKOFF_HOME/tasks/opts.conf"; grep -q "^ticket=ACME-7 https://t.example/ACME-7$" "$f" && grep -q "^runner=codex$" "$f" && grep -q "^methodology=no$" "$f" && grep -q "^report=yes$" "$f"'
check "refuses an unknown runner, a ticket with a line break and a bad +date" '! "$K" add x 2027-01-04 "$T/repo" "$T/brief.md" --runner vim 2>/dev/null && ! "$K" add x 2027-01-04 "$T/repo" "$T/brief.md" --ticket "$(printf "A\nrunner=custom")" 2>/dev/null && ! "$K" add x +3m "$T/repo" "$T/brief.md" 2>/dev/null && [ ! -e "$KICKOFF_HOME/tasks/x.conf" ]'

echo "the prompt, v2"
p=$("$K" show opts)
check "the ticket has a line of its own after the first paragraph" '[ "$(echo "$p" | sed -n 3p)" = "Ticket: ACME-7 https://t.example/ACME-7" ] && echo "$p" | sed -n 5p | grep -q "^Brief: build"'
check "--no-methodology leaves the methodology out and does not speak of it" '! echo "$p" | grep -q "How to work\|methodology" && echo "$p" | grep -q "About this repo"'
check "--report tells the session where to write its full report" 'echo "$p" | grep -q "write your full report to $KICKOFF_HOME/reports/opts.md"'
check "without them the prompt has no ticket line and no report" '! "$K" show short | grep -q "^Ticket:\|full report" && "$K" show short | grep -q "How to work"'

echo "claude with granted permissions"
reset; echo '{"permissions":{}}' > "$T/grant.json"
printf 'permission_mode=acceptEdits\ngrant_file=%s\nrunner_args=--model opus $(touch %s/pwned) *\n' "$T/grant.json" "$T" > "$KICKOFF_HOME/profiles/acme.conf"
"$K" add perm 2027-01-04 "$T/repo" "$T/brief.md" --profile acme >/dev/null
KICKOFF_TODAY=2027-01-04 "$K" run perm
check "permission mode, grant file and extra arguments are passed, prompt last" '[ "$(lastargs | sed -n 1,11p | tr "\n" "|")" = "--bg|-n|Kickoff: perm|--permission-mode|acceptEdits|--settings|$T/grant.json|--model|opus|\$(touch|$T/pwned)|" ] && [ "$(lastargs | sed -n 12p)" = "*" ] && lastargs | sed -n 13p | grep -q "^Scheduled kickoff: perm"'
check "runner_args is split on spaces and nothing in it is run" '[ ! -e "$T/pwned" ]'
out=$("$K" show perm --launch)
check "show --launch gives runner, command and grant, not the prompt" 'echo "$out" | grep -q "^runner:  claude$" && echo "$out" | grep -q "^command: .*--bg -n .*--permission-mode acceptEdits --settings $T/grant.json" && echo "$out" | grep -q "^grant:   $T/grant.json" && ! echo "$out" | grep -q "Brief: build"'
reset; "$K" add nogrant 2027-01-04 "$T/repo" "$T/brief.md" --profile acme >/dev/null; mv "$T/grant.json" "$T/grant.away"
KICKOFF_TODAY=2027-01-04 "$K" run nogrant; rc=$?; mv "$T/grant.away" "$T/grant.json"
check "a grant file that is missing stops the launch, which is retried" '[ $rc = 1 ] && [ "$(launches)" = 0 ] && grep -q "grant_file cannot be read" "$T/got.ntfy" && [ ! -e "$KICKOFF_HOME/state/nogrant.done" ] && [ "$(wc -l < "$T/cron.txt")" = 1 ]'
check "and is recorded as launch_failed" '[ "$(events nogrant)" = "scheduled claimed launch_failed notice" ] && ev launch_failed error | grep -q "grant_file"'

echo "opencode, supervised"
reset; printf 'runner=opencode\ngrant_file=%s\nrunner_args=--model big\n' "$T/grant.json" > "$KICKOFF_HOME/profiles/acme.conf"
echo "$USERLINE" > "$T/cron.txt"; "$K" add oc 2027-01-04 "$T/repo" "$T/brief.md" --profile acme >/dev/null
check "--dry-run names the runner" 'KICKOFF_TODAY=2027-01-04 "$K" run oc --dry-run | grep -q "would start now.*runner opencode"'
KICKOFF_TODAY=2027-01-04 "$K" run oc; rc=$?
check "run returns once the runner is going, with its pid recorded" '[ $rc = 0 ] && [ "$(cat "$KICKOFF_HOME/state/oc.pid")" -gt 1 ] && [ -e "$KICKOFF_HOME/state/oc.done" ]'
check "and takes its line out of the crontab" '[ "$(cat "$T/cron.txt")" = "$USERLINE" ]'
settled oc
check "opencode ran in the repo as: run --title <session> <extra> <prompt>" '[ "$(cat "$T/agent.who")" = opencode ] && [ "$(cat "$T/agent.cwd")" = "$T/repo" ] && [ "$(sed -n 1,5p "$T/agent.args" | tr "\n" " ")" = "run --title Kickoff: oc --model big " ] && sed -n 6p "$T/agent.args" | grep -q "^Scheduled kickoff: oc" && grep -q "How to work" "$T/agent.args"'
check "the grant file reaches opencode as OPENCODE_CONFIG" 'grep -q "^OPENCODE_CONFIG=$T/grant.json " "$T/agent.env"'
check "its output is kept in logs/" 'grep -q "agent output line" "$KICKOFF_HOME/logs/oc.log"'
check "a started notice names the runner and the log" 'grep "Kickoff started: oc" "$T/got.ntfy" | grep -q "opencode run (pid [0-9]*).*logs/oc.log"'
check "ending with no closing notice is recorded and said" '[ "$(ended oc)" = "exited:0" ] && grep "ended without a report: oc" "$T/got.ntfy" | grep -q "\"priority\": \"3\"" && grep "ended without a report" "$T/got.ntfy" | grep -q "agent output line"'
check "list shows how it ended" '"$K" list | grep -q "^oc .*exited with code 0 20"'
check "events tell the story in order" '[ "$(events oc)" = "scheduled claimed started notice exited notice" ] && [ "$(ev started runner)" = opencode ] && [ "$(ev started pid)" = "$(cat "$KICKOFF_HOME/state/oc.pid")" ] && [ "$(ev exited rc)" = 0 ]'
KICKOFF_TODAY=2027-01-05 "$K" run oc
check "a supervised kickoff never starts twice either" '[ "$(grep -c "\"started\"" "$KICKOFF_HOME/events.jsonl")" = 1 ]'

reset; "$K" add crash 2027-01-04 "$T/repo" "$T/brief.md" --profile acme >/dev/null
KICKOFF_TODAY=2027-01-04 FAKE_AGENT_RC=3 "$K" run crash; settled crash
check "a runner that fails is reported at high priority with its exit code" '[ "$(ended crash)" = "exited:3" ] && grep "ended without a report: crash" "$T/got.ntfy" | grep "\"priority\": \"4\"" | grep -q "code 3"'

reset; "$K" add tidy 2027-01-04 "$T/repo" "$T/brief.md" --profile acme >/dev/null
KICKOFF_TODAY=2027-01-04 FAKE_AGENT_FINISH=tidy "$K" run tidy; settled tidy
check "a runner that sent its own closing notice is left as finished" '[ "$(ended tidy)" = finished ] && grep -q "Kickoff finished: tidy" "$T/got.ntfy" && ! grep -q "ended without" "$T/got.ntfy" && [ "$(events tidy | tr " " "\n" | sort | tr "\n" " ")" = "claimed finished notice notice scheduled started " ]'

reset; "$K" add absent 2027-01-04 "$T/repo" "$T/brief.md" --profile acme >/dev/null
KICKOFF_TODAY=2027-01-04 KICKOFF_OPENCODE="$T/no-such-opencode" "$K" run absent; rc=$?
check "a runner that is not installed is reported and retried" '[ $rc = 1 ] && grep "could not start: absent" "$T/got.ntfy" | grep -q "not found" && [ ! -e "$KICKOFF_HOME/state/absent.done" ] && [ "$(wc -l < "$T/cron.txt")" = 1 ]'

echo "codex and custom"
reset; "$K" add cx 2027-01-04 "$T/repo" "$T/brief.md" --profile acme --runner codex >/dev/null
KICKOFF_TODAY=2027-01-04 "$K" run cx; settled cx
check "--runner on the kickoff beats the profile's runner" '[ "$(cat "$T/agent.who")" = codex ] && [ "$(ev scheduled runner)" = codex ]'
check "codex ran as: exec <extra> <prompt>, with the grant in KICKOFF_GRANT_FILE" '[ "$(sed -n 1,3p "$T/agent.args" | tr "\n" " ")" = "exec --model big " ] && sed -n 4p "$T/agent.args" | grep -q "^Scheduled kickoff: cx" && grep -q " KICKOFF_GRANT_FILE=$T/grant.json$" "$T/agent.env"'
reset; cat > "$KICKOFF_HOME/profiles/acme.conf" <<F
runner=custom
runner_cmd=cat > "$T/agent.stdin"; echo "\$KICKOFF_PROMPT_FILE \$1 \$PWD" > "$T/agent.custom"
runner_args=extra
F
"$K" add own 2027-01-04 "$T/repo" "$T/brief.md" --profile acme >/dev/null
KICKOFF_TODAY=2027-01-04 "$K" run own; settled own
check "a command of your own gets the prompt on stdin and its file by name, in the repo" 'grep -q "^Scheduled kickoff: own" "$T/agent.stdin" && grep -q "kickoff finished own" "$T/agent.stdin" && [ "$(cat "$T/agent.custom")" = "$KICKOFF_HOME/state/own.prompt extra $T/repo" ] && cmp -s "$T/agent.stdin" "$KICKOFF_HOME/state/own.prompt"'
check "show --launch for it does not show the prompt" 'out=$("$K" show own --launch); echo "$out" | grep -q "^runner:  custom$" && echo "$out" | grep -q "^output:  $KICKOFF_HOME/logs/own.log$" && ! echo "$out" | grep -q "Brief: build"'
reset; printf 'runner=custom\n' > "$KICKOFF_HOME/profiles/acme.conf"; "$K" add half 2027-01-04 "$T/repo" "$T/brief.md" --profile acme >/dev/null
KICKOFF_TODAY=2027-01-04 "$K" run half; rc=$?
check "runner=custom with no runner_cmd is reported, not started" '[ $rc = 1 ] && grep -q "needs runner_cmd" "$T/got.ntfy" && [ ! -e "$KICKOFF_HOME/state/half.done" ] && KICKOFF_TODAY=2027-01-04 "$K" run half --dry-run | grep -q "would not start"'

echo "how it ended"
reset; rm -f "$KICKOFF_HOME/profiles/acme.conf"; "$K" add rep 2027-01-04 "$T/repo" "$T/brief.md" --report >/dev/null; "$K" add norep 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null
KICKOFF_TODAY=2027-01-04 "$K" run rep
check "claude still starts as before, and the start is an event" '[ "$(lastargs | sed -n 1,3p | tr "\n" " ")" = "--bg -n Kickoff: rep " ] && [ "$(lastargs | wc -l)" -gt 4 ] && [ "$(ev started session)" = 1a2b3c4d ] && [ -d "$KICKOFF_HOME/reports" ]'
python3 -c 'print("R" * 2500 + "TAIL")' > "$KICKOFF_HOME/reports/rep.md"
"$K" finished rep 'Done: "quoted" \ and more' >/dev/null
check "finished adds where the report is and its first 2500 characters" 'b=$(tail -1 "$T/got.ntfy"); echo "$b" | grep -q "Done: .*Full report: $KICKOFF_HOME/reports/rep.md" && echo "$b" | grep -q "R\{2500\}" && ! echo "$b" | grep -q "TAIL"'
check "finished is recorded with its time, and listed" 'grep -qE "^20[0-9-]+T[0-9:]+Z finished$" "$KICKOFF_HOME/state/rep.ended" && "$K" list | grep -q "^rep .*finished 20"'
check "the event keeps the line exactly, whatever is in it" '[ "$(ev finished text)" = "Done: \"quoted\" \\ and more" ]'
"$K" finished norep "short" >/dev/null
check "without --report the notice is the one line" 'tail -1 "$T/got.ntfy" | grep -q "\"body\": \"short\""'
"$K" blocked norep "Which years?" >/dev/null
check "blocked is recorded and listed" '[ "$(ended norep)" = blocked ] && "$K" list | grep -q "^norep .*blocked 20" && [ "$(ev blocked text)" = "Which years?" ]'
check "every notice is an event with its route and answer" '[ "$(ev notice route)" = ntfy ] && [ "$(ev notice code)" = 200 ] && ev notice title | grep -q "needs you: norep"'
check "every line of events.jsonl is JSON with a time, a name and an event" 'python3 -c "
import json, re, sys
for l in open(sys.argv[1]):
    e = json.loads(l); assert re.match(r\"^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$\", e[\"ts\"]) and \"name\" in e and e[\"event\"]
    assert all(isinstance(v, str) for v in e.values())" "$KICKOFF_HOME/events.jsonl"'
"$K" remove rep >/dev/null
check "remove takes the end marker and the report along, and is an event" 'ls "$KICKOFF_HOME"/removed/rep-*/rep.ended "$KICKOFF_HOME"/removed/rep-*/rep.md "$KICKOFF_HOME"/removed/rep-*/rep.done >/dev/null 2>&1 && [ ! -e "$KICKOFF_HOME/reports/rep.md" ] && [ "$(events rep | awk "{print \$NF}")" = removed ]'
: > "$C"; "$K" notify "t" "b" >/dev/null
check "a notice nobody took is an event too" '[ "$(ev notice route)" = none ] && [ "$(ev notice name)" = "" ]'
printf "$NTFY" > "$C"

echo "cron-install"
reset; echo "$USERLINE" > "$T/cron.txt"; "$K" add watch 2027-01-04 "$T/repo" "$T/brief.md" >/dev/null
out=$("$K" cron-install watch)
check "adds one hourly line for watch and keeps the others" '[ "$(wc -l < "$T/cron.txt")" = 3 ] && [ "$(head -1 "$T/cron.txt")" = "$USERLINE" ] && tail -1 "$T/cron.txt" | grep -qE "^17 \* \* \* \* KICKOFF_HOME=$KICKOFF_HOME .*kickoff watch$" && echo "$out" | grep -q "every hour"'
before=$(cat "$T/cron.txt"); out=$("$K" cron-install watch --at 06:30)
check "a second call changes nothing and says so" '[ "$(cat "$T/cron.txt")" = "$before" ] && echo "$out" | grep -q "Nothing changed"'
"$K" cron-install sync --at 06:30 >/dev/null
check "sync at a time of day" 'tail -1 "$T/cron.txt" | grep -qE "^30 6 \* \* \* .*kickoff sync$"'
"$K" cron-uninstall sync >/dev/null; "$K" cron-install sync >/dev/null
check "sync is hourly at minute 47 unless told" 'tail -1 "$T/cron.txt" | grep -qE "^47 \* \* \* \* .*kickoff sync$"'
"$K" cron-uninstall watch >/dev/null
check "cron-uninstall removes that line only, not a kickoff that is named watch" '[ "$(wc -l < "$T/cron.txt")" = 3 ] && grep -q "kickoff run watch$" "$T/cron.txt" && grep -q "kickoff sync$" "$T/cron.txt" && ! grep -q "kickoff watch$" "$T/cron.txt" && grep -qF "$USERLINE" "$T/cron.txt"'
check "cron-uninstall with nothing to remove says so and succeeds" '"$K" cron-uninstall watch | grep -q "Nothing changed"'
before=$(cat "$T/cron.txt")
check "an unreadable crontab is never written over, and a bad time or word is refused" '! FAKE_CRON_BROKEN=1 "$K" cron-install watch 2>/dev/null && ! FAKE_CRON_READONLY=1 "$K" cron-install watch 2>/dev/null && ! "$K" cron-install watch --at 7pm 2>/dev/null && ! "$K" cron-install everything 2>/dev/null && [ "$(cat "$T/cron.txt")" = "$before" ]'

echo "the other programs"
# The shell core hands init, sync, status, doctor, watch and metrics to programs next to it.
# The Go kickoff has all of them in it.
mkdir "$T/bin"; cp "$K" "$T/bin/kickoff"
if [ "$(head -c 2 "$K")" = '#!' ]; then
  out=$("$T/bin/kickoff" doctor 2>&1); rc=$?
  check "a part that is not installed is said plainly" '[ $rc = 1 ] && echo "$out" | grep -q "not installed: $T/bin/kickoff-status is missing"'
fi
for s in init sync status; do printf '#!/bin/bash\necho "%s|$*|$KICKOFF_HOME|$KICKOFF_SELF"\n' "$s" > "$T/bin/kickoff-$s"; chmod +x "$T/bin/kickoff-$s"; done
if [ "$(head -c 2 "$K")" = '#!' ]; then
  check "init and sync go to their own programs with the arguments" '[ "$("$T/bin/kickoff" init --yes)" = "init|--yes|$KICKOFF_HOME|$T/bin/kickoff" ] && [ "$("$T/bin/kickoff" sync --dry-run x)" = "sync|--dry-run x|$KICKOFF_HOME|$T/bin/kickoff" ]'
  check "status, doctor, watch and metrics go to kickoff-status, which is told which" 'all=1; for c in status doctor watch metrics; do [ "$("$T/bin/kickoff" $c --json)" = "status|$c --json|$KICKOFF_HOME|$T/bin/kickoff" ] || all=0; done; [ $all = 1 ]'
  check "they are told the home even when it is the default" '[ "$(env -u KICKOFF_HOME HOME="$T/fakehome" "$T/bin/kickoff" status)" = "status|status|$T/fakehome/.local/share/kickoffs|$T/bin/kickoff" ]'
else
  check "init is in it, and a kickoff-init next to it is not used" '"$T/bin/kickoff" init --help | grep -q "^kickoff init \[repo-dir\]"'
  check "sync is in it, and a kickoff-sync next to it is not used" '"$T/bin/kickoff" sync --dry-run | grep -q "^Sync: no profile has a tracker"'
  check "status, doctor, watch and metrics are in it, and a kickoff-status next to it is not used" '"$T/bin/kickoff" status --json | grep -q "\"kickoffs\": \[" && "$T/bin/kickoff" metrics | grep -q "^# TYPE kickoff_state gauge" && "$T/bin/kickoff" doctor | grep -q "crontab" && [ -z "$("$T/bin/kickoff" watch 2>&1)" ] && [ -s "$KICKOFF_HOME/state/watch.last" ]'
  check "the home is the default when none is given" '[ "$(env -u KICKOFF_HOME HOME="$T/fakehome" "$T/bin/kickoff" status --json | grep -c "\"home\": \"$T/fakehome/.local/share/kickoffs\"")" = 1 ]'
fi

echo; echo "$pass passed, $fail failed"; [ $fail = 0 ]
