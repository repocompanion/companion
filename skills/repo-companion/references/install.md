# Install and connect Repo Companion

Use this guide when the skill is available but `companion` is not installed, MCP
is not connected, or the docs store is not initialized. Ask before any
system-wide install, `sudo`, client configuration edit, shell profile change,
or store initialization. Never pipe a downloaded script into a shell.

## 1. Detect what is already there

macOS and Linux:

```sh
uname -s              # Darwin or Linux
uname -m              # x86_64/amd64 or arm64/aarch64
command -v companion
companion version 2>/dev/null || true
command -v brew || true
go version 2>/dev/null || true
git --version
```

Windows PowerShell:

```powershell
[System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture
Get-Command companion -ErrorAction SilentlyContinue
companion version
Get-Command brew -ErrorAction SilentlyContinue
go version
git --version
```

Map the result:

- OS: Darwin to `darwin`, Linux to `linux`, Windows to `windows`.
- Architecture: x86_64/amd64 to `amd64`, arm64/aarch64 to `arm64`.
- If `companion version` prints a version, the binary is already installed. Skip
  to [Verify the install](#verify-the-install), then connect the store.
- Companion needs Git 2.30 or newer. If `git --version` is older, report it and
  ask the user how to proceed.

## 2. Install the CLI

Use the first option that fits the machine. Prefer a user-local install without
`sudo`. If an option needs administrative rights, stop and ask the user first.

### Option A: Homebrew (macOS and Linux)

Use when `brew` is already installed and the user agrees to a package install:

```sh
brew install repocompanion/tap/repo-companion
```

The formula installs the `companion` binary with shell completions. Do not
install Homebrew itself as part of this flow; use a prebuilt binary instead.

### Option B: Checksum-verified prebuilt binary

Releases publish `companion_<version>_<os>_<arch>.tar.gz` for macOS and Linux,
`companion_<version>_<os>_<arch>.zip` for Windows, and `checksums.txt` (SHA-256)
at `https://github.com/repocompanion/companion/releases`. `<version>` is the
release version without the leading `v` (for example `0.3.0`); `<arch>` is
`amd64` or `arm64`.

Find the latest release tag, or use the version the user asked for:

```sh
gh release view --repo repocompanion/companion --json tagName --jq .tagName
```

Without `gh`, read `tag_name` from
`https://api.github.com/repos/repocompanion/companion/releases/latest` and strip
the leading `v`.

macOS and Linux:

```sh
VERSION="0.3.0"        # release version without the leading v
OS="darwin"            # darwin or linux
ARCH="arm64"           # amd64 or arm64
BASE="https://github.com/repocompanion/companion/releases/download/v${VERSION}"
ARCHIVE="companion_${VERSION}_${OS}_${ARCH}.tar.gz"
TMP="$(mktemp -d)"

curl -fsSL "$BASE/$ARCHIVE" -o "$TMP/$ARCHIVE"
curl -fsSL "$BASE/checksums.txt" -o "$TMP/checksums.txt"

EXPECTED="$(awk -v f="$ARCHIVE" '$2 == f {print $1}' "$TMP/checksums.txt")"
# Linux: replace shasum with sha256sum.
ACTUAL="$(shasum -a 256 "$TMP/$ARCHIVE" | awk '{print $1}')"
if [ -z "$EXPECTED" ] || [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "checksum mismatch for $ARCHIVE" >&2
  exit 1
fi

tar -xzf "$TMP/$ARCHIVE" -C "$TMP"
mkdir -p "$HOME/.local/bin"
install -m 0755 "$TMP/companion" "$HOME/.local/bin/companion"
case ":$PATH:" in
  *":$HOME/.local/bin:"*) ;;
  *) export PATH="$HOME/.local/bin:$PATH" ;;
esac
```

Replace the `VERSION`, `OS`, and `ARCH` values with the detected ones. The
archive extracts a top-level `companion` binary. If `$HOME/.local/bin` is not
on the user's `PATH`, tell the user and add it to their shell profile only with
their consent.

Windows PowerShell:

```powershell
$version = "0.3.0"     # release version without the leading v
$arch = "amd64"        # amd64 or arm64
$base = "https://github.com/repocompanion/companion/releases/download/v$version"
$archive = "companion_${version}_windows_${arch}.zip"
$tmp = Join-Path $env:TEMP ("companion-install-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
$ProgressPreference = 'SilentlyContinue'

Invoke-WebRequest -Uri "$base/$archive" -OutFile (Join-Path $tmp $archive)
Invoke-WebRequest -Uri "$base/checksums.txt" -OutFile (Join-Path $tmp "checksums.txt")

$line = Get-Content (Join-Path $tmp "checksums.txt") | Where-Object { $_ -match "\s$([regex]::Escape($archive))$" }
if (-not $line) { throw "checksum entry not found for $archive" }
$expected = ($line -split '\s+')[0].ToLower()
$actual = (Get-FileHash (Join-Path $tmp $archive) -Algorithm SHA256).Hash.ToLower()
if ($expected -ne $actual) { throw "checksum mismatch for $archive" }

Expand-Archive -Path (Join-Path $tmp $archive) -DestinationPath $tmp -Force
$bin = Join-Path $env:USERPROFILE "bin"
New-Item -ItemType Directory -Path $bin -Force | Out-Null
Move-Item (Join-Path $tmp "companion.exe") (Join-Path $bin "companion.exe") -Force
$env:PATH = "$bin;$env:PATH"
```

On Windows, tell the user to add `%USERPROFILE%\bin` to their user `PATH`
through Environment Variables if it is missing. Do not run `setx` with a copied
`PATH` because it can truncate long values.

### Option C: Go install (Go 1.27.5 or newer)

```sh
go version    # must be go1.27.5 or newer
go install github.com/repocompanion/companion/cmd/companion@latest
```

The binary is written to `$(go env GOBIN)` or, when that is empty, to
`$(go env GOPATH)/bin`. Add that directory to `PATH` if it is not already
there. If the installed Go is older than 1.27.5, do not upgrade Go as a side
effect; use the prebuilt binary and report why.

### Option D: Build from a Companion checkout

When the working directory is a clone of the Companion repository and the Go
version is 1.27.5 or newer:

```sh
make build      # writes ./companion
make install    # installs to $(go env GOBIN) or $(go env GOPATH)/bin
```

### Verify the install

```sh
command -v companion
companion version
```

`command -v companion` must point at the binary you installed, and `companion
version` must print a version. If an older binary is earlier on `PATH`, report
the conflict instead of overwriting system files.

## 3. Connect the docs store

A local store is needed before reads or writes work. Check what is configured:

```sh
companion doctor
```

The `store` and `remote` lines show whether a store remote is configured.
This command prints warnings but exits 0, so it is safe to run before setup.

If the store is not initialized:

1. Ask the user for the Git remote URL of their docs store, for example
   `git@github.com:your-org/docs-store.git`. SSH is recommended; HTTPS works
   with a normal Git credential helper. Never invent an organization,
   repository, URL, or token.
2. Ask permission to run `companion init --remote <store-remote-url>`. Explain
   that it clones the store into `~/.companion`. If the remote is empty, it
   also pushes an initial `main` commit containing `.companion/registry.yaml`
   and therefore needs push access.
3. Only after an explicit yes, run:

```sh
companion init --remote <store-remote-url>
```

If the user has no docs store yet, stop and tell them they need a private Git
repository for the store. The recommended layout and branch protection are in
the project's `docs/STORE.md`. Do not create a repository or initialize a store
without permission.

For GitHub PR operations, check authentication:

```sh
gh auth status
```

If `gh` is not authenticated, ask the user to run `gh auth login` or provide a
token through `COMPANION_FORGE_TOKEN` or `forge.token`, as described in
`SECURITY.md`. Do not print, log, or store tokens in the repository.

Once the store and authentication are in place, run:

```sh
companion doctor --strict
```

`--strict` exits non-zero when any required check fails, including `git`,
`store`, `remote`, the GitHub token, the main mirror, worktrees, and state;
optional Universal Ctags is not a failure. If a wrong remote was
configured, fix it only with the user's confirmation. Do not weaken
authentication or branch-protection settings. For read-only use,
`companion context --store <dir>` and `companion guidance "<task>" --store <dir>`
can read a checked-out store without a local mirror.

## 4. Connect MCP or use the CLI

MCP runs over stdio (`companion mcp`). It opens no port and starts no daemon.
Ask before editing a user-level client configuration. If the client already
exposes `docs_get_context` and `docs_get_guidance`, the connection is ready.

Claude Code:

```sh
claude mcp add --scope user companion -- companion mcp
```

If `companion` is not on `PATH` for a GUI client, use its absolute path in the
client command instead of relying on shell lookup.

Cursor (`~/.cursor/mcp.json` on macOS/Linux, `%USERPROFILE%\.cursor\mcp.json`
on Windows):

```json
{
  "mcpServers": {
    "companion": {
      "command": "companion",
      "args": ["mcp"]
    }
  }
}
```

Other stdio MCP clients use the same shape: command `companion` (or the full
path to `companion.exe` on Windows) with argument `mcp`. Reload or restart the
client after changing its configuration, then confirm the tools appear.

### Non-MCP agents

Use the exports when the client cannot load MCP or the user asks for
repository-local instructions. Preview with `--stdout` first. Generated files
are agent instructions, not docs-store documents; add them to the code
repository only when the user approves:

```sh
companion export agents-md --output AGENTS.md
companion export llms-txt --output llms.txt
companion export context --format markdown --output context.md
```

`companion init` also prints a short documentation snippet to paste into
`CLAUDE.md`, `AGENTS.md`, or `.cursor/rules`.

## 5. First call checklist

- `companion version` succeeds.
- `companion doctor --strict` exits 0 after store and authentication setup, or
  report the exact failing check to the user.
- The MCP client shows `docs_get_context` and `docs_get_guidance`, or the CLI
  is on `PATH` for the fallback.
- `companion context` resolves the project, or ask the user for the missing
  project identity (`--project owner/repo` or `.companion.yaml`).
- If the mirror is stale, run `companion pull`.
