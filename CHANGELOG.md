# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[semantic versioning](https://semver.org/) with the pre-1.0 caveats in
[VERSIONING.md](VERSIONING.md).

## [Unreleased]

### Security

- Add a Trivy workflow that scans the repository and the compiled Linux
  Companion binary for HIGH and CRITICAL vulnerabilities with available fixes,
  fails on findings, and uploads SARIF results to GitHub code scanning on tag
  pushes, a weekly schedule, and manual dispatch.

## [0.3.1] - 2026-12-23

### Security

- Raise the minimum Go version to 1.27.5 and rebuild release artifacts with Go
  1.27.5, addressing five Go standard-library vulnerabilities present in Go
  1.27.3 (`CVE-2026-97044`, `CVE-2026-97048`, `CVE-2026-97049`,
  `CVE-2026-97050`, and `CVE-2026-97053`).

### Added

- Add `docs/SETUP.md`, a workflow setup guide covering a developer workstation
  with coding agents and an AI factory integration: store prerequisites, worker
  images, authentication and least privilege, read-only `--store` workers,
  changeset policy, isolation, health checks, and current limits.

## [0.3.0] - 2026-12-23

### Security

- Reject NUL bytes and case variants of the top-level `.git` path segment in
  store path resolution, reject malformed hosted-remote hosts, and redact
  schemeless or malformed credentials from remote diagnostics.
- Tighten a pre-existing `COMPANION_HOME` directory to `0700` when recording MCP
  usage history.

### Added

- Ship the `repo-companion` Agent Skill with guidance for reading, writing
  changesets, the document model, and CLI fallback when MCP is unavailable. The
  skill bootstraps setup through `references/install.md`: it detects the
  platform, installs and verifies the CLI (Homebrew, checksum-verified release
  binary, `go install`, or a local build), connects MCP or the exports, and asks
  for the docs-store remote and permission before running `companion init`. It
  asks before system-wide installs or `sudo`.
- `companion context` and `companion guidance` accept `--store <dir>` to read a
  checked-out docs store read-only without a local mirror, ignoring user config
  and environment overrides and resolving project and team from flags,
  `.companion.yaml`, or the current repository.
- Local MCP usage history and `companion usage [--since 7d]` to report tool
  executions, errors, and last-used times by client application and tool.
- A `make verify` target that checks formatting with `gofmt`, runs `go vet` and
  `go test ./...`, and builds the module.
- Deterministic retrieval evaluation harness with a fixture docs store and
  golden natural-language task queries, reporting recall@5 and MRR.
- MCP protocol contract tests covering legacy version negotiation, roots
  advertisement and timeout fallback, tool schemas and annotations, resources,
  prompts, pagination cursors, and invalid-parameter error shapes.
- Native Go fuzz targets with seed corpora for frontmatter parsing, store path
  resolution and symlink containment, remote parsing and redaction, pagination
  cursors, API URL validation, and slug generation.

### Changed

- Document search and guidance now use section-level BM25 chunks by heading
  with document-level aggregation. Tokenization splits camelCase, snake_case,
  and paths, normalizes plurals and common suffixes, and falls back to bounded
  trigram similarity for typos. Ranking also uses metadata signals (topics,
  related IDs, languages, status, scope, reference paths and symbols) while
  keeping `matched_terms` and `why` transparent.
- `docs_search` and `docs_get_guidance` results add an optional `section` field
  naming the best matching heading; snippets and line numbers point at the best
  matching section. Guidance now includes relevant flows, runbooks, READMEs,
  and architecture docs in addition to patterns, ADRs, and standards, and omits
  unmatched zero-score filler results.
- Git commands now have a default two-minute deadline and capped output
  buffers; Ctrl-C cancels active Git and GitHub work and exits with status 130.
- The MCP server now negotiates protocol versions `2024-11-05`, `2025-03-26`,
  `2025-06-18`, and `2025-11-25` instead of only `2025-11-25`. Clients that
  only speak `2026-07-28` continue to fall back to the `2025-11-25` initialize
  handshake so roots remain available.
- GitHub Actions CI now runs only on `v*` tag pushes and manual dispatch; CodeQL
  and Scorecard keep their weekly schedules and manual dispatch.
- Update Go dependencies (`modelcontextprotocol/go-sdk`, `golang.org/x/tools`,
  and `gofrs/flock`) and GitHub Actions, with workflow actions pinned to commit
  SHAs. Document Homebrew installation and `make verify` in the README.

### Fixed

- `companion usage` reports a clear lock-timeout error when the usage journal is
  busy instead of a bare context deadline.
- Apply the intended 30-second timeout and a 16 MiB response limit to GitHub
  REST and GraphQL requests.
- Return JSON-RPC `invalid params` (`-32602`) from `resources/read` for missing,
  deleted, or invalid document and template resources instead of internal
  errors (`-32603`).

## [0.2.0] - 2026-10-25

### Security

- Restrict `docs_set_context` to non-sensitive context fields. MCP clients can
  no longer change the docs-store remote, forge token, or forge API URL.
- Contain tracked symlinks in `companion edit`, config/registry reads, and
  imports.
- Broaden secret detection and scan UTF-16 content. The scanner remains a
  best-effort heuristic.
- Reject non-GitHub forge hosts unless a matching GitHub Enterprise API URL is
  configured; use the real host in exported links.
- Redact credentials from git errors and remote diagnostics.
- Require private (`0700`) companion state directories.
- Disable interactive git prompts in MCP mode and bound `gh auth token`.

### Added

- `companion version` and a real MCP server version, including a
  `debug.ReadBuildInfo` fallback for `go install`.
- `doctor --strict` for setup scripts.
- Bootstrap of an empty docs store during `companion init`.
- Exit code `2` for pending publishes, with JSON output preserved.
- Public launch documentation and community health files.

### Changed

- Raise the minimum supported Go version to 1.27.3 and update
  `golang.org/x/tools` to 0.52.0.
- Stabilize the Windows test suite with explicit LF rules and a Windows-safe
  MCP root URI; run govulncheck with a patched stable toolchain.

### Fixed

- Parse frontmatter with whole-line fences; a `---` inside a block scalar no
  longer truncates a document, and unclosed frontmatter is an error.
- Report search line numbers relative to the file.
- Fail closed when changed-file listing or the submit lint gate cannot run.
- Validate configuration on load instead of silently accepting unknown keys,
  invalid policies, cleartext non-loopback API URLs, and malformed repository
  projects.
- Propagate repository and registry load errors instead of falling back.
- Avoid requesting MCP roots from clients that did not advertise the capability.
- Make the managed `AGENTS.md` export stable for a given docs commit.
- Keep optional `ctags` out of `doctor --strict` failures.
- Reject Windows drive paths when parsing hosted remotes.

## [0.1.0] - 2026-10-25

### Added

- Initial public prototype: central Git-backed docs store, changeset
  worktrees, GitHub pull requests, guidance, BM25 search, context exports,
  legacy import, code-reference validation, and an MCP stdio server.
