package main

// `kickoff watch`, run hourly from cron: says so when a kickoff went quiet,
// never started, or is about to start and is not ready. It prints nothing and
// always succeeds, because cron must never get a failure from this.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// A notice that could not be sent is tried again this many times.
const noticeTries = 24

// markerOpen says whether to act on a marker file, and how many tries it has
// had. A notice that went out, or a check that passed, closes the marker.
func markerOpen(path string) (open bool, tries int) {
	if !there(path) {
		return true, 0
	}
	parts := strings.Fields(readText(path))
	if len(parts) >= 3 && parts[1] == "unsent" {
		if n, err := strconv.Atoi(parts[2]); err == nil {
			return n < noticeTries, n
		}
	}
	return false, 0
}

func (k *kickoff) markerWrite(path, word string, tries int) {
	os.MkdirAll(filepath.Dir(path), 0o777)
	if word == "unsent" {
		word += " " + strconv.Itoa(tries)
	}
	os.WriteFile(path, []byte(iso(k.clock)+" "+word+"\n"), 0o666)
}

// markSent writes down whether a notice went out.
func (k *kickoff) markSent(path string, sent bool, tries int) {
	if sent {
		k.markerWrite(path, "sent", 0)
	} else {
		k.markerWrite(path, "unsent", tries)
	}
}

// once sends one notice for this kickoff and this reason, and remembers it.
func (k *kickoff) once(it *item, word, title, body string, event ...string) {
	path := k.path("state/" + it.name + "." + word)
	open, tries := markerOpen(path)
	if !open {
		return
	}
	k.markSent(path, k.notify(it.profile, title, body, 4), tries+1)
	if len(event) > 0 && tries == 0 {
		k.statusEvent(it.name, event[0], event[1:]...)
	}
}

// watchOne looks at one kickoff and says what is wrong with it, if anything is.
func (k *kickoff) watchOne(it *item) {
	label, host := it.label, hostname()
	if label == "" {
		label = it.name
	}
	dead := it.state == "running" && it.pidAlive != nil && !*it.pidAlive && k.clock-*it.started > 300
	switch {
	case it.state == "quiet" || dead:
		hours := k.hoursSince(*it.started)
		var look string
		if it.runner == "claude" {
			look = "Look at it: claude attach " + it.session
			if it.session == "" {
				look += "<id from `claude agents`>"
			}
		} else {
			log := it.log
			if log == "" {
				log = k.path("logs/" + it.name + ".log")
			}
			look = "Its output is in " + log + "."
			if it.pid != "" {
				alive := "no longer running"
				if it.pidAlive != nil && *it.pidAlive {
					alive = "still running"
				}
				look += " Process " + it.pid + " is " + alive + "."
			}
		}
		said := fmt.Sprintf("has not reported for %d hours", hours)
		if dead {
			said = "has stopped without reporting"
		}
		k.once(it, "quiet", k.kind(it.profile)+" went quiet: "+label,
			"It started at "+local(it.started)+" on "+host+" and "+said+". "+look+" More: kickoff status "+it.name,
			"quiet", "hours", strconv.Itoa(hours))
	case it.state == "overdue":
		k.once(it, "overdue", k.kind(it.profile)+" has not started: "+label,
			"It was set to start on "+it.date+" at "+it.at+" on "+host+" and has not. Find out why: kickoff doctor "+it.name)
	case it.state == "waiting":
		// The day before: check now that it can start, while there is time to fix it.
		left, dated := k.daysUntil(it.date)
		path := k.path("state/" + it.name + ".preflight")
		open, tries := markerOpen(path)
		if !dated || float64(left) > k.number(it.profile, "preflight_days", 1) || !open {
			return
		}
		var problems []string
		for _, f := range k.runChecks([]*item{it}, false, true) {
			if f.status == "problem" {
				problems = append(problems, f.text)
			}
		}
		ready := "yes"
		if len(problems) > 0 {
			ready = "no"
			sent := k.notify(it.profile, k.kind(it.profile)+" is not ready: "+label,
				label+" starts on "+it.date+" and is not ready: "+strings.Join(problems, "; ")+". More: kickoff doctor "+it.name, 4)
			k.markSent(path, sent, tries+1)
		} else {
			k.markerWrite(path, "ok", 0)
		}
		if tries == 0 {
			k.statusEvent(it.name, "preflight", "ok", ready, "problems", strings.Join(problems, "; "))
		}
	}
}

func (k *kickoff) cmdWatch() {
	defer func() { recover() }() // whatever goes wrong, cron hears nothing of it
	if !isDir(k.kh) {
		return // nothing has been set up here yet
	}
	var errs []string
	items, _ := k.allItems()
	for _, it := range items {
		func() {
			defer func() {
				if r := recover(); r != nil {
					errs = append(errs, fmt.Sprintf("%s: %v", it.name, r))
				}
			}()
			k.watchOne(it)
		}()
	}
	before := k.watchLast()
	if os.MkdirAll(k.path("state"), 0o777) == nil && os.WriteFile(k.path("state/watch.last"), []byte(iso(k.clock)+"\n"), 0o666) == nil {
		// One `watch` event a day is enough to show it is alive; more would only grow the file.
		if before == nil || iso(*before)[:10] != iso(k.clock)[:10] || len(errs) > 0 {
			var problems []string
			if len(errs) > 0 {
				problems = []string{"problems", clip500(strings.Join(errs, "; "))}
			}
			k.statusEvent("", "watch", problems...)
		}
	}
	if dir := k.setting("", "metrics_textfile_dir"); dir != "" {
		k.writeTextfile(dir)
	}
}

// clip500 is the first 500 characters of s.
func clip500(s string) string {
	if r := []rune(s); len(r) > 500 {
		return string(r[:500])
	}
	return s
}
