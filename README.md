<div align="center">

# episki

</div>

# episki CLI

The official command-line interface for episki.

## Install

### Homebrew

```sh
brew install episki/tap/episki
```

### curl

```sh
curl -sSf https://cli.episki.com/install.sh | sh
```

### Nix

Run without installing:

```sh
nix run github:episki/episki-cli -- auth status
```

Install into your profile:

```sh
nix profile install github:episki/episki-cli
```

Requires [Nix](https://nixos.org/download) with flakes enabled.

### Install with Go

Requires [Go](https://go.dev/doc/install) 1.25+.

```sh
go install 'github.com/episki/episki-cli/cmd/episki@latest'
```

The binary lands in `$(go env GOPATH)/bin`. Add that to your `PATH` if commands aren't found.

## Quick start

```sh
episki auth login                 # browser sign-in (Google by default)
episki workspaces list            # workspaces you belong to
episki workspaces use <id|slug>   # pick the active workspace
episki work-items list            # you're in business
```

## Commands

```sh
episki [resource] <command> [flags...]
```

| Resource | Commands |
| --- | --- |
| `auth` | `login`, `logout`, `status`, `whoami`, `refresh` |
| `workspaces` (`ws`) | `list`, `current`, `use <id\|slug>` |
| `frameworks` | `list`, `get <id>` |
| `controls` | `list`, `get <id\|ref>` |
| `programs` | `list`, `get <id>` |
| `work-items` (`wi`, `tasks`) | `list [--kind K] [--archived]`, `get <id\|ref>`, `update <id\|ref> --status/--due/--name`, `archive`, `restore`, `comments <id\|ref>`, `comment <id\|ref> <text\|->` |
| `recurring` (`schedules`) | `list`, `run <id>` |
| `evidence` | `list`, `get <id>`, `upload <file>`, `verify <id> [--version N]` |
| `policies` | `list`, `get <id>` |
| `risks` | `list`, `get <id\|ref>` |
| `vendors` | `list`, `get <id>` |
| `obligations` | `list`, `get <id\|ref>` |
| `exceptions` | `list`, `get <id>` |
| `goals` | `list`, `get <id>` |
| `terraform` (`tf`) | `push --stack <label> --file <path\|->`, `uploads` |

Assessments, reviews, decisions and the rest of the work-item kinds are
`work-items list --kind <kind>` — they all live in one table.

List commands take `--limit N` (default 50, server caps at 1000) and `--json`
for scripting; `get` always prints JSON. For help on any command, append `--help`.

## Evidence

`episki evidence upload <file>` puts a local file into the workspace's
evidence store — the point of a CLI for this is piping artifacts straight out
of a CI job:

```sh
episki evidence upload ./scan-report.pdf --type export --source "ci: nightly-scan"
episki evidence upload ./soc2.pdf --evidence 7f3c…   # attach to an existing record
```

By default a new evidence record is created, named after the file; `--evidence`
attaches to an existing one instead. To replace a record's file rather than add
another, upload it as a new version:

```sh
episki evidence upload ./soc2-2027.pdf --evidence 7f3c… --new-version --renewal --note "FY27 report"
```

`--renewal` moves the record's valid-through date forward from today, as the
web app's renewal prompt does; without it a replacement keeps the expiry.

`episki evidence verify <id>` checks a version against episki's tamper-evident
ledger: digests, ledger entry, Merkle proofs, the signed checkpoint and its
timestamp. It exits non-zero on a mismatch, and `--json` returns the proof
material for offline re-verification. Files are de-duplicated by SHA-256 across
the workspace, so re-uploading bytes that are already there reports the
existing record and uploads nothing — safe to run on every CI build.

The bucket accepts PDF, ZIP, PNG/JPEG/WebP/GIF, Word/Excel, and plain
text/CSV/Markdown, up to 50 MiB. The bytes go straight from your machine to
storage on a short-lived signed URL; the app only ever sees the file's name,
size, and hash.

## Terraform

`episki terraform push` sends a Terraform state into the workspace's asset
inventory. Its resources merge with what your cloud integrations discover, and
episki shows drift both ways: what Terraform declares that the cloud no longer
has, and what the cloud has that no stack declares. Run it after each apply:

```sh
terraform show -json > state.json && episki terraform push --stack prod/network --file state.json
terraform show -json | episki terraform push --stack prod/network --file - --wait
episki terraform uploads --stack prod/network   # recent uploads and their parse status
```

It takes a raw `terraform.tfstate` (format 4) or `terraform show -json` of a
state or a saved plan, up to 50 MiB. Uploads with the same `--stack` replace
each other's resources. The file is parsed by a worker and deleted; only
resource addresses, types, providers, ids, names, regions and tags are kept.
`--wait` blocks until it's parsed and exits non-zero if parsing fails, which is
what you want in a pipeline. Needs the workspace's asset inventory turned on.

## Authentication

The CLI talks to the episki Supabase Data API (PostgREST) using the signed-in
user's JWT. **All authorization is enforced by Row Level Security policies in
Postgres** — the CLI grants no permissions of its own; whatever your user can
see and do in [app.episki.com](https://app.episki.com) is what you can see
and do here.

`episki auth login` opens your browser, where episki asks you to approve the
CLI, the same way you'd connect an MCP client. The approval carries your
sign-in to the CLI, including two-factor and single sign-on, so this is the
login to use if your account has an authenticator app or your workspace
requires SSO. Tokens are stored in your OS keychain and refreshed
automatically. The CLI registers itself with episki's OAuth server on first
login and reuses that registration afterwards (saved under `[oauth]` in the
config file; it is not a secret).

`episki auth login --email you@example.com` signs in with a 6-digit code
emailed to you, which the CLI then prompts for — no browser round-trip. Add
`--code <n>` to pass a code from a previous send non-interactively, which is
the shape CI wants. episki won't grant a workspace to a code session if your
account has two-factor or the workspace requires SSO; the CLI says so and
points you to the browser login.

Credentials are resolved in this order:

1. `--api-key <jwt>` flag
2. `EPISKI_API_KEY` environment variable (a user-scoped access token)
3. OAuth session from `episki auth login` (stored in your OS keychain)

Run `episki auth status` to see which credential is active.

> The `--api-key` / `EPISKI_API_KEY` paths are intended for non-interactive
> use (CI scripts) and expect a **user-scoped access token**, never a
> service-role or secret key.

## Workspaces

Everything in episki is scoped to a **workspace**, and the scoping lives in
your token: the active workspace id is a claim on your JWT
(`app_metadata.workspace_id`) that every RLS policy reads. Without it, all
entity commands would return nothing — so the CLI errors with a hint instead.

- `episki workspaces use <id|slug>` asks the episki app to stamp the claim,
  then refreshes your session so the new token carries it.
- Each session keeps its own workspace: switching in the web app (or another
  terminal) doesn't move this one, and `workspaces use` here doesn't move the
  browser.
- If episki withholds the workspace (two-factor or SSO not satisfied by this
  session), `auth status` and every command say why and how to fix it.
- `episki auth status` and `episki workspaces current` show the active
  workspace.

## Global flags

- `--api-key` — user access token for non-interactive use.
- `--debug` — Enable debug logging.
- `--version`, `-v` — Show the CLI version.
- `--help` — Show command-line usage.

## Environment variables

| Variable                 | Description                                                    |
| ------------------------ | -------------------------------------------------------------- |
| `EPISKI_API_KEY`         | User access token for non-interactive use.                     |
| `SUPABASE_URL`           | Override the Supabase project URL (e.g. local dev).            |
| `SUPABASE_KEY`           | Override the publishable key (`sb_publishable_*`).             |
| `SUPABASE_ANON_KEY`      | Legacy alias for `SUPABASE_KEY`; wins if both are set.         |
| `EPISKI_APP_URL`         | Override the web app origin used by `workspaces use`.          |
| `EPISKI_INSTALL_DIR`     | Override the install dir for `episki upgrade`.                 |
| `EPISKI_NO_UPDATE_CHECK` | Set to `1` to silence the daily update notice.                 |

## Configuration

User config lives at `~/.config/episki/config.toml` (or
`$XDG_CONFIG_HOME/episki/config.toml`). The defaults baked into the binary
point at the production episki project (`https://api.episki.com`); override
per-host as needed:

```toml
app_url = "https://app.episki.com"

[supabase]
url      = "https://api.episki.com"
anon_key = "sb_publishable_..."   # publishable key; field name is historical
provider = "google"               # default OAuth provider for `episki auth login`
```

For local development against `supabase start`, set `SUPABASE_URL=http://127.0.0.1:54321`
and `SUPABASE_KEY` to your local publishable key.

## Upgrading

```sh
episki upgrade                  # latest
episki upgrade --version 0.3.1  # pin a version
episki upgrade --force          # reinstall current
```

Set `EPISKI_INSTALL_DIR` to override the install location.

When a newer release is available, `episki` prints a one-line notice on
stderr after the command runs (at most once per day). To disable:

```sh
export EPISKI_NO_UPDATE_CHECK=1
```

## Development

```sh
./scripts/run auth status   # run the CLI from source
go test ./...               # unit tests
go vet ./...
```

Dependencies are vendored (the Nix flake relies on it) — after changing
`go.mod`, re-run `go mod vendor` and commit the result.

## Releasing

Releases are automated: release-please opens a version PR off `main`;
merging it tags a release and goreleaser builds darwin/linux (amd64/arm64)
archives, publishes them to GitHub Releases, and pushes a Homebrew formula
to `episki/homebrew-tap`.

One-time setup before the first release:

1. Create the `episki/episki-cli` GitHub repo and push `main`.
2. Create an empty `episki/homebrew-tap` repo.
3. Add a `TAP_GITHUB_TOKEN` repo secret (a token with push access to the
   tap) — the default `GITHUB_TOKEN` can't write to other repos.
4. Serve `bin/install.sh` at `https://cli.episki.com/install.sh` (the
   `episki upgrade` command and the curl installer both point there).

## License

[MIT](LICENSE)
