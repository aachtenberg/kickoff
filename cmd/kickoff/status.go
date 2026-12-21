package main

// What every kickoff is doing: `kickoff status [name] [--json]`.
//
// status, doctor, watch and metrics read the files in $KICKOFF_HOME and write
// only: state/<name>.quiet, .overdue and .preflight, state/watch.last, their
// own events in events.jsonl, and the metrics file.
//
// For tests: KICKOFF_NOW (UTC time, 2027-01-04T14:00:00Z, or seconds),
// KICKOFF_TODAY, KICKOFF_CRONTAB, KICKOFF_CLAUDE, KICKOFF_CRON_PATH (the whole
// PATH a kickoff job runs with), KICKOFF_CLAUDE_JSON, KICKOFF_SELF (the program
// notices are sent through) and KICKOFF_CHECK_<CHECK>=ok|problem|skip to force
// one doctor check, where <CHECK> is one of CRON CRONTAB LINE WATCH_LINE REPO
// RUNNER BRIEF PROFILE GRANT TRUST ROUTE PERMS WATCH_LAST LOGIN.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const tableWidth = 100

// fail ends the command with a message that is already whole, such as a usage line.
func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

// ---- time -------------------------------------------------------------------

var secondsRE = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// parseUTC gives seconds since 1970 for a UTC time such as 2027-01-04T14:07:02Z,
// or for a number of seconds. A time with no zone is taken as UTC.
func parseUTC(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if secondsRE.MatchString(s) {
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	}
	for _, layout := range []string{
		time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05.999999999", "2006-01-02T15:04", "2006-01-02 15:04", day,
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return float64(t.Unix()) + float64(t.Nanosecond())/1e9, true
		}
	}
	return 0, false
}

// timeIn is the time written in text, or nil when there is none.
func timeIn(text string) *float64 {
	if v, ok := parseUTC(text); ok && v != 0 {
		return &v
	}
	return nil
}

// timeOf is the time written in a state file, or else when the file was last changed.
func timeOf(text string, st os.FileInfo) *float64 {
	if t := timeIn(text); t != nil {
		return t
	}
	m := st.ModTime()
	v := float64(m.Unix()) + float64(m.Nanosecond())/1e9
	return &v
}

func whole(ts float64) time.Time { return time.Unix(int64(math.Floor(ts)), 0) }

func iso(ts float64) string { return whole(ts).UTC().Format("2006-01-02T15:04:05Z") }

func isoOrNil(ts *float64) *string {
	if ts == nil {
		return nil
	}
	s := iso(*ts)
	return &s
}

// local is a time on this machine's clock, the one the user gave --at in.
func local(ts *float64) string {
	if ts == nil {
		return ""
	}
	return whole(*ts).Format("2006-01-02 15:04")
}

// hoursSince is the whole hours from ts to now.
func (k *kickoff) hoursSince(ts float64) int { return int(math.Floor((k.clock - ts) / 3600)) }

var dueRE = regexp.MustCompile(`^([0-9]{4})-([0-9]{1,2})-([0-9]{1,2}) ([0-9]{1,2}):([0-9]{1,2})$`)

// dueTime is when a kickoff is set to start, on this machine's clock.
func dueTime(date, at string) *float64 {
	if at == "" {
		at = "09:07"
	}
	m := dueRE.FindStringSubmatch(date + " " + at)
	if m == nil {
		return nil
	}
	var n [5]int
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	t := time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], 0, 0, time.Local)
	if t.Year() != n[0] || int(t.Month()) != n[1] || t.Day() != n[2] || n[3] > 23 || n[4] > 59 {
		return nil
	}
	v := float64(t.Unix())
	return &v
}

// daysUntil is how many days from today to date.
func (k *kickoff) daysUntil(date string) (int, bool) {
	d, err1 := time.Parse(day, date)
	t, err2 := time.Parse(day, k.clockDay)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return int(math.Round(d.Sub(t).Hours() / 24)), true
}

// ---- files ------------------------------------------------------------------

func readText(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

// there says whether path exists, following a link to what it points at.
func there(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// number is a setting that is a number, or def when it is absent or is not one.
func (k *kickoff) number(profile, key string, def float64) float64 {
	if f, err := strconv.ParseFloat(strings.TrimSpace(k.setting(profile, key)), 64); err == nil {
		return f
	}
	return def
}

// short is a path with ~ in place of the home directory.
func (k *kickoff) short(path string) string {
	if strings.HasPrefix(path, k.home+"/") {
		return "~" + path[len(k.home):]
	}
	return path
}

// clip cuts text to n characters, with ".." where it was cut.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n < 2 {
		n = 2
	}
	return string(r[:n-2]) + ".."
}

// ---- events -----------------------------------------------------------------

