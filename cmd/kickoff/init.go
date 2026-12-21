package main

// kickoff init: set kickoff up for one repo with a short interview.
//
//	kickoff init [repo-dir]          ask a few questions, show the files, write them
//	kickoff init [repo-dir] --yes    take every default, ask nothing
//
// It finds out what it can (the repo's name, its git remote, which agents are
// installed, a profile this repo already has) and asks only for the rest. It
// writes profiles/<name>.md and profiles/<name>.conf in $KICKOFF_HOME, and
// config and methodology.md when they are not there yet. It never replaces a
// file without asking, and it shows every file before it writes anything.
//
// Every answer can also be given as a flag or as KICKOFF_INIT_<NAME> in the
// environment (--tracker-url is KICKOFF_INIT_TRACKER_URL), so an agent session
// or a test can run it in one command. See `kickoff init --help`.
//
// Secrets are never flags. A Slack webhook URL or a tracker token is typed at a
// prompt that does not show it, or given as KICKOFF_INIT_SLACK_WEBHOOK /
// KICKOFF_INIT_TRACKER_TOKEN, or as the path of a file that already holds it.
//
// For tests: KICKOFF_INIT_INSTALLED (the agents taken as installed),
// KICKOFF_INIT_FILES (a directory to take examples/ and skills/ from, in place
// of the copies built into the program) and KICKOFF_SELF (the program asked to
// add the crontab lines).

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"

	bundled "github.com/aachtenberg/kickoff"
)

const (
	agentsMarker = "<!-- kickoff: agent instructions (added by kickoff init) -->"
	waitsDefault = "database migrations, releases, and anything done to production by hand"
)

var (
	initKeys  = strings.Fields("name runner tracker tracker-url tracker-user tracker-label tracker-token-file plane-workspace plane-project jira-project merge waits notify slack-webhook-file ntfy-url ntfy-topic permission-mode title-prefix skill agents watch sync overwrite")
	initBools = map[string]bool{"merge": true, "skill": true, "agents": true, "watch": true, "sync": true, "overwrite": true}

	wordRE      = regexp.MustCompile(`^[A-Za-z0-9._@:/+-]+$`)
	webRE       = regexp.MustCompile(`^https?://[A-Za-z0-9._:/@%+~-]+$`)
	anyWebRE    = regexp.MustCompile(`^https?://[^\s]+$`)
	remoteURLRE = regexp.MustCompile(`^[a-z+]+://([^/@]*@)?([^/:]+)(:[0-9]+)?/(.+)$`)
	remoteSCPRE = regexp.MustCompile(`^([^/@]*@)?([^/:]+):(.+)$`)
	hostRE      = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)
	repoPathRE  = regexp.MustCompile(`^[A-Za-z0-9._/~-]+$`)
)

const initUsage = `kickoff init [repo-dir] [--yes] [--dry-run] [answers]

Sets kickoff up for one repo (default: the current directory). It asks a few
questions, shows the files it will write, and writes them.

  --yes        take every default and ask nothing
  --dry-run    show what would be written and stop

Answers, each also read from KICKOFF_INIT_<NAME> (--tracker-url is KICKOFF_INIT_TRACKER_URL):
  --name NAME                 profile name (default: the repo's directory name)
  --runner claude|opencode|codex
  --tracker github|plane|jira|none
  --tracker-url URL  --tracker-user WHO  --tracker-label TEXT  --tracker-token-file FILE
  --plane-workspace SLUG  --plane-project ID  --jira-project KEY
  --merge yes|no              may the session merge its own pull request
  --waits TEXT                what must wait for you
  --notify slack|ntfy|log|keep
  --slack-webhook-file FILE  --ntfy-url URL  --ntfy-topic TOPIC
  --permission-mode MODE      claude only (default: leave as your own default)
  --title-prefix TEXT         how notices name this repo
  --skill yes|no              install the kickoff skill for Claude Code
  --agents yes|no             add the kickoff section to the repo's AGENTS.md
  --watch yes|no  --sync yes|no    add the hourly crontab lines
  --overwrite yes|no          replace files that are already there

Secrets are never flags: type them when asked, or set KICKOFF_INIT_SLACK_WEBHOOK
or KICKOFF_INIT_TRACKER_TOKEN, or name a file that already holds them.
`

func initDie(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "kickoff init: "+format+"\n", a...)
	os.Exit(1)
}

// ---- asking ------------------------------------------------------------------

// interview asks the questions. An answer given ahead of time is not asked for;
// with --yes, and at the end of input, every question takes its default.
type interview struct {
	given map[string]string
	yes   bool
	in    *bufio.Reader
	eof   bool
	line  string
}

func hasControl(s string) bool { return strings.IndexFunc(s, unicode.IsControl) >= 0 }

// set takes one answer given as a flag or in the environment.
func (iv *interview) set(key, value string) {
	known := false
	for _, k := range initKeys {
		known = known || k == key
	}
	if !known {
		initDie("I do not know --%s. See: kickoff init --help", key)
	}
	if hasControl(value) {
		initDie("--%s must be one line of plain text", key)
	}
	if initBools[key] {
		switch strings.ToLower(value) {
		case "y", "yes", "true", "1":
			value = "yes"
		case "n", "no", "false", "0":
			value = "no"
		default:
			initDie("--%s needs yes or no", key)
		}
	}
	iv.given[key] = value
}

