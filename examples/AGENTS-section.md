<!-- kickoff:agents-section -->
## Scheduling work for later (kickoff)

kickoff starts one agent session by itself on or after a date, from cron on this machine. Use it when work is put off to a date, or the user says "schedule this", "do this on <date>" or "check back in N weeks".

1. Offer in one line and wait for a yes. Agree the date, what the session may do, and what must wait for the user.
2. Check the setup: `kickoff status`. If it reports a problem, or no file in `${KICKOFF_HOME:-~/.local/share/kickoffs}/profiles/*.conf` has `repo=` set to this repo, tell the user and run `kickoff init --yes` in the repo.
3. Write a brief to a file. The future session has none of this conversation. Put in it: what this is and why it waited; what to read first (full URLs and paths); numbered steps with exact commands; what done means; what waits for the user. For a comparison, measure the baseline now and write the number, today's date and the exact command into the brief. No secrets.
4. Schedule it from the repo root:
   - a change to ship: `kickoff add <name> <date> <brief.md>`
   - a check and a report: add `--no-methodology --report`
   - tracked work: add `--ticket <id or URL> --label <id>`
   - `<date>` is `YYYY-MM-DD`, `+Nd` or `+Nw`. `--at HH:MM` sets the time (default 09:07, this machine's clock).
5. Run `kickoff show <name>` and read it. It is exactly what the session will be told.
6. Tell the user the name, the date, where notices arrive (Slack, ntfy or `kickoff.log`, as set in `config` or the profile's conf), and that `kickoff remove <name>` cancels it.
7. If there is a ticket, comment on it with your own tracker tools: the kickoff's name, the date and how to cancel. `kickoff add` does not write to the tracker.

The brief is carried out with the user's authority and nobody is watching. Keep it to what the user agreed in this session. Do not grant merges, deploys, deletes or migrations unless they said so. Do not change `permission_mode`, `grant_file` or `runner_args` yourself.

Example:

```
kickoff add readings-growth +3w /tmp/kickoff-readings-growth.md --no-methodology --report
kickoff show readings-growth
```
