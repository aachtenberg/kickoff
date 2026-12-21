package main

// Whether a kickoff can start: `kickoff doctor [name] [--send-test]`.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// output runs a command that must answer within the time given, with nothing
// to read, and gives what it printed. A command that ran and failed still
// gives its output; ran is false when it could not be run or did not answer.
func output(limit time.Duration, env []string, name string, args ...string) (stdout, stderr string, rc int, ran bool) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr, cmd.Env, cmd.WaitDelay = &out, &errOut, env, 2*time.Second
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return "", "it did not answer in " + limit.String(), -1, false
	case err == nil:
		return out.String(), errOut.String(), 0, true
	case errors.As(err, &exit):
		return out.String(), errOut.String(), exit.ExitCode(), true
	}
	return "", startError(err), -1, false
}

// ---- the crontab, read once and only read -------------------------------------

type cronView struct {
	lines []string // the lines that say something: not blank, not a comment
	err   string   // why it could not be read, or ""
}

func (k *kickoff) cronView() cronView {
	stdout, stderr, rc, ran := output(20*time.Second, nil, k.crontab, "-l")
	if !ran {
		return cronView{err: stderr}
	}
	if rc != 0 {
		if strings.Contains(strings.ToLower(stderr), "no crontab") {
			return cronView{}
		}
		if first, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n"); first != "" {
			return cronView{err: first}
		}
		return cronView{err: "it gave an error"}
	}
	var c cronView
	for _, l := range strings.Split(stdout, "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			c.lines = append(c.lines, l)
		}
	}
	return c
}

func isKickoff(word string) bool { return word == "kickoff" || strings.HasSuffix(word, "/kickoff") }

func (c cronView) hasRun(name string) bool {
	for _, l := range c.lines {
		if f := strings.Fields(l); len(f) >= 3 && f[len(f)-1] == name && f[len(f)-2] == "run" && isKickoff(f[len(f)-3]) {
			return true
		}
	}
	return false
}

// watch is the words of the line that runs `kickoff watch`, or nil.
func (c cronView) watch() []string {
	for _, l := range c.lines {
		if f := strings.Fields(l); len(f) >= 3 && f[len(f)-1] == "watch" && isKickoff(f[len(f)-2]) {
			return f
		}
	}
	return nil
}

var cronPathRE = regexp.MustCompile(`^\s*PATH\s*=\s*(.*)$`)

// path is the PATH a job gets: the crontab's own PATH= line, else cron's default.
func (c cronView) path() string {
	p := "/usr/bin:/bin"
	for _, l := range c.lines {
		if m := cronPathRE.FindStringSubmatch(l); m != nil {
			p = strings.Trim(strings.TrimSpace(m[1]), `"'`)
		}
	}
	return p
}

// cronRunning says whether something is there to start the crontab's lines: a
// cron daemon, or kickoff's own scheduler, which stands in for one in the container.
func cronRunning() bool {
	procs, _ := os.ReadDir("/proc")
	for _, p := range procs {
		pid := p.Name()
		if pid[0] < '0' || pid[0] > '9' {
			continue
		}
		switch strings.TrimSpace(readText("/proc/" + pid + "/comm")) {
		case "cron", "crond", "fcron", "supercronic", "anacron":
			return true
		case "kickoff":
			if args := strings.Split(readText("/proc/"+pid+"/cmdline"), "\x00"); len(args) > 1 && args[1] == "_cron" {
				return true
			}
		}
	}
	return false
}

// which finds a command as cron would, in the PATH given.
func which(name, path string) string {
	runs := func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && !st.IsDir() && syscall.Access(p, 1) == nil
	}
	if strings.Contains(name, "/") {
		if runs(name) {
			return name
		}
		return ""
	}
	for _, dir := range strings.Split(path, ":") {
		p := name
		if dir != "" {
			p = strings.TrimSuffix(dir, "/") + "/" + name
		}
		if runs(p) {
			return p
		}
	}
	return ""
}

// ---- who else can change the files ---------------------------------------------

