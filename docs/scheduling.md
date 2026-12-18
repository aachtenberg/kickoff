# Scheduling work

There are three ways to schedule work. All of them end in the same thing: one crontab line, and one session on the date.

## From a session

This is the main way. When work is put off to a date, say so:

> Schedule this for 4 January.
>
> Check the table size again in three weeks and tell me how much it grew.

The agent knows what to do because `kickoff init` installed a skill (Claude Code) or a section in `AGENTS.md` (opencode, Codex). It will:

1. Offer in one line, and wait for your yes.
2. Write a brief that stands alone, because the later session has none of this conversation.
3. Measure any baseline now, and write the number, the date and the exact command into the brief.
4. Run `kickoff add`, then tell you the date, where notices will arrive and how to cancel.
5. If the work has a ticket, note the kickoff on the ticket with its own tracker tools.

## From a ticket

See [Trackers](trackers.md). In short: give a Plane or Jira item the `kickoff` label and a start date, and `kickoff sync` schedules it within the hour.

## By hand

```
kickoff add <name> <date> [<repo-dir>] <brief.md> [options]
```

| Part | Meaning |
|---|---|
| `<name>` | Lower-case letters, digits, dot, dash or underscore |
| `<date>` | `YYYY-MM-DD`, or `+3d`, or `+2w` |
| `<repo-dir>` | Left out, it is the current directory |
| `--at HH:MM` | The machine's clock. Default 09:07 |
| `--profile P` | Left out, the profile that names this repo is used |
| `--ticket TEXT` | A ticket id or link, added to the prompt |
| `--label TEXT` | What notices call this kickoff |
| `--runner R` | `claude`, `opencode`, `codex` or `custom`, for this kickoff only |
| `--no-methodology` | Leave the ticket, branch and PR steps out of the prompt |
| `--report` | Ask for a full report in a file; its start goes in the "finished" notice |

## Two kinds of work

**Ship a change.** The default. The methodology takes the session through ticket, branch, PR, review, and merge if the profile allows it.

```
kickoff add fix-export 2027-01-04 brief.md --ticket "#123"
```

**Check and report.** Nothing to merge; the result is what you read.

```
kickoff add table-growth +3w brief.md --no-methodology --report
```

[`examples/brief.md`](../examples/brief.md) and [`examples/brief-report.md`](../examples/brief-report.md) are a brief of each kind.

## Before the date

```
kickoff show fix-export            # the whole prompt
kickoff show fix-export --launch   # the command and the permissions
kickoff run fix-export --dry-run   # what cron would do right now
kickoff doctor fix-export          # can it start?
```

## Changing your mind

```
kickoff remove fix-export
```

The brief and its files are kept under `removed/`. To move a kickoff, remove it and add it again with the new date.