// event is one line of events.jsonl, with its keys in the order they were written.
type event struct {
	keys []string
	vals []json.RawMessage
}

func (e event) index(key string) int {
	for i, k := range e.keys {
		if k == key {
			return i
		}
	}
	return -1
}

// str is the value of key when it is text, else "".
func (e event) str(key string) string {
	var s string
	if i := e.index(key); i >= 0 && json.Unmarshal(e.vals[i], &s) == nil {
		return s
	}
	return ""
}

// text is the value of key as it reads: text as it is, a number as written.
func (e event) text(key string) string {
	i := e.index(key)
	if i < 0 {
		return ""
	}
	var s string
	if json.Unmarshal(e.vals[i], &s) == nil {
		return s
	}
	switch raw := strings.TrimSpace(string(e.vals[i])); raw {
	case "null":
		return ""
	case "true":
		return "True"
	case "false":
		return "False"
	default:
		return raw
	}
}

func (e event) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range e.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(jsonString(k) + ":")
		b.Write(e.vals[i])
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// parseEvent reads one line. It is an event when it is a JSON object with an "event".
func parseEvent(line string) (event, bool) {
	var e event
	d := json.NewDecoder(strings.NewReader(line))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return e, false
	}
	for d.More() {
		tok, err := d.Token()
		key, isKey := tok.(string)
		var val json.RawMessage
		if err != nil || !isKey || d.Decode(&val) != nil {
			return e, false
		}
		if i := e.index(key); i >= 0 {
			e.vals[i] = val
		} else {
			e.keys, e.vals = append(e.keys, key), append(e.vals, val)
		}
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') {
		return e, false
	}
	if _, err := d.Token(); err != io.EOF {
		return e, false
	}
	return e, e.index("event") >= 0
}

// loadEvents is every readable line of events.jsonl. A missing file or a
// broken line is not an error.
func (k *kickoff) loadEvents() []event {
	var out []event
	for _, line := range strings.Split(readText(k.path("events.jsonl")), "\n") {
		if e, ok := parseEvent(line); ok {
			out = append(out, e)
		}
	}
	return out
}

// statusEvent writes an event of status, doctor or watch, timed by their clock.
func (k *kickoff) statusEvent(name, ev string, kv ...string) {
	appendEvent(k.path("events.jsonl"), eventLine(iso(k.clock), name, ev, kv...))
}

func (k *kickoff) eventText(e event) string {
	var extra []string
	for i, key := range e.keys {
		if key == "ts" || key == "name" || key == "event" {
			continue
		}
		if v := e.text(key); v != "" || strings.TrimSpace(string(e.vals[i])) == "null" {
			if v == "" {
				v = "None"
			}
			extra = append(extra, key+"="+v)
		}
	}
	when, what := local(timeIn(e.text("ts"))), e.text("event")
	if when == "" {
		when = "?"
	}
	line := when + "  " + what
	if len(extra) > 0 {
		line += "  " + strings.Join(extra, " ")
	}
	return line
}

// ---- kickoffs ---------------------------------------------------------------

// item is one kickoff as status, doctor, watch and metrics see it.
type item struct {
	name, date, at, repo, profile, label, ticket, runner string
	due, started, ended                                  *float64
	result                                               string // finished, blocked or exited:<code>; "" while it has not ended
	state                                                string // waiting, overdue, running, quiet, finished, blocked or exited
	events                                               []event
	session, pid                                         string
	pidAlive                                             *bool  // nil when it is not asked
	log, report                                          string // the files, or "" when they are not there
}

func pidAlive(pid string) bool {
	n, err := strconv.Atoi(strings.TrimSpace(pid))
	if err != nil || n <= 0 {
		return false
	}
	err = syscall.Kill(n, 0)
	return err == nil || err == syscall.EPERM
}

