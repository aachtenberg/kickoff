# The Go port of kickoff, one program at a time. Until all of it is ported,
# bin/kickoff stays the shell script and stays the one that is installed; the
# Go core is built into build/, next to links to the programs not yet ported,
# so build/kickoff can be tried as a whole.
.PHONY: build test

build:
	go build -o build/kickoff ./cmd/kickoff
	ln -sf ../bin/kickoff-init ../bin/kickoff-sync ../bin/kickoff-status build/

# The same suite must pass against the shell core and the Go core.
test: build
	go vet ./...
	go test ./...
	tests/run.sh
	KICKOFF_BIN=build/kickoff tests/run.sh
