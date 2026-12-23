package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const apiTimeout = 30 * time.Second

// maxAPIResponseBytes is a variable so tests can exercise the limit with a
// small response.
var maxAPIResponseBytes int64 = 16 << 20

type responseTooLargeError struct {
	limit int64
}

func (e *responseTooLargeError) Error() string {
	return fmt.Sprintf("GitHub API response exceeds %d bytes", e.limit)
}

// limitedTransport caps every response body read from the GitHub API so a
// misbehaving or huge response cannot exhaust memory. The timeout on the
// http.Client bounds total request time; this bounds bytes.
func newLimitedTransport(base http.RoundTripper, limit int64) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &limitedTransport{base: base, limit: limit}
}

type limitedTransport struct {
	base  http.RoundTripper
	limit int64
}

func (t *limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = &limitedBody{ReadCloser: resp.Body, remaining: t.limit, limit: t.limit}
	return resp, nil
}

type limitedBody struct {
	io.ReadCloser
	remaining int64
	limit     int64
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.remaining < 0 {
		return 0, &responseTooLargeError{limit: b.limit}
	}
	if int64(len(p)) > b.remaining+1 {
		p = p[:b.remaining+1]
	}
	n, err := b.ReadCloser.Read(p)
	b.remaining -= int64(n)
	if b.remaining < 0 {
		return 0, &responseTooLargeError{limit: b.limit}
	}
	return n, err
}

func newAPIClient() *http.Client {
	return &http.Client{
		Timeout:   apiTimeout,
		Transport: newLimitedTransport(http.DefaultTransport, maxAPIResponseBytes),
	}
}

func (c *Client) apiClient() *http.Client {
	if c.apiHTTP != nil {
		return c.apiHTTP
	}
	return newAPIClient()
}

type graphqlEnvelope struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

func (c *Client) graphql(ctx context.Context, query string, variables map[string]any, out any) error {
	payload := map[string]any{"query": query}
	if variables != nil {
		payload["variables"] = variables
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	apiURL, err := c.graphqlURL()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.apiClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("GitHub GraphQL returned HTTP %d", resp.StatusCode)
	}
	var env graphqlEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("GitHub GraphQL: %w", err)
	}
	if len(env.Errors) > 0 {
		return fmt.Errorf("GitHub GraphQL: %s", env.Errors[0].Message)
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("GitHub GraphQL: %w", err)
		}
	}
	return nil
}