// accounts gives the lines of the system's passwd or group list: from getent,
// which also knows accounts kept on a network, else from the file in /etc.
func accounts(db string, key ...string) ([]string, bool) {
	if _, err := exec.LookPath("getent"); err == nil {
		stdout, _, rc, ran := output(10*time.Second, nil, "getent", append([]string{db}, key...)...)
		if ran {
			return strings.Split(strings.TrimSpace(stdout), "\n"), rc == 0
		}
	}
	var lines []string
	for _, l := range strings.Split(readText("/etc/"+db), "\n") {
		if f := strings.Split(l, ":"); len(key) == 0 || (len(f) > 2 && f[2] == key[0]) {
			lines = append(lines, l)
		}
	}
	return lines, len(lines) > 0
}

// groupIsYoursAlone is true when nobody else is in this group, as with the
// one-user groups most Linux systems make.
func groupIsYoursAlone(gid uint32) bool {
	uid, group := strconv.Itoa(os.Geteuid()), strconv.FormatUint(uint64(gid), 10)
	me, found := accounts("passwd", uid)
	if !found {
		return false
	}
	entry, found := accounts("group", group)
	if !found {
		return false
	}
	myName, _, _ := strings.Cut(me[0], ":")
	if f := strings.Split(entry[0], ":"); len(f) > 3 {
		for _, member := range strings.Split(f[3], ",") {
			if member != "" && member != myName {
				return false
			}
		}
	}
	everyone, _ := accounts("passwd")
	for _, l := range everyone {
		if f := strings.Split(l, ":"); len(f) > 3 && f[3] == group && f[2] != uid {
			return false
		}
	}
	return true
}

// glob is the files in a directory of ours whose names do not start with a dot.
func (k *kickoff) glob(dir, suffix string) []string {
	entries, _ := os.ReadDir(k.path(dir))
	var out []string
	for _, e := range entries {
		if n := e.Name(); !strings.HasPrefix(n, ".") && strings.HasSuffix(n, suffix) {
			out = append(out, k.path(dir+"/"+n))
		}
	}
	return out
}

// openToOthers is the files that are instructions to a session and that
// another user could change.
func (k *kickoff) openToOthers() []string {
	paths := []string{k.kh, k.path("tasks"), k.path("profiles"), k.path("state"), k.path("config"), k.path("methodology.md")}
	files := append(k.glob("tasks", ""), k.glob("profiles", "")...)
	sort.Strings(files)
	var bad []string
	alone := map[uint32]bool{}
	for _, p := range append(paths, files...) {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		if !ok {
			continue
		}
		if _, seen := alone[sys.Gid]; !seen {
			alone[sys.Gid] = groupIsYoursAlone(sys.Gid)
		}
		mode := st.Mode().Perm()
		if int(sys.Uid) != os.Geteuid() || mode&0o002 != 0 || (mode&0o020 != 0 && !alone[sys.Gid]) {
			bad = append(bad, p)
		}
	}
	return bad
}

