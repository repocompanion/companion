package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/repocompanion/companion/internal/gitx"
	"github.com/repocompanion/companion/internal/store"
)

var contractToolNames = []string{
	"docs_change_join", "docs_change_reopen", "docs_change_start", "docs_change_status",
	"docs_change_submit", "docs_change_sync", "docs_code_find", "docs_code_map", "docs_delete", "docs_diff", "docs_get_context",
	"docs_get_guidance", "docs_history", "docs_list", "docs_move", "docs_patch", "docs_propose_pattern",
	"docs_pull", "docs_read", "docs_record_decision", "docs_review_comments",
	"docs_scaffold_project", "docs_search", "docs_set_context", "docs_stale", "docs_validate_code_refs", "docs_write",
}

var contractReadOnlyTools = map[string]bool{
	"docs_get_context":        true,
	"docs_get_guidance":       true,
	"docs_list":               true,
	"docs_search":             true,
	"docs_read":               true,
	"docs_history":            true,
	"docs_diff":               true,
	"docs_validate_code_refs": true,
	"docs_stale":              true,
	"docs_code_map":           true,
	"docs_code_find":          true,
	"docs_review_comments":    true,
}

var contractRequiredFields = map[string][]string{
	"docs_change_join":     {"pr"},
	"docs_change_start":    {"title"},
	"docs_code_find":       {"symbol"},
	"docs_delete":          {"base_rev", "path"},
	"docs_diff":            {"path"},
	"docs_get_guidance":    {"task"},
	"docs_history":         {"path"},
	"docs_move":            {"base_rev", "new_path", "path"},
	"docs_patch":           {"base_rev", "path"},
	"docs_propose_pattern": {"rules", "title", "when_to_use"},
	"docs_read":            {"path"},
	"docs_record_decision": {"consequences", "context", "decision", "title"},
	"docs_review_comments": {"pr"},
	"docs_search":          {"query"},
	"docs_set_context":     {"field", "scope", "value"},
	"docs_write":           {"content", "path"},
}

func connectContractClient(t *testing.T, ctx context.Context, server *mcp.Server, client *mcp.Client, opts *mcp.ClientSessionOptions) *mcp.ClientSession {
	t.Helper()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := client.Connect(ctx, ct, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func connectTestClient(t *testing.T, ctx context.Context, server *mcp.Server, opts *mcp.ClientSessionOptions) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "contract-test", Version: "test"}, nil)
	return connectContractClient(t, ctx, server, client, opts)
}

func toolText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func callToolJSON(t *testing.T, ctx context.Context, cs *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("%s returned tool error: %s", name, toolText(t, res))
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(toolText(t, res)), &out); err != nil {
		t.Fatalf("%s output is not JSON: %v\n%s", name, err, toolText(t, res))
	}
	return out
}

func rpcErrorCode(err error) (int64, string, bool) {
	var werr *jsonrpc.Error
	if errors.As(err, &werr) {
		return werr.Code, werr.Message, true
	}
	return 0, "", false
}

