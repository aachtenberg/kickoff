# What a scheduled session may do

A kickoff session runs as you, with nobody watching. Three settings say what it may do. Put them in `config`, or in `profiles/<p>.conf` for one repo.

| Setting | What it is |
|---|---|
| `grant_file` | A permissions file in the agent's own format. kickoff hands it to the agent and does not read it |
| `permission_mode` | Claude Code only. Passed as `--permission-mode` |
| `runner_args` | Extra arguments added to the agent's launch command |

With none of them set, the session starts the way your agent starts by default.

`kickoff show <name> --launch` prints the launch command, the runner and the grant for one kickoff. Read it before the date.

## The stronger limit

A grant file is a list of patterns that the agent checks against its own commands. It is useful, and it is not a wall. A command can be written in a way no pattern expects.

The stronger limit is what the OS user or the container can reach. If the session must not delete things in the cluster, run it with a kubeconfig whose role cannot delete. If it must not change the database, give it a role that can only read. If it must not see a directory, do not mount it. Set that first, then use the grant file to keep an honest session on track.

## Claude Code (`runner=claude`)

```
runner=claude
grant_file=~/.local/share/kickoffs/grant-claude.json
permission_mode=dontAsk
```

- `grant_file` is passed as `--settings <file>`. It is a Claude Code settings file. [`grant-claude.json`](grant-claude.json) is a sample: git, `gh` and the test runners are allowed; changes to the cluster, database clients and force pushes are denied. Copy it out of the clone and edit it for your repo.
- `permission_mode=dontAsk` fits a session nobody is watching: what the allow list names runs, everything else is refused, and nothing waits for an answer. The modes are `manual`, `acceptEdits`, `plan`, `auto`, `dontAsk` and `bypassPermissions`. Do not use `bypassPermissions` on a machine that can reach anything you care about.
- A deny rule wins over an allow rule. The file is added to your own Claude Code settings, so denies in your user settings still hold.
- The sample allows `kickoff finished` and `kickoff blocked`, so the session can send its closing notice. Keep those lines.
- The sample denies `psql`. A report job that reads a database needs its own grant with that command allowed, and a database role that can only read.
- The sample denies edits to kickoff's own `config`, `profiles/` and `tasks/`. If you set `KICKOFF_HOME`, change those paths to match.

## opencode (`runner=opencode`)

```
runner=opencode
grant_file=~/.local/share/kickoffs/grant-opencode.json
```

- `grant_file` is exported as `OPENCODE_CONFIG`. It is an opencode config file. Its `permission` section sets `allow` or `deny` for edits and for bash command patterns:

```
{
  "$schema": "https://opencode.ai/config.json",
  "permission": {
    "edit": "allow",
    "bash": {
      "*": "deny",
      "git *": "allow",
      "gh pr *": "allow",
      "npm test*": "allow",
      "kubectl get *": "allow"
    }
  }
}
```

- Use `allow` and `deny`. Nobody is there to answer `ask`.
- `runner_args` goes to `opencode run`, for example `runner_args=--model anthropic/claude-sonnet-4-5`. `opencode run --auto` approves everything that is not denied; leave it out unless the OS user or container is the limit you trust.

## Codex (`runner=codex`)

```
runner=codex
runner_args=--sandbox workspace-write
```

- Codex is limited by its sandbox, which you choose with `runner_args`. `--sandbox read-only` suits a check that changes nothing. `--sandbox workspace-write` lets it change files in the repo. `--sandbox danger-full-access` removes the sandbox.
- A job that must reach the network or the cluster may not work inside the sandbox. Then the OS user or a container has to be the limit.
- `grant_file` is exported as `KICKOFF_GRANT_FILE` and Codex does not read it. To keep a set of Codex settings for kickoffs, make a profile in `~/.codex/config.toml` and use `runner_args=--profile kickoff`.

## Custom (`runner=custom`)

```
runner=custom
runner_cmd=my-agent --prompt-file "$KICKOFF_PROMPT_FILE"
```

- `runner_cmd` runs with `bash -c` in the repo. The prompt is on standard input, and its file path is in `$KICKOFF_PROMPT_FILE`.
- `grant_file` is exported as `KICKOFF_GRANT_FILE`. Your command decides what to do with it.

## Notes

- `runner_args` is split on spaces and is not run through a shell. An argument that holds a space cannot be given this way.
- A profile's value overrides the one in `config`. One kickoff can use another runner with `kickoff add ... --runner <r>`.
- These files are instructions carried out with your authority. Keep `$KICKOFF_HOME` and your grant files writable by you alone.
