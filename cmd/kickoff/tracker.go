package main

// Plane and Jira, read for `kickoff sync`. Each gives the tickets that carry
// the label, in one shape. The token is sent in a header from this process: it
// is never on a command line, and never printed.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxPages = 200
	maxBody  = 32 * 1024 * 1024
)

var (
	uuidRE      = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	identRE     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.]*-[0-9]+$`)
	slugRE      = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	jiraKeyRE   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	jiraFieldRE = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
)

// syncError is something the user can act on. The text is shown as it is.
type syncError string

func (e syncError) Error() string { return string(e) }

func syncErrorf(format string, a ...any) error { return syncError(fmt.Sprintf(format, a...)) }

// ticket is one tracker item, in the shape both trackers are brought to.
type ticket struct {
	identifier, title, url, description string
	startDate                           string // YYYY-MM-DD, or ""
	open                                bool   // not done and not cancelled
	labels                              []string
	mine                                bool // created by, or assigned to, tracker_user
}

func (t ticket) hasLabel(label string) bool {
	for _, l := range t.labels {
		if strings.EqualFold(l, label) {
			return true
		}
	}
	return false
}

// tracker is what sync needs of Plane or Jira.
type tracker interface {
	// tickets gives the items that carry the label, plus those whose identifier is in known.
	tickets(known map[string]bool) ([]ticket, error)
}

// asDate is YYYY-MM-DD from a date or date-time value, or "" if it is neither.
func asDate(v any) string {
	if !truthy(v) {
		return ""
	}
	s := asText(v)
	if r := []rune(s); len(r) > 10 {
		s = string(r[:10])
	}
	if !dateRE.MatchString(s) {
		return ""
	}
	if _, err := time.Parse(day, s); err != nil {
		return ""
	}
	return s
}

// ---- HTTP ----------------------------------------------------------------------------

// param is one part of a query, kept in the order given.
type param struct{ key, value string }

type trackerHTTP struct {
	base, what, token string
	headers           map[string]string
	client            *http.Client
}

func newTrackerHTTP(base string, headers map[string]string, token, what string, timeout time.Duration) (*trackerHTTP, error) {
	base = strings.TrimRight(base, "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, syncErrorf("tracker_url is not a web address: %s", base)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(base, "?#") {
		return nil, syncErrorf("tracker_url must be a plain address, with no user, password or query in it.")
	}
	if host := strings.ToLower(u.Hostname()); u.Scheme != "https" && host != "localhost" && host != "127.0.0.1" && host != "::1" {
		return nil, syncErrorf("tracker_url must start with https:// (the token is sent to it): %s", base)
	}
	return &trackerHTTP{base: base, what: what, token: token, headers: headers, client: &http.Client{
		Timeout: timeout,
		// A redirect would carry the token to another address. Do not follow.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// get asks for path and reads the JSON it answers with. With missingOK, a 404
// is not an error: found is false.
func (h *trackerHTTP) get(path string, query []param, missingOK bool) (data any, found bool, err error) {
	address := h.base + path
	for i, p := range query {
		sep := "&"
		if i == 0 {
			sep = "?"
		}
		address += sep + url.QueryEscape(p.key) + "=" + url.QueryEscape(p.value)
	}
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return nil, false, h.unreachable(err)
	}
	req.Header.Set("User-Agent", "kickoff")
	req.Header.Set("Accept", "application/json")
	for k, v := range h.headers {
		req.Header.Set(k, v)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, false, h.unreachable(err)
	}
	defer resp.Body.Close()
	if code := resp.StatusCode; code < 200 || code > 299 {
		if code == 404 && missingOK {
			return nil, false, nil
		}
		return nil, false, syncError(h.explain(code, path))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, false, h.unreachable(err)
	}
	if len(raw) > maxBody {
		return nil, false, syncErrorf("%s sent an answer too large to read (%s).", h.what, path)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber() // a number stays as it was written: 45, not 45.0
	if d.Decode(&data) != nil || d.More() {
		return nil, false, syncErrorf("%s did not answer with JSON at %s. Check tracker_url.", h.what, path)
	}
	return data, true, nil
}

// unreachable is the error for refused, DNS, TLS and timeout.
func (h *trackerHTTP) unreachable(err error) error {
	reason := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) { // the bare cause: without the address, which holds the query
		reason = ue.Err.Error()
		if ue.Timeout() {
			reason = "timed out"
		}
	}
	return syncErrorf("cannot reach %s at %s (%s). Is it up, and can this machine reach it?", h.what, h.base, h.clean(reason))
}

func (h *trackerHTTP) explain(code int, path string) string {
	switch {
	case code == 401 || code == 403:
		return fmt.Sprintf("%s refused the token (HTTP %d). Check the token file and tracker_user.", h.what, code)
	case code == 404:
		return fmt.Sprintf("%s has nothing at %s (HTTP 404). Check tracker_url and the workspace or project settings.", h.what, path)
	case code == 429:
		return fmt.Sprintf("%s says too many requests (HTTP 429). Try again later.", h.what)
	case code >= 300 && code < 400:
		return fmt.Sprintf("%s sent a redirect (HTTP %d), which is not followed. Check tracker_url.", h.what, code)
	}
	return fmt.Sprintf("%s answered HTTP %d at %s.", h.what, code, path)
}

// clean takes the token out of text that will be shown.
func (h *trackerHTTP) clean(text string) string {
	for _, secret := range []string{h.token, base64.StdEncoding.EncodeToString([]byte(h.token))} {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	for _, v := range h.headers {
		if _, secret, isAuth := strings.Cut(v, " "); isAuth && secret != "" {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	if r := []rune(text); len(r) > 200 {
		text = string(r[:200])
	}
	return text
}

// ---- Plane ---------------------------------------------------------------------------

type plane struct {
	label, user, slug, project string
	http                       *trackerHTTP
	web, ws, proj, prefix      string
	states, labels             map[string]string
	me                         map[string]bool
	ready                      bool
}

func newPlane(get func(key, def string) string, token string, timeout time.Duration) (*plane, error) {
	p := &plane{label: get("tracker_label", "kickoff"), user: get("tracker_user", ""), slug: get("plane_workspace", ""), project: get("plane_project", "")}
	if p.slug == "" || p.project == "" {
		return nil, syncErrorf("set plane_workspace (the workspace slug) and plane_project (the project identifier).")
	}
	if !slugRE.MatchString(p.slug) {
		return nil, syncErrorf("plane_workspace is not a workspace slug: %s", p.slug)
	}
	base := get("tracker_url", "https://api.plane.so")
	var err error
	if p.http, err = newTrackerHTTP(base, map[string]string{"X-API-Key": token}, token, "Plane", timeout); err != nil {
		return nil, err
	}
	p.web = get("plane_web_url", "")
	if p.web == "" {
		p.web = base
		if u, err := url.Parse(base); err == nil && strings.EqualFold(u.Hostname(), "api.plane.so") {
			p.web = "https://app.plane.so"
		}
	}
	p.web = strings.TrimRight(p.web, "/")
	p.ws = "/api/v1/workspaces/" + url.PathEscape(p.slug)
	return p, nil
}

// pages gives every result of a list endpoint. Plane pages with cursor / next_cursor.
func (p *plane) pages(path string, missingOK bool) (out []any, found bool, err error) {
	cursor := ""
	for i := 0; i < maxPages; i++ {
		query := []param{{"per_page", "100"}}
		if cursor != "" {
			query = append(query, param{"cursor", cursor})
		}
		data, found, err := p.http.get(path, query, missingOK)
		if err != nil || !found {
			return nil, false, err
		}
		if l, isList := data.([]any); isList {
			return append(out, l...), true, nil
		}
		results, isList := asMap(data)["results"].([]any)
		if !isList {
			return nil, false, syncErrorf("Plane sent an answer in a shape this does not know at %s.", path)
		}
		out = append(out, results...)
		next := textIfSet(asMap(data), "next_cursor")
		if !truthy(asMap(data)["next_page_results"]) || next == "" || next == cursor {
			return out, true, nil
		}
		cursor = next
	}
	return nil, false, syncErrorf("Plane kept sending more pages at %s; stopped.", path)
}

// all is pages for a list that must be there.
func (p *plane) all(path string) ([]any, error) {
	out, _, err := p.pages(path, false)
	return out, err
}

// byID reads a list of objects into id -> the value of key.
func byID(rows []any, key string) map[string]string {
	out := map[string]string{}
	for _, r := range rows {
		if m := asMap(r); m != nil {
			out[asText(m["id"])] = field(m, key)
		}
	}
	return out
}

func (p *plane) prepare() error {
	// The project: by id, or by its identifier (OTTER).
	var project map[string]any
	if uuidRE.MatchString(p.project) {
		data, _, err := p.http.get(p.ws+"/projects/"+p.project+"/", nil, false)
		if err != nil {
			return err
		}
		project = asMap(data)
	} else {
		rows, err := p.all(p.ws + "/projects/")
		if err != nil {
			return err
		}
		for _, r := range rows {
			if m := asMap(r); m != nil && strings.EqualFold(field(m, "identifier"), p.project) {
				project = m
				break
			}
		}
		if project == nil {
			return syncErrorf("Plane workspace '%s' has no project with the identifier '%s'.", p.slug, p.project)
		}
	}
	pid := field(project, "id")
	p.prefix = field(project, "identifier")
	if !uuidRE.MatchString(pid) || p.prefix == "" {
		return syncErrorf("Plane did not say which project '%s' is.", p.project)
	}
	p.proj = p.ws + "/projects/" + pid
	states, err := p.all(p.proj + "/states/")
	if err != nil {
		return err
	}
	labels, err := p.all(p.proj + "/labels/")
	if err != nil {
		return err
	}
	p.states, p.labels = byID(states, "group"), byID(labels, "name")
	// Who tracker_user is, as a member id.
	p.me = map[string]bool{}
	if uuidRE.MatchString(p.user) {
		p.me[strings.ToLower(p.user)] = true
	} else {
		members, found, err := p.pages(p.ws+"/members/", true)
		if err == nil && !found {
			members, err = p.all(p.proj + "/members/")
		}
		if err != nil {
			return err
		}
		for _, row := range members {
			m := asMap(row)
			if inner := asMap(m["member"]); inner != nil {
				m = inner
			}
			if truthy(m["id"]) && strings.EqualFold(field(m, "email"), p.user) {
				p.me[strings.ToLower(asText(m["id"]))] = true
			}
		}
		if len(p.me) == 0 {
			return syncErrorf("Plane workspace '%s' has no member with the e-mail '%s'. Set tracker_user to "+
				"your Plane e-mail or member id.", p.slug, p.user)
		}
	}
	p.ready = true
	return nil
}

func (p *plane) tickets(known map[string]bool) ([]ticket, error) {
	if !p.ready {
		if err := p.prepare(); err != nil {
			return nil, err
		}
	}
	// Plane is renaming issues to work items: try the new path, then the old one.
	rows, found, err := p.pages(p.proj+"/work-items/", true)
	if err == nil && !found {
		rows, err = p.all(p.proj + "/issues/")
	}
	if err != nil {
		return nil, err
	}
	var out []ticket
	for _, r := range rows {
		if m := asMap(r); m != nil {
			if t := p.ticket(m); t.hasLabel(p.label) || known[t.identifier] {
				out = append(out, t)
			}
		}
	}
	return out, nil
}

// planeID is the id of a member given as an id or as an object that has one.
func planeID(v any) string {
	if m := asMap(v); m != nil {
		return strings.ToLower(field(m, "id"))
	}
	if !truthy(v) {
		return ""
	}
	return strings.ToLower(asText(v))
}

func (p *plane) ticket(r map[string]any) ticket {
	t := ticket{identifier: p.prefix + "-" + field(r, "sequence_id")}
	group := ""
	if st := asMap(r["state"]); st != nil {
		group = field(st, "group")
	} else {
		group = p.states[asText(r["state"])]
	}
	for _, l := range asList(r["labels"]) {
		if m := asMap(l); m != nil {
			t.labels = append(t.labels, field(m, "name"))
		} else {
			t.labels = append(t.labels, p.labels[asText(l)])
		}
	}
	people := []string{planeID(r["created_by"])}
	for _, a := range asList(r["assignees"]) {
		people = append(people, planeID(a))
	}
	for _, id := range people {
		t.mine = t.mine || (id != "" && p.me[id])
	}
	if s, _ := r["description_html"].(string); s != "" {
		t.description = htmlToText(s)
	}
	if s, _ := r["description_stripped"].(string); t.description == "" {
		t.description = tidy(s)
	}
	t.title = oneLineText(textIfSet(r, "name"))
	t.url = p.web + "/" + url.PathEscape(p.slug) + "/browse/" + t.identifier + "/"
	t.startDate = asDate(r["start_date"])
	// A state this cannot place is treated as done, so nothing is started by mistake.
	t.open = group == "backlog" || group == "unstarted" || group == "started" || group == "triage"
	return t
}

// ---- Jira ----------------------------------------------------------------------------

type jira struct {
	label, user, project, startField string
	fromDue, cloud                   bool
	http                             *trackerHTTP
	me                               map[string]bool
}

func newJira(get func(key, def string) string, token string, timeout time.Duration) (*jira, error) {
	j := &jira{label: get("tracker_label", "kickoff"), user: get("tracker_user", ""), project: get("jira_project", "")}
	base := get("tracker_url", "")
	if base == "" {
		return nil, syncErrorf("set tracker_url to your Jira address, for example https://you.atlassian.net")
	}
	if j.project != "" && !jiraKeyRE.MatchString(j.project) {
		return nil, syncErrorf("jira_project is not a project key: %s", j.project)
	}
	if j.startField = get("jira_start_field", "customfield_10015"); !jiraFieldRE.MatchString(j.startField) {
		return nil, syncErrorf("jira_start_field is not a field id: %s", j.startField)
	}
	switch strings.ToLower(get("jira_start_from_due", "")) {
	case "yes", "true", "1":
		j.fromDue = true
	}
	auth := strings.ToLower(get("jira_auth", ""))
	if auth == "" {
		auth = "bearer"
		if u, err := url.Parse(base); err == nil && strings.HasSuffix(strings.ToLower(u.Hostname()), ".atlassian.net") {
			auth = "basic"
		}
	}
	if auth != "basic" && auth != "bearer" {
		return nil, syncErrorf("jira_auth must be basic or bearer.")
	}
	// basic = Jira Cloud (REST v3, e-mail + API token). bearer = Data Center (REST v2, personal token).
	j.cloud = auth == "basic"
	header := "Bearer " + token
	if j.cloud {
		header = "Basic " + base64.StdEncoding.EncodeToString([]byte(j.user+":"+token))
	}
	var err error
	j.http, err = newTrackerHTTP(base, map[string]string{"Authorization": header}, token, "Jira", timeout)
	return j, err
}

func (j *jira) prepare() error {
	j.me = map[string]bool{strings.ToLower(j.user): true}
	if j.cloud {
		// Cloud often hides e-mail addresses, so match on the account id of the token's owner.
		who, _, err := j.http.get("/rest/api/3/myself", nil, false)
		if err != nil {
			return err
		}
		if id := textIfSet(asMap(who), "accountId"); id != "" {
			j.me[strings.ToLower(id)] = true
		}
	}
	return nil
}

func (j *jira) search(jql string) ([]any, error) {
	fields := "summary,description,labels,status,creator,assignee,duedate," + j.startField
	var out []any
	token := ""
	for i := 0; i < maxPages; i++ {
		path, query := "/rest/api/3/search/jql", []param{{"jql", jql}, {"fields", fields}, {"maxResults", "100"}}
		if !j.cloud {
			path, query = "/rest/api/2/search", append(query, param{"startAt", strconv.Itoa(len(out))})
		} else if token != "" {
			query = append(query, param{"nextPageToken", token})
		}
		data, _, err := j.http.get(path, query, false)
		if err != nil {
			return nil, err
		}
		answer := asMap(data)
		issues, isList := answer["issues"].([]any)
		if !isList {
			return nil, syncErrorf("Jira sent an answer in a shape this does not know.")
		}
		out = append(out, issues...)
		if j.cloud {
			next := textIfSet(answer, "nextPageToken")
			if truthy(answer["isLast"]) || next == "" || next == token || len(issues) == 0 {
				return out, nil
			}
			token = next
		} else {
			total, _ := strconv.Atoi(textIfSet(answer, "total"))
			if len(issues) == 0 || len(out) >= total {
				return out, nil
			}
		}
	}
	return nil, syncErrorf("Jira kept sending more pages; stopped.")
}

func (j *jira) tickets(known map[string]bool) ([]ticket, error) {
	if j.me == nil {
		if err := j.prepare(); err != nil {
			return nil, err
		}
	}
	scope := ""
	if j.project != "" {
		scope = `project = "` + j.project + `" AND `
	}
	label := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(j.label)
	rows, err := j.search(scope + `labels = "` + label + `" ORDER BY key ASC`)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, r := range rows {
		if m := asMap(r); m != nil {
			have[field(m, "key")] = true
		}
	}
	// Items kickoff already holds that no longer show up: ask for them by key, to say why.
	var rest []string
	for key := range known {
		inProject := j.project == "" || strings.HasPrefix(strings.ToUpper(key), strings.ToUpper(j.project)+"-")
		if !have[key] && identRE.MatchString(key) && inProject {
			rest = append(rest, `"`+key+`"`)
		}
	}
	sort.Strings(rest)
	for len(rest) > 0 {
		n := min(len(rest), 50)
		// A key that no longer exists makes Jira refuse the whole query; nothing to say then.
		if more, err := j.search("key in (" + strings.Join(rest[:n], ", ") + ")"); err == nil {
			rows = append(rows, more...)
		}
		rest = rest[n:]
	}
	var out []ticket
	for _, r := range rows {
		if m := asMap(r); m != nil {
			out = append(out, j.ticket(m))
		}
	}
	return out, nil
}

// jiraIDs is every name a Jira user goes by.
func jiraIDs(v any) []string {
	var out []string
	u := asMap(v)
	for _, key := range []string{"accountId", "emailAddress", "name", "key"} {
		if id := textIfSet(u, key); id != "" {
			out = append(out, strings.ToLower(id))
		}
	}
	return out
}

func (j *jira) ticket(r map[string]any) ticket {
	f := asMap(r["fields"])
	t := ticket{identifier: field(r, "key"), title: oneLineText(textIfSet(f, "summary")), description: adfToText(f["description"])}
	t.url = j.http.base + "/browse/" + t.identifier
	if t.startDate = asDate(f[j.startField]); t.startDate == "" && j.fromDue {
		t.startDate = asDate(f["duedate"])
	}
	category := field(asMap(asMap(f["status"])["statusCategory"]), "key")
	t.open = category == "new" || category == "indeterminate"
	for _, l := range asList(f["labels"]) {
		t.labels = append(t.labels, asText(l))
	}
	for _, id := range append(jiraIDs(f["creator"]), jiraIDs(f["assignee"])...) {
		t.mine = t.mine || j.me[id]
	}
	return t
}
