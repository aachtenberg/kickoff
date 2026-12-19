// kickoff: start a coding-agent session by itself, once, on or after a date,
// and say so when it starts and when it ends.
//
// cron calls `kickoff run <name>` every day. Before the date that does nothing.
// On or after it, it starts one session in the task's repo with a prompt put
// together from the task's brief, the repo's profile and the shared
// methodology, sends a notice, and takes its own line out of the crontab.
// A launch that fails is tried again the next day.
//
// The session is the agent you already use. `claude --bg` looks after itself.
// opencode, codex and a command of your own do not, so those run detached under
// `kickoff _supervise`, which keeps their output and says so when they end.
//
// Everything personal lives in $KICKOFF_HOME (default ~/.local/share/kickoffs):
//
//	config                 key=value: slack_webhook_file, ntfy_url, ntfy_topic,
//	                       runner, runner_cmd, runner_args, permission_mode, grant_file
//	methodology.md         how to work; added to every prompt
//	profiles/<p>.md        what is true of one repo; added to its prompts
//	profiles/<p>.conf      key=value overrides of config, plus title_prefix and repo
//	tasks/<name>.md        the brief
//	tasks/<name>.conf      date, at, repo, profile, label, created, and when set:
//	                       methodology, runner, report, ticket
//	state/<name>.done      written when the session has started
//	state/<name>.ended     how it ended: finished, blocked or exited:<code>
//	state/<name>.pid, state/<name>.prompt, logs/<name>.log     a supervised run
//	reports/<name>.md      the long report of a kickoff added with --report
//	events.jsonl           one JSON line for everything that happens
//	kickoff.log
package main

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

