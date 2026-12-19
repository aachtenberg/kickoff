# kickoff is one Go program, cmd/kickoff.
BINDIR ?= $(HOME)/.local/bin
.PHONY: build install test

build:
	go build -o build/kickoff ./cmd/kickoff

# Put the program where cron finds it. It is built beside the one that is there
# and moved into place, so a run that is going on keeps the program it started with.
install:
	mkdir -p $(BINDIR)
	go build -o $(BINDIR)/kickoff.new ./cmd/kickoff
	mv -f $(BINDIR)/kickoff.new $(BINDIR)/kickoff

# tests/container.sh is apart: it needs Docker and takes about three minutes.
test: build
	go vet ./...
	go test ./...
	tests/run.sh
	tests/init.sh
	tests/sync.sh
	tests/status.sh
