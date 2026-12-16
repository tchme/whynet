// Package domain limits saved and shared site names to canonical DNS names.
package domain

import (
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// Site accepts lower-case ASCII names under a known public top-level domain.
// A name alone cannot tell us whether the address it resolves to is public.
func Site(host string) bool {
	dot := strings.LastIndexByte(host, '.')
	if dot < 1 || len(host) > 253 || strings.HasPrefix(host, ".") || strings.Contains(host, "..") {
		return false
	}
	tld := host[dot+1:]
	_, known := publicsuffix.PublicSuffix(tld)
	if !known || tld == "arpa" || tld == "onion" {
		return false
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil || ascii != host {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) > 63 {
			return false
		}
	}
	return true
}
