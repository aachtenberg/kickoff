#!/bin/bash
# Tests for bin/kickoff-init. Nothing real is touched: a scratch KICKOFF_HOME, a scratch
# HOME, scratch git repos, a scratch copy of the kickoff repo, and a fake `kickoff`
# (KICKOFF_SELF) that only writes down how it was called.
#   tests/init.sh
#   KICKOFF_BIN=build/kickoff tests/init.sh    the same tests against the Go kickoff, which has init in it
# shellcheck disable=SC2034  # out and rc are read inside the strings check() evaluates
set -u
HERE="$(cd "$(dirname "$0")" && pwd)"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
pass=0; fail=0
ok()   { pass=$((pass+1)); echo "  ok   $1"; }
bad()  { fail=$((fail+1)); echo "  FAIL $1"; [ -n "${2:-}" ] && echo "       $2"; }
check(){ if eval "$2"; then ok "$1"; else bad "$1" "$2"; fi; }

# A scratch copy of the kickoff repo, so the tests decide which of its parts exist.
mkdir -p "$T/kk/bin" "$T/kk/examples"
if [ -n "${KICKOFF_BIN:-}" ]; then
  # The Go kickoff is run as `kickoff init`, and carries its files inside it: a two-line
  # stand-in lets every test below call it as $I, and KICKOFF_INIT_FILES points it at the scratch copy.
  [ -x "$KICKOFF_BIN" ] || { echo "nothing to test at $KICKOFF_BIN" >&2; exit 1; }
  printf '#!/bin/sh\nexec "%s" init "$@"\n' "$(readlink -f "$KICKOFF_BIN")" > "$T/kk/bin/kickoff-init"; chmod +x "$T/kk/bin/kickoff-init"
  export KICKOFF_INIT_FILES="$T/kk"
else
  cp "$HERE/../bin/kickoff-init" "$T/kk/bin/kickoff-init"
fi
printf 'How to work: ticket, branch, PR.\n' > "$T/kk/examples/methodology.md"
I="$T/kk/bin/kickoff-init"

cat > "$T/fake-kickoff" <<'F'
#!/bin/bash
echo "$*" >> "$FAKE_CORE_LOG"
[ -n "${FAKE_CORE_FAIL:-}" ] && { echo "kickoff: cannot read the crontab" >&2; exit 1; }
echo "added: $*"
F
chmod +x "$T/fake-kickoff"
export HOME="$T/userhome" KICKOFF_HOME="$T/home" KICKOFF_SELF="$T/fake-kickoff" FAKE_CORE_LOG="$T/core.log"
export KICKOFF_INIT_INSTALLED="claude" KICKOFF_TEST_ANY_WEBHOOK=1
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
mkdir -p "$HOME"
KH="$KICKOFF_HOME"
reset() { rm -rf "$KH" "$HOME" "$T/core.log" "$T/kk/skills" "$T/kk/examples/AGENTS-section.md"; mkdir -p "$HOME"; }
repo()  { rm -rf "${T:?}/$1"; mkdir -p "$T/$1"; git -C "$T/$1" init -q; [ -z "${2:-}" ] || git -C "$T/$1" remote add origin "$2"; }
cronlog() { cat "$T/core.log" 2>/dev/null; }
mode()  { stat -c %a "$1"; }

