package main

// kickoff _cron: run the due lines of one crontab file, as the plain user.
//
// Why this and not the cron daemon: Debian's cron must run as root (it switches
// user for every job and keeps its files under /var/spool). The kickoff
// container runs as a plain user with no way to become root, so a real cron
// cannot start in it. This loop does the one thing kickoff needs: once a minute
// it reads the crontab file on the volume and starts every line whose five time
// fields match the local time. The file is written by container/crontab, which
// stands in for the `crontab` command, so the rest of kickoff is unchanged.
//
// Understood: the five fields with numbers, *, lists (1,5), ranges (1-5), steps
// (*/10, 1-30/5), month and weekday names, and NAME=value lines. Not understood
// (logged once and skipped): @reboot and the other @ words. A % in a command is
// an ordinary character here, not a line end as it is in cron. A minute that
// passes while the container is stopped is not made up afterwards; kickoff's
// own line runs every day, so a missed start happens the next day.
//
// Files, next to the crontab: cron.log (what was started, and what the jobs
// printed) and cron.heartbeat (touched every minute; the health check reads it).
//
//	kickoff _cron                      the loop
//	kickoff _cron --due "<five fields>"   does this match the current minute? For testing a line.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

var (
	cronNames = [5]map[string]int{nil, nil, nil,
		{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12},
		{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}}
	cronRanges    = [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	cronAssignRE  = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$`)
	errNotAField  = errors.New("not a time field")
	cronTimeStart = regexp.MustCompile(`^[0-9*]`)
)

// cronField is the set of values one time field allows: the minute, hour, day
// of the month, month or day of the week, by i.
func cronField(text string, i int) (map[int]bool, error) {
	lo, hi := cronRanges[i][0], cronRanges[i][1]
	value := func(s string) (int, error) {
		if n, named := cronNames[i][s]; named {
			return n, nil
		}
		return strconv.Atoi(s)
	}
	out := map[int]bool{}
	for _, part := range strings.Split(strings.ToLower(text), ",") {
		step := 1
		if p, s, stepped := strings.Cut(part, "/"); stepped {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 {
				return nil, errNotAField
			}
			part, step = p, n
		}
		var a, b int
		var err1, err2 error
		if from, to, isRange := strings.Cut(part, "-"); part == "*" {
			a, b = lo, hi
		} else if isRange {
			a, err1 = value(from)
			b, err2 = value(to)
		} else if a, err1 = value(part); step == 1 {
			b = a
		} else {
			b = hi
		}
		if err1 != nil || err2 != nil || a < lo || b > hi || a > b {
			return nil, errNotAField
		}
		for v := a; v <= b; v += step {
			out[v] = true
		}
	}
	if i == 4 && out[7] { // 0 and 7 are both Sunday
		out[0] = true
	}
	return out, nil
}

// cronDue says whether the five fields match local time t, by cron's rule for
// the two day fields: when both are given, either is enough.
func cronDue(fields []string, t time.Time) (bool, error) {
	if len(fields) != 5 {
		return false, errNotAField
	}
	var sets [5]map[int]bool
	for i, f := range fields {
		var err error
		if sets[i], err = cronField(f, i); err != nil {
			return false, err
		}
	}
	if !sets[0][t.Minute()] || !sets[1][t.Hour()] || !sets[3][int(t.Month())] {
		return false, nil
	}
	dom, dow := sets[2][t.Day()], sets[4][int(t.Weekday())]
	if strings.HasPrefix(fields[2], "*") || strings.HasPrefix(fields[4], "*") {
		return dom && dow, nil
	}
	return dom || dow, nil
}

// cronLine reads one line of the crontab. It is a setting (NAME=value), or a
// job with five time fields and a command, or neither (a blank or a comment).
func cronLine(raw string) (name, value string, fields []string, command string, kind string) {
	line := strings.TrimSpace(raw)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", nil, "", ""
	}
	// The first five words, and the rest of the line as it stands.
	rest := line
	for len(fields) < 5 && rest != "" {
		end := strings.IndexFunc(rest, unicode.IsSpace)
		if end < 0 {
			end = len(rest)
		}
		fields = append(fields, rest[:end])
		rest = strings.TrimLeftFunc(rest[end:], unicode.IsSpace)
	}
	if m := cronAssignRE.FindStringSubmatch(line); m != nil && !(len(fields) == 5 && rest != "" && cronTimeStart.MatchString(fields[0])) {
		v := strings.TrimSpace(m[2])
		if n := len(v); n >= 2 && v[0] == v[n-1] && (v[0] == '\'' || v[0] == '"') {
			v = v[1 : n-1]
		}
		return m[1], v, nil, "", "setting"
	}
	if len(fields) < 5 || rest == "" {
		return "", "", nil, "", "unknown"
	}
	return "", "", fields, rest, "job"
}

// scheduler is the loop's files and what it remembers.
type scheduler struct {
	file, log, beat, home string
	warned                map[string]bool
}

func (s *scheduler) say(format string, a ...any) {
	line := now() + " " + fmt.Sprintf(format, a...)
	appendLine(s.log, line)
	fmt.Println(line)
}

// tick starts every line that is due at local time t.
func (s *scheduler) tick(t time.Time) {
	data, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		s.say("cannot read %s: %s", s.file, errnoText(err))
		return
	}
	env := map[string]string{}
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		env[name] = value
	}
	for _, raw := range strings.Split(string(data), "\n") {
		raw = strings.TrimSuffix(raw, "\r")
		name, value, fields, command, kind := cronLine(raw)
		switch kind {
		case "":
			continue
		case "setting": // sets the environment of the lines after it, as in cron
			env[name] = value
			continue
		}
		due, err := false, errNotAField
		if kind == "job" {
			due, err = cronDue(fields, t)
		}
		if err != nil {
			if !s.warned[raw] {
				s.warned[raw] = true
				s.say("skipped a line this scheduler does not understand: %s", raw)
			}
			continue
		}
		if !due {
			continue
		}
		s.say("starting: %s", command)
		out, err := os.OpenFile(s.log, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
		if err == nil {
			cmd := exec.Command("/bin/bash", "-c", command)
			cmd.Stdout, cmd.Stderr, cmd.Dir = out, out, s.home
			for name, value := range env {
				cmd.Env = append(cmd.Env, name+"="+value)
			}
			// Its own session, so a job (and the agent it starts) is not tied to this loop.
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if err = cmd.Start(); err == nil {
				go cmd.Wait() // so that a job that has ended does not linger
			}
			out.Close()
		}
		if err != nil {
			s.say("could not start: %s (%s)", command, startError(err))
		}
	}
}

func (k *kickoff) cmdScheduler(argv []string) int {
	if len(argv) == 2 && argv[0] == "--due" {
		due, err := cronDue(strings.Fields(argv[1]), time.Now())
		if err != nil {
			fmt.Fprintf(os.Stderr, "kickoff: not five time fields: %s\n", argv[1])
			return 1
		}
		if due {
			fmt.Println("yes")
		} else {
			fmt.Println("no")
		}
		return 0
	}
	if len(argv) != 0 {
		fail(`usage: kickoff _cron [--due "<five fields>"]`)
	}
	file := envOr("KICKOFF_CRON_FILE", "/data/crontab")
	dir := filepath.Dir(file)
	s := &scheduler{file: file, log: dir + "/cron.log", beat: dir + "/cron.heartbeat", home: k.home, warned: map[string]bool{}}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-stop
		os.Exit(0)
	}()
	s.say("scheduler started: reading %s every minute, clock %s", file, time.Now().Format("15:04 MST"))
	last := time.Now().Unix() / 60
	for {
		os.WriteFile(s.beat, []byte(now()+"\n"), 0o666)
		at := time.Now()
		time.Sleep(time.Minute - time.Duration(at.Second())*time.Second - time.Duration(at.Nanosecond()) + 50*time.Millisecond)
		minute := time.Now().Unix() / 60
		if minute == last {
			continue
		}
		if minute-last > 1 {
			s.say("was asleep for %d minutes; those minutes are not made up", minute-last-1)
		}
		last = minute
		s.tick(time.Unix(minute*60, 0))
	}
}
