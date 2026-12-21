package main

import (
	"fmt"
	"regexp"
	"strings"
)

// plan is how one kickoff is started.
type plan struct {
	runner  string
	sname   string   // the session's name
	launch  []string // the command, to which the prompt is added
	grant   string   // the permissions file, or ""
	grantAs string   // how the runner is given it
	err     string   // why it cannot start, or ""
}

// launchPlan works out how <name> is started. runner_args is split on spaces
// and never handed to a shell.
func (k *kickoff) launchPlan(name string) plan {
	profile := k.task(name, "profile")
	p := plan{sname: k.kind(profile) + ": " + name, grantAs: "KICKOFF_GRANT_FILE"}
	p.runner = k.task(name, "runner")
	if p.runner == "" {
		p.runner = k.setting(profile, "runner")
	}
	if p.runner == "" {
		p.runner = "claude"
	}
	p.grant = k.setting(profile, "grant_file")
	extra := strings.FieldsFunc(k.setting(profile, "runner_args"), func(r rune) bool { return r == ' ' || r == '\t' })
	switch p.runner {
	case "claude":
		p.launch, p.grantAs = []string{k.claude, "--bg", "-n", p.sname}, "--settings"
		if mode := k.setting(profile, "permission_mode"); mode != "" {
			p.launch = append(p.launch, "--permission-mode", mode)
		}
		if p.grant != "" {
			p.launch = append(p.launch, "--settings", p.grant)
		}
	case "opencode":
		p.launch, p.grantAs = []string{k.opencode, "run", "--title", p.sname}, "OPENCODE_CONFIG"
	case "codex":
		p.launch = []string{k.codex, "exec"}
	case "custom":
		cmd := k.setting(profile, "runner_cmd")
		if cmd == "" {
			p.err = "runner=custom needs runner_cmd in the config or the profile"
			return p
		}
		p.launch = []string{"bash", "-c", cmd, "kickoff"} // runner_args reach the command as "$@"
	default:
		p.err = "unknown runner '" + p.runner + "' (use claude, opencode, codex or custom)"
		return p
	}
	p.launch = append(p.launch, extra...)
	// A grant that is named but missing stops the launch: starting without it would
	// run the session under permissions the user did not choose.
	if p.grant != "" && !readable(p.grant) {
		p.err = "grant_file cannot be read: " + p.grant
	}
	return p
}

var plainWordRE = regexp.MustCompile(`^[A-Za-z0-9_./:=@+-]+$`)

// shellWord is a word as it could be typed at a shell: quoted when it needs to be.
func shellWord(a string) string {
	if plainWordRE.MatchString(a) {
		return a
	}
	if strings.IndexFunc(a, func(r rune) bool { return r < ' ' || r == 0x7f }) < 0 {
		return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	var b strings.Builder
	b.WriteString("$'")
	for _, r := range a {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\\' || r == '\'':
			b.WriteString(`\` + string(r))
		case r < ' ' || r == 0x7f:
			fmt.Fprintf(&b, `\%03o`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString("'")
	return b.String()
}

// showLaunch prints the command that will start a kickoff and the permissions it is given.
func (k *kickoff) showLaunch(name string) {
	p := k.launchPlan(name)
	if p.err != "" {
		die("%s", p.err)
	}
	line := ""
	for _, a := range p.launch {
		line += shellWord(a) + " "
	}
	fmt.Println("runner:  " + p.runner)
	fmt.Println("in:      " + k.task(name, "repo"))
	if p.runner == "custom" {
		fmt.Println("command: " + line + "< the prompt")
	} else {
		fmt.Println("command: " + line + "<the prompt>")
	}
	if p.grant != "" {
		fmt.Println("grant:   " + p.grant + " (given as " + p.grantAs + ")")
	} else {
		fmt.Println("grant:   none (the runner's own default permissions)")
	}
	if p.runner != "claude" {
		fmt.Println("output:  " + k.path("logs/"+name+".log"))
	}
	fmt.Println("The prompt itself: kickoff show " + name)
}