func TestProtocolVersionNegotiation(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COMPANION_HOME", t.TempDir())
	for _, version := range []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"} {
		t.Run(version, func(t *testing.T) {
			server, err := NewServer(Options{Cwd: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			cs := connectTestClient(t, ctx, server, &mcp.ClientSessionOptions{ProtocolVersion: version})
			if got := cs.InitializeResult().ProtocolVersion; got != version {
				t.Fatalf("negotiated protocol = %q, want %q", got, version)
			}
			res, err := cs.ListTools(ctx, nil)
			if err != nil {
				t.Fatalf("ListTools: %v", err)
			}
			if len(res.Tools) != len(contractToolNames) {
				t.Fatalf("ListTools returned %d tools, want %d", len(res.Tools), len(contractToolNames))
			}
		})
	}

	t.Run("latest client falls back to legacy handshake", func(t *testing.T) {
		server, err := NewServer(Options{Cwd: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		// A default SDK client speaks 2026-07-28. Companion intentionally does
		// not advertise that version yet because it replaces server-initiated
		// roots requests, so the client must fall back to 2025-11-25.
		cs := connectTestClient(t, ctx, server, nil)
		if got := cs.InitializeResult().ProtocolVersion; got != "2025-11-25" {
			t.Fatalf("negotiated protocol = %q, want 2025-11-25", got)
		}
		if _, err := cs.ListTools(ctx, nil); err != nil {
			t.Fatalf("ListTools: %v", err)
		}
	})
}

func TestToolContracts(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COMPANION_HOME", t.TempDir())
	server, err := NewServer(Options{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	cs := connectTestClient(t, ctx, server, nil)
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.NextCursor != "" {
		t.Fatalf("ListTools returned unexpected cursor %q", res.NextCursor)
	}
	var names []string
	byName := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if _, dup := byName[tool.Name]; dup {
			t.Fatalf("duplicate tool %q", tool.Name)
		}
		byName[tool.Name] = tool
	}
	sort.Strings(names)
	if !slices.Equal(names, contractToolNames) {
		t.Fatalf("tools = %v, want %v", names, contractToolNames)
	}

	for _, tool := range res.Tools {
		if !strings.HasPrefix(tool.Name, "docs_") {
			t.Errorf("tool %q does not use the docs_ prefix", tool.Name)
		}
		if strings.TrimSpace(tool.Description) == "" {
			t.Errorf("tool %q has an empty description", tool.Name)
		}
		schema, ok := tool.InputSchema.(map[string]any)
		if !ok {
			t.Errorf("tool %q input schema has type %T, want object map", tool.Name, tool.InputSchema)
			continue
		}
		if schema["type"] != "object" {
			t.Errorf("tool %q input schema type = %v, want object", tool.Name, schema["type"])
		}
		if schema["additionalProperties"] != false {
			t.Errorf("tool %q input schema additionalProperties = %v, want false", tool.Name, schema["additionalProperties"])
		}
		props, _ := schema["properties"].(map[string]any)
		wantRequired := slices.Clone(contractRequiredFields[tool.Name])
		sort.Strings(wantRequired)
		var gotRequired []string
		if raw, ok := schema["required"].([]any); ok {
			for _, v := range raw {
				if s, ok := v.(string); ok {
					gotRequired = append(gotRequired, s)
				}
			}
		}
		sort.Strings(gotRequired)
		if !slices.Equal(gotRequired, wantRequired) {
			t.Errorf("tool %q required fields = %v, want %v", tool.Name, gotRequired, wantRequired)
		}
		for _, field := range wantRequired {
			if props[field] == nil {
				t.Errorf("tool %q required field %q is missing from properties", tool.Name, field)
			}
		}

		a := tool.Annotations
		if a == nil {
			t.Errorf("tool %q has no annotations", tool.Name)
			continue
		}
		if a.ReadOnlyHint != contractReadOnlyTools[tool.Name] {
			t.Errorf("tool %q ReadOnlyHint = %v, want %v", tool.Name, a.ReadOnlyHint, contractReadOnlyTools[tool.Name])
		}
		if !a.ReadOnlyHint && a.DestructiveHint == nil {
			t.Errorf("tool %q must set DestructiveHint explicitly", tool.Name)
		}
		if a.DestructiveHint != nil && *a.DestructiveHint && a.ReadOnlyHint {
			t.Errorf("tool %q is both read-only and destructive", tool.Name)
		}
	}

	assertBoolAnnotation := func(name string, get func(*mcp.ToolAnnotations) *bool, want bool) {
		t.Helper()
		a := byName[name].Annotations
		if a == nil || get(a) == nil || *get(a) != want {
			t.Errorf("%s annotation = %+v, want %v", name, a, want)
		}
	}
	assertBoolAnnotation("docs_get_context", func(a *mcp.ToolAnnotations) *bool { return a.OpenWorldHint }, true)
	assertBoolAnnotation("docs_pull", func(a *mcp.ToolAnnotations) *bool { return a.DestructiveHint }, false)
	assertBoolAnnotation("docs_pull", func(a *mcp.ToolAnnotations) *bool { return a.OpenWorldHint }, true)
	assertBoolAnnotation("docs_change_join", func(a *mcp.ToolAnnotations) *bool { return a.OpenWorldHint }, true)
	assertBoolAnnotation("docs_write", func(a *mcp.ToolAnnotations) *bool { return a.DestructiveHint }, true)
	assertBoolAnnotation("docs_delete", func(a *mcp.ToolAnnotations) *bool { return a.DestructiveHint }, true)
	if !byName["docs_pull"].Annotations.IdempotentHint {
		t.Error("docs_pull should be idempotent")
	}
	for _, name := range []string{"docs_record_decision", "docs_propose_pattern", "docs_scaffold_project", "docs_change_reopen", "docs_change_status", "docs_set_context"} {
		if !byName[name].Annotations.IdempotentHint {
			t.Errorf("%s should be idempotent", name)
		}
	}

	// Unknown tools are protocol errors; invalid arguments are tool errors.
	_, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "docs_does_not_exist", Arguments: map[string]any{}})
	code, msg, ok := rpcErrorCode(err)
	if !ok || code != jsonrpc.CodeInvalidParams || !strings.Contains(msg, "unknown tool") {
		t.Fatalf("unknown tool error = code %d msg %q ok=%v, want -32602 unknown tool", code, msg, ok)
	}

	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{name: "missing required argument", args: map[string]any{}},
		{name: "wrong argument type", args: map[string]any{"path": 42}},
		{name: "unknown argument", args: map[string]any{"path": "README.md", "extra": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "docs_read", Arguments: tc.args})
			if err != nil {
				t.Fatalf("expected a tool result error, got protocol error %v", err)
			}
			if !res.IsError {
				t.Fatalf("result = %+v, want IsError", res)
			}
			if strings.TrimSpace(toolText(t, res)) == "" {
				t.Fatal("tool error has no text")
			}
		})
	}

	// MCP list cursors are validated by the protocol layer.
	for _, tc := range []struct {
		name string
		list func() error
	}{
		{
			name: "tools",
			list: func() error {
				_, err := cs.ListTools(ctx, &mcp.ListToolsParams{Cursor: "not-a-cursor"})
				return err
			},
		},
		{
			name: "prompts",
			list: func() error {
				_, err := cs.ListPrompts(ctx, &mcp.ListPromptsParams{Cursor: "not-a-cursor"})
				return err
			},
		},
		{
			name: "resource templates",
			list: func() error {
				_, err := cs.ListResourceTemplates(ctx, &mcp.ListResourceTemplatesParams{Cursor: "not-a-cursor"})
				return err
			},
		},
	} {
		t.Run("invalid "+tc.name+" cursor", func(t *testing.T) {
			err := tc.list()
			code, _, ok := rpcErrorCode(err)
			if !ok || code != jsonrpc.CodeInvalidParams {
				t.Fatalf("error = %v (code=%d ok=%v), want -32602 invalid params", err, code, ok)
			}
		})
	}
}

