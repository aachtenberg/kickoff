package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
)

// cronFields splits a crontab line as cron does: on spaces and tabs.
func cronFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' })
}

// cronIsOurs says whether a crontab line is one of ours. Our lines end in
// "<...>kickoff <what>", where <what> is "run <name>", "watch" or "sync".
func cronIsOurs(line, what string) bool {
	f, w := cronFields(line), cronFields(what)
	if len(f) <= len(w) {
		return false
	}
	if c := f[len(f)-len(w)-1]; c != "kickoff" && !strings.HasSuffix(c, "/kickoff") {
		return false
	}
	for i := range w {
		if f[len(f)-len(w)+i] != w[i] {
			return false
		}
	}
	return true
}

// cronRead gives the crontab without the line breaks at its end. An empty or
// absent crontab is fine; anything else that stops us reading it is an error,
// because writing back a guess would lose lines.
func (k *kickoff) cronRead() (string, bool) {
	var out, errOut bytes.Buffer
	cmd := exec.Command(k.crontab, "-l")
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		if strings.Contains(strings.ToLower(errOut.String()), "no crontab") {
			return "", true
		}
		return "", false
	}
	return strings.TrimRight(out.String(), "\n"), true
}

func (k *kickoff) cronHas(what string) bool {
	cur, _ := k.cronRead()
	for _, line := range strings.Split(cur, "\n") {
		if cronIsOurs(line, what) {
			return true
		}
	}
	return false
}

// cronInstall makes text the whole crontab.
func (k *kickoff) cronInstall(text string) bool {
	if text != "" {
		text += "\n"
	}
	cmd := exec.Command(k.crontab, "-")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(text), os.Stdout, os.Stderr
	return cmd.Run() == nil
}

// cronAdd adds the line "<when> * * * <kickoff> <what>", where when is
// "<minute> <hour>", and checks that the crontab took it.
func (k *kickoff) cronAdd(when, what string) error {
	cur, ok := k.cronRead()
	if !ok {
		return errors.New("cannot read the crontab")
	}
	next := when + " * * * " + k.cronCmd() + " " + what
	if cur != "" {
		next = cur + "\n" + next
	}
	if !k.cronInstall(next) {
		return errors.New("could not write the crontab")
	}
	// Every line that was there must still be there, plus ours.
	check, ok := k.cronRead()
	if !ok {
		return errors.New("cannot read the crontab back")
	}
	if check != next {
		k.cronInstall(cur)
		return errors.New("crontab did not take the change; put back as it was")
	}
	return nil
}

// cronWithout gives the crontab without our lines for <what>, and how many it left out.
func cronWithout(cur, what string) (string, int) {
	var keep []string
	n := 0
	for _, line := range strings.Split(cur, "\n") {
		if cronIsOurs(line, what) {
			n++
		} else {
			keep = append(keep, line)
		}
	}
	return strings.TrimRight(strings.Join(keep, "\n"), "\n"), n
}

// cronRemove removes exactly one line or leaves the crontab alone. It is true
// when the line is gone, whether or not it was there.
func (k *kickoff) cronRemove(what string) bool {
	who := strings.TrimPrefix(what, "run ")
	cur, ok := k.cronRead()
	if !ok {
		k.log("%s: cannot read the crontab; its line is left in place (harmless)", who)
		return false
	}
	next, n := cronWithout(cur, what)
	if n == 0 {
		return true
	}
	if n != 1 {
		lines := strings.Count(cur, "\n") + 1
		k.log("%s: crontab not as expected (%d -> %d lines); left alone", who, lines, lines-n)
		return false
	}
	if !k.cronInstall(next) {
		return false
	}
	k.log("%s: crontab line removed", who)
	return true
}