echo "all defaults"
reset; repo My@App "git@github.com:acme/my-app.git"
out=$(cd "$T/My@App" && "$I" --yes 2>&1 </dev/null); rc=$?
check "runs in the current directory and ends well" '[ "$rc" = 0 ]'
check "names the profile after the repo, lower-case and safe" '[ -s "$KH/profiles/my-app.md" ] && [ -s "$KH/profiles/my-app.conf" ]'
check "the conf names the repo, the agent and the notice prefix" 'grep -qx "repo=$T/My@App" "$KH/profiles/my-app.conf" && grep -qx "runner=claude" "$KH/profiles/my-app.conf" && grep -qx "title_prefix=My-app" "$KH/profiles/my-app.conf"'
check "no permission mode and no tracker keys unless chosen" '! grep -q "^permission_mode=\|^tracker" "$KH/profiles/my-app.conf"'
check "a github.com remote means GitHub issues, on the owner and repo found" 'grep -qx -- "- Tracker: GitHub issues on acme/my-app. Closing the issue is Done." "$KH/profiles/my-app.md"'
check "the profile has the shape of the example: about, tracker, merge, waits" '[ "$(head -1 "$KH/profiles/my-app.md")" = "About this repo (my-app):" ] && grep -q "^- Merge: do not merge" "$KH/profiles/my-app.md" && grep -q "^- Waits for the user: database migrations" "$KH/profiles/my-app.md"'
check "writes config and methodology.md when they are absent" 'grep -q "kickoff.log only" "$KH/config" && [ "$(cat "$KH/methodology.md")" = "How to work: ticket, branch, PR." ]'
check "shows the files before writing them" 'echo "$out" | grep -q "This is what will be written" && echo "$out" | grep -q "^    repo=$T/My@App$"'
check "installs the watch line through the kickoff command, and no sync line" '[ "$(cronlog)" = "cron-install watch" ]'
check "says the skill is not in this copy when skills/ is absent" 'echo "$out" | grep -q "Skipped the Claude Code skill: .*skills/kickoff is not in this copy"'
check "ends with three summary lines and one next step" '[ "$(echo "$out" | tail -4 | cut -d: -f1 | tr "\n" " ")" = "Profile Notices Files Next " ] && echo "$out" | tail -1 | grep -q "kickoff add <name> <date> brief.md"'
check "asks nothing with --yes" '! echo "$out" | grep -q "\]: "'

echo "a second run"
before=$(cat "$KH/profiles/my-app.conf" "$KH/profiles/my-app.md" "$KH/config")
out=$("$I" "$T/My@App" --yes --merge yes 2>&1 </dev/null); rc=$?
check "never replaces a file without being told to" '[ "$rc" = 0 ] && [ "$(cat "$KH/profiles/my-app.conf" "$KH/profiles/my-app.md" "$KH/config")" = "$before" ] && echo "$out" | grep -q "left as it is"'
echo "grant_file=/x/grant.json" >> "$KH/profiles/my-app.conf"; echo "- Review: comment /review to run it again." >> "$KH/profiles/my-app.md"
echo "custom=1" >> "$KH/config"
out=$("$I" "$T/My@App" --yes --merge yes --overwrite yes 2>&1 </dev/null)
check "--overwrite yes replaces the profile and keeps a copy of the old one" 'grep -q "^- Merge: you may merge.$" "$KH/profiles/my-app.md" && grep -q "do not merge" "$KH/profiles/my-app.md.before-init"'
check "settings and lines the user added are carried over" 'grep -qx "grant_file=/x/grant.json" "$KH/profiles/my-app.conf" && grep -qx -- "- Review: comment /review to run it again." "$KH/profiles/my-app.md" && [ "$(grep -c "^repo=" "$KH/profiles/my-app.conf")" = 1 ]'
check "config is only written when absent" 'grep -qx "custom=1" "$KH/config" && [ ! -e "$KH/config.before-init" ]'
out=$("$I" "$T/My@App" --yes 2>&1 </dev/null)
check "the old answers are the defaults the next time" 'grep -q "^- Merge: you may merge.$" "$KH/profiles/my-app.md" && echo "$out" | grep -q "merge: yes"'

echo "the interview"
reset; repo web "https://oauth2:s3cr3ttoken@git.example.com/team/web.git"
out=$(printf '%s\n' opencode none y "deploys to production" log y y y | KICKOFF_INIT_INSTALLED="claude opencode" "$I" "$T/web" 2>&1); rc=$?
check "answers typed one per line are used" '[ "$rc" = 0 ] && grep -qx "runner=opencode" "$KH/profiles/web.conf" && grep -q "^- Tracker: none" "$KH/profiles/web.md" && grep -q "^- Merge: you may merge" "$KH/profiles/web.md" && grep -qx -- "- Waits for the user: deploys to production." "$KH/profiles/web.md"'
check "each question shows its default" 'echo "$out" | grep -q "Which agent runs the work? claude, opencode or codex \[claude\]: " && echo "$out" | grep -q "\[y/N\]: "'
check "permission mode is asked for claude only" '! echo "$out" | grep -q "Permission mode"'
check "a token in the remote URL is never shown or stored" '! echo "$out" | grep -q "s3cr3ttoken" && ! grep -rq "s3cr3ttoken" "$KH" && echo "$out" | grep -q "git.example.com team/web"'
reset
out=$(printf '%s\n' "" "" "" "" "" n | "$I" "$T/web" 2>&1); rc=$?
check "answering n to \"Write these files?\" writes nothing" '[ "$rc" != 0 ] && [ ! -e "$KH/profiles/web.conf" ] && [ ! -e "$T/core.log" ]'
out=$(printf '%s\n' bogus claude acceptEdits | KICKOFF_INIT_INSTALLED="claude codex" "$I" "$T/web" 2>&1); rc=$?
check "a wrong answer is asked again; the end of input takes the defaults" '[ "$rc" = 0 ] && echo "$out" | grep -q "Answer one of: claude, opencode, codex." && grep -qx "permission_mode=acceptEdits" "$KH/profiles/web.conf"'
reset
out=$("$I" "$T/web" --yes --dry-run 2>&1 </dev/null); rc=$?
check "--dry-run shows the files and writes nothing" '[ "$rc" = 0 ] && echo "$out" | grep -q "runner=claude" && [ ! -e "$KH" ] && [ ! -e "$T/core.log" ]'

