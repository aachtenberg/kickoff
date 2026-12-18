# kickoff

Start a Claude Code session by itself, once, on or after a date, from cron on your own machine. It tells you when the session starts and when it ends.

```
kickoff add fix-export 2027-01-04 ~/repos/my-app brief.md --at 09:07 --profile my-app --label "#123"
```

On 4 January at 09:07 a background Claude Code session opens in `~/repos/my-app` with your brief, the repo's standing rules and your way of working. You get a notice that it started, and another when it has finished or needs you.

This is an independent project. It is not made or endorsed by Anthropic; it runs the `claude` command you already have.

## Why

- Claude Code's own scheduler lives inside a session and ends with it. It cannot hold a date weeks away.
- A scheduled agent in the cloud cannot reach what only your machine can: a private network, a cluster, local credentials.

`kickoff` is about 270 lines of bash around `cron` and `claude --bg`.

## What it does

`kickoff add` puts one line in your crontab: `kickoff run <name>`, every day at the time you gave.

- Before the date, that does nothing.
- On or after the date it starts **one** background session (`claude --bg`) in the repo, sends a "started" notice, and removes its own crontab line.
- If the machine was off that day, it starts the next day it runs.
- If the launch fails (not logged in, repo missing), you get a "could not start" notice and it tries again the next day.
- It claims the run before launching, so two runs at the same moment start one session, and a started kickoff never starts twice.

## What the session is told

The prompt is put together from four parts, in this order. `kickoff show <name>` prints it exactly.

| Part | File | What goes in it |
|---|---|---|
| The brief | `tasks/<name>.md` | This piece of work: what to read first, what to build, what "done" means |
| The repo profile | `profiles/<profile>.md` | What is true of this repo every time: tracker, how reviews arrive, whether merging is allowed, how to check a deploy, what must wait for you |
| The methodology | `methodology.md` | How you work, in any repo: ticket, branch, PR, review, merge, clean up |
| Closing notice | written by `kickoff` | The two commands the session runs when its turn ends |

Start from the files in [`examples/`](examples/).

## Install

Needs Linux, bash, cron, curl, python3, and a Claude Code CLI that has `--bg`, logged in as the user whose crontab this is.

```
git clone https://github.com/aachtenberg/kickoff ~/src/kickoff
ln -s ~/src/kickoff/bin/kickoff ~/.local/bin/kickoff

mkdir -p ~/.local/share/kickoffs/profiles
cp ~/src/kickoff/examples/config         ~/.local/share/kickoffs/config
cp ~/src/kickoff/examples/methodology.md ~/.local/share/kickoffs/methodology.md
cp ~/src/kickoff/examples/profile.md     ~/.local/share/kickoffs/profiles/my-app.md
cp ~/src/kickoff/examples/profile.conf   ~/.local/share/kickoffs/profiles/my-app.conf
```

Edit the copies. Everything of yours stays in `~/.local/share/kickoffs` (or `$KICKOFF_HOME`), never in the clone.

## Commands

| Command | What it does |
|---|---|
| `kickoff add <name> <YYYY-MM-DD> <repo-dir> <brief.md> [--at HH:MM] [--profile P] [--label TEXT]` | Schedule a session. `--at` is this machine's clock, default 09:07. `--label` is what notices call it, such as a ticket number |
| `kickoff list` | What is waiting and what has started |
| `kickoff show <name>` | The whole prompt the session will get |
| `kickoff run <name> --dry-run` | What cron would do right now, without doing it |
| `kickoff remove <name>` | Unschedule. The brief is kept under `removed/` |
| `kickoff notify [--profile P] <title> <body> [priority]` | Send a notice now. Also the way to test your setup |
| `kickoff finished <name> <line>` and `kickoff blocked <name> <line>` | Run by the session itself when its turn ends |

## Notices

A notice goes to Slack if `slack_webhook_file` names a file holding an incoming-webhook URL and Slack accepts the post. Otherwise it goes to [ntfy](https://ntfy.sh) if `ntfy_url` and `ntfy_topic` are set. With neither, it is written to `kickoff.log` only.

Set these in `config`, and override them per repo in `profiles/<profile>.conf`.

```
echo 'https://hooks.slack.com/services/...' > ~/.local/share/kickoffs/slack-webhook-url
kickoff notify "Test" "If you can read this, notices work."
```

That prints `sent (Slack)`, `sent (ntfy)` or `not sent`.

Two of the four notices come from `kickoff` itself and are certain: "started" and "could not start". The other two, "finished" and "needs you", are sent by the session because the prompt asks it to. A session that crashes or ignores the request sends nothing.

## Safety

A session started this way acts with your account and your permissions, and nobody is watching it. Read this part before you schedule anything.

- **The permission mode is the real limit.** The session starts in whatever mode is your Claude Code default. Do not make "bypass permissions" your default for the sake of this tool.
- **"Merging is off unless the profile allows it" is an instruction, not a lock.** The example methodology tells the session to stop at a green PR unless the profile says it may merge. That is text in a prompt. What actually stops an unwanted merge is your permission mode and your branch protection.
- **Your files here are instructions carried out with your authority.** Anyone who can write to `$KICKOFF_HOME` can tell a future session what to do. Keep it writable by you alone.
- **Read the prompt before the date.** `kickoff show <name>` prints all of it.
- **The webhook URL is a secret.** It is read from a file kept at mode 600, passed to `curl` on standard input so it stays out of the process list, and never logged.
- **The crontab is handled carefully.** `kickoff` adds one line and later removes exactly that line. It will not write a crontab it could not read, and it checks the result after writing.

## Files

In `$KICKOFF_HOME`, default `~/.local/share/kickoffs`:

```
config                  slack_webhook_file, ntfy_url, ntfy_topic
methodology.md          added to every prompt
profiles/<p>.md         added to the prompts of kickoffs with --profile <p>
profiles/<p>.conf       overrides of config, and title_prefix
tasks/<name>.md         the brief (a copy of the file you gave)
tasks/<name>.conf       date, time, repo, profile, label
state/<name>.done       written when the session has started; delete it to allow another start
removed/                briefs of kickoffs you removed
kickoff.log
```

## Limits

- Linux only as written: it uses GNU `readlink -f` and `date -d`.
- One start per kickoff. It does not repeat.
- The time is the machine's clock and time zone.
- cron must be running, and the Claude Code login must still be valid on the day.
- Paths with spaces are refused.

## Tests

```
tests/run.sh
```

Nothing real is touched: a scratch home, a fake `claude`, a fake `crontab` kept in a file, and local stand-ins for Slack and ntfy.

## Licence

MIT. See [LICENSE](LICENSE).
