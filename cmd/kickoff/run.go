package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var sessionIDRE = regexp.MustCompile(`\b[0-9a-f]{8}\b`)

// oneLine is a command's output as one short line for the log and a notice.
func oneLine(s string) string {
	r := []rune(strings.TrimSpace(strings.ReplaceAll(s, "\n", " ")))
	if len(r) > 200 {
		r = r[:200]
	}
	return string(r)
}

// noStart is a start that did not happen: say so, and give the claim back so
// tomorrow's run tries again.
func (k *kickoff) noStart(name, profile, what, body string) {
	os.Remove(k.path("state/" + name + ".done"))
	k.log("%s: %s", name, what)
	k.event(name, "launch_failed", "error", what)
	k.sendNotice(profile, k.kind(profile)+" could not start: "+k.label(name), body+" It will try again tomorrow. Log: "+k.path("kickoff.log"), "4")
	os.Exit(1)
}

func (k *kickoff) cmdRun(argv []string) {
	dry, force, name := false, false, ""
	for _, a := range argv {
		switch a {
		case "--dry-run":
			dry = true
		case "--force":
			force = true
		default:
			name = a
		}
	}
	if name == "" {
		die("usage: kickoff run <name> [--dry-run] [--force]")
	}
	if !k.hasTask(name) {
		k.log("%s: run called but no such kickoff", name)
		if dry {
			fmt.Println("no such kickoff")
		}
		os.Exit(1)
	}
	date, repo, profile := k.task(name, "date"), k.task(name, "repo"), k.task(name, "profile")
	k.evName = name
	done := k.path("state/" + name + ".done")
	if !force && k.today < date {
		if dry {
			fmt.Printf("nothing to do: not before %s (today is %s)\n", date, k.today)
		}
		return
	}
	if exists(done) {
		if dry {
			started, _ := os.ReadFile(done)
			fmt.Printf("nothing to do: already started %s\n", strings.TrimRight(string(started), "\n"))
		}
		return
	}
	if !readable(k.path("tasks/" + name + ".md")) {
		k.log("%s: brief missing", name)
		os.Exit(1)
	}
	p := k.launchPlan(name)
	if dry {
		if p.err != "" {
			fmt.Println("would not start: " + p.err)
			os.Exit(1)
		}
		with := ""
		if p.runner != "claude" {
			with = ", runner " + p.runner
		}
		fmt.Printf("would start now in %s: session \"%s\", prompt of %d bytes%s\n", repo, p.sname, len(k.compose(name)), with)
		return
	}

	// Claim the run before starting anything, so two cron ticks cannot both launch.
	os.MkdirAll(k.path("state"), 0o777)
	claim, err := os.OpenFile(done, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return
	}
	claim.WriteString(now() + "\n")
	claim.Close()
	// What an earlier start left behind is not about this one.
	os.Remove(k.path("state/" + name + ".ended"))
	os.Remove(k.path("state/" + name + ".pid"))
	k.event(name, "claimed")
	os.Setenv("PATH", k.home+"/.local/bin:/usr/local/bin:"+os.Getenv("PATH"))
	if os.Chdir(repo) != nil {
		k.noStart(name, profile, "repo missing: "+repo+" (will retry tomorrow)", "The repo is missing at "+repo+" on "+hostname()+".")
	}
	os.Setenv("PWD", repo)
	if p.err != "" {
		k.noStart(name, profile, "cannot start, will retry tomorrow: "+p.err, "On "+hostname()+": "+p.err+".")
	}
	if k.task(name, "report") == "yes" {
		os.MkdirAll(k.path("reports"), 0o777)
	}
	if p.runner == "claude" {
		k.startClaude(name, profile, repo, p)
	} else {
		k.startSupervised(name, profile, p)
	}
	k.cronRemove("run " + name)
}

// startClaude starts a Claude Code background session, which looks after itself.
func (k *kickoff) startClaude(name, profile, repo string, p plan) {
	var out bytes.Buffer
	cmd := exec.Command(p.launch[0], append(p.launch[1:], k.promptArg(name))...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, &out, &out
	if err := cmd.Run(); err != nil {
		said := oneLine(out.String())
		if said == "" {
			said = oneLine(startError(err))
		}
		k.noStart(name, profile, "launch failed, will retry tomorrow: "+said, "claude --bg failed on "+hostname()+": "+said+".")
	}
	k.log("%s: started: %s", name, oneLine(out.String()))
	id := sessionIDRE.FindString(out.String())
	k.event(name, "started", "runner", "claude", "session", id, "pid", "")
	session, attach := "", "<id from claude agents>"
	if id != "" {
		session, attach = " ("+id+")", id
	}
	k.sendNotice(profile, k.kind(profile)+" started: "+k.label(name), "A background Claude Code session"+session+" has started on "+hostname()+" in "+repo+". Follow it in the Claude app, or with: claude attach "+attach+". It will send another notice when it finishes or needs you.", "3")
}

// startSupervised starts a runner that does not put itself in the background:
// detached, in a session of its own, so it outlives cron's job. The supervisor
// writes the pid file once the runner is going, and sends the "started" notice.
func (k *kickoff) startSupervised(name, profile string, p plan) {
	if _, err := exec.LookPath(p.launch[0]); err != nil {
		k.noStart(name, profile, "cannot start, will retry tomorrow: "+p.launch[0]+" not found", "The command '"+p.launch[0]+"' was not found on "+hostname()+".")
	}
	logPath, pidPath := k.path("logs/"+name+".log"), k.path("state/"+name+".pid")
	os.MkdirAll(k.path("logs"), 0o777)
	out, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|os.O_APPEND, 0o600)
	if err == nil {
		cmd := exec.Command(k.self, "_supervise", name)
		cmd.Stdout, cmd.Stderr = out, out
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		err = cmd.Start()
		out.Close()
		if err == nil {
			cmd.Process.Release()
			for i := 0; i < 100 && !notEmpty(pidPath); i++ {
				time.Sleep(100 * time.Millisecond)
			}
		}
	}
	if !notEmpty(pidPath) {
		k.noStart(name, profile, "the "+p.runner+" run did not start, will retry tomorrow (see "+logPath+")", "The "+p.runner+" run did not start on "+hostname()+". See "+logPath+".")
	}
}

