package forge

import (
	"net/url"
	"strings"
	"testing"

	"github.com/repocompanion/companion/internal/config"
	"github.com/repocompanion/companion/internal/gitx"
)

func FuzzNewFromRemote(f *testing.F) {
	for _, seed := range [][2]string{
		{"git@github.com:acme/api.git", ""},
		{"https://gitlab.com/acme/api.git", ""},
		{"git@github.example.com:acme/api.git", "https://github.example.com/api/v3"},
		{"git@github.example.com:acme/api.git", "https://other.example.com/api/v3"},
		{"https://user:secret@github.com/acme/api.git", ""},
		{"", ""},
		{"not a remote", "://bad"},
	} {
		f.Add(seed[0], seed[1])
	}

	f.Fuzz(func(t *testing.T, remote, apiURL string) {
		c, err := NewFromRemote(remote, config.ForgeConfig{Token: "test", APIURL: apiURL})
		host, owner, repo, serr := gitx.SplitRemote(remote)
		if serr != nil {
			if c == nil || c.Available() || c.Owner != "" || c.Repo != "" || c.Host != "" {
				t.Fatalf("NewFromRemote(%q, %q) built a client for an invalid remote: %+v err=%v", remote, apiURL, c, err)
			}
			return
		}
		if gitx.IsGitHubHost(host) {
			if err != nil || c == nil || c.Host != host || c.Owner != owner || c.Repo != repo || !c.Available() {
				t.Fatalf("NewFromRemote(%q, %q) = %+v err=%v, want GitHub client", remote, apiURL, c, err)
			}
			return
		}
		apiHost := ""
		if u, perr := url.Parse(apiURL); perr == nil {
			apiHost = u.Hostname()
		}
		matching := apiHost != "" && strings.EqualFold(apiHost, host)
		if matching {
			if err != nil || c == nil || c.Host != host || c.Owner != owner || c.Repo != repo {
				t.Fatalf("NewFromRemote(%q, %q) = %+v err=%v, want matching enterprise client", remote, apiURL, c, err)
			}
			return
		}
		if err == nil {
			t.Fatalf("NewFromRemote(%q, %q) accepted an unsupported host %q", remote, apiURL, host)
		}
	})
}
