# How it works

kickoff is one small program around two things you already have: `cron` and your coding agent's command line. It has no daemon and no interface of its own.

## The parts

![The parts of kickoff: three ways in, one local run, notices out](img/parts.svg)

- **Three ways in, one thing stored.** However work is scheduled, the result is a brief, a date and a few options in `$KICKOFF_HOME`, plus one line in your crontab.
- **The run is local.** The agent starts as an ordinary process on the machine where kickoff is installed, so it reaches whatever that machine reaches.
- **Notices come from two places.** kickoff itself sends "started" and "could not start". The session sends "finished" or "needs you". `kickoff watch` covers the gap when a session never reports.

## The life of one kickoff

![The states of one kickoff](img/lifecycle.svg)

`kickoff status` shows these states. `exited` only happens for runners kickoff supervises itself (opencode, Codex, custom); a Claude Code background session is managed by Claude, so a silent end there shows up as `quiet`.

## What happens on the date

![What happens when cron runs a kickoff](img/on-the-date.svg)

The claim is made before anything starts, so two cron runs at the same moment start one session, and a started kickoff never starts twice.

## What the session is told

![The prompt a scheduled session gets, top to bottom](img/prompt.svg)

`kickoff show <name>` prints exactly this text. `kickoff show <name> --launch` prints the command line and the permissions instead.

The brief is the part that matters most. The session that runs weeks later knows nothing about the conversation in which the work was put off, so the brief has to carry it: what to read first, what to build or check, what "done" means, and any number measured today that the later run should compare against.

## Where things live

Everything of yours is in `$KICKOFF_HOME` (default `~/.local/share/kickoffs`), never in the clone.

```
config                  notices, and defaults for every repo        written by kickoff init
methodology.md          how you work anywhere                       written by kickoff init
profiles/<p>.md, .conf  one pair per repo                           written by kickoff init
tasks/<name>.md, .conf  the brief and its options                   written by kickoff add or sync
state/                  what has started, ended, gone quiet         written by kickoff run and watch
logs/, reports/         output of non-Claude runs; long reports     written during the run
events.jsonl            every change of state                       appended as things happen
```

## The program

kickoff is one Go program with no dependencies outside Go's standard library.

| File | What it does |
|---|---|
| `cmd/kickoff/` | The program. `add.go` and `run.go` schedule and start a kickoff; `notice.go` sends notices; `cron.go` edits the crontab |
| `cmd/kickoff/status.go`, `doctor.go`, `watch.go`, `metrics.go` | status, doctor, watch and metrics |
| `cmd/kickoff/sync.go`, `tracker.go`, `text.go` | Reads Plane and Jira and schedules labelled items |
| `cmd/kickoff/init.go` | The setup interview |
| `files.go`, `skills/kickoff/` and `examples/` | What teaches an agent session to schedule work, and the methodology. `kickoff init` hands these out; they are built into the program |
| `container/` | The image, the compose example and a host wrapper. Its scheduler is `kickoff _cron` (`cmd/kickoff/scheduler.go`) |
