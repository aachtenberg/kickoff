#!/bin/bash
# Tests for bin/kickoff. Nothing real is touched: a scratch KICKOFF_HOME, a fake
# `claude`, a fake `crontab` kept in a file, and local stand-ins for Slack and ntfy.
#   tests/run.sh
# shellcheck disable=SC2034  # out, rc and p are read inside the strings check() evaluates
set -u
HERE="$(cd "$(dirname "$0")" && pwd)"; K="$HERE/../bin/kickoff"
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
chmod +x "$T/crontab" "$T/claude"
export KICKOFF_HOME="$T/home" KICKOFF_CLAUDE="$T/claude" KICKOFF_CRONTAB="$T/crontab" KICKOFF_TEST_ANY_WEBHOOK=1
export FAKE_CRON="$T/cron.txt" FAKE_CLAUDE_LOG="$T/claude.log"
mkdir -p "$KICKOFF_HOME/profiles" "$T/repo" "$T/repo2"
launches() { [ -e "$T/claude.log" ] && grep -c launch "$T/claude.log" || echo 0; }
lastargs() { cat "$(ls -t "$T"/claude.log.args.* | head -1)"; }
reset()   { rm -rf "$KICKOFF_HOME/tasks" "$KICKOFF_HOME/state" "$KICKOFF_HOME/removed" "$KICKOFF_HOME/kickoff.log" "$T"/claude.log* "$T/cron.txt" "$T"/got.*; }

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

echo; echo "$pass passed, $fail failed"; [ $fail = 0 ]
