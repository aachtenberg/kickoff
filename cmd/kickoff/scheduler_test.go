package main

import (
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func values(set map[int]bool) string {
	var v []int
	for n := range set {
		v = append(v, n)
	}
	sort.Ints(v)
	var s []string
	for _, n := range v {
		s = append(s, strconv.Itoa(n))
	}
	return strings.Join(s, " ")
}

func TestCronField(t *testing.T) {
	for _, c := range []struct {
		text string
		i    int
		want string
	}{
		{"7", 0, "7"}, {"0,15,30,45", 0, "0 15 30 45"}, {"1-5", 0, "1 2 3 4 5"}, {"*/20", 0, "0 20 40"}, {"1-30/10", 0, "1 11 21"},
		{"50/5", 0, "50 55"}, // a number with a step runs to the end of the range
		{"*", 1, "0 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23"}, {"9-17/4", 1, "9 13 17"},
		{"JAN", 3, "1"}, {"feb-apr", 3, "2 3 4"}, {"mar,Jun", 3, "3 6"}, {"*/3", 3, "1 4 7 10"},
		{"mon-fri", 4, "1 2 3 4 5"}, {"7", 4, "0 7"}, {"sun", 4, "0"}, {"5-7", 4, "0 5 6 7"}, {"sat,sun", 4, "0 6"},
	} {
		got, err := cronField(c.text, c.i)
		if err != nil || values(got) != c.want {
			t.Errorf("cronField(%q, %d) = %q, %v; want %q", c.text, c.i, values(got), err, c.want)
		}
	}
	for _, c := range []struct {
		text string
		i    int
	}{{"60", 0}, {"24", 1}, {"0", 2}, {"32", 2}, {"13", 3}, {"8", 4}, {"10-5", 0}, {"*/0", 0}, {"*/x", 0}, {"", 0}, {"-1", 0}, {"1-", 0}, {"1,,2", 0}, {"january", 3}, {"jan", 0}, {"@reboot", 0}} {
		if got, err := cronField(c.text, c.i); err == nil {
			t.Errorf("cronField(%q, %d) = %q, and it is not a field", c.text, c.i, values(got))
		}
	}
}

func TestCronDue(t *testing.T) {
	mon := time.Date(2027, 1, 4, 9, 7, 0, 0, time.UTC)  // a Monday
	sun := time.Date(2027, 1, 3, 0, 15, 0, 0, time.UTC) // a Sunday
	for _, c := range []struct {
		fields string
		t      time.Time
		want   bool
	}{
		{"* * * * *", mon, true}, {"7 9 * * *", mon, true}, {"8 9 * * *", mon, false}, {"7 10 * * *", mon, false}, {"7 9 * 2 *", mon, false},
		{"7 9 4 1 *", mon, true}, {"7 9 5 1 *", mon, false}, {"7 9 * * mon", mon, true}, {"7 9 * * tue", mon, false}, {"7 9 * jan 1-5", mon, true},
		// With both day fields given, either is enough.
		{"7 9 5 * mon", mon, true}, {"7 9 4 * tue", mon, true}, {"7 9 5 * tue", mon, false},
		// A day field that starts with * does not count as given.
		{"7 9 */2 * tue", mon, false}, {"7 9 5 * */1", mon, false},
		{"15 0 * * 0", sun, true}, {"15 0 * * 7", sun, true}, {"15 0 * * sun", sun, true}, {"*/15 */6 * * *", sun, true}, {"15 0 * * 1-6", sun, false},
	} {
		got, err := cronDue(strings.Fields(c.fields), c.t)
		if err != nil || got != c.want {
			t.Errorf("cronDue(%q) at %s = %v, %v; want %v", c.fields, c.t.Format("Mon 2006-01-02 15:04"), got, err, c.want)
		}
	}
	for _, fields := range []string{"7 9 * *", "7 9 * * * *", "61 * * * *", "* * * * 9", "@daily", "1 2 3 x *", ""} {
		if _, err := cronDue(strings.Fields(fields), mon); err == nil {
			t.Errorf("cronDue(%q) took a line that is not five time fields", fields)
		}
	}
	// A field that is wrong stops the line even when an earlier field already does not match.
	if _, err := cronDue(strings.Fields("8 9 * 13 *"), mon); err == nil {
		t.Error("a wrong month was not seen behind a minute that does not match")
	}
}

func TestCronLine(t *testing.T) {
	for _, c := range []struct{ raw, kind, name, value, fields, command string }{
		{"", "", "", "", "", ""}, {"   ", "", "", "", "", ""}, {"  # a comment", "", "", "", "", ""},
		{"PATH=/a:/b", "setting", "PATH", "/a:/b", "", ""}, {" FOO = 'x y' ", "setting", "FOO", "x y", "", ""}, {`BAR="q"`, "setting", "BAR", "q", "", ""},
		{"X=", "setting", "X", "", "", ""}, {"X='", "setting", "X", "'", "", ""}, {"A=1 2 3 4 5 6", "setting", "A", "1 2 3 4 5 6", "", ""},
		{"MAILTO=me * * * * x", "setting", "MAILTO", "me * * * * x", "", ""},
		{"* * * * * cmd arg", "job", "", "", "* * * * *", "cmd arg"},
		{"7 9 * * * KICKOFF_HOME=/x /opt/kickoff run a", "job", "", "", "7 9 * * *", "KICKOFF_HOME=/x /opt/kickoff run a"},
		{"*/5   *\t* * *   echo   spaced   out  ", "job", "", "", "*/5 * * * *", "echo   spaced   out"},
		{"* * * * * date +%F >> x", "job", "", "", "* * * * *", "date +%F >> x"},
		{"@daily a b c d e f", "job", "", "", "@daily a b c d", "e f"}, // five words and more: a job whose fields will not parse
		{"* * * * *", "unknown", "", "", "", ""}, {"@reboot cmd", "unknown", "", "", "", ""}, {"1 2 3", "unknown", "", "", "", ""}, {"5=x", "unknown", "", "", "", ""},
	} {
		name, value, fields, command, kind := cronLine(c.raw)
		if kind != c.kind || name != c.name || value != c.value || strings.Join(fields, " ") != c.fields || command != c.command {
			t.Errorf("cronLine(%q) = %s: %q=%q, %q, %q", c.raw, kind, name, value, strings.Join(fields, " "), command)
		}
	}
}

func TestSchedulerTick(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FROM_OUTSIDE", "outside")
	s := &scheduler{file: dir + "/crontab", log: dir + "/cron.log", beat: dir + "/cron.heartbeat", home: dir, warned: map[string]bool{}}
	s.tick(time.Now()) // no crontab yet: nothing happens, nothing is said
	if there(s.log) {
		t.Errorf("a crontab that is not there was written about: %s", readText(s.log))
	}
	os.WriteFile(s.file, []byte("# c\nMARK=hello\n* * * * * echo \"tick $MARK $FROM_OUTSIDE $PWD\" > "+dir+"/tick; echo printed\n"+
		"0 0 1 1 * echo newyear > "+dir+"/ny\n@reboot echo never\n61 * * * * echo bad\nMARK=later\n* * * * * echo \"$MARK\" > "+dir+"/second\n"), 0o644)
	printed := func() (n int) { // the lines a job printed, not the lines that name its command
		for _, ln := range strings.Split(readText(s.log), "\n") {
			if ln == "printed" {
				n++
			}
		}
		return n
	}
	at := time.Date(2027, 6, 15, 10, 30, 0, 0, time.Local)
	s.tick(at)
	s.tick(at)
	for i := 0; i < 100 && !(notEmpty(dir+"/tick") && notEmpty(dir+"/second") && printed() == 2); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if got := readText(dir + "/tick"); got != "tick hello outside "+dir+"\n" {
		t.Errorf("the job ran with: %q", got)
	}
	if got := readText(dir + "/second"); got != "later\n" {
		t.Errorf("a setting did not reach the line after it: %q", got)
	}
	if there(dir + "/ny") {
		t.Error("a line that is not due ran")
	}
	log := readText(s.log)
	if strings.Count(log, "starting: echo \"tick") != 2 || printed() != 2 {
		t.Errorf("each tick starts the due lines once, and their output is kept:\n%s", log)
	}
	if strings.Count(log, "skipped a line this scheduler does not understand: @reboot echo never") != 1 || strings.Count(log, "does not understand: 61 * * * * echo bad") != 1 {
		t.Errorf("a line that is not understood is said once:\n%s", log)
	}
}