// startError says why a command did not run, without the names of system calls.
func startError(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Path + ": " + pe.Err.Error()
	}
	return err.Error()
}

// exitCode is the code a shell would report: 128 plus the signal for a runner
// that was killed.
func exitCode(st *os.ProcessState) int {
	if ws, ok := st.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return st.ExitCode()
}

// tailOf is the last n bytes of a file as one line.
func tailOf(path string, n int) string {
	data, _ := os.ReadFile(path)
	if len(data) > n {
		data = data[len(data)-n:]
	}
	return strings.ReplaceAll(strings.ToValidUTF8(string(data), ""), "\n", " ")
}

// cmdSupervise is the long-lived parent of a runner that does not put itself in
// the background. cron's `kickoff run` starts this detached and leaves; this
// stays until the runner ends.
func (k *kickoff) cmdSupervise(argv []string) {
	if len(argv) != 1 {
		die("usage: kickoff _supervise <name> (kickoff run calls this)")
	}
	name := argv[0]
	k.needTask(name)
	profile, repo := k.task(name, "profile"), k.task(name, "repo")
	k.evName = name
	p := k.launchPlan(name)
	if p.err != "" {
		die("%s", p.err)
	}
	if p.runner == "claude" {
		die("claude puts itself in the background; it is not supervised")
	}
	// Closing the terminal or ending cron's job must not end the run. The runner
	// inherits this.
	signal.Ignore(syscall.SIGHUP)
	if os.Chdir(repo) != nil {
		die("repo missing: %s", repo)
	}
	os.Setenv("PWD", repo)
	// The prompt is kept in a file: runner=custom reads it, and it records what was said.
	prompt := k.promptArg(name)
	logPath, promptPath := k.path("logs/"+name+".log"), k.path("state/"+name+".prompt")
	ended := k.path("state/" + name + ".ended")
	os.MkdirAll(k.path("logs"), 0o777)
	os.MkdirAll(k.path("state"), 0o777)
	if err := os.WriteFile(promptPath, []byte(prompt+"\n"), 0o600); err != nil {
		die("cannot write %s: %v", promptPath, err)
	}
	os.Setenv("KICKOFF_PROMPT_FILE", promptPath)
	if p.grant != "" {
		os.Setenv(p.grantAs, p.grant)
	}
	out, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o666)
	if err != nil {
		die("cannot write %s: %v", logPath, err)
	}
	var cmd *exec.Cmd
	if p.runner == "custom" {
		in, err := os.Open(promptPath)
		if err != nil {
			die("cannot read %s: %v", promptPath, err)
		}
		cmd = exec.Command(p.launch[0], p.launch[1:]...)
		cmd.Stdin = in
	} else {
		cmd = exec.Command(p.launch[0], append(p.launch[1:], prompt)...)
	}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		die("cannot start the %s run: %s", p.runner, startError(err))
	}
	pid := strconv.Itoa(cmd.Process.Pid)
	os.WriteFile(k.path("state/"+name+".pid"), []byte(pid+"\n"), 0o666)
	k.log("%s: started: %s, pid %s", name, p.runner, pid)
	k.event(name, "started", "runner", p.runner, "session", "", "pid", pid)
	k.sendNotice(profile, k.kind(profile)+" started: "+k.label(name), "A background "+p.runner+" run (pid "+pid+") has started on "+hostname()+" in "+repo+". Its output goes to "+logPath+". It will send another notice when it finishes or needs you.", "3")
	cmd.Wait()
	rc := strconv.Itoa(exitCode(cmd.ProcessState))
	if exists(ended) {
		k.log("%s: %s exited (%s) after its closing notice", name, p.runner, rc)
		return
	}
	os.WriteFile(ended, []byte(now()+" exited:"+rc+"\n"), 0o666)
	k.log("%s: %s exited (%s) without a closing notice", name, p.runner, rc)
	k.event(name, "exited", "rc", rc)
	prio := "4"
	if rc == "0" {
		prio = "3"
	}
	k.sendNotice(profile, k.kind(profile)+" ended without a report: "+k.label(name), "The "+p.runner+" run on "+hostname()+" in "+repo+" exited with code "+rc+" and sent no closing notice. Read its output: "+logPath+". It ends: "+tailOf(logPath, 300), prio)
}