echo "trackers"
reset
out=$(KICKOFF_INIT_TRACKER_TOKEN=plane_api_SECRET "$I" "$T/web" --yes --tracker plane --plane-workspace acme --plane-project WEB --tracker-user me@example.com 2>&1 </dev/null); rc=$?
c="$KH/profiles/web.conf"
check "Plane: the keys sync needs are in the conf" '[ "$rc" = 0 ] && grep -qx "tracker=plane" "$c" && grep -qx "tracker_url=https://api.plane.so" "$c" && grep -qx "plane_workspace=acme" "$c" && grep -qx "plane_project=WEB" "$c" && grep -qx "tracker_label=kickoff" "$c" && grep -qx "tracker_token_file=$KH/tracker-token-web" "$c"'
check "the token is in its own file, mode 600, and nowhere else" '[ "$(cat "$KH/tracker-token-web")" = plane_api_SECRET ] && [ "$(mode "$KH/tracker-token-web")" = 600 ] && ! echo "$out" | grep -q plane_api_SECRET && ! grep -q plane_api_SECRET "$c" "$KH/profiles/web.md"'
check "a tracker adds the sync line as well as the watch line" '[ "$(cronlog | tr "\n" ",")" = "cron-install watch,cron-install sync," ]'
reset
out=$("$I" "$T/web" --yes --tracker jira 2>&1 </dev/null); rc=$?
check "Jira without its address stops, names the flag, and writes nothing" '[ "$rc" != 0 ] && echo "$out" | grep -q -- "--tracker-url" && [ ! -e "$KH/profiles/web.conf" ]'
out=$(KICKOFF_INIT_TRACKER=jira KICKOFF_INIT_TRACKER_URL=https://acme.atlassian.net/ KICKOFF_INIT_JIRA_PROJECT=WEB KICKOFF_INIT_TRACKER_USER=me@example.com "$I" "$T/web" --yes --sync no 2>&1 </dev/null); rc=$?
check "Jira: every answer can come from the environment" '[ "$rc" = 0 ] && grep -qx "tracker=jira" "$c" && grep -qx "tracker_url=https://acme.atlassian.net" "$c" && grep -qx "jira_project=WEB" "$c" && grep -qx "tracker_user=me@example.com" "$c"'
check "with no token yet, it says where to put it" 'echo "$out" | grep -q "Put your jira API token in .*tracker-token-web"'
check "--sync no leaves the sync line out" '[ "$(cronlog)" = "cron-install watch" ]'
reset
out=$(printf '%s\n' jira https://acme.atlassian.net WEB me@example.com typedTOKEN n "" log y n n | "$I" "$T/web" --permission-mode default 2>&1); rc=$?
check "a token typed at the prompt is stored at mode 600 and not shown" '[ "$rc" = 0 ] && [ "$(cat "$KH/tracker-token-web")" = typedTOKEN ] && [ "$(mode "$KH/tracker-token-web")" = 600 ] && ! echo "$out" | grep -q typedTOKEN && [ ! -e "$T/core.log" ]'

echo "notices"
reset
out=$(KICKOFF_INIT_SLACK_WEBHOOK=http://127.0.0.1:1/services/T0/B0/hookSECRET "$I" "$T/web" --yes --notify slack 2>&1 </dev/null); rc=$?
check "Slack: the webhook is in a mode-600 file that config names" '[ "$rc" = 0 ] && [ "$(mode "$KH/slack-webhook-url")" = 600 ] && grep -q hookSECRET "$KH/slack-webhook-url" && grep -qx "slack_webhook_file=$KH/slack-webhook-url" "$KH/config"'
check "the webhook is never shown" '! echo "$out" | grep -q hookSECRET && echo "$out" | grep -q "a secret, not shown"'
repo api ""
out=$("$I" "$T/api" --yes --notify ntfy --ntfy-url http://ntfy.example.com --ntfy-topic api-work 2>&1 </dev/null)
check "with a config already there, a new route goes in the profile, not config" 'grep -qx "ntfy_url=http://ntfy.example.com" "$KH/profiles/api.conf" && grep -qx "ntfy_topic=api-work" "$KH/profiles/api.conf" && ! grep -q ntfy "$KH/config" && echo "$out" | grep -q "Slack is tried first"'
out=$("$I" "$T/api" --yes --overwrite yes 2>&1 </dev/null)
check "the default the next time is to keep notices as they are" 'grep -qx "ntfy_topic=api-work" "$KH/profiles/api.conf" && echo "$out" | grep -q "as before"'
reset
out=$(KICKOFF_TEST_ANY_WEBHOOK="" KICKOFF_INIT_SLACK_WEBHOOK=http://evil.example.com/x "$I" "$T/web" --yes --notify slack 2>&1 </dev/null); rc=$?
check "something that is not a Slack webhook URL is refused" '[ "$rc" != 0 ] && [ ! -e "$KH/slack-webhook-url" ]'
echo "http://127.0.0.1:1/services/T0/B0/fileSECRET" > "$T/myhook"; chmod 644 "$T/myhook"
out=$("$I" "$T/web" --yes --notify slack --slack-webhook-file "$T/myhook" 2>&1 </dev/null)
check "a webhook file the user already has is used in place and set to mode 600" 'grep -qx "slack_webhook_file=$T/myhook" "$KH/config" && [ "$(mode "$T/myhook")" = 600 ] && ! echo "$out" | grep -q fileSECRET'

echo "agent instructions"
reset; mkdir -p "$T/kk/skills/kickoff"; echo "the skill" > "$T/kk/skills/kickoff/SKILL.md"
out=$("$I" "$T/web" --yes 2>&1 </dev/null)
check "copies the skill for Claude Code" '[ "$(cat "$HOME/.claude/skills/kickoff/SKILL.md")" = "the skill" ]'
check "then the next step is to ask in a session" 'echo "$out" | tail -1 | grep -q "say: schedule this for <date>"'
out=$("$I" "$T/web" --yes 2>&1 </dev/null)
check "an installed skill is not copied again" 'echo "$out" | grep -q "skill is already installed" && [ ! -e "$HOME/.claude/skills/kickoff/kickoff" ]'
echo "mine" > "$HOME/.claude/skills/kickoff/SKILL.md"
out=$("$I" "$T/web" --yes 2>&1 </dev/null)
check "a skill the user changed is left alone unless asked" '[ "$(cat "$HOME/.claude/skills/kickoff/SKILL.md")" = mine ]'
out=$("$I" "$T/web" --yes --skill yes 2>&1 </dev/null)
check "--skill yes updates it and keeps the old one" '[ "$(cat "$HOME/.claude/skills/kickoff/SKILL.md")" = "the skill" ] && [ "$(cat "$HOME/.claude/skills/kickoff.before-init/SKILL.md")" = mine ]'
reset; mkdir -p "$T/kk/skills/kickoff"
out=$("$I" "$T/web" --yes --skill no 2>&1 </dev/null)
check "--skill no skips it" '[ ! -e "$HOME/.claude" ]'
reset; repo web ""
out=$(KICKOFF_INIT_INSTALLED="codex" "$I" "$T/web" --yes 2>&1 </dev/null)
check "codex: with no section file, AGENTS.md is skipped with a clear line" 'echo "$out" | grep -q "Skipped AGENTS.md: .*AGENTS-section.md is not in this copy" && [ ! -e "$T/web/AGENTS.md" ] && grep -qx "runner=codex" "$KH/profiles/web.conf"'
printf '## Scheduling work\nUse kickoff add.\n' > "$T/kk/examples/AGENTS-section.md"; printf '# Agents\nBe kind.\n' > "$T/web/AGENTS.md"
out=$(KICKOFF_INIT_INSTALLED="codex" "$I" "$T/web" --yes 2>&1 </dev/null)
check "codex: the section is added after what AGENTS.md already says" '[ "$(head -1 "$T/web/AGENTS.md")" = "# Agents" ] && grep -q "^Use kickoff add.$" "$T/web/AGENTS.md" && echo "$out" | tail -1 | grep -q "in a codex session"'
out=$(KICKOFF_INIT_INSTALLED="codex" "$I" "$T/web" --yes 2>&1 </dev/null)
check "and never twice" '[ "$(grep -c "^Use kickoff add.$" "$T/web/AGENTS.md")" = 1 ] && echo "$out" | grep -q "already has the kickoff section"'
reset; repo web ""
out=$(KICKOFF_INIT_INSTALLED="claude codex" "$I" "$T/web" --yes 2>&1 </dev/null)
check "when claude runs the work, AGENTS.md is not touched unless asked" '[ ! -e "$T/web/AGENTS.md" ] && grep -qx "runner=claude" "$KH/profiles/web.conf"'

echo "odd cases"
reset
out=$(FAKE_CORE_FAIL=1 "$I" "$T/web" --yes 2>&1 </dev/null); rc=$?
check "a crontab that cannot be changed is reported, and the profile is still written" '[ "$rc" = 0 ] && echo "$out" | grep -q "Could not add the hourly watch line" && echo "$out" | grep -q "watch no" && [ -s "$KH/profiles/web.conf" ]'
out=$("$I" "$T/web" --yes --watch no 2>&1 </dev/null)
check "--watch no leaves the crontab alone" '[ "$(cronlog | wc -l)" = 1 ]'
mkdir -p "$T/other/web"; git -C "$T/other/web" init -q
out=$("$I" "$T/other/web" --yes --watch no 2>&1 </dev/null)
check "a second repo of the same name gets its own profile" 'grep -qx "repo=$T/other/web" "$KH/profiles/web-2.conf" && grep -qx "repo=$T/web" "$KH/profiles/web.conf"'
out=$("$I" "$T/other/web" --yes --watch no --name web 2>&1 </dev/null); rc=$?
check "--name of another repo's profile is refused" '[ "$rc" != 0 ] && grep -qx "repo=$T/web" "$KH/profiles/web.conf"'
mkdir -p "$T/web/src/deep"
out=$(cd "$T/web/src/deep" && "$I" --yes --watch no 2>&1 </dev/null)
check "run from inside the repo, it finds the repo and its profile" 'echo "$out" | grep -q "profile   web (already here" && [ ! -e "$KH/profiles/deep.conf" ]'
reset; mkdir -p "$KH/profiles"; printf 'title_prefix=Old\n' > "$KH/profiles/web.conf"
out=$("$I" "$T/web" --yes --watch no 2>&1 </dev/null)
check "a profile from before init is kept, and the user is told the line to add" '[ "$(cat "$KH/profiles/web.conf")" = "title_prefix=Old" ] && echo "$out" | grep -q "Add this line to it: repo=$T/web"'
mkdir -p "$T/plain dir"
check "refuses a path with spaces, a missing directory and an unknown flag" '! "$I" "$T/plain dir" --yes >/dev/null 2>&1 && ! "$I" "$T/nope" --yes >/dev/null 2>&1 && ! "$I" "$T/web" --yes --frobnicate 1 >/dev/null 2>&1'
check "refuses an answer that could add a second setting" '! "$I" "$T/web" --yes --overwrite yes --waits "$(printf "a\nrunner=custom")" >/dev/null 2>&1 && ! grep -q "runner=custom" "$KH/profiles/web.conf"'
reset; mkdir -p "$T/notgit"
out=$(KICKOFF_INIT_INSTALLED="" "$I" "$T/notgit" --yes --watch no 2>&1 </dev/null); rc=$?
check "works in a directory that is not a git repo, with no agent installed, and says so" '[ "$rc" = 0 ] && grep -q "^- Tracker: none" "$KH/profiles/notgit.md" && echo "$out" | grep -q "is not installed here yet"'
check "--help lists the answers" '"$I" --help | grep -q -- "--tracker github|plane|jira|none"'

echo
echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
