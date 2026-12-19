package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// confValue is the value of key in a key=value file, or "" if it is absent.
// The first line whose text before the first "=" is exactly key decides; lines
// that start with # are comments. One pair of quotes around the value is dropped.
func confValue(path, key string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r") // a file saved with Windows line ends
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			continue
		}
		i := strings.IndexByte(line, '=')
		if i < 0 || line[:i] != key {
			continue
		}
		v := line[i+1:]
		if n := len(v); n >= 2 && ((v[0] == '"' && v[n-1] == '"') || (v[0] == '\'' && v[n-1] == '\'')) {
			v = v[1 : n-1]
		}
		return v
	}
	return ""
}

// path is a file of ours under $KICKOFF_HOME. The home is used as it was given,
// because the same text goes into prompts and notices.
func (k *kickoff) path(rel string) string { return k.kh + "/" + rel }

// tilde puts the home directory in place of a leading ~.
func (k *kickoff) tilde(v string) string {
	if strings.HasPrefix(v, "~") {
		return k.home + v[1:]
	}
	return v
}

// setting is the profile's value if it has one, else the one in config.
func (k *kickoff) setting(profile, key string) string {
	v := ""
	if profile != "" {
		v = confValue(k.path("profiles/"+profile+".conf"), key)
	}
	if v == "" {
		v = confValue(k.path("config"), key)
	}
	return k.tilde(v)
}

func (k *kickoff) task(name, key string) string {
	return confValue(k.path("tasks/"+name+".conf"), key)
}

// names is every kickoff on file, in order.
func (k *kickoff) names() []string {
	entries, _ := os.ReadDir(k.path("tasks"))
	var names []string
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".conf") && !strings.HasPrefix(n, ".") {
			names = append(names, strings.TrimSuffix(n, ".conf"))
		}
	}
	sort.Strings(names)
	return names
}

// hasTask says whether a kickoff of this name is on file. A name that add would
// never have taken is not looked for, so it cannot point outside tasks/.
func (k *kickoff) hasTask(name string) bool {
	return nameRE.MatchString(name) && readable(k.path("tasks/"+name+".conf"))
}

func (k *kickoff) needTask(name string) {
	if !k.hasTask(name) {
		die("no kickoff named '%s' (see: kickoff list)", name)
	}
}

// kind is "Docs kickoff" when the profile sets title_prefix=Docs, else "Kickoff".
func (k *kickoff) kind(profile string) string {
	if p := k.setting(profile, "title_prefix"); p != "" {
		return p + " kickoff"
	}
	return "Kickoff"
}

// label is what notices call a kickoff: its label, or its name.
func (k *kickoff) label(name string) string {
	if l := k.task(name, "label"); l != "" {
		return l
	}
	return name
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func readable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// notEmpty says whether path is there and holds something.
func notEmpty(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}

// realpath is the path with every link followed, as `readlink -f` gives it: the
// last part need not exist, the rest must.
func realpath(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r, true
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", false
	}
	return filepath.Join(dir, filepath.Base(abs)), true
}
