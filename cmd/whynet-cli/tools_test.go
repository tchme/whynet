package main

import (
	"testing"
	"whynet/internal/inspect"
)

func TestToolFlags(t *testing.T) {
	for _, o := range []inspect.Options{{Kind: "monitor", Amount: 180}, {Kind: "journal", Amount: 24}, {Kind: "series", Amount: 20, Host: "example.com"}} {
		name, n := o.Kind, 0
		if name == "journal" {
			name = "events"
		}
		if name == "series" {
			n = 1
		}
		flags := map[string]bool{name: true, "lang": true, "save": true, "json": true}
		if !validToolArgs(o, flags, n) || validToolArgs(o, flags, n+1) {
			t.Fatal(name)
		}
		for _, bad := range []string{"app", "live", "udp", "load", "frames", "health", "sites", "watch", "timeline", "download", "monitor", "events", "series", "for", "steam-online"} {
			if bad == name {
				continue
			}
			flags[bad] = true
			if validToolArgs(o, flags, n) {
				t.Error("allowed conflicting flag", bad)
			}
			delete(flags, bad)
		}
	}
}

func TestMonitorOptionalHostAndRecordingFlags(t *testing.T) {
	flags := map[string]bool{"monitor": true, "traffic": true, "correlate": true}
	o := inspect.Options{Kind: "monitor", Amount: 15}
	if !validToolArgs(o, flags, 0) || validToolArgs(o, flags, 1) {
		t.Fatal("host count")
	}
	o.Host = "https://example.com/a?query"
	if !validToolArgs(o, flags, 1) || validToolArgs(o, flags, 2) {
		t.Fatal("optional target")
	}
	o.Host = "127.0.0.1"
	if validToolArgs(o, flags, 1) {
		t.Fatal("nonpublic target")
	}
	for _, name := range []string{"traffic", "correlate"} {
		if validToolArgs(inspect.Options{Kind: "journal", Amount: 1}, map[string]bool{"events": true, name: true}, 0) || validToolArgs(inspect.Options{Kind: "series", Amount: 10, Host: "example.com"}, map[string]bool{"series": true, name: true}, 1) {
			t.Fatal(name)
		}
	}
}
