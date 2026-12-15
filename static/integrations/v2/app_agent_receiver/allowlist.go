package app_agent_receiver

import (
	"fmt"
	"net/url"
	"strings"
)

// hostAllowlist restricts which DNS names source maps may be downloaded from.
//
// Entries are either an exact hostname ("dziat.com") or a wildcard of the form
// "*.dziat.com", which matches any subdomain at any depth but not the apex
// domain itself. Matching is done on the parsed, lowercased hostname, never on
// the raw URL string, so "https://dziat.com.evil.net" does not match "dziat.com".
type hostAllowlist struct {
	exact    map[string]struct{}
	suffixes []string // stored with a leading dot, e.g. ".dziat.com"
}

// newHostAllowlist validates and builds an allowlist. It returns nil when
// hosts is empty, meaning no host restriction is configured.
func newHostAllowlist(hosts []string) (*hostAllowlist, error) {
	if len(hosts) == 0 {
		return nil, nil
	}
	al := &hostAllowlist{exact: make(map[string]struct{})}
	for _, h := range hosts {
		h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
		if err := validateAllowedHost(h); err != nil {
			return nil, fmt.Errorf("invalid download_allowed_hosts entry %q: %w", h, err)
		}
		if rest, ok := strings.CutPrefix(h, "*"); ok {
			al.suffixes = append(al.suffixes, rest)
		} else {
			al.exact[h] = struct{}{}
		}
	}
	return al, nil
}

// denyAllHosts returns an allowlist that allows no host. It is what a store
// uses when its configured list is invalid, so a bad list fails closed.
func denyAllHosts() *hostAllowlist {
	return &hostAllowlist{exact: map[string]struct{}{}}
}

func validateAllowedHost(h string) error {
	if h == "" {
		return fmt.Errorf("host must not be empty")
	}
	if strings.ContainsAny(h, "/:@?#\\ ") {
		return fmt.Errorf("must be a bare hostname without scheme, port, path or userinfo")
	}
	name := h
	if strings.HasPrefix(h, "*") {
		if !strings.HasPrefix(h, "*.") {
			return fmt.Errorf(`wildcard must be of the form "*.example.com"`)
		}
		name = h[2:]
	}
	if strings.Contains(name, "*") {
		return fmt.Errorf(`"*" is only allowed as the leading label`)
	}
	// A wildcard matches by suffix, so "*.0.0.1" would match every address that
	// ends in ".0.0.1". No real top-level domain is all digits, so refuse it.
	if name != h && isAllDigits(name[strings.LastIndex(name, ".")+1:]) {
		return fmt.Errorf("a wildcard must not end in a numeric label; list IP addresses without a wildcard")
	}
	if !strings.Contains(name, ".") {
		return fmt.Errorf("must contain at least two labels")
	}
	return nil
}

// allowed reports whether rawURL is an http(s) URL whose hostname is allowed.
// A nil allowlist allows every host.
func (a *hostAllowlist) allowed(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if a == nil {
		return true
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return false
	}
	if _, ok := a.exact[host]; ok {
		return true
	}
	for _, s := range a.suffixes {
		if len(host) > len(s) && strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
