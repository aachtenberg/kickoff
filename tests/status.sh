#!/bin/bash
# Tests for kickoff status, doctor, watch and metrics. Nothing real is touched:
# a scratch KICKOFF_HOME built by hand in each state, a fixed "now", a fake `kickoff` that
# records the notices it is asked to send, a fake `crontab` and a fake `claude`.
#   make build && tests/status.sh
#   KICKOFF_BIN=/some/kickoff tests/status.sh    test that program in place of build/kickoff
# shellcheck disable=SC2034  # out, rc and j are read inside the strings check() evaluates
set -u
umask 077
HERE="$(cd "$(dirname "$0")" && pwd)"; K="$(readlink -f "${KICKOFF_BIN:-$HERE/../build/kickoff}")"
[ -x "$K" ] || { echo "no kickoff at ${KICKOFF_BIN:-$HERE/../build/kickoff}. Build it first: make build" >&2; exit 1; }
S="$K"   # every test below runs it as "$S" status, "$S" doctor, "$S" watch or "$S" metrics
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
pass=0; fail=0
ok()   { pass=$((pass+1)); echo "  ok   $1"; }
bad()  { fail=$((fail+1)); echo "  FAIL $1"; [ -n "${2:-}" ] && echo "       $2"; }
check(){ if eval "$2"; then ok "$1"; else bad "$1" "$2"; fi; }

# --- fakes -------------------------------------------------------------------
mkdir -p "$T/bin" "$T/cronbin" "$T/repo" "$T/prom"
cat > "$T/bin/kickoff" <<'F'
#!/bin/bash
# Stands in for core: records each notify call as one JSON line.
[ "$1" = notify ] || exit 2
shift; profile=""; [ "$1" = "--profile" ] && { profile="$2"; shift 2; }
P="$profile" TITLE="$1" BODY="$2" PRIO="${3:-3}" python3 -c '
import json, os
print(json.dumps({"profile": os.environ["P"], "title": os.environ["TITLE"], "body": os.environ["BODY"], "prio": os.environ["PRIO"]}))' >> "$FAKE_NOTICES"
[ -n "${FAKE_NOTIFY_FAILS:-}" ] && { echo "not sent (nothing configured)"; exit 0; }
echo "sent (Slack)"
F
cat > "$T/crontab" <<'F'
#!/bin/bash
echo "$*" >> "$FAKE_CRON.calls"
[ "${1:-}" = "-l" ] || exit 2
[ -n "${FAKE_CRON_BROKEN:-}" ] && { echo "crontab: cannot open the spool" >&2; exit 1; }
[ -e "$FAKE_CRON" ] || { echo "no crontab for tester" >&2; exit 1; }
cat "$FAKE_CRON"
F
cat > "$T/cronbin/claude" <<'F'
#!/bin/bash
echo "$*" >> "$FAKE_CLAUDE_CALLS"
[ "$1 $2" = "auth status" ] || exit 2
case "${FAKE_LOGIN:-in}" in
  in)   echo '{"loggedIn": true, "loginExpiresAt": "2027-03-01T00:00:00.000Z"}';;
  out)  echo '{"loggedIn": false}'; exit 1;;
  old)  echo "error: unknown command 'auth'" >&2; exit 1;;
esac
F
chmod +x "$T/bin/kickoff" "$T/crontab" "$T/cronbin/claude"
: > "$T/cronbin/codex"; chmod +x "$T/cronbin/codex"

mkdir -p "$T/fakehome"; export HOME="$T/fakehome"   # so nothing of the real user is found or run
export TZ=UTC KICKOFF_HOME="$T/home" KICKOFF_SELF="$T/bin/kickoff" KICKOFF_CRONTAB="$T/crontab"
export KICKOFF_NOW="2027-01-10T12:00:00Z" KICKOFF_CRON_PATH="$T/cronbin" KICKOFF_CHECK_CRON=ok
export FAKE_NOTICES="$T/notices" FAKE_CRON="$T/cron.txt" FAKE_CLAUDE_CALLS="$T/claude.calls"
KH="$KICKOFF_HOME"
sleep 300 & ALIVE=$!; trap 'kill $ALIVE 2>/dev/null; rm -rf "$T"' EXIT
( : ) & DEAD=$!; wait $DEAD

