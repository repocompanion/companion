package store

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzParseDoc(f *testing.F) {
	for _, seed := range []string{
		"# Hello\n",
		"",
		"---\nid: a\nkind: pattern\ntitle: A\nstatus: approved\n---\n# Body\n",
		"\r\n---\r\nid: crlf\r\ntitle: CRLF\r\n---\r\n# Body\r\n",
		"\ufeff---\r\nid: bom\r\n---\r\n# Body\r\n",
		"\ufeff# Body\n",
		"---\nid: broken\ntitle: Broken\n",
		"---\nid: end\ntitle: End\n...\n# Body\n",
		"---\n---\n",
		"---\n",
		"---",
		"---\nid: block\nnotes: |\n  ---\n  still yaml\n---\n# Body\n",
		"---\nid: [1, 2\n---\n# Body\n",
		"---\nid: dup\nid: dup2\n---\n",
		"---\nlast_reviewed: 2026-01-01\nsuperseded_by: {a: [1, 2]}\n---\n",
		"---\nreference_impls:\n  - repo: acme/api\n    path: internal\n---\n",
		"---\n\xff\xfe: bad\n---\n\xff\n",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		doc, err := ParseDoc("docs/test.md", raw)
		if err != nil {
			if doc != nil {
				t.Fatalf("ParseDoc returned a document with an error: %+v", doc)
			}
			return
		}
		if doc == nil {
			t.Fatal("ParseDoc returned a nil document without an error")
		}
		if doc.Path != "docs/test.md" || doc.Raw != raw {
			t.Fatalf("path/raw changed: path=%q raw matches=%v", doc.Path, doc.Raw == raw)
		}

		trimmed := strings.TrimPrefix(raw, "\ufeff")
		lines := strings.SplitAfter(trimmed, "\n")
		if doc.BodyLine < 0 || doc.BodyLine > len(lines) {
			t.Fatalf("BodyLine = %d, want 0..%d", doc.BodyLine, len(lines))
		}
		if joined := strings.Join(lines[doc.BodyLine:], ""); joined != doc.Body {
			t.Fatalf("Body does not match line %d of input", doc.BodyLine)
		}
		if doc.BodyLine > 0 {
			fence := trimEOL(lines[doc.BodyLine-1])
			if fence != "---" && fence != "..." {
				t.Fatalf("BodyLine = %d ends at non-fence %q", doc.BodyLine, fence)
			}
			if !utf8.ValidString(doc.Body) && utf8.ValidString(trimmed) {
				t.Fatal("Body lost valid UTF-8")
			}
		}
	})
}

func FuzzCleanRel(f *testing.F) {
	for _, seed := range []string{
		"docs/readme.md",
		"a//b/./c.md",
		"a\\b\\c.md",
		".gitignore",
		"..foo/bar",
		"",
		".",
		"..",
		"../escape.md",
		"a/../../escape.md",
		"a/..",
		"/etc/passwd",
		"\\etc\\passwd",
		"//server/share",
		"C:\\Windows\\system.ini",
		".git",
		".git/config",
		".GIT/config",
		".Git/HEAD",
		"a\x00b.md",
		"a/\x00/b",
		" projects/acme/api/readme.md ",
		"projects/acme/api/文档.md",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, rel string) {
		clean, err := CleanRel(rel)
		if err != nil {
			if clean != "" {
				t.Fatalf("CleanRel(%q) returned %q with error %v", rel, clean, err)
			}
			return
		}
		assertCleanRelInvariant(t, rel, clean)
	})
}

