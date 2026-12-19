package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

func (k *kickoff) cmdList() {
	const row = "%-22s %-11s %-6s %-12s %-26s %s\n"
	fmt.Printf(row, "NAME", "NOT BEFORE", "AT", "PROFILE", "REPO", "STATUS")
	entries, _ := os.ReadDir(k.path("tasks"))
	var names []string
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".conf") && !strings.HasPrefix(n, ".") {
			names = append(names, strings.TrimSuffix(n, ".conf"))
		}
	}
	sort.Strings(names)
	crontab, _ := k.cronRead()
	for _, name := range names {
		st := "NOT in the crontab"
		if ts, how, ok := k.howEnded(name); ok {
			st = strings.Replace(how, ":", " with code ", 1) + " " + ts
		} else if started, err := os.ReadFile(k.path("state/" + name + ".done")); err == nil {
			st = "started " + strings.TrimRight(string(started), "\n")
		} else {
			for _, line := range strings.Split(crontab, "\n") {
				if cronIsOurs(line, "run "+name) {
					st = "waiting"
				}
			}
		}
		repo := k.task(name, "repo")
		if repo != "" {
			repo = filepath.Base(repo)
		}
		fmt.Printf(row, name, k.task(name, "date"), k.task(name, "at"), k.task(name, "profile"), repo, st)
	}
}

// howEnded reads state/<name>.ended: when, and finished, blocked or exited:<code>.
func (k *kickoff) howEnded(name string) (ts, how string, ok bool) {
	data, err := os.ReadFile(k.path("state/" + name + ".ended"))
	if err != nil {
		return "", "", false
	}
	line, _, _ := strings.Cut(string(data), "\n")
	ts, how, _ = strings.Cut(strings.TrimSpace(line), " ")
	return ts, strings.TrimSpace(how), ts != ""
}

// moveInto moves a file into a directory under a new name, across file systems if it must.
func moveInto(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, st.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Remove(from)
}

func (k *kickoff) cmdRemove(argv []string) {
	if len(argv) != 1 {
		die("usage: kickoff remove <name>")
	}
	name := argv[0]
	k.needTask(name)
	if !k.cronRemove("run " + name) {
		die("could not take '%s' out of the crontab; nothing else was changed", name)
	}
	to := k.path("removed/" + name + "-" + time.Now().UTC().Format("20060102T150405Z"))
	if err := os.MkdirAll(to, 0o777); err != nil {
		die("cannot make %s: %v", to, err)
	}
	// Everything of this name goes along, so a later kickoff of the same name starts
	// clean. The report is <name>.md like the brief, so it is kept as <name>.report.md.
	files := [][2]string{{"tasks/" + name + ".conf", ""}, {"tasks/" + name + ".md", ""}}
	for _, ext := range []string{"done", "ended", "quiet", "preflight", "overdue", "pid", "prompt"} {
		files = append(files, [2]string{"state/" + name + "." + ext, ""})
	}
	files = append(files, [2]string{"logs/" + name + ".log", ""}, [2]string{"reports/" + name + ".md", name + ".report.md"})
	for _, f := range files {
		from, as := k.path(f[0]), f[1]
		if as == "" {
			as = filepath.Base(from)
		}
		if !exists(from) {
			continue
		}
		if err := moveInto(from, to+"/"+as); err != nil {
			fmt.Fprintf(os.Stderr, "kickoff: %s was not moved: %v\n", from, err)
		}
	}
	k.log("%s: removed", name)
	k.event(name, "removed")
	fmt.Printf("Removed '%s'. Its brief is kept in %s\n", name, to)
}

func (k *kickoff) cmdNotify(argv []string) {
	profile := ""
	if len(argv) > 0 && argv[0] == "--profile" {
		if len(argv) > 1 {
			profile = argv[1]
			argv = argv[2:]
		} else {
			argv = nil
		}
	}
	if len(argv) < 2 {
		die("usage: kickoff notify [--profile P] <title> <body> [priority 1-5]")
	}
	prio := "3"
	if len(argv) > 2 && argv[2] != "" {
		prio = argv[2]
	}
	fmt.Println(k.sendNotice(profile, argv[0], argv[1], prio))
}