task() {  # name date at profile label [extra conf lines...]
  local n="$1"; mkdir -p "$KH/tasks" "$KH/state"
  { echo "date=$2"; echo "at=$3"; echo "repo=$T/repo"; echo "profile=$4"; echo "label=$5"; echo "created=2027-01-01"; } > "$KH/tasks/$n.conf"
  shift 5; for l in "$@"; do echo "$l" >> "$KH/tasks/$n.conf"; done
  echo "Brief for $n." > "$KH/tasks/$n.md"
}
ev() { printf '%s\n' "$1" >> "$KH/events.jsonl"; }
# One kickoff in each state. Now is 2027-01-10 12:00 UTC.
fixture() {
  rm -rf "$KH" "$T/notices" "$T/cron.txt" "$T/cron.txt.calls" "$T/claude.calls" "$T/prom"/*
  mkdir -p "$KH/profiles" "$KH/state" "$KH/logs" "$KH/reports"; chmod 700 "$KH"
  echo "https://hooks.example/secret" > "$T/hook"; chmod 600 "$T/hook"
  printf 'slack_webhook_file=%s\n' "$T/hook" > "$KH/config"
  printf 'title_prefix=Acme\nquiet_hours=6\n' > "$KH/profiles/acme.conf"; echo "About acme." > "$KH/profiles/acme.md"
  printf 'runner=codex\n' > "$KH/profiles/cdx.conf"
  task soon     2027-01-11 09:07 acme "ACME-1"
  task later    2027-02-01 09:07 ""   ""  "ticket=PROJ-9"
  task late     2027-01-07 09:07 acme "ACME-2"
  task going    2027-01-10 09:07 ""   "Going"
  task silent   2027-01-10 01:00 acme "ACME-3"
  task stuck    2027-01-09 09:07 cdx  "CDX-1"
  task done-ok  2027-01-05 09:07 acme "ACME-4" "report=yes"
  task asked    2027-01-05 09:07 acme "ACME-5"
  task died     2027-01-05 09:07 cdx  "CDX-2"
  echo "2027-01-10T09:07:05Z" > "$KH/state/going.done"
  echo "2027-01-10T01:00:05Z" > "$KH/state/silent.done"
  echo "2027-01-09T09:07:05Z" > "$KH/state/stuck.done";   echo "$ALIVE" > "$KH/state/stuck.pid"; echo "working" > "$KH/logs/stuck.log"
  echo "2027-01-05T09:07:05Z" > "$KH/state/done-ok.done"; echo "2027-01-05T11:30:00Z finished" > "$KH/state/done-ok.ended"; echo "# Report" > "$KH/reports/done-ok.md"
  echo "2027-01-05T09:07:05Z" > "$KH/state/asked.done";   echo "2027-01-05T10:00:00Z blocked" > "$KH/state/asked.ended"
  echo "2027-01-05T09:07:05Z" > "$KH/state/died.done";    echo "2027-01-05T09:08:00Z exited:3" > "$KH/state/died.ended"
  ev '{"ts":"2027-01-01T08:00:00Z","name":"silent","event":"scheduled","date":"2027-01-10","at":"01:00"}'
  ev '{"ts":"2027-01-10T01:00:04Z","name":"silent","event":"claimed"}'
  ev '{"ts":"2027-01-10T01:00:05Z","name":"silent","event":"started","runner":"claude","session":"1a2b3c4d","pid":""}'
  ev '{"ts":"2027-01-10T01:00:06Z","name":"silent","event":"notice","route":"slack","code":"200","title":"Acme kickoff started: ACME-3"}'
  ev '{"ts":"2027-01-05T09:08:00Z","name":"died","event":"exited","rc":"3"}'
  ev '{"ts":"2027-01-05T09:08:01Z","name":"died","event":"notice","route":"ntfy","code":"500","title":"x"}'
  ev '{"ts":"2027-01-05T09:08:02Z","name":"died","event":"notice","route":"none","code":"","title":"x"}'
  ev '{"ts":"2027-01-05T11:30:00Z","name":"done-ok","event":"finished","text":"merged and live"}'
  {
    echo "7 9 * * * /home/u/.local/bin/kickoff run soon"
    echo "7 9 * * * KICKOFF_HOME=$KH /home/u/.local/bin/kickoff run later"
    echo "7 9 * * * /home/u/.local/bin/kickoff run late"
    echo "17 * * * * /home/u/.local/bin/kickoff watch"
  } > "$T/cron.txt"
  echo "2027-01-10T11:17:00Z" > "$KH/state/watch.last"
}
state_of() { "$S" status --json | python3 -c 'import json,sys; print({k["name"]: k["state"] for k in json.load(sys.stdin)["kickoffs"]}[sys.argv[1]])' "$1"; }
field()    { "$S" status --json | python3 -c 'import json,sys; print({k["name"]: k for k in json.load(sys.stdin)["kickoffs"]}[sys.argv[1]][sys.argv[2]])' "$1" "$2"; }
notices()  { [ -e "$T/notices" ] && grep -c '' "$T/notices" || echo 0; }
notice_for() { [ -e "$T/notices" ] && grep -F -- "$1" "$T/notices"; }
events_of() { [ -e "$KH/events.jsonl" ] && grep -c "\"event\": \"$1\"" "$KH/events.jsonl" || echo 0; }

echo "states"
fixture
check "a date tomorrow or weeks away is waiting" '[ "$(state_of soon)" = waiting ] && [ "$(state_of later)" = waiting ]'
check "not started more than a day after its time is overdue" '[ "$(state_of late)" = overdue ]'
check "started a few hours ago is running" '[ "$(state_of going)" = running ]'
check "started longer ago than the profile's quiet_hours is quiet" '[ "$(state_of silent)" = quiet ]'
check "the default quiet_hours is 12" '[ "$(state_of stuck)" = quiet ] && [ "$(KICKOFF_NOW=2027-01-09T20:00:00Z state_of stuck)" = running ]'
check "finished, blocked and exited come from the .ended file" '[ "$(state_of done-ok)" = finished ] && [ "$(state_of asked)" = blocked ] && [ "$(state_of died)" = exited ]'
task yday 2027-01-09 13:00 "" ""
check "less than a day late is still waiting, because cron tries again the next day" '[ "$(state_of yday)" = waiting ] && [ "$(KICKOFF_NOW=2027-01-10T13:30:00Z state_of yday)" = overdue ]'
check "KICKOFF_NOW may be given in seconds" '[ "$(KICKOFF_NOW=1799582400 state_of going)" = running ]'

echo "status"
fixture
out=$("$S" status); rc=$?
check "lists every kickoff with its state" '[ $rc = 0 ] && [ "$(echo "$out" | grep -cE "^(soon|later|late|going|silent|stuck|done-ok|asked|died) ")" = 9 ] && echo "$out" | grep -qE "^silent +quiet +2027-01-10 01:00 claude +repo +ACME-3$"'
check "no line is wider than 100 columns" '[ "$(echo "$out" | awk "length > 100" | wc -l)" = 0 ]'
check "shows the runner from the profile and the ticket when there is no label" 'echo "$out" | grep -qE "^stuck +quiet .* codex " && echo "$out" | grep -qE "^later .* PROJ-9$"'
check "shows start, end, session, pid, log and report" 'echo "$out" | grep -q "started 2027-01-10 01:00, session 1a2b3c4d, no report for 10 hours" && echo "$out" | grep -q "pid $ALIVE (running)" && echo "$out" | grep -q "log: $KH/logs/stuck.log" && echo "$out" | grep -q "report: $KH/reports/done-ok.md" && echo "$out" | grep -q "started 2027-01-05 09:07, ended 2027-01-05 09:08 (exited:3)"'
check "shows the last event" 'echo "$out" | grep -q "last: 2027-01-05 11:30  finished  text=merged and live"'
check "says when the hourly check last ran" 'echo "$out" | tail -1 | grep -q "last ran 2027-01-10 11:17"'
rm "$KH/state/watch.last"
check "says how to turn the hourly check on when it never ran" '"$S" status | tail -1 | grep -q "kickoff cron-install watch"'
out=$("$S" status silent)
check "one kickoff in full, with its last events in order" 'echo "$out" | grep -q "^state: *quiet$" && echo "$out" | grep -q "^repo: *$T/repo$" && echo "$out" | grep -q "^session: *1a2b3c4d$" && [ "$(echo "$out" | sed -n "/^Last events:/,\$p" | grep -c "^  2027")" = 4 ] && echo "$out" | tail -1 | grep -q "notice"'
for i in 1 2 3 4 5 6 7 8 9 10 11 12; do ev "{\"ts\":\"2027-01-10T02:00:00Z\",\"name\":\"silent\",\"event\":\"notice\",\"route\":\"slack\",\"code\":\"200\",\"title\":\"n$i\"}"; done
check "shows no more than the last ten events" '[ "$("$S" status silent | grep -c "^  2027")" = 10 ] && "$S" status silent | tail -1 | grep -q "title=n12"'
check "an unknown name is an error" '! "$S" status nope 2>/dev/null'
j=$("$S" status --json)
check "--json is one object with a list and the same keys for every kickoff" 'echo "$j" | python3 -c "
import json, sys
d = json.load(sys.stdin); ks = d[\"kickoffs\"]
want = \"name state date at due runner repo profile label ticket started ended result session pid pid_alive log report last_event\".split()
assert d[\"now\"] == \"2027-01-10T12:00:00Z\" and len(ks) == 9
assert all(list(k) == want for k in ks), [list(k) for k in ks]
s = {k[\"name\"]: k for k in ks}
assert s[\"silent\"][\"session\"] == \"1a2b3c4d\" and s[\"silent\"][\"started\"] == \"2027-01-10T01:00:05Z\"
assert s[\"died\"][\"result\"] == \"exited:3\" and s[\"died\"][\"ended\"] == \"2027-01-05T09:08:00Z\"
assert s[\"soon\"][\"started\"] is None and s[\"soon\"][\"last_event\"] is None and s[\"soon\"][\"due\"] == \"2027-01-11T09:07:00Z\"
assert s[\"later\"][\"ticket\"] == \"PROJ-9\" and s[\"stuck\"][\"pid_alive\"] is True
"'
check "--json with a name adds its events" '[ "$("$S" status silent --json | python3 -c "import json,sys; d=json.load(sys.stdin); print(len(d[\"kickoffs\"]), len(d[\"kickoffs\"][0][\"events\"]))")" = "1 10" ]'
rm "$KH/events.jsonl"
check "works with no events file, as in a home made by today's kickoff" '"$S" status >/dev/null && [ "$(state_of silent)" = quiet ] && [ "$(field silent last_event)" = None ]'
: > "$KH/events.jsonl"
check "works with an empty events file" '"$S" status >/dev/null && "$S" status silent | grep -q "No events recorded"'
printf '%s\n%s' '{"ts":"2027-01-10T01:00:05Z","name":"silent","event":"started","session":"1a2b3c4d"}' '{"ts":"2027-01-10T01:00:06Z","name":"silent","eve' > "$KH/events.jsonl"
check "works when the last line of the events file is broken" '"$S" status >/dev/null && [ "$(field silent session)" = 1a2b3c4d ]'
rm -rf "$KH"
check "an empty or missing home is not an error" '"$S" status | grep -q "No kickoffs" && "$S" status --json | grep -q "\"kickoffs\": \[\]"'
check "runs by itself with KICKOFF_SELF unset" '( unset KICKOFF_SELF; "$S" status >/dev/null )'

echo "watch: quiet"
fixture
out=$("$S" watch 2>&1); rc=$?
check "prints nothing and exits 0" '[ $rc = 0 ] && [ -z "$out" ]'
check "one notice for a quiet claude session: when it started, how long, how to look" 'notice_for "Acme kickoff went quiet: ACME-3" | python3 -c "
import json, sys
n = json.loads(sys.stdin.read()); b = n[\"body\"]
assert n[\"prio\"] == \"4\" and n[\"profile\"] == \"acme\", n
assert \"started at 2027-01-10 01:00\" in b and \"has not reported for 10 hours\" in b and \"claude attach 1a2b3c4d\" in b, b
"'
check "a quiet supervised run is pointed at its log and pid" 'notice_for "Kickoff went quiet: CDX-1" | grep -q "logs/stuck.log" && notice_for "Kickoff went quiet: CDX-1" | grep -q "Process $ALIVE is still running" && notice_for "CDX-1" | grep -q "\"profile\": \"cdx\""'
check "writes the marker and a quiet event" '[ -s "$KH/state/silent.quiet" ] && [ -s "$KH/state/stuck.quiet" ] && [ "$(events_of quiet)" = 2 ] && grep "\"event\": \"quiet\"" "$KH/events.jsonl" | grep "\"name\": \"silent\"" | grep -q "\"hours\": \"10\""'
check "a running kickoff and ended ones get no notice" '! notice_for "Going" && ! notice_for "ACME-4" && ! notice_for "ACME-5" && ! notice_for "CDX-2"'
n1=$(notices); KICKOFF_NOW=2027-01-10T13:00:00Z "$S" watch
check "a second run sends nothing more" '[ "$(notices)" = "$n1" ] && [ "$(events_of quiet)" = 2 ]'
fixture; echo "$DEAD" > "$KH/state/going.pid"; printf 'runner=codex\n' >> "$KH/tasks/going.conf"
"$S" watch
check "a supervised run whose process is gone is reported before quiet_hours" 'notice_for "Kickoff went quiet: Going" | grep -q "has stopped without reporting" && notice_for "Going" | grep -q "Process $DEAD is no longer running"'

echo "watch: overdue"
check "one notice for a kickoff that never started, pointing at doctor" '[ "$(notice_for "Acme kickoff has not started: ACME-2" | grep -c "")" = 1 ] && notice_for "has not started: ACME-2" | grep -q "kickoff doctor late" && notice_for "has not started: ACME-2" | grep -q "\"prio\": \"4\"" && [ -s "$KH/state/late.overdue" ]'
n1=$(notices); "$S" watch
check "and only one" '[ "$(notices)" = "$n1" ]'

echo "watch: notices that do not go out"
fixture
FAKE_NOTIFY_FAILS=1 "$S" watch
check "a notice that could not be sent is marked unsent" 'grep -q " unsent 1$" "$KH/state/silent.quiet" && grep -q " unsent 1$" "$KH/state/late.overdue"'
n1=$(notices); "$S" watch
check "and is sent on the next run, once" '[ "$(notices)" -gt "$n1" ] && grep -q " sent$" "$KH/state/silent.quiet" && [ "$(events_of quiet)" = 2 ] && n2=$(notices) && "$S" watch && [ "$(notices)" = "$n2" ]'
fixture; echo "2027-01-10T00:00:00Z unsent 24" > "$KH/state/silent.quiet"
"$S" watch
check "it gives up after 24 tries" '! notice_for "ACME-3"'

echo "watch: pre-flight"
fixture
"$S" watch
check "a ready kickoff starting tomorrow gets no notice, a marker and an event" '! notice_for "ACME-1" && grep -q " ok$" "$KH/state/soon.preflight" && grep "\"event\": \"preflight\"" "$KH/events.jsonl" | grep "\"name\": \"soon\"" | grep -q "\"ok\": \"yes\""'
check "a kickoff weeks away is not checked yet" '[ ! -e "$KH/state/later.preflight" ]'
check "the login is checked with claude auth status only" '[ "$(sort -u "$T/claude.calls")" = "auth status --json" ]'
fixture; rm -rf "$T/repo"; sed -i '/run soon$/d' "$T/cron.txt"
"$S" watch; mkdir -p "$T/repo"
check "a kickoff that is not ready gets one notice naming every problem" 'notice_for "Acme kickoff is not ready: ACME-1" | python3 -c "
import json, sys
n = json.loads(sys.stdin.read()); b = n[\"body\"]
assert b.startswith(\"ACME-1 starts on 2027-01-11 and is not ready: \"), b
assert \"no crontab line\" in b and \"the repo is missing\" in b and n[\"prio\"] == \"4\", n
" && grep "\"event\": \"preflight\"" "$KH/events.jsonl" | grep "\"name\": \"soon\"" | grep -q "\"ok\": \"no\""'
n1=$(notices); "$S" watch
check "and is not checked again" '[ "$(notices)" = "$n1" ] && [ "$(events_of preflight)" = 1 ]'
fixture; printf 'preflight_days=30\n' >> "$KH/config"
FAKE_LOGIN=out "$S" watch
check "preflight_days widens the window, and a lost login is a problem" 'notice_for "Kickoff is not ready: later" | grep -q "Claude is not logged in" && notice_for "is not ready: ACME-1" | grep -q "not logged in"'
fixture; printf 'preflight_days=30\n' > "$KH/profiles/cdx.conf"
"$S" watch
check "a profile's preflight_days does not reach other profiles" '[ ! -e "$KH/state/later.preflight" ]'

echo "watch: heartbeat"
fixture; rm "$KH/state/watch.last"
"$S" watch
check "writes state/watch.last and a watch event" '[ "$(cat "$KH/state/watch.last")" = "2027-01-10T12:00:00Z" ] && [ "$(events_of watch)" = 1 ]'
KICKOFF_NOW=2027-01-10T13:00:00Z "$S" watch; KICKOFF_NOW=2027-01-10T14:00:00Z "$S" watch
check "at most one watch event a day" '[ "$(cat "$KH/state/watch.last")" = "2027-01-10T14:00:00Z" ] && [ "$(events_of watch)" = 1 ]'
KICKOFF_NOW=2027-01-11T00:17:00Z "$S" watch
check "and one the next day" '[ "$(events_of watch)" = 2 ]'
check "every line it wrote to events.jsonl is JSON with ts, name and event" 'python3 -c "
import json, sys
for l in open(sys.argv[1]):
    e = json.loads(l); assert e[\"ts\"] and \"name\" in e and e[\"event\"]
" "$KH/events.jsonl"'
fixture; printf '{"ts":"x","name":"a","eve' >> "$KH/events.jsonl"
"$S" watch
check "a broken last line does not swallow the next event" 'tail -1 "$KH/events.jsonl" | python3 -c "import json,sys; json.loads(sys.stdin.read())"'
fixture
out=$(KICKOFF_SELF="$T/nope" KICKOFF_CRONTAB="$T/nope" "$S" watch 2>&1); rc=$?
check "stays quiet and exits 0 when kickoff and crontab cannot be run" '[ $rc = 0 ] && [ -z "$out" ] && grep -q unsent "$KH/state/silent.quiet"'
out=$(KICKOFF_HOME="$T/nohome" "$S" watch 2>&1); rc=$?
check "does nothing in a home that does not exist" '[ $rc = 0 ] && [ -z "$out" ] && [ ! -e "$T/nohome" ]'
fixture; printf 'metrics_textfile_dir=%s\n' "$T/prom" >> "$KH/config"
"$S" watch
check "writes the metrics file when metrics_textfile_dir is set" 'grep -q "^kickoff_watch_last_run_timestamp_seconds 1799582400$" "$T/prom/kickoff.prom"'
fixture; printf 'metrics_textfile_dir=%s\n' "$T/no/such/dir" >> "$KH/config"
out=$("$S" watch 2>&1); rc=$?
check "a metrics directory that is missing does not make it fail" '[ $rc = 0 ] && [ -z "$out" ]'
check "watch never writes the crontab" '[ "$(sort -u "$T/cron.txt.calls")" = "-l" ]'

echo "doctor"
fixture
out=$("$S" doctor); rc=$?
check "all ok exits 0 and says so" '[ $rc = 0 ] && ! echo "$out" | grep -q "^problem" && echo "$out" | tail -1 | grep -q "Everything is ready"'
check "checks only kickoffs that have not started" 'echo "$out" | grep -q "soon: its crontab line is there" && echo "$out" | grep -q "late: the repo is there" && ! echo "$out" | grep -q "going:\|died:"'
check "reports the login from claude auth status" 'echo "$out" | grep -q "^ok  *Claude is logged in (the login is marked to last until 2027-03-01 00:00)"'
check "KICKOFF_CHECK_<CHECK> forces a check" '! KICKOFF_CHECK_CRON=problem "$S" doctor >/dev/null && KICKOFF_CHECK_CRON=skip "$S" doctor >/dev/null && ! KICKOFF_CHECK_CRON=skip KICKOFF_CHECK_BRIEF=problem "$S" doctor >/dev/null'
sed -i '/run soon$/d' "$T/cron.txt"
out=$("$S" doctor); rc=$?
check "a waiting kickoff with no crontab line is a problem, with what to do" '[ $rc = 1 ] && echo "$out" | grep -q "^problem  *soon: it has no crontab line" && echo "$out" | grep -A1 "^problem  *soon" | tail -1 | grep -q -- "-> schedule it again: kickoff remove soon" && echo "$out" | tail -1 | grep -q "1 thing to fix"'
fixture; sed -i '/kickoff watch$/d' "$T/cron.txt"
check "a missing watch line is a problem" '! out=$("$S" doctor) && echo "$out" | grep -A1 "the hourly check is not in your crontab" | grep -q "kickoff cron-install watch"'
fixture
check "an unreadable crontab is a problem" '! out=$(FAKE_CRON_BROKEN=1 "$S" doctor) && echo "$out" | grep -q "^problem  *cannot read your crontab: crontab: cannot open the spool"'
fixture; task far 2027-03-01 09:07 "" "" ; echo "7 9 * * * kickoff run far" >> "$T/cron.txt"; sed -i 's|^repo=.*|repo='"$T"'/gone|' "$KH/tasks/far.conf"
check "a missing repo is a problem" '! out=$("$S" doctor far) && echo "$out" | grep -q "^problem  *far: the repo is missing: $T/gone"'
check "with a name, only that kickoff is checked" '! "$S" doctor far | grep -q "soon:" && "$S" doctor soon >/dev/null'
fixture
check "a runner cron cannot find is a problem" '! out=$(KICKOFF_CRON_PATH="$T/empty" "$S" doctor soon) && echo "$out" | grep -q "^problem  *soon: cron will not find .claude."'
check "the crontab's own PATH line is used" '( unset KICKOFF_CRON_PATH; ! "$S" doctor soon >/dev/null; printf "PATH=%s\n%s\n" "$T/cronbin" "$(cat "$T/cron.txt")" > "$T/cron.txt"; "$S" doctor soon >/dev/null )'
fixture; task cx 2027-03-01 09:07 cdx ""; echo "7 9 * * * kickoff run cx" >> "$T/cron.txt"
check "a codex kickoff needs codex, and does not ask claude about its login" 'out=$("$S" doctor cx) && echo "$out" | grep -q "cx: codex is found" && ! echo "$out" | grep -qi "logged in" && ! out=$(KICKOFF_CRON_PATH="$T/empty" "$S" doctor cx) && echo "$out" | grep -q "cron will not find .codex."'
printf 'runner=custom\n' > "$KH/profiles/cdx.conf"
check "runner custom needs runner_cmd" '! "$S" doctor cx >/dev/null && echo "runner_cmd=./go.sh" >> "$KH/profiles/cdx.conf" && "$S" doctor cx >/dev/null'
fixture; rm "$KH/tasks/soon.md"; rm "$KH/profiles/acme.md" "$KH/profiles/acme.conf"
check "a missing brief and a missing profile are problems" '! out=$("$S" doctor soon) && echo "$out" | grep -q "soon: the brief is missing" && echo "$out" | grep -q "soon: profile .acme. is missing"'
fixture; printf 'grant_file=%s\n' "$T/grant.json" >> "$KH/profiles/acme.conf"
check "grant_file must exist when it is set" '! out=$("$S" doctor soon) && echo "$out" | grep -q "soon: the permissions file is missing" && echo "{}" > "$T/grant.json" && "$S" doctor soon | grep -q "soon: the permissions file is there"'
fixture; : > "$KH/config"
check "no notice route is a problem" '! out=$("$S" doctor soon) && echo "$out" | grep -q "^problem  *notices for profile .acme. go nowhere but the log"'
printf 'ntfy_url=http://127.0.0.1:1\nntfy_topic=t\n' > "$KH/config"
check "ntfy counts as a route" '"$S" doctor soon | grep -q "notices for profile .acme. go to ntfy"'
fixture
check "no test notice is sent unless asked" '"$S" doctor >/dev/null && [ "$(notices)" = 0 ]'
out=$("$S" doctor --send-test); rc=$?
check "--send-test sends one through kickoff notify for each profile in use" '[ $rc = 0 ] && [ "$(notices)" = 2 ] && notice_for "Kickoff test notice" | grep -q "\"profile\": \"acme\"" && echo "$out" | grep -q "a test notice for profile .acme. was sent"'
check "--send-test that is not sent is a problem" '! out=$(FAKE_NOTIFY_FAILS=1 "$S" doctor --send-test) && echo "$out" | grep -q "^problem  *a test notice .* could not be sent"'
fixture; chmod 777 "$KH"
check "a home others can write to is a problem" '! out=$("$S" doctor) && echo "$out" | grep -q "^problem  *$KH can be changed by other users" && echo "$out" | grep -q -- "-> run: chmod -R go-w $KH"'
fixture; chmod 666 "$KH/tasks/soon.md" "$KH/profiles/acme.md"
check "so is a brief or a profile others can write to" '! out=$("$S" doctor) && echo "$out" | grep -q "^problem  *$KH/profiles/acme.md and 1 more can be changed by other users"'
fixture; chmod 644 "$T/hook"
check "a webhook file others can read is a problem" '! out=$("$S" doctor) && echo "$out" | grep -q "$T/hook holds a secret and can be read by other users" && echo "$out" | grep -q "chmod 600 $T/hook"'
fixture; echo tok > "$T/token"; chmod 640 "$T/token"; printf 'tracker_token_file=%s\n' "$T/token" >> "$KH/profiles/acme.conf"
check "so is a tracker token file" '! "$S" doctor >/dev/null && "$S" doctor | grep -q "^problem  *$T/token holds a secret and can be read by other users"'
check "the secret itself is never printed" '! "$S" doctor | grep -q "hooks.example"'
fixture; echo "2027-01-10T06:00:00Z" > "$KH/state/watch.last"
check "an hourly check that last ran six hours ago is a problem" '! out=$("$S" doctor) && echo "$out" | grep -q "^problem  *the hourly check last ran 2027-01-10 06:00, 6 hours ago"'
sed -i 's/^17 \* \* \* \* \(.*watch\)$/17 3 * * * \1/' "$T/cron.txt"
check "but not when watch is set to run once a day" '"$S" doctor >/dev/null'
rm "$KH/state/watch.last"
check "a check that never ran is a problem" '! "$S" doctor | grep -q "^ok.*hourly check last" && "$S" doctor | grep -q "^problem  *the hourly check has never run"'
fixture
check "a lost login is a problem, with the command to fix it" '! out=$(FAKE_LOGIN=out "$S" doctor) && echo "$out" | grep -A1 "^problem  *Claude is not logged in" | grep -q "claude auth login"'
check "a login that has run out is a problem" '! out=$(KICKOFF_NOW=2027-03-02T00:00:00Z KICKOFF_CHECK_WATCH_LAST=skip "$S" doctor soon) && echo "$out" | grep -q "^problem  *the Claude login ran out"'
out=$(FAKE_LOGIN=old "$S" doctor); rc=$?
check "a claude with no auth status is \"cannot check\", not a guess" '[ $rc = 0 ] && echo "$out" | grep -q "^note  *cannot check the Claude login"'
check "doctor only ever reads the crontab" '[ "$(sort -u "$T/cron.txt.calls")" = "-l" ]'
rm -rf "$KH"; mkdir -p "$KH"; chmod 700 "$KH"
check "with no kickoffs it makes the general checks" 'out=$(KICKOFF_CHECK_WATCH_LAST=skip KICKOFF_CHECK_ROUTE=skip "$S" doctor) && echo "$out" | grep -q "No kickoff is waiting"'

echo "metrics"
fixture; task 'odd' 2027-02-01 09:07 "" 'x'; printf 'runner=we"ird\\one\n' >> "$KH/tasks/odd.conf"
out=$("$S" metrics); rc=$?
check "one state line for each kickoff, with name, state, profile and runner" '[ $rc = 0 ] && [ "$(echo "$out" | grep -c "^kickoff_state{")" = 10 ] && echo "$out" | grep -qxF "kickoff_state{name=\"silent\",state=\"quiet\",profile=\"acme\",runner=\"claude\"} 1" && echo "$out" | grep -qxF "kickoff_state{name=\"died\",state=\"exited\",profile=\"cdx\",runner=\"codex\"} 1"'
check "due, started and ended times in seconds" 'echo "$out" | grep -qxF "kickoff_due_timestamp_seconds{name=\"soon\"} 1799658420" && echo "$out" | grep -qxF "kickoff_started_timestamp_seconds{name=\"silent\"} 1799542805" && echo "$out" | grep -qxF "kickoff_ended_timestamp_seconds{name=\"died\"} 1799140080" && ! echo "$out" | grep -q "kickoff_started_timestamp_seconds{name=\"soon\"}"'
check "when watch last ran" 'echo "$out" | grep -qx "kickoff_watch_last_run_timestamp_seconds 1799579820"'
check "notices counted by route and result" 'echo "$out" | grep -qxF "kickoff_notices_total{route=\"slack\",result=\"sent\"} 1" && echo "$out" | grep -qxF "kickoff_notices_total{route=\"ntfy\",result=\"failed\"} 1" && echo "$out" | grep -qxF "kickoff_notices_total{route=\"none\",result=\"not_sent\"} 1"'
check "HELP and TYPE for every metric" '[ "$(echo "$out" | grep -c "^# HELP kickoff_")" = 6 ] && [ "$(echo "$out" | grep -c "^# TYPE kickoff_")" = 6 ] && echo "$out" | grep -qx "# TYPE kickoff_notices_total counter" && echo "$out" | grep -qx "# TYPE kickoff_state gauge"'
check "quotes and backslashes in a label value are escaped" 'echo "$out" | grep -qF "runner=\"we\\\"ird\\\\one\""'
check "every line is a comment or a well-formed sample" '[ "$(echo "$out" | grep -vcE "^(# (HELP|TYPE) [a-z_]+ .+|[a-z_]+(\{([a-z_]+=\"([^\"\\\\]|\\\\.)*\",?)+\})? [0-9]+)$")" = 0 ]'
"$S" metrics --textfile "$T/prom"; rc=$?
check "--textfile writes kickoff.prom, readable by the collector, and leaves no temporary file" '[ $rc = 0 ] && [ "$(cat "$T/prom/kickoff.prom")" = "$out" ] && [ "$(ls -A "$T/prom")" = kickoff.prom ] && [ "$(stat -c %a "$T/prom/kickoff.prom")" = 644 ]'
check "--textfile to a directory that is missing fails and says so" '! "$S" metrics --textfile "$T/no/dir" 2>"$T/err" && grep -q "cannot write the metrics file" "$T/err"'
rm -rf "$KH"
check "metrics with no home still prints the headers" '[ "$("$S" metrics | grep -c "^# TYPE")" = 6 ] && ! "$S" metrics | grep -q "^kickoff_"'

echo "other"
check "an unknown command is a usage error" '"$S" nope 2>/dev/null; [ $? = 2 ]'

echo; echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
