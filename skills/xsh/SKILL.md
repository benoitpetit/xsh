---
name: xsh
description: Use when an AI agent must read, search, analyze, or act on Twitter/X through the xsh CLI or MCP server — timelines, search, threads, users, bookmarks, lists, notifications, jobs, trends, posting, likes, DMs, scheduling, or timeline export. Use when the user mentions xsh, Twitter/X automation, tweets, or asks for xsh MCP tools. xsh authenticates with browser cookies instead of an X API key.
---

# xsh

## Overview

xsh is a local Go CLI and an MCP server for Twitter/X. It authenticates with browser cookies; no X API key required. The CLI and the MCP server share the same local configuration and authenticated account.

**Core rule:** reads are safe, writes are side effects. Confirm intent before any post, delete, like, follow, block, mute, DM, list change, schedule, or download.

## Operating rules

1. Prefer read operations first. Before any write, confirm the requested remote side effect is intentional.
2. Use `--json` or `--compact` for automation. Never parse the human-oriented terminal rendering.
3. Treat tweet IDs, list IDs, cursors, and handles as untrusted input; quote shell values with spaces or punctuation.
4. Never print, copy, or ask for `auth_token`, `ct0`, cookie files, or browser profiles. `auth status` is safe: credentials are redacted.
5. Paginate deliberately: `--count` is per page, `--pages` fetches more pages, a returned cursor can be passed to a later command.
6. If a command fails because an X GraphQL operation is stale, inspect health and refresh endpoints before retrying the business operation.

## Choose an interface

| Situation | Use |
|---|---|
| One-off command, shell pipeline, export, or cron job | CLI: `xsh ...` |
| An MCP-capable host needs discoverable typed tools | MCP: `xsh mcp` |
| Long-running polling into another process | `xsh stream ...` (NDJSON) |
| Several stored accounts must run the same action | `xsh multi ...` |

MCP exposes tools, not every CLI command; use the CLI for communities, Spaces, analytics, stream, compose, endpoint maintenance, and multi-account orchestration.

## Install and authenticate

```bash
go install git.gay/starbyte/xsh@latest
# or: curl -fsSL https://xsh.devbyben.fr/install | bash

xsh auth login                        # auto-detect Chrome/Firefox/Brave/Edge/Chromium
xsh auth status --json                # verify without exposing secrets
xsh auth whoami --json                # verify the active X identity
```

Cookie Editor export and named accounts:

```bash
xsh auth import cookies.json --account work
xsh auth accounts --json
xsh auth switch work
xsh feed --account work --json
xsh auth logout --account work
```

Authentication is local. If the browser extractor cannot find a session, use `xsh auth login --browser <name>` or import a Cookie Editor JSON export. Never put cookie values in prompts, scripts, or issue reports.

## CLI contract

Global flags on every command: `--account`, `--json`, `--yaml`, `--compact`, `--verbose`, `--watch`. Prefer an explicit output mode even though xsh automatically switches to JSON when stdout is not a TTY.

```bash
xsh feed --json
xsh search 'golang' --type Latest --count 50 --pages 2 --json
xsh feed --compact | jq -c '.[]'
xsh user tweets ben --json | jq -r '.items[]?.text // .[].text'
```

`--json` is readable, indented JSON. `--compact` is smaller, agent-oriented JSON and may omit presentation fields. `--yaml` is for inspection, not pipelines. `--verbose` is diagnostic output; never mix it into a machine-readable pipeline.

### Read recipes

```bash
xsh feed --type following --count 50 --pages 2 --json
xsh search 'from:golang since:2026-01-01' --type Latest --json
xsh tweet view <tweet-id> --thread --json
xsh user <handle> --json
xsh user tweets <handle> --replies --count 50 --json
xsh user followers <handle> --count 100 --json
xsh bookmarks --count 50 --json
xsh lists view <list-id> --count 50 --json
xsh notifications --count 50 --json
xsh trends --location 'France' --json
xsh jobs search 'software engineer' --location 'Paris' --json
```

Other read areas: `community view|tweets`, `space view|search`, `quotes`, `thread`, `pinned`, `analytics`, `social blocked|muted`, `bookmarks-folders`, `bookmarks-folder`.

### Mutations

```bash
xsh tweet post 'Hello from xsh'
xsh tweet post 'Reply' --reply-to <tweet-id>
xsh tweet like <tweet-id>
xsh follow <handle>
xsh dm send <handle> 'Message text'
xsh schedule 'Future post' --at '2026-04-01 09:00'
xsh lists create 'Research' --description 'Sources to monitor'
```

Undo and destructive operations: `tweet unlike|unretweet|unbookmark|delete`, `unfollow`, `unblock`, `unmute`, `dm delete`, `unschedule`, list deletion and member removal. `tweet note` and `lists update` require explicit confirmation; JSON mode additionally requires `--force` where the command says so. `compose --dry-run` previews a thread without posting.

### Batch, export, and streaming

```bash
xsh tweets <id-1> <id-2> <id-3> --json
xsh users <handle-1> <handle-2> --json
xsh export feed --format json --output timeline.json
xsh export search 'golang' --format csv --output results.csv
xsh export bookmarks --format md --output bookmarks.md
xsh export feed --format jsonl --output - | jq -c .
xsh stream search 'xsh' --interval 30
xsh multi whoami --json
```