// reportStart is how a report begins: its first 2500 characters.
func reportStart(path string) string {
	data, _ := os.ReadFile(path)
	r := []rune(strings.ToValidUTF8(string(data), "\uFFFD"))
	cut := ""
	if len(r) > 2500 {
		r, cut = r[:2500], "\n[cut here; the rest is in the file]"
	}
	return strings.TrimRight(strings.TrimRightFunc(string(r), unicode.IsSpace)+cut, "\n")
}

// cmdEnd is `kickoff finished` and `kickoff blocked`, which the session runs
// itself when its turn ends.
func (k *kickoff) cmdEnd(how string, argv []string) {
	if len(argv) != 2 {
		die("usage: kickoff %s <name> <one line>", how)
	}
	name, body := argv[0], argv[1]
	k.needTask(name)
	profile := k.task(name, "profile")
	k.evName = name
	// Recorded before the notice goes out, so a supervisor that sees the runner exit knows it reported.
	os.MkdirAll(k.path("state"), 0o777)
	os.WriteFile(k.path("state/"+name+".ended"), []byte(now()+" "+how+"\n"), 0o666)
	k.log("%s: %s", name, how)
	k.event(name, how, "text", body)
	if how == "blocked" {
		fmt.Println(k.sendNotice(profile, k.kind(profile)+" needs you: "+k.label(name), body, "4"))
		return
	}
	// A kickoff added with --report: the notice carries where the report is and how it begins.
	if k.task(name, "report") == "yes" {
		if rep := k.path("reports/" + name + ".md"); notEmpty(rep) {
			body += "\n\nFull report: " + rep + "\n\n" + reportStart(rep)
		} else {
			body += "\n\nNo report was written to " + rep + "."
		}
	}
	fmt.Println(k.sendNotice(profile, k.kind(profile)+" finished: "+k.label(name), body, "3"))
}

// cmdCron is cron-install and cron-uninstall: the hourly lines for watch and sync.
func (k *kickoff) cmdCron(op string, argv []string) {
	what, when := "", ""
	if len(argv) > 0 {
		what = argv[0]
	}
	switch what {
	case "watch":
		when = "17 *"
	case "sync":
		when = "47 *"
	default:
		opts := ""
		if op == "install" {
			opts = " [--at HH:MM | --hourly]"
		}
		die("usage: kickoff cron-%s <watch|sync>%s", op, opts)
	}
	if op == "uninstall" {
		if !k.cronHas(what) {
			fmt.Printf("Your crontab has no 'kickoff %s' line. Nothing changed.\n", what)
			return
		}
		if !k.cronRemove(what) {
			die("could not take 'kickoff %s' out of the crontab; nothing was changed", what)
		}
		fmt.Printf("Removed 'kickoff %s' from your crontab.\n", what)
		return
	}
	at := ""
	for i := 1; i < len(argv); i++ {
		switch argv[i] {
		case "--at":
			if i++; i >= len(argv) {
				die("--at needs a value")
			}
			at = argv[i]
		case "--hourly":
			at = ""
		default:
			die("unknown option %s", argv[i])
		}
	}
	if at != "" {
		var ok bool
		if when, ok = cronWhen(at); !ok {
			die("not a time (HH:MM, 24 h, this machine's clock): '%s'", at)
		}
	}
	k.safeHome()
	if k.cronHas(what) {
		fmt.Printf("Your crontab already runs 'kickoff %s'. Nothing changed. To change when: kickoff cron-uninstall %s, then install again.\n", what, what)
		return
	}
	if err := k.cronAdd(when, what); err != nil {
		fmt.Fprintln(os.Stderr, err)
		die("not added")
	}
	k.log("crontab line added: kickoff %s", what)
	if at != "" {
		fmt.Printf("Added to your crontab: 'kickoff %s' every day at %s.\n", what, at)
	} else {
		fmt.Printf("Added to your crontab: 'kickoff %s' every hour, at minute %s.\n", what, strings.Fields(when)[0])
	}
}