// kickoff holds what the environment decides once, at the start.
type kickoff struct {
	self      string // this program's real path; it goes into crontab lines and prompts
	home      string // $HOME
	kh        string // $KICKOFF_HOME
	defaultKH string
	claude    string
	opencode  string
	codex     string
	crontab   string
	today     string // YYYY-MM-DD on this machine's clock
	evName    string // the kickoff a notice is about, for its line in events.jsonl

	// What status, doctor, watch and metrics take as now, in seconds since
	// 1970, and the day that is here.
	clock    float64
	clockDay string
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

func die(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "kickoff: "+format+"\n", a...)
	os.Exit(1)
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

// envOr is the value of a variable, or def when it is unset or empty.
func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func newKickoff() *kickoff {
	home := os.Getenv("HOME")
	if home == "" {
		if u, err := user.Current(); err == nil {
			home = u.HomeDir
		}
	}
	self, err := os.Executable()
	if err != nil {
		self = os.Args[0]
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	def := home + "/.local/share/kickoffs"
	clock := float64(time.Now().UnixNano()) / 1e9
	if t := timeIn(os.Getenv("KICKOFF_NOW")); t != nil {
		clock = *t
	}
	return &kickoff{
		clock:     clock,
		clockDay:  envOr("KICKOFF_TODAY", whole(clock).Format(day)),
		self:      self,
		home:      home,
		kh:        envOr("KICKOFF_HOME", def),
		defaultKH: def,
		claude:    envOr("KICKOFF_CLAUDE", "claude"),
		opencode:  envOr("KICKOFF_OPENCODE", "opencode"),
		codex:     envOr("KICKOFF_CODEX", "codex"),
		crontab:   envOr("KICKOFF_CRONTAB", "crontab"),
		today:     envOr("KICKOFF_TODAY", time.Now().Format("2006-01-02")),
	}
}

// init and sync are separate programs next to this one.
func (k *kickoff) sibling(program string, args []string) {
	exe := filepath.Dir(k.self) + "/" + program
	if st, err := os.Stat(exe); err != nil || st.IsDir() || syscall.Access(exe, 1) != nil {
		die("this part of kickoff is not installed: %s is missing. Update your copy of kickoff and try again.", exe)
	}
	os.Setenv("KICKOFF_HOME", k.kh)
	os.Setenv("KICKOFF_SELF", k.self)
	err := syscall.Exec(exe, append([]string{exe}, args...), os.Environ())
	die("cannot run %s: %v", exe, err)
}

const usage = `kickoff: start a coding-agent session by itself, once, on or after a date.

  kickoff init                    Set up, by answering a few questions.
  kickoff add <name> <date> [<repo-dir>] <brief.md> [options]
        Schedule it. Adds one line to your crontab.
        <date>            YYYY-MM-DD, or +3d (three days from today), or +2w (two weeks)
        <repo-dir>        left out: the directory you are in
        --at HH:MM        this machine's clock (default 09:07)
        --profile P       left out: the profile whose conf has repo=<this repo>
        --label TEXT      what notices call it
        --ticket TEXT     a ticket id or link, given to the session
        --runner R        claude, opencode, codex or custom, for this kickoff only
        --no-methodology  leave methodology.md out of the prompt
        --report          ask for a full report in reports/<name>.md, sent with the last notice
  kickoff list                    What is scheduled, what has started, and how it ended.
  kickoff show <name>             The whole prompt the session will get.
  kickoff show <name> --launch    The command that will start it, and the permissions it is given.
  kickoff run <name> --dry-run    What cron would do right now. (cron itself calls: kickoff run <name>)
  kickoff remove <name>           Unschedule it. The brief is kept.
  kickoff status | doctor | watch | metrics     How things stand, a check of your setup,
        the hourly look for kickoffs that went quiet, and the numbers.
  kickoff sync                    Schedule kickoffs from your tracker's tickets.
  kickoff cron-install <watch|sync> [--at HH:MM | --hourly]     Run that by itself. Hourly unless --at.
  kickoff cron-uninstall <watch|sync>
  kickoff notify [--profile P] <title> <body> [priority]     Send a notice now (also a way to test).
  kickoff finished <name> <line>  \  called by the session itself when its turn ends
  kickoff blocked <name> <line>   /

Settings, in config or profiles/<p>.conf: runner (claude, opencode, codex, custom), runner_cmd,
runner_args, permission_mode, grant_file, slack_webhook_file, ntfy_url, ntfy_topic, title_prefix.

Files are in $KICKOFF_HOME (default ~/.local/share/kickoffs): config, methodology.md,
profiles/<p>.md and .conf, tasks/<name>.md and .conf, state/, logs/, reports/, events.jsonl, kickoff.log.
`

func main() {
	k := newKickoff()
	cmd, rest := "help", []string(nil)
	if len(os.Args) > 1 && os.Args[1] != "" {
		cmd, rest = os.Args[1], os.Args[2:]
	}
	switch cmd {
	case "add":
		k.cmdAdd(rest)
	case "run":
		k.cmdRun(rest)
	case "list":
		k.cmdList()
	case "show":
		if !(len(rest) == 1 || (len(rest) == 2 && rest[1] == "--launch")) {
			die("usage: kickoff show <name> [--launch]")
		}
		k.needTask(rest[0])
		if len(rest) == 2 {
			k.showLaunch(rest[0])
		} else {
			os.Stdout.WriteString(k.compose(rest[0]))
		}
	case "remove":
		k.cmdRemove(rest)
	case "notify":
		k.cmdNotify(rest)
	case "finished", "blocked":
		k.cmdEnd(cmd, rest)
	case "_supervise":
		k.cmdSupervise(rest)
	case "cron-install":
		k.cmdCron("install", rest)
	case "cron-uninstall":
		k.cmdCron("uninstall", rest)
	case "init":
		k.sibling("kickoff-init", rest)
	case "sync":
		k.sibling("kickoff-sync", rest)
	case "status":
		os.Exit(k.cmdStatus(rest))
	case "doctor":
		os.Exit(k.cmdDoctor(rest))
	case "watch":
		k.cmdWatch()
	case "metrics":
		os.Exit(k.cmdMetrics(rest))
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}
