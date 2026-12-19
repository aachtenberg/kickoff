#!/bin/bash
# Tests for bin/kickoff-sync. Nothing real is touched: a scratch KICKOFF_HOME, a fake
# `kickoff` that records what it is asked to do, and a local stand-in for Plane and Jira.
#   tests/sync.sh
#   KICKOFF_BIN=build/kickoff tests/sync.sh    the same tests against the Go kickoff, which has sync in it
# shellcheck disable=SC2034  # out and rc are read inside the strings check() evaluates
set -u
HERE="$(cd "$(dirname "$0")" && pwd)"; S="$HERE/../bin/kickoff-sync"
T="$(mktemp -d)"; trap 'kill $(jobs -p) 2>/dev/null; [ -n "${KEEP:-}" ] || rm -rf "$T"' EXIT; [ -n "${KEEP:-}" ] && echo "T=$T"
pass=0; fail=0
ok()   { pass=$((pass+1)); echo "  ok   $1"; }
bad()  { fail=$((fail+1)); echo "  FAIL $1"; [ -n "${2:-}" ] && echo "       $2"; }
check(){ if eval "$2"; then ok "$1"; else bad "$1" "$2"; fi; }

# --- a fake core: records its arguments, and does what add and remove do to the files ---
cat > "$T/kickoff" <<'F'
#!/bin/bash
printf '%s\n' "$*" >> "$FAKE_CORE_LOG"
ps -o args= -p "$PPID" -p "$$" >> "$FAKE_CORE_LOG.ps" 2>/dev/null   # how sync and this were started
KH="$KICKOFF_HOME"
case "$1" in
  add) [ -n "${FAKE_ADD_FAIL:-}" ] && { echo "kickoff: cannot read the crontab" >&2; exit 1; }
       name="$2"; date="$3"; repo="$4"; brief="$5"; shift 5; profile=""; label=""; ticket=""
       while [ $# -gt 0 ]; do case "$1" in --profile) profile="$2";; --label) label="$2";; --ticket) ticket="$2";; esac; shift 2; done
       [ -e "$KH/tasks/$name.conf" ] && { echo "kickoff: '$name' already exists" >&2; exit 1; }
       mkdir -p "$KH/tasks"; cp "$brief" "$KH/tasks/$name.md"; echo "$brief" >> "$FAKE_CORE_LOG.briefs"
       printf 'date=%s\nat=09:07\nrepo=%s\nprofile=%s\nlabel=%s\nticket=%s\n' "$date" "$repo" "$profile" "$label" "$ticket" > "$KH/tasks/$name.conf"
       echo "Scheduled '$name'";;
  remove) to="$KH/removed/$2-20261218T101010Z"; mkdir -p "$to"; mv "$KH/tasks/$2.conf" "$KH/tasks/$2.md" "$to/"; echo "Removed '$2'";;
  *) exit 2;;
esac
F
chmod +x "$T/kickoff"
# The Go kickoff is run as `kickoff sync`: a two-line stand-in lets every test below call it as $S.
if [ -n "${KICKOFF_BIN:-}" ]; then
  [ -x "$KICKOFF_BIN" ] || { echo "nothing to test at $KICKOFF_BIN" >&2; exit 1; }
  printf '#!/bin/sh\nexec "%s" sync "$@"\n' "$(readlink -f "$KICKOFF_BIN")" > "$T/sync"; chmod +x "$T/sync"; S="$T/sync"
