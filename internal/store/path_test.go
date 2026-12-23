package store

import "testing"

func TestCleanRelRejectsUnsafePaths(t *testing.T) {
	for _, rel := range []string{
		"",
		".",
		"..",
		"../escape.md",
		"a/../../escape.md",
		"/etc/passwd",
		"\\\\server\\share",
		"a\\..\\..\\escape.md",
		".git",
		".git/config",
		".GIT/config",
		".Git/HEAD",
		"a\x00b.md",
		"a/\x00/b",
	} {
		if clean, err := CleanRel(rel); err == nil {
			t.Errorf("CleanRel(%q) = %q, want error", rel, clean)
		}
	}
}

func TestCleanRelNormalizesSafePaths(t *testing.T) {
	cases := map[string]string{
		"docs/readme.md":                   "docs/readme.md",
		"a//b/./c.md":                      "a/b/c.md",
		"a\\b\\c.md":                       "a/b/c.md",
		".gitignore":                       ".gitignore",
		"..foo/bar":                        "..foo/bar",
		"projects/acme/api/readme.md":      "projects/acme/api/readme.md",
		" projects/acme/api/readme.md ":    " projects/acme/api/readme.md ",
		"projects/acme/api/文档.md":          "projects/acme/api/文档.md",
		"a/b/../c.md":                      "a/c.md",
		"projects/acme/api/../../x/readme": "projects/x/readme",
	}
	for in, want := range cases {
		got, err := CleanRel(in)
		if err != nil {
			t.Errorf("CleanRel(%q): %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("CleanRel(%q) = %q, want %q", in, got, want)
		}
	}
}