func (k *kickoff) loadItem(name string, events []event) *item {
	it := &item{name: name, date: k.task(name, "date"), at: k.task(name, "at"), repo: k.task(name, "repo"),
		profile: k.task(name, "profile"), label: k.task(name, "label"), ticket: k.task(name, "ticket")}
	if it.runner = k.task(name, "runner"); it.runner == "" {
		it.runner = k.setting(it.profile, "runner")
	}
	if it.runner == "" {
		it.runner = "claude"
	}
	it.due = dueTime(it.date, it.at)
	done, ended := k.path("state/"+name+".done"), k.path("state/"+name+".ended")
	if st, err := os.Stat(done); err == nil {
		it.started = timeOf(readText(done), st)
	}
	if st, err := os.Stat(ended); err == nil {
		parts := strings.Fields(readText(ended))
		when := ""
		if len(parts) > 0 {
			when = parts[0]
		}
		it.ended, it.result = timeOf(when, st), "exited"
		if len(parts) > 1 {
			it.result = parts[1]
		}
	}
	switch how, _, _ := strings.Cut(it.result, ":"); {
	case it.result != "" && (how == "finished" || how == "blocked"):
		it.state = how
	case it.result != "":
		it.state = "exited"
	case it.started != nil && k.clock-*it.started > k.number(it.profile, "quiet_hours", 12)*3600:
		it.state = "quiet"
	case it.started != nil:
		it.state = "running"
	case it.due != nil && k.clock-*it.due > 86400:
		it.state = "overdue"
	default:
		it.state = "waiting"
	}
	for _, e := range events {
		if e.str("name") == name {
			it.events = append(it.events, e)
		}
	}
	for i := len(it.events) - 1; i >= 0; i-- {
		if e := it.events[i]; e.str("event") == "started" {
			it.session, it.pid = e.text("session"), e.text("pid")
			break
		}
	}
	if pid := strings.TrimSpace(readText(k.path("state/" + name + ".pid"))); pid != "" {
		it.pid = pid
	}
	if it.pid != "" && (it.state == "running" || it.state == "quiet") {
		alive := pidAlive(it.pid)
		it.pidAlive = &alive
	}
	if p := k.path("logs/" + name + ".log"); there(p) {
		it.log = p
	}
	if p := k.path("reports/" + name + ".md"); there(p) {
		it.report = p
	}
	return it
}

func (k *kickoff) allItems() ([]*item, []event) {
	events := k.loadEvents()
	items := []*item{}
	for _, n := range k.names() {
		items = append(items, k.loadItem(n, events))
	}
	return items, events
}

// oneItem keeps only the kickoff of this name, or ends the command when there is none.
func oneItem(items []*item, name string) []*item {
	for _, it := range items {
		if it.name == name {
			return []*item{it}
		}
	}
	fail("kickoff: no kickoff named '%s' (see: kickoff status)", name)
	return nil
}

func (it *item) lastEvent() *event {
	if len(it.events) == 0 {
		return nil
	}
	return &it.events[len(it.events)-1]
}

// lastEvents is the last n events, oldest first.
func (it *item) lastEvents(n int) []event {
	if len(it.events) > n {
		return it.events[len(it.events)-n:]
	}
	return it.events
}

func (it *item) pidText() string {
	if it.pid == "" {
		return ""
	}
	switch {
	case it.pidAlive == nil:
		return it.pid
	case *it.pidAlive:
		return it.pid + " (running)"
	}
	return it.pid + " (not running)"
}

func (k *kickoff) watchLast() *float64 { return timeIn(readText(k.path("state/watch.last"))) }

// ---- status -----------------------------------------------------------------

// publicItem is the --json shape. Every key is always there; a missing value is null.
type publicItem struct {
	Name      string   `json:"name"`
	State     string   `json:"state"`
	Date      string   `json:"date"`
	At        string   `json:"at"`
	Due       *string  `json:"due"`
	Runner    string   `json:"runner"`
	Repo      string   `json:"repo"`
	Profile   string   `json:"profile"`
	Label     string   `json:"label"`
	Ticket    string   `json:"ticket"`
	Started   *string  `json:"started"`
	Ended     *string  `json:"ended"`
	Result    *string  `json:"result"`
	Session   *string  `json:"session"`
	Pid       *string  `json:"pid"`
	PidAlive  *bool    `json:"pid_alive"`
	Log       *string  `json:"log"`
	Report    *string  `json:"report"`
	LastEvent *event   `json:"last_event"`
	Events    *[]event `json:"events,omitempty"`
}

func orNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (it *item) public(withEvents bool) publicItem {
	p := publicItem{Name: it.name, State: it.state, Date: it.date, At: it.at, Due: isoOrNil(it.due), Runner: it.runner,
		Repo: it.repo, Profile: it.profile, Label: it.label, Ticket: it.ticket, Started: isoOrNil(it.started),
		Ended: isoOrNil(it.ended), Result: orNil(it.result), Session: orNil(it.session), Pid: orNil(it.pid),
		PidAlive: it.pidAlive, Log: orNil(it.log), Report: orNil(it.report), LastEvent: it.lastEvent()}
	if withEvents {
		events := append([]event{}, it.lastEvents(10)...)
		p.Events = &events
	}
	return p
}