func FuzzEnsureArea(f *testing.F) {
	for _, seed := range [][2]string{
		{"projects/acme/api", "projects/acme/api/readme.md"},
		{"projects/acme/api", "projects/acme/api/../other/readme.md"},
		{"projects/acme/api", "org/standards/style.md"},
		{"", "projects/acme/api/readme.md"},
		{"../etc", "../etc/passwd"},
		{"a", "a/../b"},
		{"a\\b", "a/b/c.md"},
		{"a/", "a//b"},
		{".", "."},
		{"projects/acme/api", "projects/acme/api\x00.md"},
	} {
		f.Add(seed[0], seed[1])
	}

	f.Fuzz(func(t *testing.T, area, rel string) {
		clean, err := EnsureArea(area, rel)
		if err != nil {
			if clean != "" {
				t.Fatalf("EnsureArea(%q, %q) returned %q with error %v", area, rel, clean, err)
			}
			return
		}
		again, cerr := CleanRel(rel)
		if cerr != nil || again != clean {
			t.Fatalf("EnsureArea(%q, %q) = %q, CleanRel = %q, %v", area, rel, clean, again, cerr)
		}
		assertCleanRelInvariant(t, rel, clean)
		trimmed := strings.Trim(area, "/")
		if trimmed == "" || (clean != trimmed && !strings.HasPrefix(clean, trimmed+"/")) {
			t.Fatalf("EnsureArea(%q, %q) = %q escaped area", area, rel, clean)
		}
	})
}

func FuzzStoreAbs(f *testing.F) {
	root := f.TempDir()
	outside := f.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		f.Fatal(err)
	}
	const secret = "outside-secret"
	if err := os.WriteFile(filepath.Join(root, "docs", "ok.md"), []byte("ok"), 0o644); err != nil {
		f.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte(secret), 0o644); err != nil {
		f.Fatal(err)
	}
	// Symlink creation can require extra privileges on Windows; the seed corpus
	// still exercises the containment checks without these links.
	_ = os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(root, "escape.md"))
	_ = os.Symlink(outside, filepath.Join(root, "escape-dir"))
	_ = os.Symlink(filepath.Join(root, "docs", "ok.md"), filepath.Join(root, "ok-link.md"))

	for _, seed := range []string{
		"docs/ok.md",
		"ok-link.md",
		"escape.md",
		"escape-dir/secret.md",
		"docs/../../escape.md",
		"/etc/passwd",
		".git/config",
		".GIT/config",
		"a\x00b",
		"missing/new.md",
	} {
		f.Add(seed)
	}

	st := &Store{Mirror: root}
	f.Fuzz(func(t *testing.T, rel string) {
		full, err := st.Abs(rel)
		if err != nil {
			return
		}
		if !testPathWithin(root, full) {
			t.Fatalf("Abs(%q) = %q escapes root %q", rel, full, root)
		}
		resolvedRoot, rerr := filepath.EvalSymlinks(root)
		if rerr != nil {
			resolvedRoot = root
		}
		cur := full
		for {
			resolved, eerr := filepath.EvalSymlinks(cur)
			if eerr == nil {
				if !testPathWithin(resolvedRoot, resolved) {
					t.Fatalf("Abs(%q) resolves to %q outside root %q", rel, resolved, resolvedRoot)
				}
				break
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
		if b, rerr := ReadFileUnder(root, rel); rerr == nil && string(b) == secret {
			t.Fatalf("ReadFileUnder(%q) read outside the store", rel)
		}
	})
}

func assertCleanRelInvariant(t *testing.T, input, clean string) {
	t.Helper()
	if clean == "" || clean == "." || path.Clean(clean) != clean {
		t.Fatalf("CleanRel(%q) = %q is not a clean relative path", input, clean)
	}
	if path.IsAbs(clean) || filepath.IsAbs(clean) {
		t.Fatalf("CleanRel(%q) = %q is absolute", input, clean)
	}
	if strings.ContainsAny(clean, "\\\x00") {
		t.Fatalf("CleanRel(%q) = %q contains a backslash or NUL", input, clean)
	}
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") || strings.HasSuffix(clean, "/..") {
		t.Fatalf("CleanRel(%q) = %q contains a parent traversal", input, clean)
	}
	first, _, _ := strings.Cut(clean, "/")
	if strings.EqualFold(first, ".git") {
		t.Fatalf("CleanRel(%q) = %q exposes the .git directory", input, clean)
	}
	if !testPathWithin("store-root", filepath.Join("store-root", filepath.FromSlash(clean))) {
		t.Fatalf("CleanRel(%q) = %q leaves the store root when joined", input, clean)
	}
}

func testPathWithin(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
