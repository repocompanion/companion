package forge

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/repocompanion/companion/internal/config"
)

func TestLimitedBodyAllowsExactLimitAndRejectsOverflow(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{"exact", "12345", false},
		{"short", "123", false},
		{"over", "123456", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := &limitedBody{
				ReadCloser: io.NopCloser(strings.NewReader(tc.body)),
				remaining:  5,
				limit:      5,
			}
			got, err := io.ReadAll(body)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "exceeds 5 bytes") {
					t.Fatalf("err = %v, want response size error", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if string(got) != tc.body {
				t.Fatalf("body = %q, want %q", got, tc.body)
			}
		})
	}
}

func TestLimitedTransportStopsOversizedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", 32))
	}))
	defer srv.Close()
	client := &http.Client{Transport: newLimitedTransport(http.DefaultTransport, 16)}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, err = io.ReadAll(resp.Body)
	if err == nil || !strings.Contains(err.Error(), "exceeds 16 bytes") {
		t.Fatalf("err = %v, want response size error", err)
	}
}

func TestGraphQLChecksHTTPStatusBeforeDecode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "<html>bad gateway</html>")
	}))
	defer srv.Close()
	c := &Client{Token: "test", Owner: "acme", Repo: "docs", BaseURL: srv.URL + "/api/v3/", apiHTTP: newAPIClient()}
	err := c.graphql(context.Background(), "query { viewer { login } }", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("err = %v, want HTTP 502", err)
	}
}

func TestGraphQLLimitsResponseSize(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat(" ", 128)+`{"data":{}}`)
	}))
	defer srv.Close()
	c := &Client{
		Token: "test", Owner: "acme", Repo: "docs", BaseURL: srv.URL + "/api/v3/",
		apiHTTP: &http.Client{Transport: newLimitedTransport(http.DefaultTransport, 32)},
	}
	err := c.graphql(context.Background(), "query { viewer { login } }", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "exceeds 32 bytes") {
		t.Fatalf("err = %v, want response size error", err)
	}
}

func TestNewFromRemoteLimitsRESTResponses(t *testing.T) {
	old := maxAPIResponseBytes
	maxAPIResponseBytes = 64
	defer func() { maxAPIResponseBytes = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"number":1,"title":"`+strings.Repeat("x", 128)+`"}`)
	}))
	defer srv.Close()
	c, err := NewFromRemote("git@github.com:acme/docs.git", config.ForgeConfig{Token: "test", APIURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.gh.Client().Timeout; got != apiTimeout {
		t.Fatalf("REST timeout = %s, want %s", got, apiTimeout)
	}
	if _, ok := c.apiClient().Transport.(*limitedTransport); !ok {
		t.Fatalf("GraphQL transport = %T, want *limitedTransport", c.apiClient().Transport)
	}
	if _, err := c.Get(context.Background(), 1); err == nil || !strings.Contains(err.Error(), "exceeds 64 bytes") {
		t.Fatalf("REST get err = %v, want response size error", err)
	}
}