func (iv *interview) has(key string) bool {
	_, has := iv.given[key]
	return has
}

// asking says whether there is anybody to ask.
func (iv *interview) asking() bool { return !iv.yes && !iv.eof }

// readline reads one line of input into iv.line. At the end of input every
// later question takes its default.
func (iv *interview) readline(hidden bool) bool {
	iv.line = ""
	if iv.eof {
		return false
	}
	restore := func() {}
	if st, err := os.Stdin.Stat(); hidden && err == nil && st.Mode()&os.ModeCharDevice != 0 {
		restore = hideTyping()
	}
	s, err := iv.in.ReadString('\n')
	restore()
	if err != nil {
		iv.eof = true
	}
	if hidden {
		fmt.Println()
	}
	iv.line = strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r")
	return !iv.eof || iv.line != ""
}

// hideTyping stops the terminal showing what is typed, and gives the function
// that puts it back. A break at the keyboard puts it back as well.
func hideTyping() (restore func()) {
	stty := func(arg string) {
		cmd := exec.Command("stty", arg)
		cmd.Stdin = os.Stdin
		cmd.Run()
	}
	stty("-echo")
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case <-stop:
			stty("echo")
			fmt.Println()
			os.Exit(130)
		case <-done:
		}
	}()
	return func() {
		signal.Stop(stop)
		close(done)
		stty("echo")
	}
}

// A check says why an answer will not do, or "" when it will.
type check func(string) string

func anyLine(s string) string {
	if hasControl(s) {
		return "One line of plain text, please."
	}
	return ""
}

func required(s string) string {
	if why := anyLine(s); why != "" {
		return why
	}
	if s == "" {
		return "This one is needed."
	}
	return ""
}

func aWord(s string) string {
	if why := required(s); why != "" {
		return why
	}
	if !wordRE.MatchString(s) {
		return "No spaces or special characters."
	}
	return ""
}

func aWebAddress(s string) string {
	if !webRE.MatchString(s) {
		return "A web address that starts with https:// is needed."
	}
	return ""
}

func aName(s string) string {
	if !nameRE.MatchString(s) {
		return "Use lower-case letters, digits, dots and dashes."
	}
	return ""
}

func aFile(s string) string {
	if why := required(s); why != "" {
		return why
	}
	if strings.Contains(s, " ") {
		return "The path must not have spaces."
	}
	return ""
}

// ask gives the answer to one question: the one given ahead of time, else the
// one typed, else the default.
func (iv *interview) ask(key, question, def string, ok check) string {
	if ans, given := iv.given[key]; given {
		if why := ok(ans); why != "" {
			initDie("--%s '%s' will not do. %s", key, ans, why)
		}
		return ans
	}
	for tries := 0; iv.asking(); {
		if def != "" {
			fmt.Printf("%s [%s]: ", question, def)
		} else {
			fmt.Printf("%s: ", question)
		}
		if !iv.readline(false) {
			fmt.Println()
			break
		}
		ans := iv.line
		if ans == "" {
			ans = def
		}
		ans = strings.TrimSpace(ans)
		why := ok(ans)
		if why == "" {
			return ans
		}
		fmt.Println("  " + why)
		if tries++; tries >= 5 {
			initDie("no usable answer for: %s", question)
		}
	}
	if ok(def) != "" {
		initDie("I need an answer for \"%s\". Give it with --%s.", question, key)
	}
	return def
}

// pick asks for one of the options; a unique start of one is enough.
func (iv *interview) pick(key, question, def string, options ...string) string {
	picked := ""
	iv.ask(key, question, def, func(s string) string {
		want, hits := strings.ToLower(s), 0
		for _, o := range options {
			if strings.ToLower(o) == want {
				picked = o
				return ""
			}
		}
		for _, o := range options {
			if want != "" && strings.HasPrefix(strings.ToLower(o), want) {
				picked, hits = o, hits+1
			}
		}
		if hits == 1 {
			return ""
		}
		return "Answer one of: " + strings.Join(options, ", ") + "."
	})
	return picked
}

// yesno asks a question that is answered with yes or no.
func (iv *interview) yesno(key, question string, def bool) bool {
	if ans, given := iv.given[key]; given {
		return ans == "yes"
	}
	hint := "y/N"
	if def {
		hint = "Y/n"
	}
	for iv.asking() {
		fmt.Printf("%s [%s]: ", question, hint)
		if !iv.readline(false) {
			fmt.Println()
			break
		}
		switch strings.ToLower(iv.line) {
		case "":
			return def
		case "y", "yes":
			return true
		case "n", "no":
			return false
		}
		fmt.Println("  Answer y or n.")
	}
	return def
}

// secret asks for something that is typed without being shown. It is "" when skipped.
func (iv *interview) secret(question string) string {
	if !iv.asking() {
		return ""
	}
	fmt.Printf("%s: ", question)
	iv.readline(true)
	return stripSecret(iv.line)
}

// stripSecret takes out what is never part of a token or a webhook URL but
// comes along when one is pasted: blanks, line ends and quotes.
func stripSecret(s string) string {
	return strings.NewReplacer(" ", "", "\t", "", "\r", "", "\n", "", `"`, "", "'", "").Replace(s)
}

// ---- the files init hands out --------------------------------------------------

