# kickoff in a container

kickoff runs wherever it is installed and can reach what that place can reach. In a plain terminal that is everything you can reach. In a container it is only what you mount in: one repo, one kubeconfig, one set of database credentials, one share. The compose file is the grant, and you can read it in a minute.

Use this beside the plain install or in place of it. The commands are the same.

## Three steps

1. Copy the example and change the lines marked `CHANGE` (your user id, your time zone, your repo).

   ```
   cd container
   cp compose.example.yml compose.yml
   ```

2. Build and start it. It stays up and comes back after a reboot.

   ```
   docker compose up -d --build
   ```

3. Use kickoff from the host as usual, through the wrapper.

   ```
   ./kickoff add fix-export 2027-01-04 ~/repos/my-app brief.md --at 09:07
   ./kickoff list
   ./kickoff show fix-export
   ```

   Link it onto your PATH if you like: `ln -s "$PWD/kickoff" ~/.local/bin/kickoff-box`.

The wrapper copies the brief in for you. The repo is mounted at the same path inside as outside, so the paths you type are right in both places.

Before the first real kickoff, log the agent in (next part) and set up notices. Your settings live on the volume, in `/data/kickoffs`:

```
./kickoff shell
mkdir -p /data/kickoffs/profiles
cp /opt/kickoff/examples/config /data/kickoffs/config
cp /opt/kickoff/examples/methodology.md /data/kickoffs/methodology.md
```

Edit the copies. In `config`, point `slack_webhook_file` at a file under `/data/kickoffs`.

## The agent's login

The image holds no login. A session can only start if the agent is logged in inside the container. There are three ways. **None of them has been tested here with a real login**; the tests use a stand-in for `claude`. Try one with `./kickoff shell` and `claude -p "say hello"` before you rely on it.

- **A long-lived token in an env file.** For Claude Code, run `claude setup-token` on your own machine and put the token in `container/agent.env`:

  ```
  CLAUDE_CODE_OAUTH_TOKEN=...
  ```

  Then `chmod 600 agent.env`, and turn on the `env_file` lines in `compose.yml`. Other agents read their own variable (for example `ANTHROPIC_API_KEY` or `OPENAI_API_KEY`); put that in the same file. Never put a token in `compose.yml` itself. `compose.yml`, `agent.env` and `db.env` in this directory are for you alone: do not commit them.

- **Log in once inside.** `./kickoff shell`, start `claude`, and log in as it asks. The login is kept in `/data/claude` on the volume, so it is still there after a restart.

- **Mount a credentials directory.** Add a line such as `- ~/.claude-kickoff:/data/claude` under `volumes`, with a directory that holds a login made for this purpose. Do not mount your everyday `~/.claude`: a session could then read all your other sessions.

A token in an env file can be read by anyone who can run `docker inspect` on the machine, and by every session in the container. That is the same reach a session has in a plain terminal, but know it.

## What the grant is

A scheduled session can read and change exactly this:

| It can reach | Because of |
|---|---|
| The repos you mounted | the `volumes` lines |
| The cluster, as far as the role allows | the kubeconfig you mounted, if any |
| The database, as far as the role allows | the variables in `db.env`, if any |
| The shares you mounted | the `volumes` lines |
| The network the host can reach | Docker's default network. It is not cut off from the internet or your LAN |
| kickoff's own files and crontab, and the agent's login | the `kickoff-data` volume |

It cannot reach your home directory, your other repos, your SSH keys, your own kubeconfig or the Docker daemon, because none of them is mounted. It runs as a plain user with every Linux capability dropped and no way to become root.

Two things the container does not do for you:

- **The agent's own permission mode still applies.** The container limits what a session can touch. The agent's settings limit what it does without asking. With nobody at the keyboard, a session that stops to ask just waits. Set the permission mode and the allowed commands on purpose; the smaller grant here is what makes a looser mode reasonable.
- **A credential is as wide as its role.** A read-only mount cannot be written to, but a kubeconfig or a database password lets a session do whatever that role may do. Make a role for this.

## Tools the sessions need

The image has bash, curl, git and python3. Add Debian packages with the `EXTRA_PACKAGES` build arg in `compose.yml` (for example `postgresql-client jq`). For anything else, such as `kubectl`, add a `RUN` line to the `Dockerfile` or mount the binary read-only:

```
- /usr/local/bin/kubectl:/usr/local/bin/kubectl:ro
```

The agent itself comes from the `AGENTS` build arg: `claude`, `opencode`, both, or empty. Each runs the vendor's own install line. Rebuild to update: `docker compose build --no-cache && docker compose up -d`.

## How it works inside

- The container runs as the user `kickoff`, never root. Debian's cron needs root, so the container has its own small scheduler, `kickoff _cron`. Once a minute it reads `/data/crontab` and starts the lines that are due. `crontab -l` and `crontab -` inside work on that file, so kickoff is unchanged.
- It is long-lived on purpose. A `claude --bg` session lives in a background process. If the container stopped after the launch, the session would stop with it.
- One volume, `/data`, holds what must last: `kickoffs/` (kickoff's files), `crontab`, `claude/` (the agent's login and sessions), `cron.log` and `cron.heartbeat`.

## Watching it

```
docker compose ps                  # "healthy" means the scheduler looked at the crontab in the last 3 minutes
docker compose logs -f             # what the scheduler started, and when
./kickoff list                     # what is waiting and what has started
./kickoff shell                    # then: claude agents, claude attach <id>, tail /data/kickoffs/kickoff.log
```

## Limits

- **Stopping the container stops its sessions.** `docker compose down`, a rebuild or a reboot ends any session that is still working. Schedules and files survive; a running session does not come back by itself.
- **A minute missed while the container is down is not made up.** A kickoff whose time passed starts the next day at its time, as kickoff does on a machine that was off.
- **The clock is the container's.** `--at` is read in the `TZ` you set in `compose.yml`.
- **The scheduler is not all of cron.** It knows the five time fields, lists, ranges, steps and names. It skips `@reboot` and the like, and says so in the log.
- **Following a session from the Claude app on another machine is not tested here.** Inside, `claude agents` and `claude attach` are the sure way.
- **Paths must be the same inside and outside** for the wrapper's repo argument to mean the same thing. That is why the example mounts the repo at its own path.
- **The agent installs are the vendors' scripts.** They are fetched when the image is built and are not pinned to a version.

## Test

```
tests/container.sh
```

It builds the image, runs `tests/run.sh` inside it, schedules a kickoff for the next minute with a stand-in for `claude`, waits for the container's scheduler to start it, and checks that the schedule is still there after the container is made again. It removes what it made. Without docker it says so and passes.
