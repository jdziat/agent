package app_agent_receiver

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_hostAllowlist(t *testing.T) {
	al, err := newHostAllowlist([]string{"dziat.com", "*.Static.Dziat.com"})
	require.NoError(t, err)

	allowed := []string{
		"https://dziat.com/app.js",
		"http://DZIAT.com:8080/app.js",
		"https://dziat.com./app.js",
		"https://a.static.dziat.com/app.js",
		"https://a.b.static.dziat.com/app.js",
	}
	for _, u := range allowed {
		require.True(t, al.allowed(u), u)
	}

	denied := []string{
		"https://dziat.com.evil.net/app.js",
		"https://evil.net/dziat.com",
		"https://evildziat.com/app.js",
		"https://static.dziat.com/app.js", // wildcard excludes its apex
		"https://dziat.com@evil.net/app.js",
		"https://evil.net#@dziat.com/app.js",
		"ftp://dziat.com/app.js",
		"file:///etc/passwd",
		"not a url",
		"https:///app.js",
	}
	for _, u := range denied {
		require.False(t, al.allowed(u), u)
	}
}

func Test_hostAllowlist_nilAllowsAllHTTP(t *testing.T) {
	al, err := newHostAllowlist(nil)
	require.NoError(t, err)
	require.Nil(t, al)
	require.True(t, al.allowed("https://anything.example/x.js"))
	require.False(t, al.allowed("file:///etc/passwd"))
}

func Test_newHostAllowlist_invalid(t *testing.T) {
	for _, h := range []string{"", "*", "*.com", "com", "https://dziat.com", "dziat.com:443", "dziat.com/x", "a.*.com", "*dziat.com", "user@dziat.com"} {
		_, err := newHostAllowlist([]string{h})
		require.Error(t, err, h)
	}
}

func Test_hostAllowlist_ipv4EntryMatchesOnlyThatAddress(t *testing.T) {
	al, err := newHostAllowlist([]string{"127.0.0.1"})
	require.NoError(t, err)
	require.True(t, al.allowed("http://127.0.0.1:8080/app.js"))
	require.False(t, al.allowed("http://127.0.0.2/app.js"))
	require.False(t, al.allowed("http://localhost/app.js"))

	_, err = newHostAllowlist([]string{"localhost"})
	require.ErrorContains(t, err, "at least two labels")
}

func Test_denyAllHosts(t *testing.T) {
	al := denyAllHosts()
	for _, u := range []string{"https://dziat.com/app.js", "http://127.0.0.1/app.js", "https://a.b.example.com/x"} {
		require.False(t, al.allowed(u), u)
	}
}

func Test_newHostAllowlist_wildcardCannotCoverIPAddresses(t *testing.T) {
	for _, entry := range []string{"*.0.0.1", "*.1.1", "*.168.1.1"} {
		_, err := newHostAllowlist([]string{entry})
		require.ErrorContains(t, err, "numeric label", entry)
	}
	// A wildcard under a real domain is still fine, and so is an exact address.
	_, err := newHostAllowlist([]string{"*.dziat.com", "10.0.0.1"})
	require.NoError(t, err)
}

func Test_newHostAllowlist_trailingDotOnEntryIsIgnored(t *testing.T) {
	al, err := newHostAllowlist([]string{"dziat.com."})
	require.NoError(t, err)
	require.True(t, al.allowed("https://dziat.com/app.js"))
}