// handouts is where the methodology, the skill and the AGENTS.md section come
// from: the copies built into the program, or a directory named for a test.
type handouts struct {
	files fs.FS
	dir   string // "" for the copies built into the program
}

// from says where one of the files is, for a line that is shown.
func (h handouts) from(rel string) string {
	if h.dir == "" {
		return "the one that comes with kickoff"
	}
	return h.dir + "/" + rel
}

// treesMatch says whether a directory on disk holds exactly the files of src.
func treesMatch(src fs.FS, dst string) bool {
	same := true
	names := map[string]bool{}
	fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !same {
			same = false
			return fs.SkipAll
		}
		names[p] = true
		st, serr := os.Stat(filepath.Join(dst, p))
		if serr != nil || st.IsDir() != d.IsDir() {
			same = false
		} else if !d.IsDir() {
			want, _ := fs.ReadFile(src, p)
			have, rerr := os.ReadFile(filepath.Join(dst, p))
			same = rerr == nil && bytes.Equal(want, have)
		}
		return nil
	})
	filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if rel, rerr := filepath.Rel(dst, p); err != nil || rerr != nil || !names[filepath.ToSlash(rel)] {
			same = false
		}
		return nil
	})
	return same
}

// copyTree writes the files of src into a new directory.
func copyTree(src fs.FS, dst string) error {
	return fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(dst, p)
		if d.IsDir() {
			return os.MkdirAll(to, 0o777)
		}
		data, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		mode := fs.FileMode(0o666)
		if info, err := d.Info(); err == nil && info.Mode()&0o100 != 0 {
			mode = 0o777
		}
		return os.WriteFile(to, data, mode)
	})
}

// ---- the plan ------------------------------------------------------------------

// planned is one file init means to write.
type planned struct {
	path, body string
	secret     bool
	act        string // new, replace, keep or same
}

// showPath is a path with ~ in place of the home directory.
func (k *kickoff) showPath(p string) string { return k.short(p) }

// writeFile puts one planned file in place: written whole beside it, then
// moved. A file that is replaced is kept beside the new one as .before-init.
func writeFile(f planned) error {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o777); err != nil {
		return fmt.Errorf("cannot make %s", filepath.Dir(f.path))
	}
	mode := fs.FileMode(0o666)
	if f.secret {
		mode = 0o600
	}
	tmp := fmt.Sprintf("%s.init.%d", f.path, os.Getpid())
	if err := os.WriteFile(tmp, []byte(f.body+"\n"), mode); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("cannot write %s", f.path)
	}
	if f.secret {
		os.Chmod(tmp, 0o600)
	}
	if f.act == "replace" {
		old, err := os.ReadFile(f.path)
		st, serr := os.Stat(f.path)
		if err == nil && serr == nil {
			err = os.WriteFile(f.path+".before-init", old, st.Mode().Perm())
		}
		if err == nil && serr == nil {
			os.Chmod(f.path+".before-init", st.Mode().Perm())
			os.Chtimes(f.path+".before-init", st.ModTime(), st.ModTime())
		}
		if err != nil || serr != nil {
			os.Remove(tmp)
			return fmt.Errorf("cannot keep a copy of %s", f.path)
		}
	}
	if err := os.Rename(tmp, f.path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("cannot write %s", f.path)
	}
	return nil
}

// ---- the command ---------------------------------------------------------------

// gitSays runs git in a repo and gives what it printed, or "" when it failed.
func gitSays(repo string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(out), "\n")
}

