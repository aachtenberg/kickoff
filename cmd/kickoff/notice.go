package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

var slackHookRE = regexp.MustCompile(`^https://hooks\.slack\.com/services/[A-Z0-9]+/[A-Z0-9]+/[A-Za-z0-9]+$`)

// One post may take 20 seconds. A redirect is an answer, not followed.
var httpClient = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// post sends body to url and gives the HTTP status as three digits, or "000"
// when there was no answer. The error is not returned: it names the URL, and a
// webhook URL is a secret.
func post(url, body string, headers ...string) string {
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return "000"
	}
	req.Header.Set("User-Agent", "kickoff")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headerText(headers[i+1]))
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "000"
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	return fmt.Sprintf("%03d", resp.StatusCode)
}

// headerText makes a title safe as an HTTP header: one line, no control characters.
func headerText(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// webhookURL is the first word of the file; anything after it is ignored.
func webhookURL(file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' }); len(f) > 0 {
			return strings.NewReplacer("\r", "", `"`, "", "'", "").Replace(f[0])
		}
	}
	return ""
}

// slackPayload is the JSON Slack is sent: the title in bold, then the body.
func slackPayload(title, body, prio string) string {
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
	mark := ""
	if prio >= "4" {
		mark = ":warning: "
	}
	return `{"text": ` + jsonString(mark+"*"+esc(title)+"*\n"+esc(body)) + `}`
}

// sendNotice sends a notice: to Slack if a webhook is configured and accepts
// the post, else to ntfy if that is configured, else to the log only. It gives
// back the line that says where it went, and never fails the caller.
func (k *kickoff) sendNotice(profile, title, body, prio string) string {
	route, code := "none", ""
	if file := k.setting(profile, "slack_webhook_file"); file != "" && notEmpty(file) {
		os.Chmod(file, 0o600)
		hook := webhookURL(file)
		if slackHookRE.MatchString(hook) || os.Getenv("KICKOFF_TEST_ANY_WEBHOOK") != "" {
			code = post(hook, slackPayload(title, body, prio), "Content-Type", "application/json")
			k.log("notice [slack %s]: %s", code, title)
			if code == "200" {
				route = "slack"
			}
		} else {
			k.log("notice [slack: %s does not hold a webhook URL]: %s", file, title)
		}
	}
	url, topic := k.setting(profile, "ntfy_url"), k.setting(profile, "ntfy_topic")
	if route == "none" && url != "" && topic != "" {
		// The content type is the one `curl -d` sends, which is what ntfy's own
		// examples use, so an ntfy server sees the request it expects.
		code = post(strings.TrimSuffix(url, "/")+"/"+topic, body,
			"Content-Type", "application/x-www-form-urlencoded", "Title", title, "Priority", prio, "Tags", "robot")
		k.log("notice [ntfy %s]: %s", code, title)
		if code == "200" {
			route = "ntfy"
		}
	}
	// The event names the route that took it; code is the answer of the last route tried.
	k.event(k.evName, "notice", "route", route, "code", code, "title", title)
	switch route {
	case "slack":
		return "sent (Slack)"
	case "ntfy":
		return "sent (ntfy)"
	}
	k.log("notice [not sent]: %s", title)
	return "not sent (nothing configured, or every route refused; see " + k.path("kickoff.log") + ")"
}
