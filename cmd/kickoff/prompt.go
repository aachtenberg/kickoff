package main

import (
	"fmt"
	"os"
	"strings"
)

func hostname() string {
	h, _ := os.Hostname()
	return h
}

// cronCmd is the command cron runs, and the one a session is told to call.
// A stable link on PATH is preferred to the file's real place.
func (k *kickoff) cronCmd() string {
	cmd, link := k.self, k.home+"/.local/bin/kickoff"
	if r, ok := realpath(link); ok && r == k.self {
		cmd = link
	}
	if k.kh != k.defaultKH {
		cmd = "KICKOFF_HOME=" + k.kh + " " + cmd
	}
	return cmd
}

// compose is the whole prompt of a kickoff: what this is, the ticket, the
// brief, the repo's profile, the methodology, and how to send the closing notice.
func (k *kickoff) compose(name string) string {
	profile, repo, date := k.task(name, "profile"), k.task(name, "repo"), k.task(name, "date")
	created, ticket, cmd := k.task(name, "created"), k.task(name, "ticket"), k.cronCmd()
	through, report := " through their methodology below", ""
	if k.task(name, "methodology") == "no" {
		through = ""
	}
	if k.task(name, "report") == "yes" {
		report = " Before that, write your full report to " + k.path("reports/"+name+".md") + ": what you did, what you found, what is left."
	}
	if created == "" {
		created = "an earlier date"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Scheduled kickoff: %s. On %s the user set this work to start by itself on or after %s, on this machine (%s), in %s, and to run%s to the end. They may not be at the keyboard: do not wait for them.\n\n",
		k.label(name), created, date, hostname(), repo, through)
	if ticket != "" {
		fmt.Fprintf(&b, "Ticket: %s\n\n", ticket)
	}
	brief, err := os.ReadFile(k.path("tasks/" + name + ".md"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "kickoff: the brief cannot be read: %v\n", err)
	}
	b.Write(brief)
	if profile != "" {
		if text, err := os.ReadFile(k.path("profiles/" + profile + ".md")); err == nil {
			b.WriteString("\n")
			b.Write(text)
		}
	}
	if through != "" {
		if text, err := os.ReadFile(k.path("methodology.md")); err == nil {
			b.WriteString("\n")
			b.Write(text)
		}
	}
	fmt.Fprintf(&b, `
Notices. A "started" notice has already been sent for you. Send one more when your turn ends, whichever way it ends: one plain-text line, under about 300 characters.%s
- finished:       %s finished %s "what is merged and live; what is waiting on the user"
- need the user:  %s blocked %s "the one question, and what is done so far"
If you have the PushNotification tool, send the same line through it as well.
`, report, cmd, name, cmd, name)
	return b.String()
}

// promptArg is the prompt as one argument of a command: no line breaks at the
// end, and no NUL, which an argument cannot hold.
func (k *kickoff) promptArg(name string) string {
	return strings.TrimRight(strings.ReplaceAll(k.compose(name), "\x00", ""), "\n")
}
