# The Go port of kickoff, one program at a time. Until all of it is ported,
# the scripts in bin/ stay as they are and stay what is installed; the Go
# kickoff is built into build/, next to links to the programs not yet ported,
# so build/kickoff can be tried as a whole.
.PHONY: build test

build:
	go build -o build/kickoff ./cmd/kickoff
	ln -sf ../bin/kickoff-init build/
	rm -f build/kickoff-status build/kickoff-sync

# What is ported so far: bin/kickoff, bin/kickoff-status and bin/kickoff-sync.
# Their suites must pass against the scripts and against the Go program.
test: build
	go vet ./...
	go test ./...
	tests/run.sh
	tests/status.sh
	tests/sync.sh
	KICKOFF_BIN=build/kickoff tests/run.sh
	KICKOFF_BIN=build/kickoff tests/status.sh
	KICKOFF_BIN=build/kickoff tests/sync.sh
