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
