#!/bin/bash
# Start of the kickoff container. With arguments it runs them and exits (used by
# the tests and for one-off commands). With none it becomes the scheduler and
# stays up: a `claude --bg` session lives in a background process that must
# outlive the launch, so the container has to be long-lived.
set -u
: "${KICKOFF_HOME:=/data/kickoffs}" "${KICKOFF_CRON_FILE:=/data/crontab}"
export KICKOFF_HOME KICKOFF_CRON_FILE
if [ $# -gt 0 ]; then exec "$@"; fi

data="$(dirname "$KICKOFF_CRON_FILE")"
if ! mkdir -p "$KICKOFF_HOME" 2>/dev/null || ! [ -w "$data" ] || ! [ -w "$KICKOFF_HOME" ]; then
  echo "kickoff: user $(id -un) (uid $(id -u)) cannot write to $data." >&2
  echo "kickoff: mount a volume there that this user owns, or build with --build-arg UID=<your uid>." >&2
  exit 1
fi
# Anyone who can write here can tell a future session what to do.
chmod 700 "$data" "$KICKOFF_HOME" 2>/dev/null
if ! command -v claude >/dev/null 2>&1 && ! command -v opencode >/dev/null 2>&1 && ! command -v codex >/dev/null 2>&1; then
  echo "kickoff: no agent command (claude, opencode, codex) is installed in this image yet. See container/README.md." >&2
fi
exec /opt/kickoff/container/kickoff-cron