// secretFiles is the webhook and token files named in config and in every profile.
func (k *kickoff) secretFiles() []string {
	found := map[string]bool{}
	for _, c := range append([]string{k.path("config")}, k.glob("profiles", ".conf")...) {
		for _, key := range []string{"slack_webhook_file", "tracker_token_file"} {
			if v := k.tilde(confValue(c, key)); v != "" && there(v) {
				found[v] = true
			}
		}
	}
	var out []string
	for p := range found {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// ---- notices ---------------------------------------------------------------------

// route is where a profile's notices go: "Slack", "ntfy" or "".
func (k *kickoff) route(profile string) string {
	if f := k.setting(profile, "slack_webhook_file"); f != "" && isFile(f) && notEmpty(f) {
		return "Slack"
	}
	if k.setting(profile, "ntfy_url") != "" && k.setting(profile, "ntfy_topic") != "" {
		return "ntfy"
	}
	return ""
}

// notify sends a notice by running `kickoff notify`, as the session itself
// would. It is true only when kickoff says the notice was sent.
func (k *kickoff) notify(profile, title, body string, prio int) bool {
	args := []string{"notify"}
	if profile != "" {
		args = append(args, "--profile", profile)
	}
	stdout, _, rc, ran := output(90*time.Second, nil, envOr("KICKOFF_SELF", k.self), append(args, title, body, strconv.Itoa(prio))...)
	return ran && rc == 0 && strings.HasPrefix(strings.TrimSpace(stdout), "sent")
}

// ---- the checks ------------------------------------------------------------------

// claudeLogin asks `claude auth status --json`, the read-only command its help documents.
func (k *kickoff) claudeLogin(binary, path, lastDate string) (status, text, fix string) {
	env := append(os.Environ(), "PATH="+path)
	stdout, _, _, ran := output(30*time.Second, env, binary, "auth", "status", "--json")
	if !ran {
		return "note", "cannot check the Claude login: `claude auth status` did not answer", ""
	}
	var d map[string]any
	logged, has := false, false
	if json.Unmarshal([]byte(stdout), &d) == nil && d != nil {
		var v any
		if v, has = d["loggedIn"]; has {
			logged = v == true
		}
	}
	if !has {
		return "note", "cannot check the Claude login: this claude has no `claude auth status` that answers in JSON", ""
	}
	if !logged {
		return "problem", "Claude is not logged in", "run: claude auth login"
	}
	until := ""
	switch v := d["loginExpiresAt"].(type) {
	case string:
		until = v
	case float64:
		until = strconv.FormatFloat(v, 'f', -1, 64)
	}
	exp := timeIn(until)
	if exp != nil && *exp < k.clock {
		return "problem", "the Claude login ran out on " + local(exp), "run: claude auth login"
	}
	text = "Claude is logged in"
	if exp != nil {
		text += " (the login is marked to last until " + local(exp) + ")"
		// Nobody here knows whether that date moves forward by itself, so say it, and do not fail.
		if lastDate != "" && lastDate > whole(*exp).Format(day) {
			return "note", text + ", and a kickoff is dated after that (" + lastDate + "). Use Claude on this machine " +
				"before then, and run `kickoff doctor` again nearer the date", ""
		}
	}
	return "ok", text, ""
}

// claudeTrusts reads Claude's own record of the folders the user has said they
// trust. It is read, never written. known is false when it cannot be read.
func (k *kickoff) claudeTrusts(repo string) (trusted, known bool) {
	var top, projects map[string]json.RawMessage
	var project map[string]any
	data, err := os.ReadFile(envOr("KICKOFF_CLAUDE_JSON", k.home+"/.claude.json"))
	if err != nil || json.Unmarshal(data, &top) != nil || top == nil {
		return false, false
	}
	if json.Unmarshal(top["projects"], &projects) != nil || json.Unmarshal(projects[repo], &project) != nil {
		return false, true
	}
	return project["hasTrustDialogAccepted"] == true, true
}

// finding is what one check found.
type finding struct{ check, name, status, text, fix string }

// runChecks checks that these kickoffs can start.
func (k *kickoff) runChecks(items []*item, sendTest, onlyBlocking bool) []finding {
	var out []finding
	add := func(check, name string, blocking bool, fn func() (string, string, string)) {
		if onlyBlocking && !blocking {
			return
		}
		var status, text, fix string
		switch forced := os.Getenv("KICKOFF_CHECK_" + check); forced {
		case "skip":
			return
		case "ok", "problem":
			status, text = forced, strings.ToLower(check)+" check set to '"+forced+"' by KICKOFF_CHECK_"+check
		default:
			func() { // one check that breaks must not hide the others
				defer func() {
					if r := recover(); r != nil {
						status, text, fix = "note", fmt.Sprintf("the %s check itself failed: %v", strings.ToLower(check), r), ""
					}
				}()
				status, text, fix = fn()
			}()
		}
		if name != "" {
			text = name + ": " + text
		}
		out = append(out, finding{check, name, status, text, fix})
	}

	ct := k.cronView()
	// kickoff puts ~/.local/bin and /usr/local/bin in front of the PATH cron gives the job.
	jobPath := envOr("KICKOFF_CRON_PATH", k.home+"/.local/bin:/usr/local/bin:"+ct.path())

	add("CRON", "", true, func() (string, string, string) {
		if cronRunning() {
			return "ok", "cron is running", ""
		}
		return "problem", "cron is not running, so nothing will start", "start it: sudo systemctl enable --now cron"
	})
	add("CRONTAB", "", true, func() (string, string, string) {
		if ct.err != "" {
			return "problem", "cannot read your crontab: " + ct.err, "try: crontab -l"
		}
		return "ok", "your crontab can be read", ""
	})
	if ct.err == "" {
		for _, it := range items {
			if it.started != nil {
				continue
			}
			add("LINE", it.name, true, func() (string, string, string) {
				if ct.hasRun(it.name) {
					return "ok", "its crontab line is there", ""
				}
				return "problem", "it has no crontab line, so it will never start", "schedule it again: kickoff remove " + it.name + ", then kickoff add"
			})
		}
		add("WATCH_LINE", "", false, func() (string, string, string) {
			if ct.watch() != nil {
				return "ok", "the hourly check is in your crontab", ""
			}
			return "problem", "the hourly check is not in your crontab, so nobody tells you when a kickoff goes wrong", "run: kickoff cron-install watch"
		})
	}

	add("WATCH_LAST", "", false, func() (string, string, string) {
		w, line := k.watchLast(), ct.watch()
		limit := 26.0 // a watch that runs once a day
		if len(line) < 2 || line[1] == "*" {
			limit = 2.5
		}
		if w == nil {
			return "problem", "the hourly check has never run", "run: kickoff cron-install watch, then look again in an hour"
		}
		if k.clock-*w > limit*3600 {
			return "problem", fmt.Sprintf("the hourly check last ran %s, %d hours ago", local(w), k.hoursSince(*w)),
				"see that cron is running and that `kickoff watch` is in: crontab -l"
		}
		return "ok", "the hourly check last ran " + local(w), ""
	})

	add("PERMS", "", false, func() (string, string, string) {
		bad := k.openToOthers()
		if len(bad) == 0 {
			return "ok", "only you can change your kickoff files", ""
		}
		more := ""
		if len(bad) > 1 {
			more = fmt.Sprintf(" and %d more", len(bad)-1)
		}
		return "problem", k.short(bad[0]) + more + " can be changed by other users, who could then tell a session what to do",
			"run: chmod -R go-w " + k.kh + " (and see that the files are yours: ls -l)"
	})
	for _, p := range k.secretFiles() {
		add("PERMS", "", false, func() (string, string, string) {
			st, err := os.Stat(p)
			if err != nil {
				panic(err)
			}
			if st.Mode().Perm()&0o077 != 0 {
				return "problem", k.short(p) + " holds a secret and can be read by other users", "run: chmod 600 " + p
			}
			return "ok", k.short(p) + " can be read only by you", ""
		})
	}

	claudeBin, askedClaude := "", false
	for _, it := range items {
		add("REPO", it.name, true, func() (string, string, string) {
			if it.repo != "" && isDir(it.repo) {
				return "ok", "the repo is there (" + k.short(it.repo) + ")", ""
			}
			repo := it.repo
			if repo == "" {
				repo = "(none set)"
			}
			return "problem", "the repo is missing: " + repo, "put it back, or schedule the kickoff again with the new place"
		})
		add("RUNNER", it.name, true, func() (string, string, string) {
			binary := it.runner
			switch it.runner {
			case "custom":
				if k.setting(it.profile, "runner_cmd") != "" {
					return "ok", "runner 'custom' has a command", ""
				}
				profile := it.profile
				if profile == "" {
					profile = "<profile>"
				}
				return "problem", "runner 'custom' has no runner_cmd", "set runner_cmd in profiles/" + profile + ".conf or config"
			case "claude":
				binary = k.claude
			case "opencode", "codex":
			default:
				return "problem", "unknown runner '" + it.runner + "'", "use claude, opencode, codex or custom"
			}
			if found := which(binary, jobPath); found != "" {
				return "ok", it.runner + " is found (" + k.short(found) + ")", ""
			}
			return "problem", "cron will not find `" + binary + "`. It looks in " + jobPath,
				"link it there: ln -s \"$(command -v " + binary + ")\" ~/.local/bin/" + binary
		})
		if it.runner == "claude" && !askedClaude {
			claudeBin, askedClaude = which(k.claude, jobPath), true
		}
		add("BRIEF", it.name, true, func() (string, string, string) {
			p := k.path("tasks/" + it.name + ".md")
			if isFile(p) && notEmpty(p) {
				return "ok", "the brief is there", ""
			}
			return "problem", "the brief is missing or empty: " + k.short(p), "write it again in that file"
		})
		add("PROFILE", it.name, true, func() (string, string, string) {
			if it.profile == "" {
				return "ok", "it uses no profile", ""
			}
			if isFile(k.path("profiles/"+it.profile+".md")) || isFile(k.path("profiles/"+it.profile+".conf")) {
				return "ok", "profile '" + it.profile + "' is there", ""
			}
			return "problem", "profile '" + it.profile + "' is missing", "make " + k.short(k.path("profiles/"+it.profile+".md"))
		})
		if it.runner == "claude" {
			// Claude will not start a background session in a folder the user has never
			// said they trust.
			add("TRUST", it.name, true, func() (string, string, string) {
				trusted, known := k.claudeTrusts(it.repo)
				switch {
				case !known:
					return "note", "cannot check whether Claude trusts the repo folder", ""
				case trusted:
					return "ok", "Claude trusts the repo folder", ""
				}
				return "problem", "Claude has not been told to trust " + k.short(it.repo), "run `claude` in that folder once and accept the trust question"
			})
		}
		if g := k.setting(it.profile, "grant_file"); g != "" {
			add("GRANT", it.name, true, func() (string, string, string) {
				if isFile(g) {
					return "ok", "the permissions file is there (" + k.short(g) + ")", ""
				}
				return "problem", "the permissions file is missing: " + g, "make it, or take grant_file out of the settings"
			})
		}
	}

	inUse := map[string]bool{}
	for _, it := range items {
		inUse[it.profile] = true
	}
	if len(inUse) == 0 {
		inUse[""] = true
	}
	var profiles []string
	for p := range inUse {
		profiles = append(profiles, p)
	}
	sort.Strings(profiles)
	for _, p := range profiles {
		add("ROUTE", "", false, func() (string, string, string) {
			who := "kickoffs with no profile"
			if p != "" {
				who = "profile '" + p + "'"
			}
			r := k.route(p)
			switch {
			case r == "":
				return "problem", "notices for " + who + " go nowhere but the log",
					"set slack_webhook_file, or ntfy_url and ntfy_topic, in " + k.short(k.path("config"))
			case !sendTest:
				return "ok", "notices for " + who + " go to " + r, ""
			case k.notify(p, "Kickoff test notice", "Sent by `kickoff doctor --send-test` on "+hostname()+". If you can read this, notices work.", 3):
				return "ok", "a test notice for " + who + " was sent; check that it arrived", ""
			}
			return "problem", "a test notice for " + who + " could not be sent", "see " + k.short(k.path("kickoff.log"))
		})
	}

	if claudeBin != "" {
		add("LOGIN", "", true, func() (string, string, string) {
			last := ""
			for _, it := range items {
				if it.runner == "claude" && it.date > last {
					last = it.date
				}
			}
			return k.claudeLogin(claudeBin, jobPath, last)
		})
	}
	return out
}

func (k *kickoff) cmdDoctor(argv []string) int {
	send := false
	var rest []string
	for _, a := range argv {
		if a == "--send-test" {
			send = true
		} else {
			rest = append(rest, a)
		}
	}
	if len(rest) > 1 || (len(rest) == 1 && strings.HasPrefix(rest[0], "-")) {
		fail("usage: kickoff doctor [name] [--send-test]")
	}
	items, _ := k.allItems()
	if len(rest) == 1 {
		items = oneItem(items, rest[0])
	} else { // the ones that still have to start
		var waiting []*item
		for _, it := range items {
			if it.started == nil {
				waiting = append(waiting, it)
			}
		}
		items = waiting
	}
	bad := 0
	for _, f := range k.runChecks(items, send, false) {
		fmt.Printf("%-8s %s\n", f.status, f.text)
		if f.fix != "" {
			fmt.Printf("%-8s -> %s\n", "", f.fix)
		}
		if f.status == "problem" {
			bad++
		}
	}
	fmt.Println()
	if len(items) == 0 && len(rest) == 0 {
		fmt.Println("No kickoff is waiting to start, so only the general checks were made.")
	}
	switch bad {
	case 0:
		fmt.Println("Everything is ready.")
		return 0
	case 1:
		fmt.Println("1 thing to fix.")
	default:
		fmt.Printf("%d things to fix.\n", bad)
	}
	return 1
}
