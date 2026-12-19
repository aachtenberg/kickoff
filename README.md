# kickoff

Tell your coding agent "do this on 4 January", and on 4 January it does it: on your own machine, with your own access, and it tells you how it went.

```
You:    We can't ship this until the new year. Schedule it for 4 January.
Agent:  Scheduled 'fix-export' to start on or after 2027-01-04 at 09:07 in ~/repos/my-app.
        You will get a notice when it starts and when it has finished or needs you.
```

![The parts of kickoff: three ways in, one local run, notices out](docs/img/parts.svg)

On the date, cron starts a session of the agent you already use (Claude Code, opencode or Codex) in the repo, with a brief written while the context was fresh. There is no new app to keep open and no new interface to learn.

This is an independent project. It is not made or endorsed by any agent's vendor; it runs the commands you already have.

## Why

- An agent's own scheduler lives inside a session or a desktop app, and stops when that closes.
- A scheduled agent in the cloud cannot reach what only your machine can: a VPN, a tunnel, a database, a mount, a cluster.
- A ticket with a date still needs someone to remember it.

`kickoff` is one small program around `cron` and your agent's command line.

## Set up

Needs Linux, cron, and at least one agent CLI, logged in as the user whose crontab this is. Building it needs Go 1.22 or later; nothing else.

```
git clone https://github.com/aachtenberg/kickoff ~/src/kickoff
make -C ~/src/kickoff install
cd ~/repos/my-app && kickoff init
```

`make install` builds the program into `~/.local/bin`, which must be on your PATH. To update, pull and run it again. Without a clone, `go install github.com/aachtenberg/kickoff/cmd/kickoff@latest` puts the same program in `~/go/bin`.

`kickoff init` asks a few questions about the repo (which agent, which tracker, whether it may merge, where notices go) and writes the files for you. It also teaches your agent about kickoff: a skill for Claude Code, or a section in `AGENTS.md` for opencode and Codex. `kickoff init --yes` takes every default without asking.

Then check it:

```
kickoff doctor --send-test
```

## Scheduling work

There are three ways. All end in the same thing: one line in your crontab that starts one session.

**Say it in a session.** "Schedule this for 4 January", or "check the table size again in three weeks and tell me how much it grew". The agent writes the brief, measures any baseline now, and runs `kickoff add`.

**Label a ticket.** With a tracker set up, `kickoff sync` runs every hour and schedules every Plane or Jira item that has the `kickoff` label and a start date, and that you created or are assigned.

**By hand.**

```
kickoff add fix-export 2027-01-04 brief.md --ticket "#123"
kickoff add table-growth +3w brief.md --no-methodology --report
```

The repo is the current directory unless you name one. `--no-methodology --report` is for work that checks something and reports, with no branch or pull request.

## What happens on the date

- Before the date, the crontab line does nothing.
- On or after it, `kickoff` starts **one** session, sends a "started" notice, and removes its own crontab line.
- If the machine was off that day, it starts the next day.
- If the start fails (not logged in, repo missing, folder not trusted), you get a "could not start" notice and it tries again the next day.
- When the session ends, it sends "finished" or "needs you". With `--report`, the full report is kept in a file and its start is in the notice.

## What the session is told

`kickoff show <name>` prints the prompt exactly. `kickoff show <name> --launch` prints the command and the permissions.

| Part | File | What goes in it |
|---|---|---|
| The brief | `tasks/<name>.md` | This piece of work: what to read first, what to build or check, what "done" means |
| The repo profile | `profiles/<profile>.md` | What is true of this repo every time: tracker, reviews, whether merging is allowed, what must wait for you |
| The methodology | `methodology.md` | How you work in any repo: ticket, branch, PR, review, merge, clean up. Left out with `--no-methodology` |
| Closing notice | written by `kickoff` | The commands the session runs when its turn ends |

## Knowing what happened

| Command | What it tells you |
|---|---|
| `kickoff status [name]` | Every kickoff and its state: waiting, overdue, running, quiet, finished, blocked or exited |
| `kickoff doctor [name]` | Whether a kickoff can start: cron, crontab lines, the agent and its login, folder trust, the repo, notices |
| `kickoff watch` | Run hourly by cron. Sends a notice when a session has gone quiet, a kickoff is overdue, or the day-before check finds a problem |
| `kickoff metrics [--textfile DIR]` | The same facts in Prometheus text format, for the node_exporter textfile collector |

Every change of state is also appended to `events.jsonl`.

"Started" and "could not start" come from `kickoff` and are certain. "Finished" and "needs you" are sent by the session because the prompt asks it to; `watch` is what tells you when a session never sent one. For opencode, Codex and custom runners, `kickoff` also sees the process end and says so.

## Agents

Set `runner` in a profile, or pass `--runner`.

