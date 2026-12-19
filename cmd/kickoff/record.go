package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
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

// jsonString is s as a JSON string. Text is kept as it is, not turned into
// \u escapes, apart from what JSON itself requires.
func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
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

// event writes one line to events.jsonl. It never fails the caller.
func (k *kickoff) event(name, ev string, kv ...string) {
	os.MkdirAll(k.kh, 0o777)
	appendLine(k.path("events.jsonl"), eventLine(now(), name, ev, kv...))
}