// remoteOf gives the host and the path of a git remote, without any user name
// or token that may be in its URL.
func remoteOf(url string) (host, path string) {
	if m := remoteURLRE.FindStringSubmatch(url); m != nil {
		host, path = m[2], m[4]
	} else if m := remoteSCPRE.FindStringSubmatch(url); m != nil {
		host, path = m[2], m[3]
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	if !hostRE.MatchString(host) || !repoPathRE.MatchString(path) {
		return "", ""
	}
	return host, path
}

var (
	notNameChar = regexp.MustCompile(`[^a-z0-9._-]`)
	nameLead    = regexp.MustCompile(`^[^a-z0-9]*`)
	manyDashes  = regexp.MustCompile(`-{2,}`)
)

// profileGuess makes a profile name of a repo's directory name: lower-case and safe.
func profileGuess(repo string) string {
	g := notNameChar.ReplaceAllString(strings.ToLower(filepath.Base(repo)), "-")
	g = strings.TrimRight(manyDashes.ReplaceAllString(nameLead.ReplaceAllString(g, ""), "-"), "-")
	if g == "" {
		return "repo"
	}
	return g
}

// lineStarting is the rest of the first line of text that starts with prefix.
func lineStarting(text, prefix string) (rest string, found bool) {
	for _, ln := range strings.Split(text, "\n") {
		if strings.HasPrefix(ln, prefix) {
			return ln[len(prefix):], true
		}
	}
	return "", false
}

func indent(text, by string) string {
	return by + strings.ReplaceAll(text, "\n", "\n"+by)
}

func oneOf(s string, options ...string) bool {
	for _, o := range options {
		if s == o {
			return true
		}
	}
	return false
}

func (k *kickoff) cmdInit(argv []string) int {
	iv := &interview{given: map[string]string{}, yes: os.Getenv("KICKOFF_INIT_YES") != "", in: bufio.NewReader(os.Stdin)}
	dry, repoArg := false, ""
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "-y" || a == "--yes":
			iv.yes = true
		case a == "--dry-run":
			dry = true
		case a == "-h" || a == "--help":
			fmt.Print(initUsage)
			return 0
		case strings.HasPrefix(a, "--") && strings.Contains(a, "="):
			key, value, _ := strings.Cut(a[2:], "=")
			iv.set(key, value)
		case strings.HasPrefix(a, "--"):
			if i+1 >= len(argv) {
				initDie("%s needs a value", a)
			}
			i++
			iv.set(a[2:], argv[i])
		default:
			if repoArg != "" {
				initDie("one repo directory at a time (got '%s' and '%s')", repoArg, a)
			}
			repoArg = a
		}
	}
	for _, key := range initKeys {
		if v, set := os.LookupEnv("KICKOFF_INIT_" + strings.ToUpper(strings.ReplaceAll(key, "-", "_"))); set && !iv.has(key) {
			iv.set(key, v)
		}
	}
	say := func(format string, a ...any) { fmt.Printf(format+"\n", a...) }
	kh := k.kh
	hand := handouts{files: bundled.Files}
	if dir := os.Getenv("KICKOFF_INIT_FILES"); dir != "" {
		hand = handouts{files: os.DirFS(dir), dir: dir}
	}

	// ---- the repo ----
	repo := repoArg
	if repo == "" {
		repo, _ = os.Getwd()
	}
	if !isDir(repo) {
		initDie("'%s' is not a directory. Give the repo's directory: kickoff init <repo-dir>", repo)
	}
	repo, _ = realpath(repo)
	isGit := false
	if top := gitSays(repo, "rev-parse", "--show-toplevel"); top != "" {
		if r, ok := realpath(top); ok {
			repo, isGit = r, true
		}
	}
	if strings.IndexFunc(repo, unicode.IsSpace) >= 0 {
		initDie("kickoff cannot use a path with spaces: %s", repo)
	}
	remoteHost, remotePath := "", ""
	if isGit {
		url := gitSays(repo, "remote", "get-url", "origin")
		if url == "" {
			if first, _, _ := strings.Cut(gitSays(repo, "remote"), "\n"); first != "" {
				url = gitSays(repo, "remote", "get-url", first)
			}
		}
		remoteHost, remotePath = remoteOf(url)
	}

	// Which agents are installed.
	var installed []string
	if list, set := os.LookupEnv("KICKOFF_INIT_INSTALLED"); set {
		installed = strings.Fields(list)
	} else {
		for _, r := range []string{"claude", "opencode", "codex"} {
			if _, err := exec.LookPath(r); err == nil {
				installed = append(installed, r)
			}
		}
	}
	has := func(agent string) bool { return oneOf(agent, installed...) }

	// A profile this repo already has: one whose conf says repo=<this repo>.
	repoOf := func(profile string) string { return k.tilde(confValue(kh+"/profiles/"+profile+".conf", "repo")) }
	isThisRepo := func(path string) bool { r, ok := realpath(path); return ok && r == repo }
	existing := ""
	for _, f := range k.glob("profiles", ".conf") {
		p := strings.TrimSuffix(filepath.Base(f), ".conf")
		if r := repoOf(p); r != "" && isThisRepo(r) {
			existing = p
			break
		}
	}

	// The profile name.
	guess, nameNote := profileGuess(repo), ""
	profile := guess
	switch name, given := iv.given["name"]; {
	case given:
		if why := aName(name); why != "" {
			initDie("--name '%s' will not do. %s", name, why)
		}
		if other := repoOf(name); other != "" && !isThisRepo(other) {
			initDie("the profile '%s' belongs to another repo (%s). Pick another --name.", name, other)
		}
		profile = name
	case existing != "":
		profile = existing
	default:
		for n := 2; ; n++ {
			if other := repoOf(profile); other == "" || isThisRepo(other) {
				break
			}
			profile = fmt.Sprintf("%s-%d", guess, n)
		}
		if profile != guess {
			nameNote = "A profile named '" + guess + "' belongs to another repo, so this one is '" + profile + "'."
		}
	}
	pmd, pconf := kh+"/profiles/"+profile+".md", kh+"/profiles/"+profile+".conf"
	haveProfile := exists(pmd) || exists(pconf)
	old := func(key string) string { return confValue(pconf, key) }
	oldMD := ""
	if exists(pmd) {
		oldMD = readText(pmd)
	}

	say("Setting up kickoff for this repo.")
	say("  repo      %s", repo)
	switch {
	case remoteHost != "":
		say("  remote    %s %s", remoteHost, remotePath)
	case isGit:
		say("  remote    none")
	default:
		say("  remote    this is not a git repo")
	}
	if len(installed) > 0 {
		say("  agents    %s", strings.Join(installed, " "))
	} else {
		say("  agents    none found on this machine")
	}
	if haveProfile {
		say("  profile   %s (already here; its answers are the defaults)", profile)
	} else {
		say("  profile   %s", profile)
	}
	if nameNote != "" {
		say("  %s", nameNote)
	}
	say("")

	// ---- the interview ----
	// 1. The agent.
	def := old("runner")
	if def == "" && len(installed) > 0 {
		def = installed[0]
	}
	if !oneOf(def, "claude", "opencode", "codex", "custom") {
		def = "claude"
	}
	var runner string
	switch {
	case !iv.has("runner") && len(installed) == 1 && def == installed[0]:
		runner = def
	case def == "custom" && !iv.has("runner"):
		runner = "custom"
	default:
		runner = iv.pick("runner", "Which agent runs the work? claude, opencode or codex", def, "claude", "opencode", "codex")
	}
	runnerNote := ""
	if runner != "custom" && !has(runner) {
		runnerNote = "'" + runner + "' is not installed here yet. Install it before the first kickoff's date."
	}

	// 2. Permission mode, for claude only.
	perm := ""
	if runner == "claude" {
		def = old("permission_mode")
		if def == "" {
			def = "default"
		}
		if mode := iv.pick("permission-mode", "Permission mode for the session? 'default' leaves it as your own Claude Code default", def,
			"default", "acceptEdits", "plan", "auto", "dontAsk"); mode != "default" {
			perm = mode
		}
	}

	// 3. The tracker.
	def = old("tracker")
	if def == "" && oldMD != "" {
		if _, found := lineStarting(oldMD, "- Tracker: GitHub"); found {
			def = "github"
		} else if _, found := lineStarting(oldMD, "- Tracker: none"); found {
			def = "none"
		}
	}
	if def == "" && remoteHost == "github.com" {
		def = "github"
	}
	if !oneOf(def, "github", "plane", "jira", "none") {
		def = "none"
	}
	tracker := iv.pick("tracker", "Where are this repo's tickets? github, plane, jira or none", def, "github", "plane", "jira", "none")
	tracked := tracker == "plane" || tracker == "jira"

	var tURL, tUser, tLabel, tTokenFile, tToken, planeWS, planeProject, jiraProject string
	if tracked {
		same := old("tracker") == tracker
		keep := func(key string) string {
			if same {
				return old(key)
			}
			return ""
		}
		if tracker == "plane" {
			def = keep("tracker_url")
			if def == "" {
				def = "https://api.plane.so"
			}
			tURL = strings.TrimSuffix(iv.ask("tracker-url", "Plane's address", def, aWebAddress), "/")
			planeWS = iv.ask("plane-workspace", "Plane workspace (the short name in its address)", keep("plane_workspace"), aWord)
			planeProject = iv.ask("plane-project", "Plane project (its id or short code)", keep("plane_project"), aWord)
			tUser = iv.ask("tracker-user", "Your Plane account email (only items you made or are assigned are picked up)", keep("tracker_user"), aWord)
		} else {
			tURL = strings.TrimSuffix(iv.ask("tracker-url", "Jira's address, such as https://yourteam.atlassian.net", keep("tracker_url"), aWebAddress), "/")
			jiraProject = iv.ask("jira-project", "Jira project key, such as APP", keep("jira_project"), aWord)
			tUser = iv.ask("tracker-user", "The email of the Jira account whose token you will use", keep("tracker_user"), aWord)
		}
		if tLabel = keep("tracker_label"); iv.has("tracker-label") {
			tLabel = iv.ask("tracker-label", "", "", required)
		} else if tLabel == "" {
			tLabel = "kickoff"
		}
		// The token: a file that already holds it, or typed now, or added later.
		if iv.has("tracker-token-file") {
			if tTokenFile = k.tilde(iv.ask("tracker-token-file", "", "", aFile)); !notEmpty(tTokenFile) {
				initDie("--tracker-token-file: %s is missing or empty", tTokenFile)
			}
		} else {
			if tTokenFile = k.tilde(keep("tracker_token_file")); tTokenFile == "" {
				tTokenFile = kh + "/tracker-token-" + profile
			}
			switch {
			case os.Getenv("KICKOFF_INIT_TRACKER_TOKEN") != "":
				tToken = stripSecret(os.Getenv("KICKOFF_INIT_TRACKER_TOKEN"))
			case notEmpty(tTokenFile):
				tToken = iv.secret("Paste a new " + tracker + " API token (it is not shown), or press Enter to keep the one saved")
			default:
				tToken = iv.secret("Paste the " + tracker + " API token (it is not shown), or press Enter to add it later")
			}
		}
	}

	// 4. Merging, and what waits.
	mayMerge := false
	for _, ln := range strings.Split(oldMD, "\n") {
		mayMerge = mayMerge || strings.HasPrefix(strings.ToLower(ln), "- merge: you may merge")
	}
	merge := "no"
	if iv.yesno("merge", "May the session merge its own pull request when checks are green?", mayMerge) {
		merge = "yes"
	}
	def, _ = lineStarting(oldMD, "- Waits for the user: ")
	if def = strings.TrimSuffix(def, "."); def == "" {
		def = waitsDefault
	}
	waits := strings.TrimSuffix(iv.ask("waits", "What must wait for you?", def, required), ".")

	// 5. Notices. They go in config when there is no config yet, else in this profile.
	haveConfig := exists(kh + "/config")
	now := "log"
	if old("slack_webhook_file")+confValue(kh+"/config", "slack_webhook_file") != "" {
		now = "slack"
	} else if old("ntfy_url")+confValue(kh+"/config", "ntfy_url") != "" {
		now = "ntfy"
	}
	var notify string
	if haveConfig || haveProfile {
		notify = iv.pick("notify", "Where do notices go? slack, ntfy, log (the log file only) or keep (as now: "+now+")", "keep", "slack", "ntfy", "log", "keep")
	} else {
		notify = iv.pick("notify", "Where do notices go? slack, ntfy or log (the log file only)", "log", "slack", "ntfy", "log")
	}
	var hook, hookFile, ntfyURL, ntfyTopic, noticeNote string
	switch notify {
	case "slack":
		if iv.has("slack-webhook-file") {
			if hookFile = k.tilde(iv.ask("slack-webhook-file", "", "", aFile)); !notEmpty(hookFile) {
				initDie("--slack-webhook-file: %s is missing or empty", hookFile)
			}
			break
		}
		hookFile = kh + "/slack-webhook-url"
		if haveConfig {
			hookFile = kh + "/slack-webhook-" + profile
		}
		for tries := 0; ; {
			fromEnv := os.Getenv("KICKOFF_INIT_SLACK_WEBHOOK") != ""
			if fromEnv {
				hook = stripSecret(os.Getenv("KICKOFF_INIT_SLACK_WEBHOOK"))
			} else {
				hook = iv.secret("Paste the Slack webhook URL (it is not shown), or press Enter to add it later")
			}
			if hook == "" || slackHookRE.MatchString(hook) || (os.Getenv("KICKOFF_TEST_ANY_WEBHOOK") != "" && anyWebRE.MatchString(hook)) {
				break
			}
			if fromEnv {
				initDie("KICKOFF_INIT_SLACK_WEBHOOK does not look like a Slack webhook URL (https://hooks.slack.com/services/...)")
			}
			say("  That does not look like a Slack webhook URL (https://hooks.slack.com/services/...).")
			if tries++; tries >= 3 {
				hook = ""
				break
			}
		}
	case "ntfy":
		ntfyURL = strings.TrimSuffix(iv.ask("ntfy-url", "ntfy server address", old("ntfy_url"), aWebAddress), "/")
		ntfyTopic = iv.ask("ntfy-topic", "ntfy topic", profile+"-kickoffs", aWord)
		if confValue(kh+"/config", "slack_webhook_file") != "" {
			noticeNote = "Your config also names a Slack webhook. Slack is tried first; ntfy is used when Slack refuses."
		}
	case "log":
		if now != "log" && (haveConfig || haveProfile) {
			noticeNote = "Notices are set to go to " + now + " in " + k.showPath(kh+"/config") + " or the old profile. Take those lines out to send them to the log only."
		}
	}

	// 6. How notices name this repo.
	title := old("title_prefix")
	if title == "" {
		title = strings.ToUpper(profile[:1]) + profile[1:]
	}
	if iv.has("title-prefix") {
		title = iv.ask("title-prefix", "", "", required)
	}

	// ---- the files ----
	md := []string{"About this repo (" + profile + "):"}
	if remoteHost != "" {
		md = append(md, "- Code: "+remotePath+" on "+remoteHost+".")
	}
	switch tracker {
	case "github":
		on := ""
		if remotePath != "" {
			on = " on " + remotePath
		}
		md = append(md, "- Tracker: GitHub issues"+on+". Closing the issue is Done.")
	case "plane":
		md = append(md, "- Tracker: Plane at "+tURL+", workspace "+planeWS+", project "+planeProject+". Work items labelled \""+tLabel+"\" are scheduled by `kickoff sync`.")
	case "jira":
		md = append(md, "- Tracker: Jira at "+tURL+", project "+jiraProject+". Issues labelled \""+tLabel+"\" are scheduled by `kickoff sync`.")
	default:
		md = append(md, "- Tracker: none. Skip the ticket steps.")
	}
	if merge == "yes" {
		md = append(md, "- Merge: you may merge.")
	} else {
		md = append(md, "- Merge: do not merge. Stop when the pull request is green and say it is ready.")
	}
	md = append(md, "- Waits for the user: "+waits+".")
	// Lines the user added to the old file are kept.
	for _, ln := range strings.Split(strings.TrimSuffix(oldMD, "\n"), "\n") {
		ours := false
		for _, start := range []string{"About this repo", "- Code: ", "- Tracker: ", "- Merge: ", "- Waits for the user: "} {
			ours = ours || strings.HasPrefix(ln, start)
		}
		if !ours && strings.TrimSpace(ln) != "" {
			md = append(md, ln)
		}
	}

	conf := []string{"# kickoff settings for " + profile + ". Written by kickoff init on " + time.Now().Format(day) + ".",
		"repo=" + repo, "runner=" + runner, "title_prefix=" + title}
	set := func(key, value string) {
		if value != "" {
			conf = append(conf, key+"="+value)
		}
	}
	set("permission_mode", perm)
	drop := "repo runner title_prefix permission_mode tracker tracker_url tracker_token_file tracker_label tracker_user plane_workspace plane_project jira_project"
	if tracked {
		conf = append(conf, "tracker="+tracker, "tracker_url="+tURL, "tracker_token_file="+tTokenFile, "tracker_label="+tLabel)
		set("tracker_user", tUser)
		set("plane_workspace", planeWS)
		set("plane_project", planeProject)
		set("jira_project", jiraProject)
	}
	if haveConfig {
		switch notify {
		case "slack":
			conf, drop = append(conf, "slack_webhook_file="+hookFile), drop+" slack_webhook_file"
		case "ntfy":
			conf, drop = append(conf, "ntfy_url="+ntfyURL, "ntfy_topic="+ntfyTopic), drop+" ntfy_url ntfy_topic"
		}
	}
	// Settings in the old file that init does not ask about are kept.
	if exists(pconf) {
		for _, ln := range strings.Split(strings.TrimSuffix(readText(pconf), "\n"), "\n") {
			key, _, isSetting := strings.Cut(ln, "=")
			if isSetting && !strings.HasPrefix(strings.TrimLeft(ln, " \t"), "#") && !oneOf(key, strings.Fields(drop)...) {
				conf = append(conf, ln)
			}
		}
	}

	config := []string{"# Where kickoff notices go unless a profile says otherwise. Written by kickoff init."}
	switch notify {
	case "slack":
		config = append(config, "# The file holds one Slack webhook URL and nothing else. It is a secret.", "slack_webhook_file="+hookFile)
	case "ntfy":
		config = append(config, "ntfy_url="+ntfyURL, "ntfy_topic="+ntfyTopic)
	default:
		config = append(config, "# Nothing is set, so notices are written to kickoff.log only.", "# slack_webhook_file="+kh+"/slack-webhook-url",
			"# ntfy_url=https://ntfy.example.com", "# ntfy_topic=kickoffs")
	}

	// The plan: each file, what is in it, whether it is a secret, and what to do.
	var plan []planned
	add := func(path, body string, secret bool) {
		body = strings.TrimRight(body, "\n")
		f := planned{path: path, body: body, secret: secret, act: "new"}
		if exists(path) {
			switch {
			case strings.TrimRight(readText(path), "\n") == body:
				f.act = "same"
			case iv.given["overwrite"] == "yes":
				f.act = "replace"
			case iv.given["overwrite"] == "no":
				f.act = "keep"
			case iv.yesno("overwrite-one", k.showPath(path)+" is already there. Replace it?", false):
				f.act = "replace"
			default:
				f.act = "keep"
			}
		}
		plan = append(plan, f)
	}
	add(pmd, strings.Join(md, "\n"), false)
	add(pconf, strings.Join(conf, "\n"), false)
	if !haveConfig {
		add(kh+"/config", strings.Join(config, "\n"), false)
	}
	methodology, methNote := kh+"/methodology.md", ""
	if !exists(methodology) {
		if text, err := fs.ReadFile(hand.files, "examples/methodology.md"); err == nil {
			add(methodology, string(text), false)
		} else {
			methNote = "No methodology.md was written: " + hand.from("examples/methodology.md") + " is not in this copy of kickoff."
		}
	}
	if hook != "" {
		add(hookFile, hook, true)
	}
	if tToken != "" {
		add(tTokenFile, tToken, true)
	}

	say("")
	say("This is what will be written:")
	todo := 0
	for _, f := range plan {
		what := map[string]string{"new": "new", "replace": "replaces the one there; the old one is kept beside it as .before-init",
			"keep": "already there, left as it is", "same": "already there and the same"}[f.act]
		say("")
		say("%s  (%s)", k.showPath(f.path), what)
		if f.act == "keep" || f.act == "same" {
			continue
		}
		todo++
		switch {
		case f.secret:
			say("    (a secret, not shown; readable by you alone)")
		case f.path == methodology && hand.dir == "":
			say("    (how to work, added to every prompt: %s)", hand.from("examples/methodology.md"))
		case f.path == methodology:
			say("    (how to work, added to every prompt: a copy of %s)", hand.from("examples/methodology.md"))
		default:
			say("%s", indent(f.body, "    "))
		}
	}
	say("")
	if methNote != "" {
		say("%s", methNote)
	}

	if dry {
		say("Nothing was written (--dry-run).")
		return 0
	}
	if todo > 0 {
		if !iv.yesno("write", "Write these files?", true) {
			say("Nothing was written.")
			return 1
		}
		if !isDir(kh) {
			if os.MkdirAll(kh, 0o777) != nil || os.Chmod(kh, 0o700) != nil {
				initDie("cannot make %s", kh)
			}
		}
		if os.MkdirAll(kh+"/profiles", 0o777) != nil {
			initDie("cannot make %s", kh+"/profiles")
		}
		for _, f := range plan {
			if f.act != "new" && f.act != "replace" {
				continue
			}
			if err := writeFile(f); err != nil {
				initDie("%v", err)
			}
			say("wrote %s", k.showPath(f.path))
		}
	} else {
		say("Nothing to write: every file is already there.")
	}
	// Files that hold a secret stay readable by the user alone, whoever made them.
	for _, f := range []string{hookFile, tTokenFile} {
		if f != "" && exists(f) {
			os.Chmod(f, 0o600)
		}
	}

	// A profile that was left alone and does not name its repo cannot be found by `kickoff add`.
	for _, f := range plan {
		if f.path == pconf && f.act == "keep" {
			say("%s was left as it is. Run again with --overwrite yes to bring it up to date.", k.showPath(pconf))
			if confValue(pconf, "repo") == "" {
				say("It does not name this repo. Add this line to it: repo=%s", repo)
			}
		}
	}

	// ---- the agent's instructions ----
	say("")
	skillOK := false
	skillDst := k.home + "/.claude/skills/kickoff"
	if has("claude") || runner == "claude" {
		skill, err := fs.Sub(hand.files, "skills/kickoff")
		if st, serr := fs.Stat(hand.files, "skills/kickoff"); err != nil || serr != nil || !st.IsDir() {
			say("Skipped the Claude Code skill: %s is not in this copy of kickoff.", hand.from("skills/kickoff"))
		} else if isDir(skillDst) && treesMatch(skill, skillDst) {
			say("The Claude Code skill is already installed.")
			skillOK = true
		} else if exists(skillDst) {
			skillOK = true
			if iv.yesno("skill", k.showPath(skillDst)+" is already there and differs from this copy. Replace it?", false) {
				if os.RemoveAll(skillDst+".before-init") == nil && os.Rename(skillDst, skillDst+".before-init") == nil && copyTree(skill, skillDst) == nil {
					say("Updated the Claude Code skill. The old one is kept as %s.", k.showPath(skillDst+".before-init"))
				} else {
					say("Could not update the skill in %s.", k.showPath(skillDst))
				}
			} else {
				say("Left the Claude Code skill as it is.")
			}
		} else if iv.yesno("skill", "Teach Claude Code to schedule kickoffs (copies a skill to "+k.showPath(skillDst)+")?", true) {
			if os.MkdirAll(filepath.Dir(skillDst), 0o777) == nil && copyTree(skill, skillDst) == nil {
				say("Installed the Claude Code skill in %s.", k.showPath(skillDst))
				skillOK = true
			} else {
				say("Could not copy the skill to %s.", k.showPath(skillDst))
			}
		} else {
			say("Skipped the Claude Code skill.")
		}
	}

	agentsOK := false
	agentsFile := repo + "/AGENTS.md"
	if has("opencode") || has("codex") || runner == "opencode" || runner == "codex" {
		section, err := fs.ReadFile(hand.files, "examples/AGENTS-section.md")
		if strings.Contains(readText(agentsFile), agentsMarker) {
			say("AGENTS.md already has the kickoff section.")
			agentsOK = true
		} else if err != nil {
			say("Skipped AGENTS.md: %s is not in this copy of kickoff.", hand.from("examples/AGENTS-section.md"))
		} else if iv.yesno("agents", "Teach opencode and codex to schedule kickoffs (adds a section to "+k.showPath(agentsFile)+")?", runner == "opencode" || runner == "codex") {
			text := agentsMarker + "\n" + string(section)
			if notEmpty(agentsFile) {
				text = "\n" + text
			}
			f, err := os.OpenFile(agentsFile, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
			if err == nil {
				_, err = f.WriteString(text)
				if cerr := f.Close(); err == nil {
					err = cerr
				}
			}
			if err == nil {
				say("Added the kickoff section to %s. Commit it when you are ready.", k.showPath(agentsFile))
				agentsOK = true
			} else {
				say("Could not write %s.", k.showPath(agentsFile))
			}
		} else {
			say("Skipped AGENTS.md.")
		}
	}

	// ---- the hourly lines ----
	cronLine := func(what string) bool {
		var said bytes.Buffer
		cmd := exec.Command(envOr("KICKOFF_SELF", k.self), "cron-install", what)
		cmd.Stdout, cmd.Stderr = &said, &said
		err := cmd.Run()
		if out := strings.TrimRight(said.String(), "\n"); out != "" {
			say("%s", indent(out, "  "))
		}
		if err != nil {
			say("Could not add the hourly %s line. Add it yourself with: kickoff cron-install %s", what, what)
		}
		return err == nil
	}
	watch, sync := "no", "no"
	if iv.yesno("watch", "Check on kickoffs every hour, and tell you when one goes quiet (adds one line to your crontab)?", true) && cronLine("watch") {
		watch = "yes"
	}
	if tracked && iv.yesno("sync", "Look in "+tracker+" every hour for tickets to schedule (adds one line to your crontab)?", true) && cronLine("sync") {
		sync = "yes"
	}

	// ---- summary ----
	var where string
	switch notify {
	case "slack":
		where = "Slack"
		if !notEmpty(hookFile) {
			where = "Slack, once the webhook URL is in " + k.showPath(hookFile)
		}
	case "ntfy":
		where = "ntfy (" + ntfyTopic + ")"
	case "log":
		where = "the log only (" + k.showPath(kh+"/kickoff.log") + ")"
	case "keep":
		where = "as before (" + now + ")"
	}
	hourly := "watch " + watch
	if tracked {
		hourly += ", sync " + sync
	}
	say("")
	say("Profile:  %s for %s (agent: %s, tickets: %s, merge: %s)", profile, repo, runner, tracker, merge)
	say("Notices:  %s. Hourly checks: %s.", where, hourly)
	say("Files:    %s and %s", k.showPath(pmd), k.showPath(pconf))
	if runnerNote != "" {
		say("Note:     %s", runnerNote)
	}
	if noticeNote != "" {
		say("Note:     %s", noticeNote)
	}
	if tracked && !notEmpty(tTokenFile) {
		say("Note:     Put your %s API token in %s (chmod 600) before the first sync.", tracker, k.showPath(tTokenFile))
	}
	if (runner == "claude" && skillOK) || (runner != "claude" && agentsOK) {
		say("Next:     in a %s session in this repo, say: schedule this for <date>", runner)
	} else {
		say("Next:     cd %s && kickoff add <name> <date> brief.md", repo)
	}
	return 0
}