func TestPromptContracts(t *testing.T) {
	ctx := context.Background()
	server, err := NewServer(Options{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	cs := connectTestClient(t, ctx, server, nil)
	res, err := cs.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]bool{
		"start-tech-docs":         {"project": false},
		"refine-flow":             {"name": true},
		"generate-docs":           {},
		"implement-with-guidance": {"task": true},
		"address-doc-review":      {"pr": true},
	}
	var gotNames []string
	for _, p := range res.Prompts {
		gotNames = append(gotNames, p.Name)
		if strings.TrimSpace(p.Description) == "" {
			t.Errorf("prompt %q has an empty description", p.Name)
		}
		wantArgs, ok := want[p.Name]
		if !ok {
			t.Errorf("unexpected prompt %q", p.Name)
			continue
		}
		gotArgs := map[string]bool{}
		for _, arg := range p.Arguments {
			if arg.Description == "" {
				t.Errorf("prompt %q argument %q has no description", p.Name, arg.Name)
			}
			gotArgs[arg.Name] = arg.Required
		}
		if len(gotArgs) != len(wantArgs) {
			t.Errorf("prompt %q arguments = %v, want %v", p.Name, gotArgs, wantArgs)
			continue
		}
		for name, required := range wantArgs {
			if r, ok := gotArgs[name]; !ok || r != required {
				t.Errorf("prompt %q argument %q required=%v (present=%v), want %v", p.Name, name, r, ok, required)
			}
		}
	}
	sort.Strings(gotNames)
	var wantNames []string
	for name := range want {
		wantNames = append(wantNames, name)
	}
	sort.Strings(wantNames)
	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("prompts = %v, want %v", gotNames, wantNames)
	}

	prompt, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{
		Name: "implement-with-guidance", Arguments: map[string]string{"task": "build a queue consumer"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(prompt.Messages) != 1 || prompt.Messages[0].Role != mcp.Role("user") {
		t.Fatalf("prompt messages = %+v", prompt.Messages)
	}
	content, ok := prompt.Messages[0].Content.(*mcp.TextContent)
	if !ok || !strings.Contains(content.Text, "build a queue consumer") {
		t.Fatalf("prompt content = %#v", prompt.Messages[0].Content)
	}

	// The optional argument may be omitted, and supplied when known.
	if _, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "start-tech-docs"}); err != nil {
		t.Fatalf("prompt without optional argument: %v", err)
	}
	prompt, err = cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "start-tech-docs", Arguments: map[string]string{"project": "acme/api"}})
	if err != nil {
		t.Fatal(err)
	}
	content = prompt.Messages[0].Content.(*mcp.TextContent)
	if !strings.Contains(content.Text, "acme/api") {
		t.Fatalf("optional project argument was ignored: %q", content.Text)
	}

	for _, tc := range []struct {
		name string
		req  *mcp.GetPromptParams
		want string
	}{
		{name: "unknown", req: &mcp.GetPromptParams{Name: "missing-prompt"}, want: "unknown prompt"},
		{name: "missing required argument", req: &mcp.GetPromptParams{Name: "implement-with-guidance"}, want: "missing required argument"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cs.GetPrompt(ctx, tc.req)
			code, msg, ok := rpcErrorCode(err)
			if !ok || code != jsonrpc.CodeInvalidParams || !strings.Contains(msg, tc.want) {
				t.Fatalf("error = code %d msg %q ok=%v, want -32602 containing %q", code, msg, ok, tc.want)
			}
		})
	}
}

