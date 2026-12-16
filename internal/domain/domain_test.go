package domain

import (
	"strings"
	"testing"
)

func TestSite(t *testing.T) {
	for _, host := range []string{"example.com", "sub.example.net", "xn--e1afmkfd.xn--p1ai", "site.github.io"} {
		if !Site(host) {
			t.Error("not accepted", host)
		}
	}
	for _, host := range []string{"", "127.0.0.1", "1.1.1.1", "[::1]", "printer.local", "web.lan", "printer.home.arpa", "foo.onion", "NAME.com", "user@foo.com", "x..com", ".com", "foo.com.", "foo.com/a", "foo:443.com", "x_.org", strings.Repeat("x", 64) + ".org"} {
		if Site(host) {
			t.Error("accepted", host)
		}
	}
}
