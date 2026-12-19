# kickoff in Go: one program, cmd/kickoff, built into build/. The scripts in
# bin/ are the same thing in shell and Python; they stay as they are, and stay
# what is installed, until the switch is made. Every suite must pass against
# the scripts and against the Go program.
.PHONY: build test

build:
	go build -o build/kickoff ./cmd/kickoff
	rm -f build/kickoff-init build/kickoff-status build/kickoff-sync

test: build
	go vet ./...
	go test ./...
	tests/run.sh
	tests/status.sh
	tests/sync.sh
	tests/init.sh
	KICKOFF_BIN=build/kickoff tests/run.sh
	KICKOFF_BIN=build/kickoff tests/status.sh
	KICKOFF_BIN=build/kickoff tests/sync.sh
	KICKOFF_BIN=build/kickoff tests/init.sh