type storeFixture struct {
	root   string
	seed   string
	remote string
	home   string
	config string
}

func newStoreFixture(t *testing.T) storeFixture {
	t.Helper()
	root := t.TempDir()
	seed := filepath.Join(root, "seed")
	remote := filepath.Join(root, "store.git")
	home := filepath.Join(root, "home")
	configPath := filepath.Join(root, "config.yaml")
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(seed, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("projects/acme/api/README.md", `---
id: readme
kind: project-doc
title: Acme API
status: approved
owners: [tester]
last_reviewed: 2026-01-01
---
# Acme API
`)
	write("projects/acme/api/flows/legacy.md", `---
id: legacy
kind: flow
title: Legacy
status: approved
owners: [tester]
last_reviewed: 2026-01-01
---
# Legacy flow
`)
	write("projects/acme/api/flows/other.md", `---
id: other
kind: flow
title: Other
status: approved
owners: [tester]
last_reviewed: 2026-01-01
---
# Other flow
`)
	ctx := context.Background()
	if out, err := gitx.Run(ctx, seed, "init", "-q", "-b", "main"); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if _, err := gitx.Run(ctx, seed, "add", "."); err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, seed, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "seed"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, root, "init", "-q", "--bare", remote); err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, seed, "remote", "add", "origin", remote); err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, seed, "push", "-q", "origin", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("remote: "+remote+"\nforge:\n  type: github\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMPANION_HOME", home)
	t.Setenv("COMPANION_CONFIG", configPath)
	t.Setenv("USER", "tester")
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "tester@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "tester@example.com")
	st := store.New(home, remote)
	if err := st.Init(ctx); err != nil {
		t.Fatalf("store init: %v", err)
	}
	t.Cleanup(func() { _ = st.MakeWritable() })
	return storeFixture{root: root, seed: seed, remote: remote, home: home, config: configPath}
}

func newContractRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	if out, err := gitx.Run(ctx, dir, "init", "-q", "-b", "main"); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, dir, "add", "."); err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, dir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "init"); err != nil {
		t.Fatal(err)
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return dir
}

