package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf16"
)

// appendLine adds one line to a file in a single write, so two kickoffs
// writing at the same moment do not mix their lines.
func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(line + "\n")
	return err
}

func (k *kickoff) log(format string, a ...any) {
	os.MkdirAll(k.kh, 0o777)
	appendLine(k.path("kickoff.log"), now()+" "+fmt.Sprintf(format, a...))
}

// asciiJSON writes every character of JSON text that is not plain ASCII as a
// \u escape, which changes nothing of what the text says. A line of
// events.jsonl is then plain ASCII, as every line written before this was a Go
// program is, and reads the same in anything.
func asciiJSON(s string) string {
	plain := true
	for i := 0; i < len(s) && plain; i++ {
		plain = s[i] < 0x7f
	}
	if plain {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x7f:
			b.WriteRune(r)
		case r > 0xffff:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, hi, lo)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

// jsonString is s as a JSON string.
func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return asciiJSON(strings.TrimSuffix(b.String(), "\n"))
}

// eventLine is one line of events.jsonl: the time, the kickoff's name, what
// happened, then key and value pairs in the order given. Every value is text.
func eventLine(ts, name, ev string, kv ...string) string {
	var b strings.Builder
	b.WriteString(`{"ts": ` + jsonString(ts) + `, "name": ` + jsonString(name) + `, "event": ` + jsonString(ev))
	for i := 0; i+1 < len(kv); i += 2 {
		b.WriteString(", " + jsonString(kv[i]) + ": " + jsonString(kv[i+1]))
	}
	b.WriteString("}")
	return b.String()
}

// appendEvent adds a line to events.jsonl. If the last line there was cut
// short, ours starts on a new line, so a broken line does not swallow it.
func appendEvent(path, line string) {
	if f, err := os.Open(path); err == nil {
		if st, err := f.Stat(); err == nil && st.Size() > 0 {
			last := make([]byte, 1)
			if _, err := f.ReadAt(last, st.Size()-1); err == nil && last[0] != '\n' {
				line = "\n" + line
			}
		}
		f.Close()
	}
	appendLine(path, line)
}

// event writes one line to events.jsonl. It never fails the caller.
func (k *kickoff) event(name, ev string, kv ...string) {
	os.MkdirAll(k.kh, 0o777)
	appendEvent(k.path("events.jsonl"), eventLine(now(), name, ev, kv...))
}