// facts are the short lines under a row of the table.
func (k *kickoff) facts(it *item) []string {
	var out, line []string
	if it.started != nil {
		line = append(line, "started "+local(it.started))
	}
	if it.ended != nil {
		how := ""
		if it.state == "exited" {
			how = " (" + it.result + ")"
		}
		line = append(line, "ended "+local(it.ended)+how)
	}
	if it.session != "" {
		line = append(line, "session "+it.session)
	}
	if it.pid != "" {
		line = append(line, "pid "+it.pidText())
	}
	if it.state == "quiet" {
		line = append(line, fmt.Sprintf("no report for %d hours", k.hoursSince(*it.started)))
	}
	if it.state == "overdue" {
		line = append(line, "has not started; run: kickoff doctor "+it.name)
	}
	if len(line) > 0 {
		out = append(out, strings.Join(line, ", "))
	}
	if it.log != "" {
		out = append(out, "log: "+k.short(it.log))
	}
	if it.report != "" {
		out = append(out, "report: "+k.short(it.report))
	}
	if e := it.lastEvent(); e != nil {
		out = append(out, "last: "+k.eventText(*e))
	}
	return out
}

func (k *kickoff) watchLine() string {
	w := k.watchLast()
	if w == nil {
		return "The hourly check has never run here. Turn it on: kickoff cron-install watch"
	}
	line := "The hourly check last ran " + local(w) + "."
	if k.clock-*w > 26*3600 {
		line += fmt.Sprintf(" That is %d hours ago; run: kickoff doctor", k.hoursSince(*w))
	}
	return line
}

// baseName is the last part of a path, "" for none.
func baseName(path string) string {
	path = strings.TrimRight(path, "/")
	return path[strings.LastIndex(path, "/")+1:]
}

func (k *kickoff) cmdStatus(argv []string) int {
	asJSON := false
	var rest []string
	for _, a := range argv {
		if a == "--json" {
			asJSON = true
		} else {
			rest = append(rest, a)
		}
	}
	if len(rest) > 1 || (len(rest) == 1 && strings.HasPrefix(rest[0], "-")) {
		fail("usage: kickoff status [name] [--json]")
	}
	items, _ := k.allItems()
	if len(rest) == 1 {
		items = oneItem(items, rest[0])
	}
	if asJSON {
		doc := struct {
			Now       string       `json:"now"`
			Home      string       `json:"home"`
			WatchLast *string      `json:"watch_last"`
			Kickoffs  []publicItem `json:"kickoffs"`
		}{iso(k.clock), k.kh, isoOrNil(k.watchLast()), []publicItem{}}
		for _, it := range items {
			doc.Kickoffs = append(doc.Kickoffs, it.public(len(rest) == 1))
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		enc.Encode(doc)
		fmt.Print(asciiJSON(b.String()))
		return 0
	}
	if len(rest) == 1 {
		it := items[0]
		ended := ""
		if it.ended != nil {
			ended = local(it.ended) + " (" + it.result + ")"
		}
		for _, row := range [][2]string{
			{"name", it.name}, {"state", it.state}, {"starts", "on or after " + it.date + " at " + it.at},
			{"runner", it.runner}, {"repo", it.repo}, {"profile", it.profile}, {"label", it.label}, {"ticket", it.ticket},
			{"started", local(it.started)}, {"ended", ended}, {"session", it.session}, {"pid", it.pidText()},
			{"log", it.log}, {"report", it.report},
		} {
			if row[1] != "" {
				fmt.Printf("%-9s %s\n", row[0]+":", row[1])
			}
		}
		if it.state == "quiet" {
			fmt.Printf("It has not reported for %d hours.\n", k.hoursSince(*it.started))
		}
		if it.state == "overdue" {
			fmt.Println("It has not started. Run: kickoff doctor " + it.name)
		}
		fmt.Println()
		if len(it.events) == 0 {
			fmt.Println("No events recorded for it.")
			return 0
		}
		fmt.Println("Last events:")
		for _, e := range it.lastEvents(10) {
			fmt.Println("  " + clip(k.eventText(e), tableWidth-2))
		}
		return 0
	}
	if len(items) == 0 {
		fmt.Println("No kickoffs. Schedule one with: kickoff add")
	} else {
		const row = "%-20s %-9s %-10s %-5s %-8s %-16s %s"
		fmt.Println(strings.TrimRight(fmt.Sprintf(row, "NAME", "STATE", "DATE", "AT", "RUNNER", "REPO", "LABEL"), " "))
		for _, it := range items {
			label := it.label
			if label == "" {
				label = it.ticket
			}
			fmt.Println(strings.TrimRight(fmt.Sprintf(row, clip(it.name, 20), it.state, it.date, it.at, clip(it.runner, 8),
				clip(baseName(it.repo), 16), clip(label, tableWidth-74)), " "))
			for _, line := range k.facts(it) {
				if !strings.HasPrefix(line, "log:") && !strings.HasPrefix(line, "report:") {
					line = clip(line, tableWidth-4)
				}
				fmt.Println("    " + line)
			}
		}
	}
	fmt.Println()
	fmt.Println(k.watchLine())
	return 0
}