func fileRootURI(p string) string {
	p = filepath.ToSlash(p)
	if runtime.GOOS == "windows" {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func samePath(got, want string) bool {
	if r, err := filepath.EvalSymlinks(got); err == nil {
		got = r
	}
	if r, err := filepath.EvalSymlinks(want); err == nil {
		want = r
	}
	return filepath.Clean(got) == filepath.Clean(want)
}

func contextRepoRoot(t *testing.T, out map[string]any) string {
	t.Helper()
	c, ok := out["context"].(map[string]any)
	if !ok {
		t.Fatalf("response has no context object: %v", out)
	}
	root, _ := c["repo_root"].(string)
	return root
}

func TestResourceContracts(t *testing.T) {
	fx := newStoreFixture(t)
	ctx := context.Background()
	server, err := NewServer(Options{Cwd: fx.seed, Project: "acme/api"})
	if err != nil {
		t.Fatal(err)
	}
	cs := connectTestClient(t, ctx, server, nil)

	resources, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resources.Resources) != 0 {
		t.Fatalf("concrete resources = %+v, want none (docs use templates)", resources.Resources)
	}
	templatesRes, err := cs.ListResourceTemplates(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	gotTemplates := map[string]string{}
	for _, rt := range templatesRes.ResourceTemplates {
		gotTemplates[rt.URITemplate] = rt.Name + "|" + rt.MIMEType
		if rt.Description == "" || rt.Title == "" {
			t.Errorf("template %q is missing description or title", rt.URITemplate)
		}
	}
	wantTemplates := map[string]string{
		docResourcePrefix + "{+path}":     "companion-docs|text/markdown",
		templateResourcePrefix + "{kind}": "companion-templates|text/markdown",
	}
	if len(gotTemplates) != len(wantTemplates) {
		t.Fatalf("templates = %v, want %v", gotTemplates, wantTemplates)
	}
	for uri, want := range wantTemplates {
		if got := gotTemplates[uri]; got != want {
			t.Errorf("template %q = %q, want %q", uri, got, want)
		}
	}

	doc, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "companion://docs/projects/acme/api/README.md"})
	if err != nil || len(doc.Contents) != 1 || !strings.Contains(doc.Contents[0].Text, "Acme API") {
		t.Fatalf("document resource = %+v, err=%v", doc, err)
	}
	tmpl, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "companion://templates/flow"})
	if err != nil || len(tmpl.Contents) != 1 || !strings.Contains(tmpl.Contents[0].Text, "## Trigger") {
		t.Fatalf("template resource = %+v, err=%v", tmpl, err)
	}

	for _, tc := range []struct {
		name     string
		uri      string
		wantCode int64
		wantMsg  string
	}{
		{name: "missing document", uri: "companion://docs/projects/acme/api/flows/missing.md", wantCode: jsonrpc.CodeInvalidParams, wantMsg: "Resource not found"},
		{name: "path escape", uri: "companion://docs/%2e%2e/%2e%2e/%2e%2e/%2e%2e/etc/passwd", wantCode: jsonrpc.CodeInvalidParams, wantMsg: "escapes the store"},
		{name: "unknown template", uri: "companion://templates/unknown", wantCode: jsonrpc.CodeInvalidParams, wantMsg: "unknown template"},
		{name: "empty uri", uri: "", wantCode: jsonrpc.CodeInvalidParams, wantMsg: "Resource not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: tc.uri})
			code, msg, ok := rpcErrorCode(err)
			if !ok || code != tc.wantCode || !strings.Contains(msg, tc.wantMsg) {
				t.Fatalf("error = code %d msg %q ok=%v, want code %d containing %q", code, msg, ok, tc.wantCode, tc.wantMsg)
			}
		})
	}

	readOut := callToolJSON(t, ctx, cs, "docs_read", map[string]any{"path": "flows/legacy.md"})
	hash, _ := readOut["hash"].(string)
	if hash == "" {
		t.Fatalf("docs_read returned no hash: %v", readOut)
	}
	delOut := callToolJSON(t, ctx, cs, "docs_delete", map[string]any{"path": "flows/legacy.md", "base_rev": hash})
	if delOut["ok"] != true {
		t.Fatalf("docs_delete = %v", delOut)
	}
	_, err = cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "companion://docs/projects/acme/api/flows/legacy.md"})
	code, msg, ok := rpcErrorCode(err)
	if !ok || code != jsonrpc.CodeInvalidParams || !strings.Contains(msg, "deleted in") {
		t.Fatalf("deleted resource error = code %d msg %q ok=%v, want -32602 with deleted detail", code, msg, ok)
	}
}

