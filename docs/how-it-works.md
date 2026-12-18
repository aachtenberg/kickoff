# How it works

kickoff is a few small scripts around two things you already have: `cron` and your coding agent's command line. It has no daemon and no interface of its own.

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

## The scripts

| File | What it does |
|---|---|
| `bin/kickoff` | The core: add, run, show, list, remove, notices, the crontab, and starting each agent |
| `bin/kickoff-init` | The setup interview |
| `bin/kickoff-sync` | Reads Plane and Jira and schedules labelled items |
| `bin/kickoff-status` | status, doctor, watch and metrics |
| `skills/kickoff/` and `examples/AGENTS-section.md` | What teaches an agent session to schedule work |
| `container/` | The image, the compose example and a host wrapper |
