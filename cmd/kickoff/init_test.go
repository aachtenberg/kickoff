package main

import (
	"bufio"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	bundled "github.com/aachtenberg/kickoff"
)

func TestRemoteOf(t *testing.T) {
	for url, want := range map[string][2]string{
		"git@github.com:acme/my-app.git":                          {"github.com", "acme/my-app"},
		"https://github.com/acme/web/":                            {"github.com", "acme/web"},
		"https://oauth2:s3cr3ttoken@git.example.com/team/web.git": {"git.example.com", "team/web"},
		"ssh://git@git.example.com:2222/team/two.git":             {"git.example.com", "team/two"},
		"git+ssh://host/~user/repo":                               {"host", "~user/repo"},
		"/srv/git/web.git":                                        {"", ""},
		"https://github.com/acme/we b.git":                        {"", ""}, // a path with a blank is not taken
		"https://bad host/x":                                      {"", ""},
		"":                                                        {"", ""},
	} {
		if host, path := remoteOf(url); host != want[0] || path != want[1] {
			t.Errorf("remoteOf(%q) = %q, %q; want %q, %q", url, host, path, want[0], want[1])
		}
	}
	if host, path := remoteOf("https://oauth2:s3cr3ttoken@git.example.com/team/web.git"); strings.Contains(host+path, "s3cr3t") {
		t.Error("the token in a remote URL came through")
	}
}

func TestProfileGuess(t *testing.T) {
	for repo, want := range map[string]string{
		"/x/My@App": "my-app", "/x/web": "web", "/x/__Odd  Name!!": "odd-name", "/x/a.b_c-d": "a.b_c-d", "/x/---": "repo", "/x/Ünï": "n", "/x/9lives": "9lives",
	} {
		if got := profileGuess(repo); got != want || !nameRE.MatchString(got) {
			t.Errorf("profileGuess(%q) = %q, want %q", repo, got, want)
		}
	}
}

func TestChecks(t *testing.T) {
	for _, c := range []struct {
		name string
		ok   check
		good []string
		bad  []string
	}{
		{"required", required, []string{"x", "two words"}, []string{"", "a\nb", "tab\there"}},
		{"aWord", aWord, []string{"me@example.com", "WEB", "a/b:c+d-e._"}, []string{"", "a b", "a;b", "a\nb", "é"}},
		{"aWebAddress", aWebAddress, []string{"https://acme.atlassian.net", "http://127.0.0.1:8080/x/"}, []string{"", "ftp://x", "https://a b", "acme.atlassian.net", "https://x?q=1"}},
		{"aName", aName, []string{"web", "web-2", "a.b_c"}, []string{"", "Web", "-web", "a b"}},
		{"aFile", aFile, []string{"/x/y", "~/tok"}, []string{"", "/x/a b", "a\nb"}},
	} {
		for _, s := range c.good {
			if why := c.ok(s); why != "" {
				t.Errorf("%s(%q) said %q", c.name, s, why)
			}
		}
		for _, s := range c.bad {
			if c.ok(s) == "" {
				t.Errorf("%s(%q) let it through", c.name, s)
			}
		}
	}
	if got := stripSecret(" 'tok en'\t\"x\"\r\n"); got != "tokenx" {
		t.Errorf("stripSecret = %q", got)
	}
}

// answers makes an interview that reads what is typed from text.
func answers(text string, given map[string]string) *interview {
	if given == nil {
		given = map[string]string{}
	}
	return &interview{given: given, in: bufio.NewReader(strings.NewReader(text))}
}