func TestToolPaginationContracts(t *testing.T) {
	fx := newStoreFixture(t)
	ctx := context.Background()
	server, err := NewServer(Options{Cwd: fx.seed, Project: "acme/api"})
	if err != nil {
		t.Fatal(err)
	}
	cs := connectTestClient(t, ctx, server, nil)

	// Walk every page of docs_list using only the returned cursor.
	cursor := ""
	var paths []string
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatal("docs_list pagination did not terminate")
		}
		args := map[string]any{"scope": "project", "limit": 1}
		if cursor != "" {
			args["cursor"] = cursor
		}
		out := callToolJSON(t, ctx, cs, "docs_list", args)
		docs, _ := out["docs"].([]any)
		if len(docs) != 1 {
			t.Fatalf("page %d returned %d docs: %v", pages, len(docs), out)
		}
		doc, _ := docs[0].(map[string]any)
		paths = append(paths, doc["path"].(string))
		next, _ := out["next_cursor"].(string)
		if next == "" {
			break
		}
		cursor = next
	}
	sort.Strings(paths)
	wantPaths := []string{
		"projects/acme/api/README.md",
		"projects/acme/api/flows/legacy.md",
		"projects/acme/api/flows/other.md",
	}
	if !slices.Equal(paths, wantPaths) {
		t.Fatalf("paginated docs = %v, want %v", paths, wantPaths)
	}

	outOfRange := base64.RawURLEncoding.EncodeToString([]byte("999"))
	for _, tc := range []struct {
		name string
		tool string
		args map[string]any
		want string
	}{
		{name: "list invalid cursor", tool: "docs_list", args: map[string]any{"scope": "project", "cursor": "not-base64!"}, want: "invalid cursor"},
		{name: "list cursor out of range", tool: "docs_list", args: map[string]any{"scope": "project", "cursor": outOfRange}, want: "cursor is out of range"},
		{name: "search invalid cursor", tool: "docs_search", args: map[string]any{"query": "flow", "cursor": "not-base64!"}, want: "invalid cursor"},
		{name: "context invalid cursor", tool: "docs_get_context", args: map[string]any{"cursor": "not-base64!"}, want: "invalid cursor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
			if err != nil {
				t.Fatalf("expected a tool error result, got protocol error %v", err)
			}
			if !res.IsError {
				t.Fatalf("result = %+v, want IsError", res)
			}
			if text := toolText(t, res); !strings.Contains(text, tc.want) {
				t.Fatalf("error text = %q, want %q", text, tc.want)
			}
		})
	}

	// Context pagination still returns a disjoint second page.
	page1 := callToolJSON(t, ctx, cs, "docs_get_context", map[string]any{"max_docs": 1})
	page1Docs, _ := page1["docs"].([]any)
	next, _ := page1["next_cursor"].(string)
	if len(page1Docs) != 1 || next == "" || page1["truncated"] != true {
		t.Fatalf("context page 1 = %v", page1)
	}
	page2 := callToolJSON(t, ctx, cs, "docs_get_context", map[string]any{"max_docs": 1, "cursor": next})
	page2Docs, _ := page2["docs"].([]any)
	if len(page2Docs) != 1 {
		t.Fatalf("context page 2 = %v", page2)
	}
	first := page1Docs[0].(map[string]any)["path"]
	second := page2Docs[0].(map[string]any)["path"]
	if first == second {
		t.Fatalf("context pagination repeated %q", first)
	}
}

// ---- raw JSON-RPC peer for roots and handshake contracts ----

type contractConn struct {
	in        chan jsonrpc.Message
	out       chan jsonrpc.Message
	closed    chan struct{}
	closeOnce sync.Once
}

func newContractConn() *contractConn {
	return &contractConn{
		in:     make(chan jsonrpc.Message, 16),
		out:    make(chan jsonrpc.Message, 32),
		closed: make(chan struct{}),
	}
}

