package main

// Ticket text made plain: what a tracker holds as HTML (Plane) or as a
// document tree (Jira Cloud) becomes lines of text that can be quoted in a brief.

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
)

var (
	manyBlankLines = regexp.MustCompile(`\n{3,}`)
	loneDash       = regexp.MustCompile(`\n-\n+`)
)

// tidy makes plain text: no control characters, no trailing blanks, no runs of
// empty lines, and the items of a list on lines that follow each other.
func tidy(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u00a0", " ").Replace(s)
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || (r >= 32 && r != 127 && !(r >= 0x80 && r < 0xa0)) {
			return r
		}
		return -1
	}, s)
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		lines[i] = strings.TrimRight(ln, " \t")
	}
	s = manyBlankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
	// "<li><p>text" puts the text a paragraph below its dash.
	s = loneDash.ReplaceAllString("\n"+s, "\n- ")
	lines = strings.Split(s, "\n")
	kept := lines[:0]
	for i, ln := range lines {
		between := ln == "" && i > 0 && i+1 < len(lines) && strings.HasPrefix(lines[i-1], "- ") && strings.HasPrefix(lines[i+1], "- ")
		if !between {
			kept = append(kept, ln)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// oneLineText is text as a single line.
func oneLineText(s string) string { return strings.Join(strings.Fields(tidy(s)), " ") }

// ---- HTML ------------------------------------------------------------------------

var (
	htmlBlock = map[string]bool{"p": true, "div": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
		"ul": true, "ol": true, "table": true, "tr": true, "blockquote": true, "pre": true, "section": true, "article": true, "hr": true}
	htmlSkip = map[string]bool{"script": true, "style": true, "head": true, "template": true}
)

// htmlTag reads the tag that starts at s[0] == '<'. It gives the tag's name in
// lower case, whether it is an end tag, its attributes, and how much of s it
// took. A "<" that starts no tag takes nothing.
func htmlTag(s string) (name string, end bool, attrs map[string]string, n int) {
	i := 1
	if strings.HasPrefix(s, "<!--") {
		if j := strings.Index(s, "-->"); j >= 0 {
			return "", false, nil, j + 3
		}
		return "", false, nil, len(s)
	}
	if strings.HasPrefix(s, "<!") || strings.HasPrefix(s, "<?") {
		if j := strings.IndexByte(s, '>'); j >= 0 {
			return "", false, nil, j + 1
		}
		return "", false, nil, len(s)
	}
	if i < len(s) && s[i] == '/' {
		end, i = true, i+1
	}
	start := i
	for i < len(s) && !strings.ContainsRune(" \t\n\r\f/>", rune(s[i])) {
		i++
	}
	name = strings.ToLower(s[start:i])
	if name == "" || !(name[0] >= 'a' && name[0] <= 'z') {
		return "", false, nil, 0
	}
	attrs = map[string]string{}
	for i < len(s) && s[i] != '>' {
		if strings.ContainsRune(" \t\n\r\f/", rune(s[i])) {
			i++
			continue
		}
		before := i
		start = i
		for i < len(s) && !strings.ContainsRune(" \t\n\r\f/>=", rune(s[i])) {
			i++
		}
		key, value := strings.ToLower(s[start:i]), ""
		for i < len(s) && strings.ContainsRune(" \t\n\r\f", rune(s[i])) {
			i++
		}
		if i < len(s) && s[i] == '=' {
			i++
			for i < len(s) && strings.ContainsRune(" \t\n\r\f", rune(s[i])) {
				i++
			}
			if i < len(s) && (s[i] == '"' || s[i] == '\'') {
				quote := s[i]
				start = i + 1
				for i++; i < len(s) && s[i] != quote; i++ {
				}
				value = s[start:i]
				if i < len(s) {
					i++
				}
			} else {
				start = i
				for i < len(s) && !strings.ContainsRune(" \t\n\r\f>", rune(s[i])) {
					i++
				}
				value = s[start:i]
			}
		}
		if key != "" {
			attrs[key] = html.UnescapeString(value)
		}
		if i == before {
			i++ // a stray character: step over it
		}
	}
	if i < len(s) {
		i++ // the ">"
	}
	return name, end, attrs, i
}

// htmlToText reduces a ticket's HTML to text: paragraphs apart, list items
// with a dash, and nothing of scripts and styles.
func htmlToText(s string) string {
	var out strings.Builder
	skip := 0
	text := func(t string) {
		if skip == 0 {
			out.WriteString(html.UnescapeString(t))
		}
	}
	for len(s) > 0 {
		lt := strings.IndexByte(s, '<')
		if lt < 0 {
			text(s)
			break
		}
		text(s[:lt])
		s = s[lt:]
		name, end, attrs, n := htmlTag(s)
		if n == 0 {
			text("<")
			s = s[1:]
			continue
		}
		s = s[n:]
		switch {
		case name == "":
		case end && htmlSkip[name]:
			if skip > 0 {
				skip--
			}
		case end && htmlBlock[name]:
			out.WriteString("\n\n")
		case end:
		case htmlSkip[name]:
			skip++
			if name == "script" || name == "style" {
				// What is inside is not HTML: go on from its end tag.
				if j := strings.Index(strings.ToLower(s), "</"+name); j >= 0 {
					s = s[j:]
				} else {
					s = ""
				}
			}
		case name == "br":
			out.WriteString("\n")
		case name == "li":
			out.WriteString("\n- ")
		case name == "td" || name == "th":
			out.WriteString(" ")
		case htmlBlock[name]:
			out.WriteString("\n\n")
		case name == "input" && attrs["type"] == "checkbox":
			if _, checked := attrs["checked"]; checked {
				out.WriteString("[x] ")
			} else {
				out.WriteString("[ ] ")
			}
		}
	}
	return tidy(out.String())
}

// ---- values as a tracker sends them --------------------------------------------------

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// truthy is false for nothing, "", 0, false and an empty list or object.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case json.Number:
		f, err := x.Float64()
		return err != nil || f != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// asText is a value as text: text as it is, a number as it was written.
func asText(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "True"
		}
		return "False"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// field is the value of key as text, or "" when the object has no such key.
func field(m map[string]any, key string) string {
	if v, has := m[key]; has {
		return asText(v)
	}
	return ""
}

// textIfSet is the value of key as text, or "" when it is absent or empty.
func textIfSet(m map[string]any, key string) string {
	if v := m[key]; truthy(v) {
		return asText(v)
	}
	return ""
}

// ---- Jira's document tree ------------------------------------------------------------

var adfBlock = map[string]bool{"paragraph": true, "heading": true, "codeBlock": true, "blockquote": true, "rule": true, "panel": true,
	"table": true, "tableRow": true, "bulletList": true, "orderedList": true, "taskList": true}

// adfToText reduces a Jira Cloud description, which is a document tree (ADF),
// to text. Jira Data Center sends plain text, which is only tidied.
func adfToText(node any) string {
	if s, isText := node.(string); isText {
		return tidy(s)
	}
	var out strings.Builder
	var walk func(any)
	walk = func(v any) {
		n := asMap(v)
		if n == nil {
			return
		}
		kind, _ := n["type"].(string)
		attrs := asMap(n["attrs"])
		switch kind {
		case "text":
			out.WriteString(field(n, "text"))
		case "hardBreak":
			out.WriteString("\n")
		case "mention", "emoji", "status":
			if t := textIfSet(attrs, "text"); t != "" {
				out.WriteString(t)
			} else {
				out.WriteString(textIfSet(attrs, "shortName"))
			}
		case "inlineCard", "blockCard":
			out.WriteString(textIfSet(attrs, "url"))
		case "listItem", "taskItem":
			out.WriteString("\n- ")
		}
		for _, c := range asList(n["content"]) {
			walk(c)
		}
		switch {
		case adfBlock[kind]:
			out.WriteString("\n\n")
		case kind == "tableCell" || kind == "tableHeader":
			out.WriteString(" ")
		}
	}
	walk(node)
	return tidy(out.String())
}
