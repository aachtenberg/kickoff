# Trackers

There are two different jobs here, and only one of them needs setting up.

- **Reading and updating a ticket during the work** is done by the agent session with its own tools, such as a Plane or Jira connector or the `gh` command. kickoff is not involved. The repo profile has a line saying which tracker the repo uses and what "In Progress" and "Done" mean there. See [`examples/profile-trackers.md`](../examples/profile-trackers.md).
- **Scheduling from a ticket** is `kickoff sync`, described below. It supports Plane and Jira.

## Set it up

`kickoff init` asks for these when you choose Plane or Jira. They end up in `profiles/<p>.conf`:

| Setting | Plane | Jira |
|---|---|---|
| `tracker` | `plane` | `jira` |
| `tracker_url` | Your Plane address, or leave the default for Plane cloud | `https://<site>.atlassian.net`, or your own server |
| `tracker_token_file` | A file holding an API token, mode 600 | The same |
| `tracker_user` | Your account email | Your account email |
| `tracker_label` | Default `kickoff` | Default `kickoff` |
| Project | `plane_workspace` and `plane_project` | `jira_project` |

`kickoff cron-install sync` adds the hourly line; `init` offers to do it.

## What sync picks up

![Which tracker items kickoff sync schedules](img/sync.svg)

- The name comes from the item's identifier: `WEB-45` becomes `web-45`.
- The brief holds the identifier, title, link and start date, then the description as clearly marked quoted text. It tells the session to read the ticket itself first, and to stop if the work is already done.
- An item whose start date has already passed is scheduled and starts at its next daily run.
- A known item whose date changed, or which lost its label, is reported with the command to act. Nothing is changed silently. `kickoff sync --reschedule <name>` moves one.

Try it without changing anything:

```
kickoff sync --dry-run
```

## Trust

Ticket text becomes instructions carried out with your authority.

- sync refuses to run a profile that has no `tracker_user`.
- It only takes items you created or are assigned.
- Anyone who can assign you an item and add the label can still start work. Use the label only in trackers whose members you trust, and set [permissions](permissions.md) for the repo.

## Not yet tried for real

`kickoff sync` has been tested against local stand-ins for both trackers, not against a live Plane or Jira. Run `kickoff sync --dry-run` first and check that the items it lists are the ones you expect.
