package config

import (
	"net"
	"net/url"
	"strings"
	"testing"
)

func FuzzValidateAPIURL(f *testing.F) {
	for _, seed := range []string{
		"",
		" ",
		"https://github.example.com/api/v3",
		"HTTPS://github.com",
		"http://localhost:8080",
		"http://127.0.0.1:1234",
		"http://[::1]:8080",
		"http://example.com",
		"ftp://localhost",
		"github.com/api",
		"://bad",
		"https://",
		"https://user:secret@example.com/api",
		"https://example.com/%zz",
		"https://example.com:bad",
		"http://localhost.evil.com",
		"http://0.0.0.0",
		"https://[::1]",
		"https://example.com\n",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		if err := validateAPIURL(raw); err != nil {
			return
		}
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.Scheme == "" || u.Hostname() == "" {
			t.Fatalf("validateAPIURL accepted invalid URL %q", raw)
		}
		if u.Scheme == "https" {
			return
		}
		if u.Scheme != "http" || !testIsLoopbackHost(u.Hostname()) {
			t.Fatalf("validateAPIURL accepted non-https non-loopback URL %q", raw)
		}
	})
}

func testIsLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