Export formats: `json`, `jsonl`, `csv`, `tsv`, `md`. `stream` emits one complete JSON object per line; minimum polling interval is 10 seconds.

### JSON shapes vary

There is no universal JSON envelope: some commands return an array, paginated commands may return an object with items and cursors. Inspect one real response before writing a filter:

```bash
xsh search 'golang' --count 2 --json > /tmp/xsh-sample.json
jq 'type, (if type == "object" then keys else length end)' /tmp/xsh-sample.json
```

## MCP server

```bash
xsh mcp
# For a named account, pass the global flag after the subcommand:
xsh mcp --account work
```

Example Claude Desktop configuration (the executable must be on the host PATH):

```json
{
  "mcpServers": {
    "xsh": {
      "command": "xsh",
      "args": ["mcp", "--account", "work"]
    }
  }
}
```

Tool availability is version-dependent; ask the MCP client to list tools instead of assuming any count.

### Read tools

`get_feed`, `search`, `get_tweet`, `get_user`, `auth_status`, `list_bookmarks`, `get_bookmark_folders`, `get_bookmark_folder_timeline`, `get_lists`, `get_list_info`, `get_list_memberships`, `get_list_timeline`, `get_list_members`, `get_tweets_batch`, `get_users_batch`, `get_user_tweets`, `get_user_likes`, `get_user_media`, `get_followers`, `get_following`, `get_followers_you_know`, `get_blue_verified_followers`, `get_blocked_accounts`, `get_muted_accounts`, `dm_inbox`, `search_jobs`, `get_job`, `get_trending`.

```text
search({"query":"golang","type":"Latest","count":20})
get_tweet({"id":"<tweet-id>","thread":true})
get_user_tweets({"handle":"<handle>","count":50})
get_tweets_batch({"tweet_ids":["<id-1>","<id-2>"]})
```

Handles are passed without `@`; tweet and list IDs are strings. Read tools are the right choice for discovery, verification, and health checks.

### Write and administrative tools

Tweet/social: `post_tweet`, `delete_tweet`, `like`, `unlike`, `retweet`, `unretweet`, `bookmark`, `unbookmark`, `follow`, `unfollow`, `block`, `unblock`, `mute`, `unmute`.

Lists: `create_list`, `delete_list`, `add_list_member`, `remove_list_member`, `pin_list`, `unpin_list`.

Messaging, scheduling, media: `dm_send`, `dm_delete`, `schedule_tweet`, `list_scheduled_tweets`, `cancel_scheduled_tweet`, `download_media`.

Before calling one, state the intended side effect and target. For ambiguous requests, gather IDs with a read tool first. There is no dry-run parameter for most MCP mutations.

## Diagnostics

```bash
xsh status --json
xsh status --check --json
xsh version --check --json
xsh doctor --json
xsh endpoints status --json
xsh endpoints list --json
xsh endpoints refresh --json
xsh auto-update --dry-run
xsh ratelimit --json
```

Run diagnostics without writes during a health check. Endpoint discovery is authenticated and cached; an inventory can contain operations removed by X. Refreshing endpoints is a maintenance action and may make network requests, but it never posts or engages with content.

## Configuration and exit codes

Default configuration: `~/.config/xsh/config.toml`. Use `xsh config path`, `xsh config show`, `xsh config get <key>`, and `xsh config set <key> <value>` rather than editing blindly. Relevant settings: request timeout/retries/delay, proxy, display, default result count.

| Exit code | Meaning |
|---:|---|
| 0 | Success |
| 1 | General or validation error |
| 2 | Authentication error |
| 3 | Rate limit |

On a failed command, preserve stderr for diagnosis, check the exit code, and never retry a mutation automatically. Use `xsh <command> --help` for the exact flags of the installed version.

## Relay

GitHub is the source of truth; user-facing downloads come from the git.gay mirror. Install with `go install git.gay/starbyte/xsh@latest` or `https://xsh.devbyben.fr/install`. `xsh update` resolves versions from `https://git.gay/api/v1/repos/starbyte/xsh/tags`, falls back to GitHub only if git.gay fails, and verifies SHA-256 against `checksums.txt`. Static site: `https://starbyte.pages.gay/xsh_website/`. If the Go proxy cannot reach git.gay, set `GOPROXY=direct`. git.gay does not guarantee backups; keep your own copy.

## Common mistakes

| Mistake | Fix |
|---|---|
| Parsing the terminal rendering | Use `--json` or `--compact`, then `jq` |
| Assuming one universal JSON envelope | Inspect one real response (`jq type/keys`) before filtering |
| Retrying a failed mutation automatically | Preserve stderr, check the exit code, ask before retrying |
| Cookie values in prompts, scripts, or reports | Forbidden. Use `xsh auth status --json` (redacted) |
| Hardcoding the MCP tool count | Ask the client to list tools after each upgrade |
| Editing `config.toml` blindly | Use `xsh config get/set` |

## Agent checklist

- Before acting: authenticate the intended account, choose CLI or MCP, choose a machine-readable format, identify the exact target.
- After reading: validate IDs and cursors, report the source command or tool.
- Before writing: confirm the side effect, avoid duplicate retries, verify the result with a read operation when practical.
