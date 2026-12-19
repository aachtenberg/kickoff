package main

// `kickoff metrics [--textfile DIR]`: Prometheus text, for the node_exporter
// textfile collector.

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"syscall"
)

// sample is one line of a metric: its labels as name and value pairs, and its number.
type sample struct {
	labels []string
	value  int64
}

func (k *kickoff) metricsText() string {
	items, events := k.allItems()
	var b strings.Builder
	esc := strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`).Replace
	family := func(name, kind, text string, samples []sample) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", name, text, name, kind)
		for _, s := range samples {
			var labels []string
			for i := 0; i+1 < len(s.labels); i += 2 {
				labels = append(labels, s.labels[i]+`="`+esc(s.labels[i+1])+`"`)
			}
			if len(labels) > 0 {
				name := name + "{" + strings.Join(labels, ",") + "}"
				fmt.Fprintf(&b, "%s %d\n", name, s.value)
			} else {
				fmt.Fprintf(&b, "%s %d\n", name, s.value)
			}
		}
	}

	var states []sample
	for _, it := range items {
		states = append(states, sample{[]string{"name", it.name, "state", it.state, "profile", it.profile, "runner", it.runner}, 1})
	}
	family("kickoff_state", "gauge", "The state of each kickoff: waiting, overdue, running, quiet, finished, blocked or exited.", states)
	for _, m := range []struct {
		name, text string
		when       func(*item) *float64
	}{
		{"kickoff_due_timestamp_seconds", "When the kickoff is set to start.", func(it *item) *float64 { return it.due }},
		{"kickoff_started_timestamp_seconds", "When the kickoff's session started.", func(it *item) *float64 { return it.started }},
		{"kickoff_ended_timestamp_seconds", "When the kickoff's session ended.", func(it *item) *float64 { return it.ended }},
	} {
		var times []sample
		for _, it := range items {
			if t := m.when(it); t != nil {
				times = append(times, sample{[]string{"name", it.name}, int64(*t)})
			}
		}
		family(m.name, "gauge", m.text, times)
	}
	var last []sample
	if w := k.watchLast(); w != nil {
		last = []sample{{nil, int64(*w)}}
	}
	family("kickoff_watch_last_run_timestamp_seconds", "gauge", "When `kickoff watch` last ran.", last)

	counts := map[[2]string]int64{}
	for _, e := range events {
		if e.str("event") != "notice" {
			continue
		}
		route, result := e.text("route"), "failed"
		if route == "" {
			route = "none"
		}
		if e.text("code") == "200" {
			result = "sent"
		} else if route == "none" {
			result = "not_sent"
		}
		counts[[2]string{route, result}]++
	}
	var keys [][2]string
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i][0] < keys[j][0] || (keys[i][0] == keys[j][0] && keys[i][1] < keys[j][1])
	})
	var notices []sample
	for _, key := range keys {
		notices = append(notices, sample{[]string{"route", key[0], "result", key[1]}, counts[key]})
	}
	family("kickoff_notices_total", "counter", "Notices by route and result, counted from events.jsonl.", notices)
	return b.String()
}

// writeTextfile writes kickoff.prom whole or not at all: a temporary file in
// the same directory, then a rename.
func (k *kickoff) writeTextfile(dir string) error {
	tmp, err := os.CreateTemp(dir, ".kickoff.prom.")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(k.metricsText())
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dir+"/kickoff.prom")
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func (k *kickoff) cmdMetrics(argv []string) int {
	if len(argv) == 0 {
		fmt.Print(k.metricsText())
		return 0
	}
	if len(argv) != 2 || argv[0] != "--textfile" {
		fail("usage: kickoff metrics [--textfile DIR]")
	}
	if err := k.writeTextfile(argv[1]); err != nil {
		why := err.Error()
		var errno syscall.Errno
		if errors.As(err, &errno) {
			why = errno.Error()
		}
		fail("kickoff: cannot write the metrics file in %s: %s", argv[1], why)
	}
	return 0
}
