# Watching and fixing

The risk with scheduled work is silence: a job that never starts, or starts and dies, weeks after you stopped thinking about it. These four commands are for that.

| Command | Use it to |
|---|---|
| `kickoff status [name]` | See every kickoff and its state. With a name: the full story and its last ten events. `--json` for scripts |
| `kickoff doctor [name]` | Check that kickoffs can start. `--send-test` also sends a test notice |
| `kickoff watch` | Nothing to type: cron runs it hourly and it tells you when something is wrong |
| `kickoff metrics` | Feed a dashboard |

## What watch does each hour

![What kickoff watch checks each hour](img/watch.svg)

- `quiet_hours` defaults to 12 and `preflight_days` to 1. Set them in `config` or a profile.
- Each notice is sent once per kickoff. One that could not be sent is tried again on later runs.
- watch prints nothing and never fails, so it does not fill your cron mail.

Turn it on or off:

```
kickoff cron-install watch
kickoff cron-uninstall watch
```

## What doctor checks

- cron is running, and your crontab can be read
- every waiting kickoff has its crontab line, and the hourly watch line is there and has run recently
- each kickoff's repo, brief and profile exist
- its agent's command is on the path cron will use
- for Claude Code: you are logged in, and Claude has been told to trust the repo folder
- a `grant_file`, if set, exists
- notices have somewhere to go
- only you can change your kickoff files, and secret files are readable by you alone

Each line is `ok`, `problem` with what to do, or `note` for something it could not check. It exits 0 only when there are no problems.

## When something goes wrong

| What you see | Likely cause | What to do |
|---|---|---|
| "could not start: Workspace not trusted" | Claude Code has never been opened in that folder | Run `claude` there once and accept the trust question |
| "could not start", login mentioned | The agent's login ran out | Log in again; it retries the next day, or run `kickoff run <name>` now |
| "has not started" | cron was not running, or the machine was off for days | `kickoff doctor <name>` |
| "went quiet" | The session is still working, is waiting on a permission question, or died | Claude Code: attach to the session. Others: read `logs/<name>.log` |
| "ended without a report" | The agent process exited before reporting | Read `logs/<name>.log`; the notice holds its last lines |
| `kickoff list` says "NOT in the crontab" | The line was removed by hand | `kickoff remove <name>`, then add it again |
| No notices at all | No route is set, or Slack refused the post | `kickoff doctor --send-test`, then `kickoff.log` |

To let a kickoff start a second time, delete `state/<name>.done` and schedule it again.

## Events

Every change of state is one line of JSON in `events.jsonl`:

```
{"ts": "2027-01-04T14:07:02Z", "name": "fix-export", "event": "started", "runner": "claude", "session": "ab12cd34", "pid": ""}
```

The events are `scheduled`, `removed`, `claimed`, `started`, `launch_failed`, `exited`, `finished`, `blocked`, `notice`, `quiet`, `preflight` and `watch`.

## Metrics

`kickoff metrics` prints Prometheus text. With `metrics_textfile_dir` set in `config`, watch writes `kickoff.prom` there each hour for the node_exporter textfile collector.

| Metric | Meaning |
|---|---|
| `kickoff_state{name,state,profile,runner}` | 1 for each kickoff's current state |
| `kickoff_due_timestamp_seconds{name}` | When it is set to start |
| `kickoff_started_timestamp_seconds{name}` | When its session started |
| `kickoff_ended_timestamp_seconds{name}` | When its session ended |
| `kickoff_watch_last_run_timestamp_seconds` | The heartbeat: when watch last ran |
| `kickoff_notices_total{route,result}` | Notices sent, failed and not sent |

Two alerts worth having: the heartbeat older than two hours, and any kickoff in state `overdue`, `quiet` or `exited`.
