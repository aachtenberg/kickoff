# kickoff in a container. What you mount into the container is what a scheduled
# session can reach, and nothing else. Build from the repo root:
#   docker build -f container/Dockerfile -t kickoff .
# (container/compose.example.yml does this for you.)
# The program is built first, in an image that has Go. Only the program goes into
# the image below. No cgo, so it needs nothing of the system it lands on.
FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod files.go ./
COPY cmd/ cmd/
COPY examples/ examples/
COPY skills/ skills/
RUN CGO_ENABLED=0 go build -trimpath -o /kickoff ./cmd/kickoff

FROM debian:12.12-slim

# UID and GID of the user inside. Set them to your own (id -u, id -g) so files
# in a repo you mount keep your ownership.
ARG UID=1000
ARG GID=1000
# Extra Debian packages the sessions need, such as "postgresql-client jq".
ARG EXTRA_PACKAGES=""

# No cron package: Debian's cron daemon must run as root. `kickoff _cron` does
# that job as the plain user (see the comment at the top of cmd/kickoff/scheduler.go).
# hadolint ignore=DL3008
RUN apt-get update \
 && apt-get install -y --no-install-recommends bash ca-certificates curl git python3 tini tzdata ${EXTRA_PACKAGES} \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd -o -g "${GID}" kickoff \
 && useradd -o -m -u "${UID}" -g "${GID}" -s /bin/bash kickoff \
 && mkdir -p /data /home/kickoff/.local/bin \
 && chown -R kickoff:kickoff /data /home/kickoff

COPY --from=build /kickoff /opt/kickoff/bin/kickoff
COPY examples/ /opt/kickoff/examples/
COPY container/crontab container/entrypoint.sh /opt/kickoff/container/
RUN chmod 755 /opt/kickoff/bin/* /opt/kickoff/container/* \
 && ln -s /opt/kickoff/container/crontab /usr/local/bin/crontab

USER kickoff
WORKDIR /home/kickoff
# One volume holds everything that must survive a restart: kickoff's files, the
# crontab, and the agent's own login and session files.
ENV KICKOFF_HOME=/data/kickoffs \
    KICKOFF_CRON_FILE=/data/crontab \
    CLAUDE_CONFIG_DIR=/data/claude \
    PATH=/opt/kickoff/bin:/home/kickoff/.local/bin:/home/kickoff/.opencode/bin:/usr/local/bin:/usr/bin:/bin

# The agent CLI is not part of the image unless you ask for it:
#   --build-arg AGENTS=claude            Claude Code
#   --build-arg AGENTS="claude opencode" both
# Each is the vendor's own install line, run as the plain user. To add one to a
# running container instead:  container/kickoff shell  and paste the line there
# (it is lost when the container is made again, so prefer the build arg).
ARG AGENTS=""
# hadolint ignore=DL4006
RUN set -e; for a in ${AGENTS}; do case "$a" in \
      claude)   curl -fsSL https://claude.ai/install.sh | bash ;; \
      opencode) curl -fsSL https://opencode.ai/install | bash ;; \
      *) echo "unknown agent '$a' (known: claude, opencode)" >&2; exit 1 ;; \
    esac; done

VOLUME /data
# Healthy while the scheduler has looked at the crontab in the last 3 minutes.
HEALTHCHECK --interval=60s --timeout=5s --start-period=90s \
  CMD find /data/cron.heartbeat -mmin -3 2>/dev/null | grep -q . || exit 1
ENTRYPOINT ["tini", "--", "/opt/kickoff/container/entrypoint.sh"]
