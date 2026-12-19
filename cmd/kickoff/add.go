package main

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	relDateRE = regexp.MustCompile(`^\+([0-9]{1,4})([dw])$`)
	dateRE    = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	timeRE    = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	homeRE    = regexp.MustCompile(`^[A-Za-z0-9_./+@-]+$`)
)

const day = "2006-01-02"

// resolveDate turns what the user gave into YYYY-MM-DD. +3d and +2w count from today.
func resolveDate(arg, today string) (string, bool) {
	if m := relDateRE.FindStringSubmatch(arg); m != nil {
		n, _ := strconv.Atoi(m[1])
		if m[2] == "w" {
			n *= 7
		}
		t, err := time.Parse(day, today)
		if err != nil {
			return "", false
		}
		return t.AddDate(0, 0, n).Format(day), true
	}
	if !dateRE.MatchString(arg) {
		return "", false
	}
	if _, err := time.Parse(day, arg); err != nil {
		return "", false
	}
	return arg, true
}

// cronWhen turns HH:MM into the "<minute> <hour>" a crontab line starts with.
func cronWhen(at string) (string, bool) {
	if !timeRE.MatchString(at) {
		return "", false
	}
	h, _ := strconv.Atoi(at[:2])
	m, _ := strconv.Atoi(at[3:])
	return fmt.Sprintf("%d %d", m, h), true
}

// safeHome refuses a KICKOFF_HOME that a shell would read as code: it is
// written into the crontab line, which a shell runs.
func (k *kickoff) safeHome() {
	if !homeRE.MatchString(k.kh) {
		die("KICKOFF_HOME may only hold letters, digits and _ . / + @ - : %s", k.kh)
	}
}

// profileOf is the profile whose conf says repo=<this repo>, if exactly one does.
func (k *kickoff) profileOf(repo string) string {
	entries, _ := os.ReadDir(k.path("profiles"))
	var found []string
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".conf") || strings.HasPrefix(n, ".") {
			continue
		}
		r := confValue(k.path("profiles/"+n), "repo")
		if r == "" {
			continue
		}
		if r, ok := realpath(k.tilde(r)); ok && r == repo {
			found = append(found, strings.TrimSuffix(n, ".conf"))
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return ""
}

// copyBrief puts the brief at tasks/<name>.md, unless that is where it already is.
func copyBrief(from, to string) error {
	src, err := os.Stat(from)
	if err != nil {
		return err
	}
	if dst, err := os.Stat(to); err == nil && os.SameFile(src, dst) {
		return nil
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, src.Mode().Perm())
}

const addUsage = "usage: kickoff add <name> <YYYY-MM-DD | +Nd | +Nw> [<repo-dir>] <brief.md> [--at HH:MM] [--profile P] [--label TEXT] [--ticket TEXT] [--runner R] [--no-methodology] [--report]"

func (k *kickoff) cmdAdd(argv []string) {
	at, profile, lbl, ticket, runner, meth, report := "09:07", "", "", "", "", "", ""
	var args []string
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		value := func() string {
			if i+1 >= len(argv) {
				die("%s needs a value", a)
			}
			i++
			return argv[i]
		}
		switch {
		case a == "--at":
			at = value()
		case a == "--profile":
			profile = value()
		case a == "--label":
			lbl = value()
		case a == "--ticket":
			ticket = value()
		case a == "--runner":
			runner = value()
		case a == "--no-methodology":
			meth = "no"
		case a == "--report":
			report = "yes"
		case strings.HasPrefix(a, "-"):
			die("unknown option %s", a)
		default:
			args = append(args, a)
		}
	}
	// The repo may be left out: then it is the directory you are in.
	if len(args) == 3 {
		pwd, _ := os.Getwd()
		args = []string{args[0], args[1], pwd, args[2]}
	}
	if len(args) != 4 {
		die("%s", addUsage)
	}
	name, brief := args[0], args[3]
	if !nameRE.MatchString(name) {
		die("name must be lower-case letters, digits, dot, dash or underscore: '%s'", name)
	}
	date, ok := resolveDate(args[1], k.today)
	if !ok {
		die("not a date (YYYY-MM-DD, or +3d, or +2w): '%s'", args[1])
	}
	when, ok := cronWhen(at)
	if !ok {
		die("not a time (HH:MM, 24 h, this machine's clock): '%s'", at)
	}
	repo, ok := realpath(args[2])
	if st, err := os.Stat(repo); !ok || err != nil || !st.IsDir() {
		die("no such directory: %s", args[2])
	}
	if strings.IndexFunc(repo, unicode.IsSpace) >= 0 {
		die("a repo path with spaces is not supported: %s", repo)
	}
	k.safeHome()
	// The label and the ticket go into a key=value file and into text sent on: one plain line each.
	if strings.IndexFunc(lbl, unicode.IsControl) >= 0 {
		die("the label must be one line of plain text")
	}
	if strings.IndexFunc(ticket, unicode.IsControl) >= 0 {
		die("the ticket must be one line of plain text")
	}
	switch runner {
	case "", "claude", "opencode", "codex", "custom":
	default:
		die("no such runner '%s' (use claude, opencode, codex or custom)", runner)
	}
	if st, err := os.Stat(brief); err != nil || st.IsDir() || st.Size() == 0 || !readable(brief) {
		die("cannot read the brief, or it is empty: %s", brief)
	}
	guessed := ""
	if profile == "" {
		profile = k.profileOf(repo)
		guessed = profile
	}
	if profile != "" && !readable(k.path("profiles/"+profile+".md")) && !readable(k.path("profiles/"+profile+".conf")) {
		die("no profile '%s' in %s", profile, k.path("profiles"))
	}
	conf := k.path("tasks/" + name + ".conf")
	if exists(conf) {
		die("'%s' already exists (kickoff remove %s first)", name, name)
	}
	if k.cronHas("run " + name) {
		die("the crontab already has a line for '%s'", name)
	}
	os.MkdirAll(k.path("tasks"), 0o777)
	os.MkdirAll(k.path("state"), 0o777)
	if err := copyBrief(brief, k.path("tasks/"+name+".md")); err != nil {
		die("cannot keep the brief: %v", err)
	}
	text := "date=" + date + "\nat=" + at + "\nrepo=" + repo + "\nprofile=" + profile + "\nlabel=" + lbl + "\ncreated=" + k.today + "\n"
	for _, kv := range [][2]string{{"methodology", meth}, {"runner", runner}, {"report", report}, {"ticket", ticket}} {
		if kv[1] != "" {
			text += kv[0] + "=" + kv[1] + "\n"
		}
	}
	if err := os.WriteFile(conf, []byte(text), 0o666); err != nil {
		die("cannot write %s: %v", conf, err)
	}
	if err := k.cronAdd(when, "run "+name); err != nil {
		os.Remove(conf)
		fmt.Fprintln(os.Stderr, err)
		die("not scheduled")
	}
	if runner == "" {
		runner = k.setting(profile, "runner")
	}
	if runner == "" {
		runner = "claude"
	}
	k.log("%s: scheduled for on or after %s at %s in %s", name, date, at, repo)
	k.event(name, "scheduled", "date", date, "at", at, "repo", repo, "runner", runner)
	fmt.Printf("Scheduled '%s': starts on or after %s at %s (%s, this machine's clock) in %s.\n", name, date, at, time.Now().Format("MST"), repo)
	if guessed != "" {
		fmt.Printf("Using the profile '%s', which names this repo.\n", guessed)
	}
	fmt.Printf("Read exactly what the session will be told:  kickoff show %s\n", name)
}