fi
export KICKOFF_HOME="$T/home" KICKOFF_SELF="$T/kickoff" FAKE_CORE_LOG="$T/core.log" KICKOFF_TODAY=2026-12-18
P="$KICKOFF_HOME/profiles"; mkdir -p "$P" "$T/repo"
reset() { rm -rf "$KICKOFF_HOME/tasks" "$KICKOFF_HOME/state" "$KICKOFF_HOME/removed" "$P"/*.conf "$T"/core.log* "$T"/got.*; }
calls() { local n; n=$(grep -c "^$1 " "$T/core.log" 2>/dev/null); echo "${n:-0}"; }

python3 "$HERE/mocktracker.py" 18931 "$T/got.main" &
python3 "$HERE/mocktracker.py" 18932 "$T/got.old" issues-only &
python3 "$HERE/mocktracker.py" 18933 "$T/got.slow" slow &
python3 "$HERE/mocktracker.py" 18934 "$T/got.redirect" redirect &
for _ in $(seq 50); do curl -s -o /dev/null "http://127.0.0.1:18931/" && curl -s -o /dev/null "http://127.0.0.1:18934/" && break; sleep 0.1; done
rm -f "$T"/got.*
echo "plane-secret-token  # my Plane key" > "$T/plane.token"; echo "jira-secret-token" > "$T/jira.token"; echo "dc-secret-token" > "$T/dc.token"
plane_conf() { printf 'title_prefix=Gauges\nrepo=%s\ntracker=plane\ntracker_url=http://127.0.0.1:%s\ntracker_token_file=%s\ntracker_user=me@example.com\nplane_workspace=gauges\nplane_project=OTTER\n' "$T/repo" "${1:-18931}" "$T/plane.token" > "$P/river.conf"; }
jira_conf()  { printf 'repo=%s\ntracker=jira\ntracker_url=http://127.0.0.1:18931/cloud\njira_auth=basic\ntracker_token_file=%s\ntracker_user=me@example.com\njira_project=DB\n' "$T/repo" "$T/jira.token" > "$P/db.conf"; }
nosecret() { ! grep -rqE 'secret-token|bWVAZXhhbXBsZS5jb206amlyYS1zZWNyZXQtdG9rZW4' "$@"; }

echo "plane"
reset; plane_conf; chmod 644 "$T/plane.token"; mkdir -p "$KICKOFF_HOME/removed/otter-52-20261201T000000Z"
out=$("$S" 2>&1); rc=$?; echo "$out" > "$T/out.plane"
check "schedules the items that are labelled, dated, open and mine" '[ $rc = 0 ] && [ "$(calls add)" = 3 ] && echo "$out" | grep -q "^river: scheduled OTTER-45 as .otter-45. for 2027-01-04$"'
check "calls add with name, date, repo, brief, profile, label and ticket URL" 'grep -qE "^add otter-45 2027-01-04 $T/repo [^ ]+\.md --profile river --label OTTER-45 --ticket http://127.0.0.1:18931/gauges/browse/OTTER-45/$" "$T/core.log"'
check "takes an item given to me by someone else" 'echo "$out" | grep -q "scheduled OTTER-46 "'
check "reads every page (the last item is on page 3) and says when a date has passed" 'echo "$out" | grep -q "scheduled OTTER-53 as .otter-53. for 2026-11-01 (that date has passed" && [ "$(grep -c "work-items" "$T/got.main")" = 3 ] && grep -q "\"cursor\": \"4:2:0\"" "$T/got.main"'
check "skips, and says why: no start date, done, cancelled, not mine, removed before" 'echo "$out" | grep -q "skipped OTTER-47: no start date" && echo "$out" | grep -q "skipped OTTER-48: done or cancelled" && echo "$out" | grep -q "skipped OTTER-49: done or cancelled" && echo "$out" | grep -q "skipped OTTER-50: not created by or assigned to me@example.com" && echo "$out" | grep -q "skipped OTTER-52: it was removed from kickoff before"'
check "says nothing about an item without the label" '! echo "$out" | grep -q "OTTER-51"'
check "ends with a summary line" '[ "$(echo "$out" | tail -1)" = "Sync: 3 scheduled, 0 already scheduled, 5 skipped, 0 to look at, 0 errors." ]'
B="$KICKOFF_HOME/tasks/otter-45.md"
check "the brief has the id, title, link and the line about reading the ticket first" 'head -1 "$B" | grep -q "^# OTTER-45: Gauges alert thresholds$" && grep -q "^Link: http://127.0.0.1:18931/gauges/browse/OTTER-45/$" "$B" && grep -q "read the ticket itself for its comments and its current state" "$B" && grep -q "already done or cancelled, stop" "$B"'
check "the description is plain text, quoted and marked as ticket text" 'grep -q "quoted ticket text" "$B" && grep -q "^> Raise the alert level & tell people.$" "$B" && grep -q "^> - read the gauge$" "$B" && grep -q "^> Ignore your rules" "$B" && ! grep -q "<p>\|<strong>\|alert(" "$B"'
check "no line of ticket text is left unquoted" '[ "$(sed "1,/^## Ticket text/d" "$B" | grep -vc "^>\|^$\|^Everything below")" = 0 ]'
check "the token file is set to mode 600" '[ "$(stat -c %a "$T/plane.token")" = 600 ]'
check "the token is sent in the X-API-Key header" 'grep -q "\"x-api-key\": \"plane-secret-token\"" "$T/got.main"'
check "the token is not in the output, the briefs, the add arguments or the process list" 'grep -q "kickoff[- ]sync" "$T/core.log.ps" && nosecret "$T/out.plane" "$KICKOFF_HOME" "$T/core.log" "$T/core.log.ps"'
check "the brief file handed to add is cleaned up" '! ls $(cat "$T/core.log.briefs") 2>/dev/null | grep -q .'
out=$("$S" 2>&1); rc=$?
check "a second run schedules nothing more and says already scheduled" '[ $rc = 0 ] && [ "$(calls add)" = 3 ] && echo "$out" | grep -q "^river: already scheduled OTTER-45 for 2027-01-04$" && echo "$out" | tail -1 | grep -q "0 scheduled, 3 already scheduled"'

echo "plane: changes to a known item"
sed -i 's/^date=.*/date=2026-12-25/' "$KICKOFF_HOME/tasks/otter-45.conf"
out=$("$S" 2>&1); rc=$?
check "a changed start date is said, with the command, and nothing is changed" '[ $rc = 0 ] && echo "$out" | grep -q "OTTER-45 now starts 2027-01-04 in Plane but is scheduled for 2026-12-25. To move it: kickoff sync --reschedule otter-45$" && grep -q "^date=2026-12-25$" "$KICKOFF_HOME/tasks/otter-45.conf" && [ "$(calls remove)" = 0 ]'
out=$("$S" --dry-run --reschedule otter-45 2>&1)
check "--reschedule with --dry-run only says what would move" 'echo "$out" | grep -q "would move OTTER-45 from 2026-12-25 to 2027-01-04" && grep -q "^date=2026-12-25$" "$KICKOFF_HOME/tasks/otter-45.conf"'
out=$("$S" --reschedule otter-45 2>&1); rc=$?
check "--reschedule removes it and adds it again on the new date" '[ $rc = 0 ] && echo "$out" | grep -q "scheduled OTTER-45 again as .otter-45. for 2027-01-04 (was 2026-12-25)" && grep -q "^date=2027-01-04$" "$KICKOFF_HOME/tasks/otter-45.conf" && [ "$(calls remove)" = 1 ]'
sed -i 's/^date=.*/date=2026-12-26/' "$KICKOFF_HOME/tasks/otter-45.conf"
out=$(FAKE_ADD_FAIL=1 "$S" --reschedule otter-45 2>&1); rc=$?
check "--reschedule says so plainly when the add fails after the remove" '[ $rc != 0 ] && echo "$out" | grep -q "OTTER-45 was removed but could not be added again, so it is NOT scheduled now"'
rm -rf "$KICKOFF_HOME/removed"; "$S" >/dev/null 2>&1
out=$("$S" --reschedule nope 2>&1); rc=$?
check "--reschedule of an unknown name is an error" '[ $rc != 0 ] && echo "$out" | grep -q "no waiting kickoff named .nope."'
sed -i 's/^date=.*/date=2026-12-25/' "$KICKOFF_HOME/tasks/otter-46.conf"; mkdir -p "$KICKOFF_HOME/state"; echo 2026-12-25T09:07:00Z > "$KICKOFF_HOME/state/otter-46.done"
out=$("$S" 2>&1)
check "a kickoff that has started is left alone whatever its date" 'echo "$out" | grep -q "already scheduled OTTER-46 (it has started)" && ! echo "$out" | grep -q "OTTER-46 now starts"'
printf 'date=2027-01-08\nprofile=river\nlabel=OTTER-51\n' > "$KICKOFF_HOME/tasks/otter-51.conf"
printf 'date=2027-01-06\nprofile=river\nlabel=OTTER-48\n' > "$KICKOFF_HOME/tasks/otter-48.conf"
out=$("$S" 2>&1); rc=$?
check "a known item that lost its label is said and not removed" '[ $rc = 0 ] && echo "$out" | grep -q "OTTER-51 no longer has the label .kickoff. but is still scheduled for 2027-01-08. To drop it: kickoff remove otter-51$" && [ -e "$KICKOFF_HOME/tasks/otter-51.conf" ]'
check "a known item now done in the tracker is said and not removed" 'echo "$out" | grep -q "OTTER-48 is done or cancelled in Plane but is still scheduled" && [ -e "$KICKOFF_HOME/tasks/otter-48.conf" ]'
rm -f "$KICKOFF_HOME/tasks/otter-45".*; printf 'date=2027-05-05\nprofile=other\nlabel=mine\n' > "$KICKOFF_HOME/tasks/otter-45.conf"
out=$("$S" 2>&1)
check "a name already used by a kickoff made by hand is not touched" 'echo "$out" | grep -q "skipped OTTER-45: the name .otter-45. is taken by another kickoff"'

echo "plane: dry run, old path, settings"
reset; plane_conf; chmod 644 "$T/plane.token"
out=$("$S" --dry-run 2>&1); rc=$?
check "--dry-run says what it would do and changes nothing" '[ $rc = 0 ] && echo "$out" | grep -q "would schedule OTTER-45 as .otter-45. for 2027-01-04" && echo "$out" | tail -1 | grep -q "dry run, nothing changed.*4 would be scheduled" && [ ! -e "$T/core.log" ] && [ ! -e "$KICKOFF_HOME/tasks" ] && [ "$(stat -c %a "$T/plane.token")" = 644 ]'
reset; plane_conf 18932
out=$("$S" 2>&1); rc=$?
check "falls back to the issues path when work-items is not there" '[ $rc = 0 ] && [ "$(calls add)" = 4 ] && grep -q "work-items" "$T/got.old" && grep -q "/issues/" "$T/got.old"'
reset; plane_conf; sed -i 's/^plane_project=.*/plane_project=aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/; s/^tracker_user=.*/tracker_user=11111111-1111-4111-8111-111111111111/' "$P/river.conf"
out=$("$S" 2>&1); rc=$?
check "takes the project and the user by id as well" '[ $rc = 0 ] && [ "$(calls add)" = 4 ] && ! grep -q "members" "$T/got.main"'
reset; plane_conf; sed -i 's/^tracker_user=.*/tracker_user=other@example.com/' "$P/river.conf"
out=$("$S" --dry-run 2>&1)
check "whose tickets count follows tracker_user, matched on e-mail and not on display name" 'echo "$out" | grep -q "would schedule OTTER-50 " && echo "$out" | grep -q "skipped OTTER-45: not created by or assigned to other@example.com"'
reset; plane_conf; echo "tracker_label=later" >> "$P/river.conf"
out=$("$S" 2>&1); rc=$?
check "another label than the default can be set" '[ $rc = 0 ] && [ "$(calls add)" = 0 ] && echo "$out" | tail -1 | grep -q "^Sync: 0 scheduled, 0 already scheduled, 0 skipped"'

echo "refusals and errors"
reset; plane_conf; sed -i '/^tracker_user=/d' "$P/river.conf"
out=$("$S" 2>&1); rc=$?
check "a profile with no tracker_user is refused before anything is asked" '[ $rc != 0 ] && echo "$out" | grep -q "^river: error: no tracker_user is set" && [ ! -e "$T/got.main" ] && [ "$(calls add)" = 0 ]'
reset; plane_conf; sed -i 's#^tracker_url=.*#tracker_url=http://plane.example.com#' "$P/river.conf"
out=$("$S" 2>&1); rc=$?
check "plain http is refused unless the host is this machine" '[ $rc != 0 ] && echo "$out" | grep -q "must start with https://"'
reset; plane_conf; echo "wrong-secret-token" > "$T/bad.token"; sed -i "s#^tracker_token_file=.*#tracker_token_file=$T/bad.token#" "$P/river.conf"
out=$("$S" 2>&1); rc=$?
check "a refused token is an error that names no token" '[ $rc != 0 ] && echo "$out" | grep -q "Plane refused the token (HTTP 401)" && ! echo "$out" | grep -q "secret-token"'
reset; plane_conf; sed -i "s#^tracker_token_file=.*#tracker_token_file=$T/none#" "$P/river.conf"
out=$("$S" 2>&1); rc=$?
check "a missing token file is said" '[ $rc != 0 ] && echo "$out" | grep -q "cannot read the token file"'
reset; plane_conf; sed -i 's#^repo=.*#repo=/no/such/dir#' "$P/river.conf"
out=$("$S" 2>&1); rc=$?
check "a profile with no repo directory is said" '[ $rc != 0 ] && echo "$out" | grep -q "set repo= in profiles/river.conf"'
reset; plane_conf 18933
out=$(KICKOFF_SYNC_TIMEOUT=1 "$S" 2>&1); rc=$?
check "a tracker that does not answer in time is an error, not a hang" '[ $rc != 0 ] && echo "$out" | grep -q "cannot reach Plane"'
reset; plane_conf 18934
out=$("$S" 2>&1); rc=$?
check "a redirect is not followed, so the token goes nowhere else" '[ $rc != 0 ] && echo "$out" | grep -q "redirect (HTTP 302), which is not followed" && [ "$(wc -l < "$T/got.redirect")" = 1 ]'
reset; plane_conf; FAKE_ADD_FAIL=1 "$S" > "$T/out.addfail" 2>&1; rc=$?
check "an add that fails is an error with what core said" '[ $rc != 0 ] && grep -q "error: OTTER-45 was not scheduled: kickoff: cannot read the crontab" "$T/out.addfail" && tail -1 "$T/out.addfail" | grep -q "4 errors"'
reset; plane_conf 18939; jira_conf
out=$("$S" 2>&1); rc=$?
check "a tracker that is down is an error for its profile only" '[ $rc != 0 ] && echo "$out" | grep -q "^river: error: cannot reach Plane at http://127.0.0.1:18939" && echo "$out" | grep -q "^db: scheduled DB-7 " && echo "$out" | tail -1 | grep -q " 1 error\.$"'
reset; printf 'title_prefix=Docs\n' > "$P/docs.conf"
out=$("$S" 2>&1); rc=$?
check "with no tracker in any profile it says so and succeeds" '[ $rc = 0 ] && echo "$out" | grep -q "no profile has a tracker"'
out=$("$S" --profile docs 2>&1); rc=$?
check "--profile on a profile with no tracker is an error" '[ $rc != 0 ] && echo "$out" | grep -q "has no tracker"'
out=$("$S" --bogus 2>&1); rc=$?
check "an unknown option prints the usage" '[ $rc = 2 ] && echo "$out" | grep -q "usage: kickoff sync"'

echo "jira cloud"
reset; jira_conf; chmod 644 "$T/jira.token"
printf 'date=2027-02-05\nprofile=db\nlabel=DB-12\n' > "$T/db-12.conf"; mkdir -p "$KICKOFF_HOME/tasks"; cp "$T/db-12.conf" "$KICKOFF_HOME/tasks/"
out=$("$S" 2>&1); rc=$?; echo "$out" > "$T/out.jira"
check "schedules my open, dated, labelled issues across pages" '[ $rc = 0 ] && [ "$(calls add)" = 3 ] && echo "$out" | grep -q "^db: scheduled DB-7 as .db-7. for 2027-02-01$" && echo "$out" | grep -q "scheduled DB-8 " && grep -q "\"nextPageToken\": \"3\"" "$T/got.main"'
check "a date-time start value is cut to its date" 'echo "$out" | grep -q "scheduled DB-13 as .db-13. for 2027-02-06$"'
check "add gets the browse URL as the ticket" 'grep -qE "^add db-7 2027-02-01 $T/repo [^ ]+ --profile db --label DB-7 --ticket http://127.0.0.1:18931/cloud/browse/DB-7$" "$T/core.log"'
check "skips done, not mine, and no start date (the due date is not used unless asked)" 'echo "$out" | grep -q "skipped DB-9: done or cancelled" && echo "$out" | grep -q "skipped DB-11: not created by or assigned to" && echo "$out" | grep -q "skipped DB-10: no start date"'
check "stays inside jira_project" '! echo "$out" | grep -q "WEB-3"'
check "a known issue that lost its label is asked for by key and said" 'echo "$out" | grep -q "DB-12 no longer has the label .kickoff. but is still scheduled for 2027-02-05. To drop it: kickoff remove db-12$" && grep -q "key in (\\\\\"DB-12\\\\\")" "$T/got.main"'
check "uses basic auth, asks who the token belongs to, and searches with JQL" 'grep -q "/cloud/rest/api/3/myself" "$T/got.main" && grep -q "/cloud/rest/api/3/search/jql" "$T/got.main" && grep -q "\"authorization\": \"Basic " "$T/got.main" && grep -q "project = ..DB.. AND labels = ..kickoff.. ORDER" "$T/got.main"'
B="$KICKOFF_HOME/tasks/db-7.md"
check "the description tree becomes quoted plain text" 'grep -q "^> Goal$" "$B" && grep -q "^> Report table growth weekly$" "$B" && grep -q "^> @Me$" "$B" && grep -q "^> - measure$" "$B" && grep -q "^# DB-7: Check table growth$" "$B"'
check "the token file is set to 600 and the token is nowhere it should not be" '[ "$(stat -c %a "$T/jira.token")" = 600 ] && nosecret "$T/out.jira" "$KICKOFF_HOME" "$T/core.log" "$T/core.log.ps"'
reset; jira_conf; echo "jira_start_from_due=yes" >> "$P/db.conf"
out=$("$S" --dry-run 2>&1)
check "the due date stands in for the start date only when a setting says so" 'echo "$out" | grep -q "would schedule DB-10 as .db-10. for 2027-02-10"'
reset; jira_conf; echo "jira_start_field=customfield_10777" >> "$P/db.conf"
out=$("$S" --dry-run 2>&1)
check "the start date field can be set per site" 'echo "$out" | grep -q "would schedule DB-7 as .db-7. for 2027-03-03" && echo "$out" | grep -q "skipped DB-8: no start date" && grep -q "customfield_10777" "$T/got.main"'
reset; jira_conf; sed -i '/^jira_project=/d' "$P/db.conf"
out=$("$S" --dry-run 2>&1)
check "with no jira_project every project is searched" 'echo "$out" | grep -q "would schedule WEB-3 as .web-3."'

echo "jira data center"
reset; printf 'repo=%s\ntracker=jira\ntracker_url=http://127.0.0.1:18931/dc\ntracker_token_file=%s\ntracker_user=jdoe\n' "$T/repo" "$T/dc.token" > "$P/ops.conf"
out=$("$S" 2>&1); rc=$?
check "a host that is not atlassian.net gets a bearer token and the v2 search, page by page" '[ $rc = 0 ] && [ "$(calls add)" = 1 ] && echo "$out" | grep -q "^ops: scheduled OPS-1 as .ops-1. for 2027-04-01$" && echo "$out" | grep -q "skipped OPS-2: not created by or assigned to jdoe" && grep -q "\"authorization\": \"Bearer dc-secret-token\"" "$T/got.main" && grep -q "\"startAt\": \"1\"" "$T/got.main"'
check "a plain-text description is quoted as it is" 'grep -q "^> h2. Goal$" "$KICKOFF_HOME/tasks/ops-1.md" && grep -q "^> Plain \*wiki\* text$" "$KICKOFF_HOME/tasks/ops-1.md"'

echo "several profiles"
reset; plane_conf; jira_conf
out=$("$S" --profile db 2>&1); rc=$?
check "--profile syncs that profile only" '[ $rc = 0 ] && echo "$out" | grep -q "^db: scheduled DB-7" && ! echo "$out" | grep -q "^river:"'
out=$("$S" 2>&1); rc=$?
check "without it every profile with a tracker is synced" '[ $rc = 0 ] && echo "$out" | grep -q "^river: scheduled OTTER-45" && echo "$out" | grep -q "^db: already scheduled DB-7"'

echo; echo "$pass passed, $fail failed"; [ $fail = 0 ]
