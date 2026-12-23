package gitx

import (
	"net"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

func FuzzSplitRemote(f *testing.F) {
	for _, seed := range []string{
		"git@github.com:acme/api.git",
		"ssh://git@github.com/acme/api.git",
		"https://github.com/acme/api.git",
		"git://github.com/acme/api",
		"ssh://git@github.example.com/acme/api.git",
		"https://user:secret@github.com/acme/api.git",
		"https://user:secret@example.com:8443/acme/api.git",
		"user:secret@github.com:acme/api.git",
		"https:/user:secret@github.com/acme/api.git",
		"https://github.com@evil.com/acme/api.git",
		"https://github.com/acme/api.git?token=secret",
		"git@github.com:acme/api.git\n",
		"git@bad host:acme/api.git",
		"git@github.com@evil.com:acme/api.git",
		"-oProxyCommand=bad:acme/api.git",
		".:acme/api.git",
		"https://[::1]/acme/api.git",
		"https://github.com/acme/.git",
		"https://github.com/acme/../api.git",
		"file:///tmp/store.git",
		"/tmp/store.git",
		"C:\\store.git",
		"",
		"host:owner/repo/extra",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, remote string) {
		host, owner, repo, err := SplitRemote(remote)
		if err != nil {
			if host != "" || owner != "" || repo != "" {
				t.Fatalf("SplitRemote(%q) returned components with error %v", remote, err)
			}
			if hasUnredactedCredential(err.Error()) {
				t.Fatalf("SplitRemote(%q) leaked credentials in error %q", remote, err.Error())
			}
			return
		}
		if !safeRemoteHost(host) {
			t.Fatalf("SplitRemote(%q) returned unsafe host %q", remote, host)
		}
		if host != strings.ToLower(host) {
			t.Fatalf("SplitRemote(%q) returned non-normalized host %q", remote, host)
		}
		if !safeRepoPart(owner) || !safeRepoPart(repo) {
			t.Fatalf("SplitRemote(%q) returned invalid repo parts %q/%q", remote, owner, repo)
		}
	})
}

func FuzzSlug(f *testing.F) {
	for _, seed := range []string{
		"Refund Flow",
		"v1.2 notes",
		"v1..v2",
		"a...b",
		"release.lock",
		".lock",
		"a.lock.lock",
		"..",
		"--.hidden.--",
		"a/b\\c:d*e?f[g]h~i^j@{k}",
		"@",
		"-",
		"_",
		".",
		"",
		"   ",
		"\x00\x01",
		"\xff\xfe",
		"Ünïcode 标题",
		"projects/acme/api",
		strings.Repeat("a", 200),
		strings.Repeat(".", 200),
		"x" + strings.Repeat("y", 55) + ".lock",
		"v1.2-notes",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, in string) {
		out := Slug(in)
		assertValidSlug(t, "Slug", out)
		if Slug(out) != out {
			t.Fatalf("Slug is not idempotent for %q: first=%q second=%q", in, out, Slug(out))
		}
		area := AreaSlug(in)
		assertValidSlug(t, "AreaSlug", area)
		if AreaSlug(area) != area {
			t.Fatalf("AreaSlug is not idempotent for %q: first=%q second=%q", in, area, AreaSlug(area))
		}
	})
}

func assertValidSlug(t *testing.T, name, slug string) {
	t.Helper()
	if slug == "" || len(slug) > 60 {
		t.Fatalf("%s produced invalid length %d: %q", name, len(slug), slug)
	}
	if strings.Contains(slug, "..") || strings.HasSuffix(slug, ".lock") || strings.Contains(slug, "@{") {
		t.Fatalf("%s produced invalid Git ref component %q", name, slug)
	}
	if !isLowerAlphaNum(slug[0]) || !isLowerAlphaNum(slug[len(slug)-1]) {
		t.Fatalf("%s produced slug with non-alphanumeric edge: %q", name, slug)
	}
	for _, r := range slug {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		t.Fatalf("%s produced unsafe character %q in %q", name, r, slug)
	}
}

func isLowerAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

func safeRemoteHost(host string) bool {
	if host == "" || host == "." || host == ".." || strings.HasPrefix(host, "-") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return true
	}
	return strings.IndexFunc(host, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r) || r == '/' || r == '\\' || r == '@' || r == ':'
	}) < 0
}

func safeRepoPart(p string) bool {
	if p == "" || p == "." || p == ".." || strings.HasPrefix(p, "-") {
		return false
	}
	return repoPartRE.MatchString(p)
}

var (
	testURLCredentialRE  = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^/\s?#]+@`)
	testBareCredentialRE = regexp.MustCompile(`[^\\\s/@:]+:[^\\\s/]*@`)
)

func hasUnredactedCredential(s string) bool {
	for _, re := range []*regexp.Regexp{testURLCredentialRE, testBareCredentialRE} {
		for _, m := range re.FindAllString(s, -1) {
			if !strings.HasSuffix(m, "***@") {
				return true
			}
		}
	}
	return false
}