func (c *contractConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	select {
	case msg := <-c.in:
		return msg, nil
	case <-c.closed:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *contractConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	select {
	case c.out <- msg:
		return nil
	case <-c.closed:
		return io.EOF
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *contractConn) Close() error {
	c.closeOnce.Do(func() { close(c.closed) })
	return nil
}

func (c *contractConn) SessionID() string { return "" }

func (c *contractConn) push(ctx context.Context, msg jsonrpc.Message) error {
	select {
	case c.in <- msg:
		return nil
	case <-c.closed:
		return io.EOF
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *contractConn) pull(ctx context.Context) (jsonrpc.Message, error) {
	select {
	case msg := <-c.out:
		return msg, nil
	case <-c.closed:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type contractTransport struct{ conn *contractConn }

func (t contractTransport) Connect(context.Context) (mcp.Connection, error) { return t.conn, nil }

type contractPeer struct {
	t        *testing.T
	conn     *contractConn
	nextID   int64
	roots    func() (any, error)
	requests []*jsonrpc.Request
}

func newContractPeer(t *testing.T, ctx context.Context, server *mcp.Server, protocol string, capabilities map[string]any) (*contractPeer, string) {
	t.Helper()
	conn := newContractConn()
	t.Cleanup(func() { _ = conn.Close() })
	ss, err := server.Connect(ctx, contractTransport{conn: conn}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	if capabilities == nil {
		capabilities = map[string]any{}
	}
	peer := &contractPeer{t: t, conn: conn}
	res, err := peer.call(ctx, "initialize", map[string]any{
		"protocolVersion": protocol,
		"capabilities":    capabilities,
		"clientInfo":      map[string]any{"name": "contract-peer", "version": "test"},
	})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	var initRes struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(res, &initRes); err != nil {
		t.Fatalf("initialize result: %v", err)
	}
	if err := peer.notify(ctx, "notifications/initialized", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	return peer, initRes.ProtocolVersion
}

func (p *contractPeer) notify(ctx context.Context, method string, params any) error {
	req := &jsonrpc.Request{Method: method}
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		req.Params = b
	}
	return p.conn.push(ctx, req)
}

func (p *contractPeer) respond(ctx context.Context, id jsonrpc.ID, result any, rpcErr error) {
	if rpcErr != nil {
		_ = p.conn.push(ctx, &jsonrpc.Response{ID: id, Error: rpcErr})
		return
	}
	b, err := json.Marshal(result)
	if err != nil {
		p.t.Fatalf("marshal response: %v", err)
	}
	_ = p.conn.push(ctx, &jsonrpc.Response{ID: id, Result: b})
}

func (p *contractPeer) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	var raw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	p.nextID++
	id, err := jsonrpc.MakeID(float64(p.nextID))
	if err != nil {
		return nil, err
	}
	if err := p.conn.push(ctx, &jsonrpc.Request{ID: id, Method: method, Params: raw}); err != nil {
		return nil, err
	}
	for {
		msg, err := p.conn.pull(ctx)
		if err != nil {
			return nil, err
		}
		switch m := msg.(type) {
		case *jsonrpc.Request:
			p.requests = append(p.requests, m)
			switch m.Method {
			case "roots/list":
				if p.roots == nil {
					continue // simulate an unresponsive client
				}
				result, err := p.roots()
				p.respond(ctx, m.ID, result, err)
			default:
				p.respond(ctx, m.ID, nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "method not found"})
			}
		case *jsonrpc.Response:
			if m.ID.Raw() != id.Raw() {
				continue
			}
			if m.Error != nil {
				return nil, m.Error
			}
			return m.Result, nil
		}
	}
}

func (p *contractPeer) rootsListRequests() int {
	n := 0
	for _, req := range p.requests {
		if req.Method == "roots/list" {
			n++
		}
	}
	return n
}

func (p *contractPeer) contextRepoRoot(ctx context.Context) string {
	p.t.Helper()
	raw, err := p.call(ctx, "tools/call", map[string]any{
		"name":      "docs_get_context",
		"arguments": map[string]any{},
	})
	if err != nil {
		p.t.Fatalf("tools/call: %v", err)
	}
	var res struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		p.t.Fatalf("tool result: %v", err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if c.Type == "text" {
			text.WriteString(c.Text)
		}
	}
	if res.IsError {
		p.t.Fatalf("docs_get_context returned tool error: %s", text.String())
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text.String()), &out); err != nil {
		p.t.Fatalf("tool output: %v\n%s", err, text.String())
	}
	c, _ := out["context"].(map[string]any)
	root, _ := c["repo_root"].(string)
	return root
}

func TestRootsContracts(t *testing.T) {
	_ = newStoreFixture(t)
	ctx := context.Background()
	fallback := newContractRepo(t)
	rootA := newContractRepo(t)
	rootB := newContractRepo(t)

	newServer := func(t *testing.T) *mcp.Server {
		t.Helper()
		server, err := NewServer(Options{Cwd: fallback, Project: "acme/api"})
		if err != nil {
			t.Fatal(err)
		}
		return server
	}

	t.Run("advertised roots override cwd", func(t *testing.T) {
		server := newServer(t)
		client := mcp.NewClient(&mcp.Implementation{Name: "contract-test", Version: "test"}, nil)
		client.AddRoots(&mcp.Root{URI: fileRootURI(rootA)})
		cs := connectContractClient(t, ctx, server, client, nil)
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out := callToolJSON(t, callCtx, cs, "docs_get_context", map[string]any{})
		if got := contextRepoRoot(t, out); !samePath(got, rootA) {
			t.Fatalf("repo_root = %q, want root %q", got, rootA)
		}
	})

	t.Run("unadvertised roots use cwd without asking", func(t *testing.T) {
		server := newServer(t)
		peer, _ := newContractPeer(t, ctx, server, "2025-11-25", nil)
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if got := peer.contextRepoRoot(callCtx); !samePath(got, fallback) {
			t.Fatalf("repo_root = %q, want cwd %q", got, fallback)
		}
		if n := peer.rootsListRequests(); n != 0 {
			t.Fatalf("server sent %d roots/list requests to a client that did not advertise roots", n)
		}
	})

	t.Run("unresponsive roots time out to cwd and are cached", func(t *testing.T) {
		old := rootsRequestTimeout
		rootsRequestTimeout = 100 * time.Millisecond
		t.Cleanup(func() { rootsRequestTimeout = old })

		server := newServer(t)
		peer, _ := newContractPeer(t, ctx, server, "2025-11-25", map[string]any{
			"roots": map[string]any{"listChanged": true},
		})
		peer.roots = nil // leave roots/list unanswered

		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		start := time.Now()
		got := peer.contextRepoRoot(callCtx)
		elapsed := time.Since(start)
		if !samePath(got, fallback) {
			t.Fatalf("repo_root = %q, want cwd fallback %q", got, fallback)
		}
		if elapsed < 50*time.Millisecond || elapsed > 2*time.Second {
			t.Fatalf("unresponsive roots elapsed = %v, want bounded timeout near 100ms", elapsed)
		}
		if n := peer.rootsListRequests(); n != 1 {
			t.Fatalf("roots/list requests = %d, want 1", n)
		}
		// The empty fallback is cached for the session, so a second call does
		// not block on the unresponsive client again.
		if got := peer.contextRepoRoot(callCtx); !samePath(got, fallback) {
			t.Fatalf("second repo_root = %q, want cwd fallback %q", got, fallback)
		}
		if n := peer.rootsListRequests(); n != 1 {
			t.Fatalf("roots/list requests after cached call = %d, want 1", n)
		}
	})

	for _, version := range []string{"2025-03-26", "2024-11-05"} {
		t.Run("roots capability on older protocol "+version, func(t *testing.T) {
			server := newServer(t)
			// Older clients may serialize an empty roots object; the server must
			// still detect the capability and issue roots/list.
			peer, negotiated := newContractPeer(t, ctx, server, version, map[string]any{
				"roots": map[string]any{},
			})
			if negotiated != version {
				t.Fatalf("negotiated protocol = %q, want %q", negotiated, version)
			}
			peer.roots = func() (any, error) {
				return map[string]any{"roots": []map[string]any{{"uri": fileRootURI(rootA)}}}, nil
			}
			callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if got := peer.contextRepoRoot(callCtx); !samePath(got, rootA) {
				t.Fatalf("repo_root = %q, want advertised root %q", got, rootA)
			}
			if n := peer.rootsListRequests(); n != 1 {
				t.Fatalf("roots/list requests = %d, want 1", n)
			}
		})
	}

	t.Run("roots list changed invalidates cache", func(t *testing.T) {
		server := newServer(t)
		client := mcp.NewClient(&mcp.Implementation{Name: "contract-test", Version: "test"}, nil)
		client.AddRoots(&mcp.Root{URI: fileRootURI(rootA)})
		cs := connectContractClient(t, ctx, server, client, nil)
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out := callToolJSON(t, callCtx, cs, "docs_get_context", map[string]any{})
		if got := contextRepoRoot(t, out); !samePath(got, rootA) {
			t.Fatalf("initial repo_root = %q, want %q", got, rootA)
		}
		client.RemoveRoots(fileRootURI(rootA))
		client.AddRoots(&mcp.Root{URI: fileRootURI(rootB)})
		deadline := time.Now().Add(2 * time.Second)
		for {
			out = callToolJSON(t, callCtx, cs, "docs_get_context", map[string]any{})
			got := contextRepoRoot(t, out)
			if samePath(got, rootB) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("repo_root did not change to %q; last was %q", rootB, got)
			}
			time.Sleep(20 * time.Millisecond)
		}
	})

	t.Run("unsupported requested version answers with newest legacy version", func(t *testing.T) {
		server := newServer(t)
		_, negotiated := newContractPeer(t, ctx, server, "2099-01-01", nil)
		if negotiated != "2025-11-25" {
			t.Fatalf("negotiated protocol = %q, want 2025-11-25", negotiated)
		}
	})
}
