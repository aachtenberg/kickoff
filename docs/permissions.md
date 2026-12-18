# Permissions

A scheduled session acts with your account, on your machine, and nobody is watching it. What it may touch is decided in layers. The outer layers are the ones that hold.

![Three layers decide what a scheduled session may touch](img/permissions.svg)

## 1. What the machine allows

Pick where kickoff runs. It has that place's access and no more.

| Where | What a session can reach | Effort |
|---|---|---|
| Your own user, in a plain terminal | Everything you can | None |
| A dedicated user | What you grant that user: its own kubeconfig, database role, git credential | Some |
| [A container](../container/README.md) | Only the mounts, networks and secrets in the compose file | Some |
| A VM | Only what the VM can reach | Most |

Useful grants to make narrow:

- a kubeconfig bound to a role that can read but not delete
- a database role with only the rights the work needs
- a git credential limited to the repos involved
- a tracker token limited to the projects involved

## 2. The agent's own rules

Set these in `profiles/<p>.conf` for one repo, or in `config` for all.

| Setting | What it does |
|---|---|
| `grant_file` | A permissions file in the agent's own format. For Claude Code it is passed as a settings file; for opencode it is set as its config; for Codex and custom runners its path is in `$KICKOFF_GRANT_FILE` |
| `permission_mode` | Claude Code only: the permission mode the session starts in |
| `runner_args` | Extra arguments for the agent's command line |

A `grant_file` that is set but missing stops the start, with a "could not start" notice. It never starts without it.

[`examples/grant-claude.json`](../examples/grant-claude.json) is a starting point and [`examples/grant.md`](../examples/grant.md) explains it for each agent. Without these settings, a session starts with your own default. Do not make "bypass permissions" your default for the sake of this tool.

See what a kickoff will run with:

```
kickoff show <name> --launch
```

## 3. The prompt

The profile says whether the session may merge and what must wait for you. The methodology tells it to stop at a green PR otherwise. That is text in a prompt. It guides a well-behaved session; it does not stop one that goes wrong. Branch protection and layers 1 and 2 do.

## Who can give instructions

- **Your files.** Anyone who can write to `$KICKOFF_HOME` can tell a future session what to do. `kickoff doctor` checks that only you can.
- **Your tracker.** With `kickoff sync`, a labelled item you are assigned becomes a brief. See [Trackers](trackers.md).
- **Secrets.** Webhook addresses and tracker tokens are kept in files at mode 600, never logged, and never put on a command line.