func TestInterview(t *testing.T) {
	iv := answers("bogus\nCL\n  spaced  \n\nmaybe\nYES\nn\npartial", map[string]string{"merge": "yes", "tracker": "j"})
	if got := iv.pick("runner", "Which?", "codex", "claude", "opencode", "codex"); got != "claude" {
		t.Errorf("a wrong answer, then a unique start in capitals: %q", got)
	}
	if got := iv.ask("waits", "What?", "the default", required); got != "spaced" {
		t.Errorf("an answer is trimmed: %q", got)
	}
	if got := iv.ask("waits", "What?", "the default", required); got != "the default" {
		t.Errorf("an empty answer is the default: %q", got)
	}
	if !iv.yesno("watch", "Watch?", false) {
		t.Error("maybe, then YES, was not yes")
	}
	if iv.yesno("sync", "Sync?", true) {
		t.Error("n was not no")
	}
	if !iv.yesno("merge", "Merge?", false) || iv.pick("tracker", "Where?", "none", "github", "plane", "jira", "none") != "jira" {
		t.Error("an answer given ahead of time was not used")
	}
	if got := iv.ask("waits", "What?", "d", required); got != "partial" || !iv.eof {
		t.Errorf("a last line with no line end: %q, eof %v", got, iv.eof)
	}
	if got := iv.ask("waits", "What?", "after the end", required); got != "after the end" || iv.yesno("skill", "Skill?", true) != true || iv.secret("Token") != "" {
		t.Errorf("after the end of input every question takes its default: %q", got)
	}
	quiet := answers("ignored\n", nil)
	quiet.yes = true
	if quiet.ask("waits", "What?", "d", required) != "d" || quiet.pick("runner", "Which?", "codex", "claude", "codex") != "codex" || quiet.secret("Token") != "" {
		t.Error("--yes asked something")
	}
	if got := answers("'tok en'\n", nil).secret("Token"); got != "token" {
		t.Errorf("secret = %q", got)
	}
}

func TestTrees(t *testing.T) {
	src := fstest.MapFS{"SKILL.md": {Data: []byte("the skill\n")}, "sub/extra.md": {Data: []byte("more\n")}, "bin/tool": {Data: []byte("#!/bin/sh\n"), Mode: 0o755}}
	dst := t.TempDir() + "/skills/kickoff"
	if treesMatch(src, dst) {
		t.Error("a directory that is not there matched")
	}
	if err := os.MkdirAll(dst+"/..", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(src, dst); err != nil || !treesMatch(src, dst) {
		t.Fatalf("copyTree: %v, and the copy matches: %v", err, treesMatch(src, dst))
	}
	if st, _ := os.Stat(dst + "/bin/tool"); st.Mode().Perm()&0o100 == 0 {
		t.Error("a file that could be run cannot be run in the copy")
	}
	if st, _ := os.Stat(dst + "/SKILL.md"); st.Mode().Perm()&0o111 != 0 {
		t.Error("a plain file can be run in the copy")
	}
	os.WriteFile(dst+"/stray.md", []byte("x"), 0o644)
	if treesMatch(src, dst) {
		t.Error("a file only in the copy went unseen")
	}
	os.Remove(dst + "/stray.md")
	os.WriteFile(dst+"/sub/extra.md", []byte("changed\n"), 0o644)
	if treesMatch(src, dst) {
		t.Error("a changed file went unseen")
	}
}

func TestWriteFile(t *testing.T) {
	dir := t.TempDir()
	plain, secret := dir+"/new/dir/a.conf", dir+"/token"
	if err := writeFile(planned{path: plain, body: "x=1", act: "new"}); err != nil || readText(plain) != "x=1\n" {
		t.Fatalf("writeFile: %v %q", err, readText(plain))
	}
	if err := writeFile(planned{path: plain, body: "x=2", act: "replace"}); err != nil || readText(plain) != "x=2\n" || readText(plain+".before-init") != "x=1\n" {
		t.Errorf("replace: %v %q, the old one %q", err, readText(plain), readText(plain+".before-init"))
	}
	os.WriteFile(secret, []byte("old\n"), 0o644)
	if err := writeFile(planned{path: secret, body: "tok", secret: true, act: "replace"}); err != nil || readText(secret) != "tok\n" {
		t.Fatalf("secret: %v", err)
	}
	if st, _ := os.Stat(secret); st.Mode().Perm() != 0o600 {
		t.Errorf("a secret was written with mode %o", st.Mode().Perm())
	}
	left, _ := os.ReadDir(dir)
	for _, e := range left {
		if strings.Contains(e.Name(), ".init.") {
			t.Errorf("a temporary file was left: %s", e.Name())
		}
	}
}

// The files init hands out are built into the program.
func TestBundledFiles(t *testing.T) {
	for _, name := range []string{"examples/methodology.md", "examples/AGENTS-section.md", "skills/kickoff/SKILL.md"} {
		if data, err := fs.ReadFile(bundled.Files, name); err != nil || len(data) == 0 {
			t.Errorf("%s is not in the program: %v", name, err)
		}
	}
}
