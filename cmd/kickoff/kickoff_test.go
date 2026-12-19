package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// scratch is a kickoff with a home of its own, and a helper that writes files into it.
func scratch(t *testing.T) (*kickoff, func(rel, text string)) {
	t.Helper()
	dir := t.TempDir()
	k := &kickoff{self: "/opt/kickoff/kickoff", home: dir + "/user", kh: dir + "/kh", defaultKH: dir + "/user/.local/share/kickoffs", claude: "claude", opencode: "opencode", codex: "codex", today: "2027-01-01"}
	write := func(rel, text string) {
		t.Helper()
		p := k.path(rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return k, write
}

func TestConfValue(t *testing.T) {
	k, write := scratch(t)
	write("c", "# repo=/commented\n  # repo=/indented\nrepos=/longer-key\n repo=/leading-space\nrepo=/first\nrepo=/second\nurl=http://x/?a=b\ndq=\"two words\"\nsq='it''s'\nhalf=\"open\nempty=\n")
	for key, want := range map[string]string{
		"repo": "/first", "repos": "/longer-key", "url": "http://x/?a=b", "dq": "two words", "sq": "it''s",
		"half": "\"open", "empty": "", "absent": "", "rep": "",
	} {
		if got := confValue(k.path("c"), key); got != want {
			t.Errorf("confValue(%q) = %q, want %q", key, got, want)
		}
	}
	if got := confValue(k.path("no-such-file"), "repo"); got != "" {
		t.Errorf("a file that is not there gave %q", got)
	}
}

func TestSetting(t *testing.T) {
	k, write := scratch(t)
	write("config", "runner=codex\nntfy_topic=all\ngrant_file=~/grant.json\n")
	write("profiles/acme.conf", "runner=opencode\ntitle_prefix=Acme\n")
	for _, c := range []struct{ profile, key, want string }{
		{"acme", "runner", "opencode"},                 // the profile decides
		{"acme", "ntfy_topic", "all"},                  // else the config
		{"", "runner", "codex"},                        // no profile
		{"other", "runner", "codex"},                   // a profile with no file
		{"acme", "grant_file", k.home + "/grant.json"}, // a leading ~ is the home
		{"acme", "absent", ""},
	} {
		if got := k.setting(c.profile, c.key); got != c.want {
			t.Errorf("setting(%q, %q) = %q, want %q", c.profile, c.key, got, c.want)
		}
	}
	if k.kind("acme") != "Acme kickoff" || k.kind("") != "Kickoff" {
		t.Errorf("kind: %q, %q", k.kind("acme"), k.kind(""))
	}
}

func TestCronIsOurs(t *testing.T) {
	for _, c := range []struct {
		line, what string
		want       bool
	}{
		{"7 9 * * * /home/u/.local/bin/kickoff run a", "run a", true},
		{"7 9 * * * KICKOFF_HOME=/x /opt/kickoff run a", "run a", true},
		{"7 9 * * * kickoff run a", "run a", true},
		{"7 9 * * *\t/opt/kickoff  run   a  ", "run a", true},
		{"7 9 * * * /opt/kickoff run ab", "run a", false}, // a name that only starts the same
		{"7 9 * * * /opt/kickoff run a", "run ab", false},
		{"7 9 * * * /opt/notkickoff run a", "run a", false},
		{"7 9 * * * /opt/kickoff run a # note", "run a", false},
		{"17 * * * * /opt/kickoff watch", "watch", true},
		{"7 9 * * * /opt/kickoff run watch", "watch", false}, // a kickoff that is named watch
		{"17 * * * * /opt/kickoff watch", "run watch", false},
		{"kickoff watch", "watch", true},
		{"watch", "watch", false},
		{"", "watch", false},
	} {
		if got := cronIsOurs(c.line, c.what); got != c.want {
			t.Errorf("cronIsOurs(%q, %q) = %v, want %v", c.line, c.what, got, c.want)
		}
	}
}

func TestCronWithout(t *testing.T) {
	other, ours := "* * * * * /usr/local/bin/job.sh", "7 9 * * * /opt/kickoff run a"
	for _, c := range []struct {
		cur, want string
		n         int
	}{
		{other + "\n" + ours, other, 1},
		{ours + "\n" + other, other, 1},
		{ours, "", 1},
		{other + "\n\n" + ours, other, 1}, // a blank line before ours does not stop it
		{other + "\n\n# note\n" + ours + "\n\n" + other, other + "\n\n# note\n\n" + other, 1},
		{other, other, 0},
		{"", "", 0},
		{ours + "\n" + ours, "", 2},
	} {
		if got, n := cronWithout(c.cur, "run a"); got != c.want || n != c.n {
			t.Errorf("cronWithout(%q) = %q, %d; want %q, %d", c.cur, got, n, c.want, c.n)
		}
	}
}

func TestResolveDate(t *testing.T) {
	for arg, want := range map[string]string{
		"2027-01-04": "2027-01-04", "2028-02-29": "2028-02-29", "+0d": "2027-01-30", "+3d": "2027-02-02",
		"+2w": "2027-02-13", "+400d": "2028-03-05",
		"2027-02-29": "", "2027-02-30": "", "2027-13-01": "", "27-01-04": "", "2027-1-4": "", "+3m": "",
		"+12345d": "", "3d": "", "+d": "", "tomorrow": "", "": "", " 2027-01-04": "",
	} {
		got, ok := resolveDate(arg, "2027-01-30")
		if got != want || ok != (want != "") {
			t.Errorf("resolveDate(%q) = %q, %v; want %q", arg, got, ok, want)
		}
	}
	if _, ok := resolveDate("+3d", "not a day"); ok {
		t.Error("+3d from a day that is not one was taken")
	}
}

func TestCronWhen(t *testing.T) {
	for at, want := range map[string]string{
		"09:07": "7 9", "00:00": "0 0", "23:59": "59 23", "14:30": "30 14",
		"24:00": "", "9:07": "", "09:60": "", "0907": "", "7pm": "", "": "", "09:07 ": "",
	} {
		got, ok := cronWhen(at)
		if got != want || ok != (want != "") {
			t.Errorf("cronWhen(%q) = %q, %v; want %q", at, got, ok, want)
		}
	}
}

func TestShellWord(t *testing.T) {
	for in, want := range map[string]string{
		"--bg": "--bg", "/a/b.json": "/a/b.json", "a=b:c@d+e": "a=b:c@d+e",
		"Kickoff: one": "'Kickoff: one'", "": "''", "it's": `'it'\''s'`, "$(touch x)": "'$(touch x)'", "*": "'*'",
		"a\tb": `$'a\tb'`, "a\nb'c": `$'a\nb\'c'`,
	} {
		if got := shellWord(in); got != want {
			t.Errorf("shellWord(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestLaunchPlan(t *testing.T) {
	k, write := scratch(t)
	write("grant.json", "{}")
	grant := k.path("grant.json")
	write("profiles/acme.conf", "title_prefix=Acme\npermission_mode=acceptEdits\ngrant_file="+grant+"\nrunner_args=--model  opus $(touch x) *\n")
	write("profiles/own.conf", "runner=custom\nrunner_cmd=cat > out; echo \"$1\"\nrunner_args=one\n")
	write("profiles/half.conf", "runner=custom\n")
	write("profiles/lost.conf", "grant_file="+k.path("no-such-grant")+"\n")
	for name, conf := range map[string]string{
		"a": "profile=acme\n", "o": "profile=acme\nrunner=opencode\n", "c": "profile=acme\nrunner=codex\n", "plain": "profile=\n",
		"own": "profile=own\n", "half": "profile=half\n", "vim": "profile=\nrunner=vim\n", "lost": "profile=lost\n",
	} {
		write("tasks/"+name+".conf", conf)
	}
	for _, c := range []struct{ name, runner, launch, grantAs, err string }{
		{"a", "claude", "claude|--bg|-n|Acme kickoff: a|--permission-mode|acceptEdits|--settings|" + grant + "|--model|opus|$(touch|x)|*", "--settings", ""},
		{"o", "opencode", "opencode|run|--title|Acme kickoff: o|--model|opus|$(touch|x)|*", "OPENCODE_CONFIG", ""},
		{"c", "codex", "codex|exec|--model|opus|$(touch|x)|*", "KICKOFF_GRANT_FILE", ""},
		{"plain", "claude", "claude|--bg|-n|Kickoff: plain", "--settings", ""},
		{"own", "custom", "bash|-c|cat > out; echo \"$1\"|kickoff|one", "KICKOFF_GRANT_FILE", ""},
		{"half", "custom", "", "KICKOFF_GRANT_FILE", "runner=custom needs runner_cmd in the config or the profile"},
		{"vim", "vim", "", "KICKOFF_GRANT_FILE", "unknown runner 'vim' (use claude, opencode, codex or custom)"},
		{"lost", "claude", "claude|--bg|-n|Kickoff: lost|--settings|" + k.path("no-such-grant"), "--settings", "grant_file cannot be read: " + k.path("no-such-grant")},
	} {
		p := k.launchPlan(c.name)
		if p.runner != c.runner || strings.Join(p.launch, "|") != c.launch || p.grantAs != c.grantAs || p.err != c.err {
			t.Errorf("launchPlan(%q) = %s, %q, as %s, err %q", c.name, p.runner, strings.Join(p.launch, "|"), p.grantAs, p.err)
		}
	}
}

func TestEventLine(t *testing.T) {
	line := eventLine("2027-01-04T09:07:00Z", "a", "finished", "text", "Done: \"q\" \\ <b> & é\nnext", "odd")
	// Text outside ASCII is written as \u escapes, as the script wrote it.
	want := `{"ts": "2027-01-04T09:07:00Z", "name": "a", "event": "finished", "text": "Done: \"q\" \\ <b> & \u00e9\nnext"}`
	if line != want {
		t.Errorf("eventLine:\n got %s\nwant %s", line, want)
	}
	var e map[string]string
	if err := json.Unmarshal([]byte(line), &e); err != nil || e["text"] != "Done: \"q\" \\ <b> & é\nnext" {
		t.Errorf("not the JSON it should be: %v %q", err, e["text"])
	}
}

func TestCompose(t *testing.T) {
	k, write := scratch(t)
	write("methodology.md", "How to work.\n")
	write("profiles/acme.md", "About this repo.\n")
	write("tasks/a.conf", "date=2027-01-04\nrepo=/repo\nprofile=acme\nlabel=ACME-1\ncreated=2027-01-01\nticket=T-1\n")
	write("tasks/a.md", "The brief.\n")
	write("tasks/b.conf", "date=2027-01-04\nrepo=/repo\nprofile=acme\nlabel=\nmethodology=no\nreport=yes\n")
	write("tasks/b.md", "No line break at the end")
	cmd := "KICKOFF_HOME=" + k.kh + " /opt/kickoff/kickoff"
	notices := "\nNotices. A \"started\" notice has already been sent for you. Send one more when your turn ends, whichever way it ends: one plain-text line, under about 300 characters."
	want := "Scheduled kickoff: ACME-1. On 2027-01-01 the user set this work to start by itself on or after 2027-01-04, on this machine (" + hostname() + "), in /repo, and to run through their methodology below to the end. They may not be at the keyboard: do not wait for them.\n\n" +
		"Ticket: T-1\n\nThe brief.\n\nAbout this repo.\n\nHow to work.\n" + notices + "\n" +
		"- finished:       " + cmd + " finished a \"what is merged and live; what is waiting on the user\"\n" +
		"- need the user:  " + cmd + " blocked a \"the one question, and what is done so far\"\n" +
		"If you have the PushNotification tool, send the same line through it as well.\n"
	if got := k.compose("a"); got != want {
		t.Errorf("compose(a):\n got %q\nwant %q", got, want)
	}
	got := k.compose("b")
	for _, part := range []string{
		"Scheduled kickoff: b. On an earlier date the user", "and to run to the end.", "\n\nNo line break at the end\nAbout this repo.\n\nNotices.",
		"300 characters. Before that, write your full report to " + k.path("reports/b.md") + ": what you did",
	} {
		if !strings.Contains(got, part) {
			t.Errorf("compose(b) lacks %q:\n%s", part, got)
		}
	}
	if strings.Contains(got, "How to work") || strings.Contains(got, "Ticket:") {
		t.Errorf("compose(b) has the methodology or a ticket line:\n%s", got)
	}
	if arg := k.promptArg("a"); strings.HasSuffix(arg, "\n") || arg+"\n" != want {
		t.Errorf("promptArg is not the prompt without its last line break")
	}
}

func TestCronCmd(t *testing.T) {
	k, _ := scratch(t)
	real := k.home + "/src/kickoff"
	os.MkdirAll(k.home+"/src", 0o755)
	os.MkdirAll(k.home+"/.local/bin", 0o755)
	os.WriteFile(real, nil, 0o755)
	k.self, _ = realpath(real)
	if got := k.cronCmd(); got != "KICKOFF_HOME="+k.kh+" "+k.self {
		t.Errorf("no link: %q", got)
	}
	link := k.home + "/.local/bin/kickoff"
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if got := k.cronCmd(); got != "KICKOFF_HOME="+k.kh+" "+link {
		t.Errorf("a link on PATH is preferred: %q", got)
	}
	k.kh = k.defaultKH
	if got := k.cronCmd(); got != link {
		t.Errorf("the default home is not named: %q", got)
	}
}

func TestReportStart(t *testing.T) {
	k, write := scratch(t)
	write("short", "Line 1\n\nLine 3   \n\n\n")
	write("long", strings.Repeat("é", 2499)+"  "+"TAIL")
	write("exact", strings.Repeat("R", 2500))
	if got := reportStart(k.path("short")); got != "Line 1\n\nLine 3" {
		t.Errorf("short: %q", got)
	}
	if got := reportStart(k.path("long")); got != strings.Repeat("é", 2499)+"\n[cut here; the rest is in the file]" {
		t.Errorf("long: ends %q", got[len(got)-60:])
	}
	if got := reportStart(k.path("exact")); got != strings.Repeat("R", 2500) {
		t.Errorf("exactly 2500 characters is not cut: ends %q", got[len(got)-40:])
	}
}

// A stand-in for Slack and ntfy: answers with a fixed status and keeps what it was sent.
// Each request is answered before the next is sent, and read only after that.
type sink struct {
	*httptest.Server
	mu     sync.Mutex
	got    []*http.Request
	bodies []string // bodies[i] is the body of got[i]
}

func newSink(t *testing.T, status int) *sink {
	s := &sink{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.got, s.bodies = append(s.got, r), append(s.bodies, string(b))
		s.mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestSendNotice(t *testing.T) {
	t.Setenv("KICKOFF_TEST_ANY_WEBHOOK", "1")
	k, write := scratch(t)
	slack, refuses, moved, ntfy := newSink(t, 200), newSink(t, 500), newSink(t, 301), newSink(t, 200)
	write("hook.ok", "\n  "+slack.URL+"/services/T0/B0/secretsecret \"pasted too much\"\n")
	write("hook.refuses", refuses.URL+"/services/T0/B0/secretsecret\n")
	write("hook.moved", moved.URL+"/services/T0/B0/secretsecret\n")
	write("config", "ntfy_url="+ntfy.URL+"/\nntfy_topic=topic\n")
	write("profiles/ok.conf", "slack_webhook_file="+k.path("hook.ok")+"\n")
	write("profiles/refuses.conf", "slack_webhook_file="+k.path("hook.refuses")+"\n")
	write("profiles/moved.conf", "slack_webhook_file="+k.path("hook.moved")+"\n")
	write("profiles/silent.conf", "slack_webhook_file="+k.path("hook.refuses")+"\nntfy_topic=\n")

	if got := k.sendNotice("ok", "T <1> & 2", "Body \"q\" é", "4"); got != "sent (Slack)" {
		t.Fatalf("Slack that accepts: %q", got)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(slack.bodies[0]), &payload); err != nil || payload["text"] != ":warning: *T &lt;1&gt; &amp; 2*\nBody \"q\" é" {
		t.Errorf("Slack was sent %q (%v)", slack.bodies[0], err)
	}
	if r := slack.got[0]; r.URL.Path != "/services/T0/B0/secretsecret" || r.Header.Get("Content-Type") != "application/json" {
		t.Errorf("Slack request: %s %s", r.URL.Path, r.Header.Get("Content-Type"))
	}
	if len(ntfy.got) != 0 {
		t.Errorf("ntfy was sent a notice Slack took")
	}

	for _, profile := range []string{"refuses", "moved"} {
		if got := k.sendNotice(profile, "Title\r\nInjected: x", "plain body", "3"); got != "sent (ntfy)" {
			t.Fatalf("Slack that answers %s falls back to ntfy: %q", profile, got)
		}
	}
	r := ntfy.got[0]
	if r.URL.Path != "/topic" || r.Header.Get("Title") != "Title  Injected: x" || r.Header.Get("Priority") != "3" || r.Header.Get("Tags") != "robot" || r.Header.Get("Injected") != "" || ntfy.bodies[0] != "plain body" {
		t.Errorf("ntfy request: %s %q %q", r.URL.Path, r.Header, ntfy.bodies[0])
	}
	if len(moved.got) != 1 {
		t.Errorf("a redirect was followed or not tried: %d requests", len(moved.got))
	}

	// With ntfy_topic set to nothing in the profile, the config's topic still applies.
	if got := k.sendNotice("silent", "t", "b", "3"); got != "sent (ntfy)" {
		t.Errorf("an empty value in the profile falls back to the config: %q", got)
	}
	write("config", "")
	if got := k.sendNotice("refuses", "nobody", "b", "3"); !strings.HasPrefix(got, "not sent (") {
		t.Errorf("nothing took it: %q", got)
	}
	if got := k.sendNotice("", "nothing set up", "b", "3"); !strings.HasPrefix(got, "not sent (") {
		t.Errorf("nothing configured: %q", got)
	}

	log, _ := os.ReadFile(k.path("kickoff.log"))
	if strings.Contains(string(log), "secretsecret") || strings.Contains(string(log), "/services/") {
		t.Errorf("the webhook URL reached the log:\n%s", log)
	}
	for _, want := range []string{"notice [slack 200]: T <1> & 2", "notice [slack 500]: ", "notice [slack 301]: ", "notice [ntfy 200]: ", "notice [not sent]: nobody"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
	events, _ := os.ReadFile(k.path("events.jsonl"))
	lines := strings.Split(strings.TrimSpace(string(events)), "\n")
	var last map[string]string
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || last["route"] != "none" || last["code"] != "" || last["event"] != "notice" {
		t.Errorf("the last event: %v %v", last, err)
	}
	var refused map[string]string
	json.Unmarshal([]byte(lines[len(lines)-2]), &refused)
	if refused["route"] != "none" || refused["code"] != "500" {
		t.Errorf("a notice only Slack was asked about keeps Slack's answer: %v", refused)
	}
}

func TestWebhookRule(t *testing.T) {
	for hook, want := range map[string]bool{
		"https://hooks.slack.com/services/T0AB/B0CD/abcDEF123": true,
		"http://hooks.slack.com/services/T0AB/B0CD/abcDEF123":  false,
		"https://hooks.slack.com.evil.example/services/T/B/x":  false,
		"https://hooks.slack.com/services/T0AB/B0CD/abc?x=1":   false,
		"https://hooks.slack.com/services/T0AB/B0CD/abc def":   false,
		"": false,
	} {
		if got := slackHookRE.MatchString(hook); got != want {
			t.Errorf("slackHookRE(%q) = %v, want %v", hook, got, want)
		}
	}
}
