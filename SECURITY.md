# Security and privacy

BurnRate reads credentials and session logs that belong to other apps. This page describes exactly what it reads, what it sends and what it stores, so you can decide whether to run it.

## What BurnRate reads

| Source | Why | Used for |
|--------|-----|----------|
| `~/.grok/auth.json` (or `~/.config/grok/auth.json`) | Grok CLI sign-in | Grok usage request |
| macOS Keychain item `Claude Code-credentials` | Claude Code OAuth sign-in | Claude usage request |
| Claude desktop app, Chrome, Edge, Brave or Arc cookies for `claude.ai`, decrypted with that app's Keychain "Safe Storage" key | Fallback when Claude Code isn't signed in | Claude usage request |
| `~/.codex/auth.json` | Codex CLI sign-in | OpenAI usage request |
| `~/.claude/projects`, `~/.codex/sessions`, `~/.grok/sessions`, `~/.grok/logs/unified.jsonl` | Agent session logs | Task state, titles and token counts |

macOS may ask you to allow Keychain access the first time. Cookie databases are copied to a temporary folder before reading, so the browser's own files are never modified, and the copy is deleted straight afterwards.

## What BurnRate sends

The only network requests are the usage checks, each sent to the provider that issued the credential:

- `https://cli-chat-proxy.grok.com/v1/billing` (Grok token)
- `https://api.anthropic.com/api/oauth/usage` or `https://claude.ai/api/organizations/…/usage` (Claude token or session)
- `https://chatgpt.com/backend-api/wham/usage` (Codex token)

Credentials are never sent anywhere else, logged or written to disk by BurnRate. These endpoints are undocumented and may change.

## What BurnRate stores

All under `~/Library/Application Support/BurnRate/`:

- `board.json`: your tile choices.
- `events.jsonl`: lifecycle hook events, holding only the provider, session id, workspace folder name, event name, tool name and timestamp. Prompts, responses and tool input or output are skipped while parsing and never stored.
- `bin/burnrate-hook-*`: copies of the BurnRate binary that the agents run as hooks.

Token counts and task state are kept in memory only.

## Changes to other apps' settings

Each time the board starts, BurnRate adds or refreshes its hook entries in `~/.claude/settings.json`, `~/.codex/hooks.json` and `~/.grok/config.toml`. Existing settings are preserved, and the files are rewritten only when something changed. To remove the hooks, delete the entries that point at `burnrate-hook-*` (in Grok's file, the block under `# BurnRate lifecycle hooks`).

## Reporting a vulnerability

Please don't open a public issue for a security problem. Use GitHub's **Report a vulnerability** button on the repository's Security tab to report it privately. We aim to reply within a week.
