// Package kickoff holds the files `kickoff init` hands out: the methodology,
// the skill for Claude Code, and the section for AGENTS.md. They are built
// into the program, so one file is all of kickoff.
//
// The program itself is in cmd/kickoff.
package kickoff

import "embed"

// Files is examples/methodology.md, examples/AGENTS-section.md and skills/kickoff.
//
//go:embed examples/methodology.md examples/AGENTS-section.md skills/kickoff
var Files embed.FS