| Runner | Started with | How you follow it |
|---|---|---|
| `claude` (default) | `claude --bg` | Attach in the Claude app or with `claude attach` |
| `opencode` | `opencode run` | `logs/<name>.log` |
| `codex` | `codex exec` | `logs/<name>.log` |
| `custom` | your `runner_cmd`, with the prompt on standard input | `logs/<name>.log` |

## Permissions

A session started this way acts with your account and nobody is watching it. Read this part before you schedule anything.

- **What the machine allows is the real limit.** Run kickoff as a user, or in a container, that can reach only what the work needs. See [`container/`](container/): there, the mounts and networks you list are the grant.
- **Then the agent's own rules.** `grant_file` in a profile names a permissions file in the agent's own format, and `permission_mode` sets Claude Code's mode. See [`examples/grant.md`](examples/grant.md). Without them, a session starts with your default. Do not make "bypass permissions" your default for the sake of this tool.
- **The prompt is not a lock.** "Stop at a green PR unless the profile allows merging" is text. Your permissions and branch protection are what stop an unwanted merge.
- **Your files here are instructions carried out with your authority.** Keep `$KICKOFF_HOME` writable by you alone.
- **So is a labelled ticket.** `kickoff sync` only takes items you created or are assigned, and will not run without `tracker_user`. Anyone who can assign you a ticket and label it can still start work, so keep the label for trackers you trust.
- **Read the prompt before the date.** `kickoff show <name>`.
- **Secrets stay in files** at mode 600. They are never logged or put on a command line.
- **The crontab is handled carefully.** `kickoff` adds one line and later removes exactly that line. It will not write a crontab it could not read, and it checks the result.

## Notices

A notice goes to Slack if `slack_webhook_file` names a file holding an incoming-webhook URL and Slack accepts the post. Otherwise it goes to [ntfy](https://ntfy.sh) if `ntfy_url` and `ntfy_topic` are set. With neither, it is written to `kickoff.log` only. `kickoff init` sets this up.

## All commands

| Command | What it does |
|---|---|
| `kickoff init [repo-dir] [--yes]` | Set a repo up |
| `kickoff add <name> <date> [<repo-dir>] <brief.md> [options]` | Schedule a session. The date is `YYYY-MM-DD`, `+Nd` or `+Nw`. Options: `--at HH:MM`, `--profile P`, `--label TEXT`, `--ticket TEXT`, `--runner R`, `--no-methodology`, `--report` |
| `kickoff list`, `kickoff status [name]` | What is waiting and what has happened |
| `kickoff show <name> [--launch]` | The prompt, or the command and permissions |
| `kickoff run <name> --dry-run` | What cron would do right now, without doing it |
| `kickoff remove <name>` | Unschedule. Its files are kept under `removed/` |
| `kickoff sync [--dry-run]` | Schedule labelled tracker items |
| `kickoff doctor`, `kickoff watch`, `kickoff metrics` | See "Knowing what happened" |
| `kickoff cron-install <watch\|sync>`, `kickoff cron-uninstall <watch\|sync>` | The hourly lines. `init` adds them for you |
| `kickoff notify [--profile P] <title> <body> [priority]` | Send a notice now |
| `kickoff finished <name> <line>`, `kickoff blocked <name> <line>` | Run by the session itself when its turn ends |

## Files

In `$KICKOFF_HOME`, default `~/.local/share/kickoffs`. You rarely need to edit these; `init` writes them. The settings are described in [`examples/config`](examples/config) and [`examples/profile.conf`](examples/profile.conf).

```
config                  where notices go, and defaults for every repo
methodology.md          added to every prompt unless a kickoff says no
profiles/<p>.md         what is true of one repo; added to its prompts
profiles/<p>.conf       the repo's folder, agent, permissions, tracker
tasks/<name>.md, .conf  the brief, and its date, time, repo and options
state/                  what has started, ended, gone quiet
logs/, reports/         output of non-Claude runs; long reports
events.jsonl            every change of state
removed/                kickoffs you removed
kickoff.log
```

## More

The [documentation](docs/README.md) covers how it works, scheduling, trackers, permissions, and watching and fixing, with diagrams.

## Limits

- Tried on Linux only. It builds for macOS, but nothing has been run there, and `kickoff doctor` looks for cron in `/proc`.
- One start per kickoff. It does not repeat.
- The time is the machine's clock and time zone, and the machine must be on.
- The agent's login must still be valid on the day. `kickoff doctor` shows what it can about that.
- Claude Code will not start in a folder you have never opened with it. `kickoff doctor` checks this.
- Paths with spaces are refused.
- Not yet tried for real: the Codex runner, `kickoff sync` against a live Plane or Jira, and an agent's login inside the container.

## Tests

```
make test && tests/container.sh
```

`make test` builds the program, runs the Go tests, and runs the four suites in `tests/` against what it built. Nothing real is touched: a scratch home, fake agents, a fake `crontab` kept in a file, and local stand-ins for Slack, ntfy, Plane and Jira. The suites need bash, curl and python3. The container test needs Docker and skips without it.

## Licence

MIT. See [LICENSE](LICENSE).
