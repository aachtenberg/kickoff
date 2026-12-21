package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseUTC(t *testing.T) {
	for in, want := range map[string]float64{
		"2027-01-10T12:00:00Z":      1799582400,
		" 2027-01-10T12:00:00Z\n":   1799582400,
		"2027-01-10T14:00:00+02:00": 1799582400,
		"2027-01-10T12:00:00.500Z":  1799582400.5,
		"2027-03-01T00:00:00.000Z":  1803859200,
		"2027-01-10T12:00:00":       1799582400, // no zone is UTC
		"2027-01-10 12:00:00":       1799582400,
		"2027-01-10":                1799539200,
		"1799582400":                1799582400,
		"1799582400.75":             1799582400.75,
	} {
		if got, ok := parseUTC(in); !ok || got != want {
			t.Errorf("parseUTC(%q) = %v, %v; want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "  ", "garbage", "2027-13-01T00:00:00Z", "12:00", "-5", "1e9"} {
		if got, ok := parseUTC(in); ok {
			t.Errorf("parseUTC(%q) = %v, and it is not a time", in, got)
		}
	}
}

func TestDueTime(t *testing.T) {
	at := func(y, m, d, h, min int) float64 {
		return float64(time.Date(y, time.Month(m), d, h, min, 0, 0, time.Local).Unix())
	}
	for _, c := range []struct {
		date, at string
		want     float64
	}{
		{"2027-01-11", "09:07", at(2027, 1, 11, 9, 7)},
		{"2027-01-11", "", at(2027, 1, 11, 9, 7)}, // no time is 09:07
		{"2028-02-29", "23:59", at(2028, 2, 29, 23, 59)},
		{"2027-1-4", "9:07", at(2027, 1, 4, 9, 7)},
	} {
		if got := dueTime(c.date, c.at); got == nil || *got != c.want {
			t.Errorf("dueTime(%q, %q) = %v, want %v", c.date, c.at, got, c.want)
		}
	}
	for _, c := range [][2]string{{"2027-02-30", "09:07"}, {"not-a-date", "09:07"}, {"2027-01-11", "24:00"}, {"2027-01-11", "09:60"}, {"", ""}} {
		if got := dueTime(c[0], c[1]); got != nil {
			t.Errorf("dueTime(%q, %q) = %v, and it is not a time", c[0], c[1], *got)
		}
	}
}

func TestDaysUntil(t *testing.T) {
	k := &kickoff{clockDay: "2027-01-10"}
	for date, want := range map[string]int{"2027-01-10": 0, "2027-01-11": 1, "2027-01-09": -1, "2027-03-01": 50, "2028-01-10": 365} {
		if got, ok := k.daysUntil(date); !ok || got != want {
			t.Errorf("daysUntil(%q) = %d, %v; want %d", date, got, ok, want)
		}
	}
	if _, ok := k.daysUntil("soon"); ok {
		t.Error("a date that is not one was counted")
	}
	k.clockDay = "nonsense"
	if _, ok := k.daysUntil("2027-01-11"); ok {
		t.Error("days were counted from a day that is not one")
	}
}

func TestClip(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{{"short", 10, "short"}, {"exactly-10", 10, "exactly-10"}, {"eleven-long", 10, "eleven-l.."}, {"ünïcödé-long", 10, "ünïcödé-.."}, {"abc", 1, ".."}, {"", 0, ""}} {
		if got := clip(c.in, c.n); got != c.want {
			t.Errorf("clip(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

func TestAsciiJSON(t *testing.T) {
	for in, want := range map[string]string{
		"plain":       `"plain"`,
		"é":           `"\u00e9"`,
		"a\u2028b":    `"a\u2028b"`,
		"😀":           `"\ud83d\ude00"`,
		"del\x7f":     `"del\u007f"`,
		"<b> & \"q\"": `"<b> & \"q\""`,
		"tab\tnl\n":   `"tab\tnl\n"`,
	} {
		got := jsonString(in)
		var back string
		if got != want || json.Unmarshal([]byte(got), &back) != nil || back != in {
			t.Errorf("jsonString(%q) = %s, want %s (read back as %q)", in, got, want, back)
		}
	}
}

func TestParseEvent(t *testing.T) {
	e, ok := parseEvent(`{"ts": "2027-01-10T01:00:05Z", "name": "a", "event": "started", "runner": "codex", "session": "", "pid": 4242, "odd": true, "none": null, "name": "b"}`)
	if !ok {
		t.Fatal("a good line was not read")
	}
	if got := strings.Join(e.keys, " "); got != "ts name event runner session pid odd none" {
		t.Errorf("keys are not in the order written: %s", got)
	}
	if e.str("name") != "b" || e.str("event") != "started" || e.str("pid") != "" || e.text("pid") != "4242" || e.text("session") != "" || e.text("absent") != "" {
		t.Errorf("values: name %q event %q pid %q/%q", e.str("name"), e.str("event"), e.str("pid"), e.text("pid"))
	}
	k := &kickoff{}
	if got, want := k.eventText(e), whole(1799542805).Format("2006-01-02 15:04")+"  started  runner=codex pid=4242 odd=True none=None"; got != want {
		t.Errorf("eventText = %q, want %q", got, want)
	}
	if out, _ := json.Marshal(e); string(out) != `{"ts":"2027-01-10T01:00:05Z","name":"b","event":"started","runner":"codex","session":"","pid":4242,"odd":true,"none":null}` {
		t.Errorf("written back as %s", out)
	}
	for _, line := range []string{
		"", "not json", `["a", "list"]`, `"text"`, `{"no": "event key"}`, `{"ts":"x","name":"a","eve`,
		`{"event": "x"} trailing`, `{"event": "x",}`, `{"event" "x"}`,
	} {
		if _, ok := parseEvent(line); ok {
			t.Errorf("%q was read as an event", line)
		}
	}
	if e, ok := parseEvent(`{"event":"watch"}`); !ok || k.eventText(e) != "?  watch" {
		t.Errorf("an event with no time: %v %q", ok, k.eventText(e))
	}
}

func TestStates(t *testing.T) {
	k, write := scratch(t)
	k.clock, _ = parseUTC("2027-01-10T12:00:00Z")
	utc := time.FixedZone("UTC", 0)
	day := func(d, h int) string {
		return time.Date(2027, 1, d, h, 7, 0, 0, utc).In(time.Local).Format("2006-01-02")
	}
	hm := func(d, h int) string { return time.Date(2027, 1, d, h, 7, 0, 0, utc).In(time.Local).Format("15:04") }
	task := func(name string, d, h int, extra string) {
		write("tasks/"+name+".conf", "date="+day(d, h)+"\nat="+hm(d, h)+"\nrepo=/repo\n"+extra)
	}
	write("profiles/acme.conf", "quiet_hours=6\nrunner=codex\n")
	task("soon", 11, 9, "")
	task("yday", 9, 13, "") // less than a day late: cron tries again the next day
	task("late", 7, 9, "")
	task("going", 10, 9, "")
	task("silent", 10, 1, "profile=acme\n")
	task("stuck", 9, 9, "runner=opencode\n")
	task("done-ok", 5, 9, "")
	task("asked", 5, 9, "")
	task("died", 5, 9, "")
	task("cut", 5, 9, "")
	write("state/going.done", "2027-01-10T09:07:05Z\n")
	write("state/silent.done", "2027-01-10T01:00:05Z\n")
	write("state/stuck.done", "2027-01-09T09:07:05Z\n")
	write("state/stuck.pid", "999999999\n")
	for name, how := range map[string]string{"done-ok": " finished", "asked": " blocked", "died": " exited:3", "cut": ""} {
		write("state/"+name+".done", "2027-01-05T09:07:05Z\n")
		write("state/"+name+".ended", "2027-01-05T11:30:00Z"+how+"\n")
	}
	write("events.jsonl", `{"ts":"2027-01-10T01:00:05Z","name":"silent","event":"started","session":"1a2b3c4d","pid":""}`+"\n"+
		`{"ts":"2027-01-10T01:00:06Z","name":"silent","event":"notice","route":"slack","code":"200"}`+"\nbroken")
	items, events := k.allItems()
	got := map[string]*item{}
	for _, it := range items {
		got[it.name] = it
	}
	for name, want := range map[string]string{
		"soon": "waiting", "yday": "waiting", "late": "overdue", "going": "running", "silent": "quiet", "stuck": "quiet",
		"done-ok": "finished", "asked": "blocked", "died": "exited", "cut": "exited",
	} {
		if got[name] == nil || got[name].state != want {
			t.Errorf("%s is %v, want %s", name, got[name], want)
		}
	}
	if len(events) != 2 || len(items) != 10 {
		t.Errorf("%d events and %d kickoffs", len(events), len(items))
	}
	s := got["silent"]
	if s.runner != "codex" || s.session != "1a2b3c4d" || s.pid != "" || s.pidAlive != nil || len(s.events) != 2 || iso(*s.started) != "2027-01-10T01:00:05Z" {
		t.Errorf("silent: %+v", s)
	}
	if st := got["stuck"]; st.runner != "opencode" || st.pid != "999999999" || st.pidAlive == nil || *st.pidAlive {
		t.Errorf("stuck: runner %s pid %s alive %v", st.runner, st.pid, st.pidAlive)
	}
	if got["died"].result != "exited:3" || got["cut"].result != "exited" || got["soon"].result != "" || got["soon"].started != nil {
		t.Errorf("results: died %q cut %q soon %q", got["died"].result, got["cut"].result, got["soon"].result)
	}
	// An hour and a half on, yesterday's kickoff is more than a day late.
	k.clock += 5400
	if it := k.loadItem("yday", nil); it.state != "overdue" {
		t.Errorf("yday an hour and a half later is %s", it.state)
	}
	if !pidAlive(" "+strconv.Itoa(os.Getpid())+"\n") || pidAlive("") || pidAlive("0") || pidAlive("-1") || pidAlive("x") {
		t.Error("pidAlive is wrong about this process or about a pid that is not one")
	}
}

func TestCronView(t *testing.T) {
	c := cronView{lines: []string{
		"MAILTO=x",
		` PATH = "/opt/bin:/usr/bin" `,
		"7 9 * * * /home/u/.local/bin/kickoff run soon",
		"7 9 * * * KICKOFF_HOME=/x /opt/kickoff run later",
		"7 9 * * * /opt/kickoff run watch",
		"17 3 * * * /opt/kickoff watch",
		"1 1 * * * /opt/notkickoff run other",
	}}
	for name, want := range map[string]bool{"soon": true, "later": true, "watch": true, "other": false, "so": false, "run": false} {
		if got := c.hasRun(name); got != want {
			t.Errorf("hasRun(%q) = %v", name, got)
		}
	}
	if w := c.watch(); len(w) != 7 || w[1] != "3" {
		t.Errorf("watch() = %v", w)
	}
	if c.path() != "/opt/bin:/usr/bin" || (cronView{}).path() != "/usr/bin:/bin" || (cronView{}).watch() != nil {
		t.Errorf("path() = %q", c.path())
	}
}

func TestWhich(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(dir+"/a", 0o755)
	os.MkdirAll(dir+"/b/tool", 0o755) // a directory is not a command
	os.WriteFile(dir+"/a/plain", []byte("x"), 0o644)
	os.WriteFile(dir+"/b/plain", []byte("x"), 0o755)
	os.WriteFile(dir+"/b/tool2", []byte("x"), 0o755)
	path := dir + "/none:" + dir + "/a/:" + dir + "/b"
	for name, want := range map[string]string{
		"plain": dir + "/b/plain", "tool": "", "tool2": dir + "/b/tool2", "absent": "",
		dir + "/b/plain": dir + "/b/plain", dir + "/a/plain": "", dir + "/nope": "",
	} {
		if got := which(name, path); got != want {
			t.Errorf("which(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestMarkers(t *testing.T) {
	k, write := scratch(t)
	k.clock, _ = parseUTC("2027-01-10T12:00:00Z")
	for text, want := range map[string][2]int{
		"2027-01-10T00:00:00Z sent\n": {0, 0}, "2027-01-10T00:00:00Z ok\n": {0, 0}, "2027-01-10T00:00:00Z unsent 1\n": {1, 1},
		"2027-01-10T00:00:00Z unsent 23\n": {1, 23}, "2027-01-10T00:00:00Z unsent 24\n": {0, 24}, "2027-01-10T00:00:00Z unsent x\n": {0, 0},
		"junk\n": {0, 0}, "": {0, 0},
	} {
		write("state/m", text)
		open, tries := markerOpen(k.path("state/m"))
		if open != (want[0] == 1) || tries != want[1] {
			t.Errorf("markerOpen(%q) = %v, %d", text, open, tries)
		}
	}
	if open, tries := markerOpen(k.path("state/none")); !open || tries != 0 {
		t.Error("a marker that is not there is not open")
	}
	k.markSent(k.path("state/new/a.quiet"), false, 3)
	k.markSent(k.path("state/new/b.quiet"), true, 3)
	if a, b := readText(k.path("state/new/a.quiet")), readText(k.path("state/new/b.quiet")); a != "2027-01-10T12:00:00Z unsent 3\n" || b != "2027-01-10T12:00:00Z sent\n" {
		t.Errorf("markers written: %q %q", a, b)
	}
}

func TestMetricsText(t *testing.T) {
	k, write := scratch(t)
	k.clock, _ = parseUTC("2027-01-10T12:00:00Z")
	write("tasks/odd.conf", "date=nope\nprofile=p\nrunner=we\"ird\\one\n")
	write("state/watch.last", "2027-01-10T11:17:00Z\n")
	write("events.jsonl", `{"name":"a","event":"notice","route":"slack","code":"200"}`+"\n"+`{"name":"a","event":"notice","route":"slack","code":"200"}`+"\n"+
		`{"name":"a","event":"notice","route":"ntfy","code":"500"}`+"\n"+`{"name":"a","event":"notice","route":"none","code":""}`+"\n"+`{"name":"a","event":"notice"}`+"\n")
	got := k.metricsText()
	for _, want := range []string{
		`kickoff_state{name="odd",state="waiting",profile="p",runner="we\"ird\\one"} 1` + "\n",
		"kickoff_watch_last_run_timestamp_seconds 1799579820\n",
		`kickoff_notices_total{route="none",result="not_sent"} 2` + "\n" + `kickoff_notices_total{route="ntfy",result="failed"} 1` + "\n" + `kickoff_notices_total{route="slack",result="sent"} 2` + "\n",
		"# TYPE kickoff_due_timestamp_seconds gauge\n# HELP kickoff_started_timestamp_seconds",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("metrics lack %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "# HELP ") != 6 || strings.Count(got, "# TYPE ") != 6 || !strings.HasSuffix(got, "\n") {
		t.Errorf("not six families:\n%s", got)
	}
	dir := t.TempDir()
	if err := k.writeTextfile(dir); err != nil || readText(dir+"/kickoff.prom") != got {
		t.Errorf("writeTextfile: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("a temporary file was left: %v", entries)
	}
	if st, _ := os.Stat(dir + "/kickoff.prom"); st.Mode().Perm() != 0o644 {
		t.Errorf("kickoff.prom has mode %o", st.Mode().Perm())
	}
	if k.writeTextfile(dir+"/no/such") == nil {
		t.Error("a directory that is not there was written to")
	}
}

func TestClaudeTrusts(t *testing.T) {
	k, write := scratch(t)
	for text, want := range map[string][2]bool{
		`{"projects": {"/repo": {"hasTrustDialogAccepted": true}}}`:  {true, true},
		`{"projects": {"/repo": {"hasTrustDialogAccepted": "yes"}}}`: {false, true},
		`{"projects": {"/other": {"hasTrustDialogAccepted": true}}}`: {false, true},
		`{"projects": []}`: {false, true},
		`{}`:               {false, true},
		`[]`:               {false, false},
		`{`:                {false, false},
	} {
		write("claude.json", text)
		t.Setenv("KICKOFF_CLAUDE_JSON", k.path("claude.json"))
		if trusted, known := k.claudeTrusts("/repo"); trusted != want[0] || known != want[1] {
			t.Errorf("claudeTrusts with %s = %v, %v", text, trusted, known)
		}
	}
	t.Setenv("KICKOFF_CLAUDE_JSON", k.path("none.json"))
	if _, known := k.claudeTrusts("/repo"); known {
		t.Error("a file that is not there was read")
	}
}
