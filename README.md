# apple-mail-cli

A Claude Code plugin marketplace with two macOS automation tools. Both target macOS 13+ Apple Silicon (arm64) only and communicate with Apple apps via Apple Events — no credentials, no network access, no API keys.

| Plugin | Binary | What it does |
|--------|--------|--------------|
| `apple-mail` | `amail` | Read and manage Mail.app — messages, search, triage, attachments, drafts, rules |
| `ical` | `aical` | Read Calendar.app — calendars and events with date-range filtering |

**Platform:** macOS 13+ · Apple Silicon (arm64) only

## Install via Claude Code

Add this marketplace to Claude Code, then install the plugin(s) you want:

```sh
/plugin marketplace add trodemaster/apple-mail-cli
/plugin install apple-mail@amail-plugins
/plugin install ical@amail-plugins
```

Each plugin ships a pre-built, ad-hoc-signed arm64 binary in its `bin/` directory. The plugin system adds it to PATH automatically — no manual setup required. On first use, macOS will prompt for automation permission — click **Allow**.

## Build from source

Requires Go 1.26+ and macOS.

```sh
make              # build, sign (ad-hoc), and install both binaries to $GOBIN
make skill        # cross-compile both arm64 plugin binaries and sign them
make skill-mail   # apple-mail plugin only
make skill-ical   # ical plugin only
make test         # unit tests (JXA tests run osascript but never contact Mail)
```

## amail commands

`amail --version` prints the version; `amail schema` prints every command and
flag as JSON. Message ids are Mail's numeric ids: global across accounts, so
commands that act on messages need only ids. **A moved, archived or deleted
message gets a new id.** The RFC Message-ID is the `messageId` field.

### Health, accounts, mailboxes

```sh
amail doctor                          # is Mail running and answering Apple Events?
amail accounts                        # cached 24 h (--force-refresh, --no-cache)
amail mailboxes [--account A] [--counts]
amail mailboxes mark-read (--mailbox M | --trash | --junk | --archive | --all) [--unread] [--dry-run]
amail sync [--account A]              # check for new mail
```

### Messages

```sh
amail messages list --mailbox INBOX [--limit 25] [--offset N] [--unread] [--flagged] \
  [--since 7d|YYYY-MM-DD] [--before DATE] [--summary]
amail messages show ID [--no-body] [--mail-text]
amail messages open ID
amail messages search [--from X] [--subject X] [--query X [--body]] [--mailbox M ...] \
  [--since D] [--before D] [--unread] [--limit 25] [--max-scan 20000] [--body-limit 200] [--timeout 60s]

amail messages mark ID... [--unread]          # all mutations take many ids, - for stdin,
amail messages flag ID... [--color C | --clear]   # and --dry-run; output has a
amail messages move ID... --to MAILBOX        # per-message status
amail messages archive ID...
amail messages delete ID...                   # to Trash; skips messages already there

amail attachments list ID
amail attachments save ID [NAME|INDEX...] -o PATH
```

- `list` bulk-reads small mailboxes and reads large ones page by page by id
  (a page of 25 from a 45k-message INBOX takes ~6 s). Lists are cached for
  5 minutes; amail's own changes clear the cache.
- `show` renders the HTML part to text locally (no remote content is
  fetched), falling back to Mail's text.
- `search` is always bounded: a time budget, the newest N messages per
  mailbox, a result limit, and a body-read limit. When any bound cuts it
  short, the JSON has `"truncated": true` and `truncatedReasons`. Body search
  (`--query --body`) needs `--mailbox` (or `--all-mailboxes`).

### Statistics

```sh
amail stats senders [--mailbox M ...] [--by domain|base|address] [--sort count|unread|stale] \
  [--top 50] [--since D] [--before D]
```

Groups messages by sender with counts, unread, flagged and replied-to counts,
date range, mailboxes, and the rules that would file them. Read-only; a
45k-message mailbox takes ~3 s.

`messages search --ids-only --limit 0 --max-scan 0 --not-flagged --not-replied`
selects a whole mailbox's matches from bulk columns (seconds), for piping
into `amail messages delete -` after a `--dry-run`.

### Draft and send

```sh
amail draft --to a@example.com --subject "Hi" --body "..." [--cc] [--bcc] [--from] [--attachment PATH]
amail send  --to a@example.com --subject "Hi" --body "..." --confirm-send   # sends immediately
```

`draft` opens a filled-in compose window and sends nothing. `send` refuses
to run without `--confirm-send`. The Claude skill
only ever uses `draft`.

### Rules

```sh
amail rules list | show NAME
amail rules audit [--usage] [--source INBOX]      # read-only: conflicts, overlaps, unused conditions
amail rules create --name N --expression example.com [--type from] [--qualifier ends-with] \
  [--condition type:qualifier:expression ...] [--all] [--disabled] ACTIONS
amail rules set-actions NAME ACTIONS
amail rules add-condition --rule NAME --expression X [--type T] [--qualifier Q] [--overflow]
amail rules remove-condition NAME (--index N | --type T --qualifier Q --expression X)
amail rules enable|disable NAME
amail rules rename OLD NEW
amail rules set-match NAME --all|--any
amail rules delete NAME
amail rules apply [--rule NAME] [--mailbox INBOX] [--dry-run] [--max-scan N] [--timeout 2m]
```

ACTIONS: `--move M`/`--no-move`, `--copy M`/`--no-copy`, `--mark-read[=false]`,
`--flag COLOUR|none`, `--delete[=false]`, `--color COLOUR|none [--color-text]`,
`--stop[=false]`. amail never sets forward, redirect, reply or script actions.

Condition types: `from` `to` `cc` `to-or-cc` `subject` `any-recipient`
`header` `every` `junk` `body` `account`. Qualifiers: `contains`
`not-contains` `begins-with` `ends-with` `equals`.

- Rules keep at most 80 conditions; `add-condition --overflow` adds to, or
  creates, the numbered sibling (`services2`, ...). Duplicates are skipped.
- `remove-condition` rebuilds the rule, because deleting a rule condition
  through scripting crashes Mail 16. The rebuilt rule moves to the end of the
  rule list.
- Rule edits are refused for about two minutes after Mail starts; Mail
  overwrites edits made while it is still loading its rules.
- `apply --rule NAME` evaluates the rule in amail (sender, subject and junk
  status in bulk; to/cc per message) and performs its actions on matches;
  `--dry-run` only lists them. Without `--rule` or `--dry-run`, Mail runs all
  enabled rules itself in batches (slow).

### Performance notes

Measured on a large (200k+ message) iCloud account (see also mail-app-cli's
PERFORMANCE.md):

| Operation | Cost |
|---|---|
| One property of one message | ~10 ms |
| One property of every message in a mailbox (bulk) | ~75 µs per message |
| `byId()` lookup | effectively free |
| AppleScript range (`messages 1 thru N`) | ~0.1 s per message: never used |
| Deleting a rule condition via scripting | crashes Mail 16: never used |
| `content()` of a message whose body isn't downloaded | can block all of Mail's scripting |

## aical commands

### Calendars

```sh
aical calendars
```

Lists all calendars with id, name, writable flag, and description.

### Events

```sh
# Events for the next 7 days (default)
aical events

# Just today
aical events --today

# Specific date range
aical events --from 2026-05-01 --to 2026-05-31

# Relative window
aical events --days 14

# Filter to one calendar
aical events --calendar "Work" --days 30 [--limit 100]
```

Flags: `--calendar NAME`, `--from YYYY-MM-DD`, `--to YYYY-MM-DD`, `--today`, `--days N` (default 7), `--limit N` (default 50), `--format json`, `--pretty`

## Output

All commands (`amail` and `aical`) print a human-readable table by default. When piped or when `--format json` is passed, output is a JSON envelope:

```json
{
  "ok": true,
  "data": <T>,
  "error": { "code": "...", "message": "..." } | null,
  "meta": { "command": "...", "timestamp": "..." }
}
```

Use `--pretty` for formatted JSON.

```sh
amail messages search --from "someone@example.com" --limit 10 --format json | jq '.data[].subject'
amail rules list --format json | jq '.data[] | select(.actions.moveToMailbox == "Work") | {name, count: (.conditions | length)}'
```

## How it works

Both binaries shell out to `osascript` and communicate with macOS apps via Apple Events. No network connections, no credential storage — they read the same data the apps show you.

Each binary is ad-hoc codesigned with the `com.apple.security.automation.apple-events` entitlement so macOS grants automation access without a Developer ID.

## Credits

Parts of amail are ported from [mail-app-cli](https://github.com/intelligrit/mail-app-cli)
by Robert Melton (MIT License): the HTML-to-text renderer, MIME body selection,
the file cache, and its JXA performance techniques. See [NOTICE](NOTICE).

## Repository structure

```
apple-mail-cli/
├── .claude-plugin/
│   └── marketplace.json          # Root marketplace catalog (lists both plugins)
├── plugins/
│   ├── apple-mail/
│   │   ├── .claude-plugin/
│   │   │   └── plugin.json       # Plugin manifest
│   │   ├── bin/
│   │   │   └── amail             # Pre-built arm64 binary (auto-added to PATH)
│   │   └── skills/apple-mail/
│   │       └── SKILL.md          # Skill instructions
│   └── ical/
│       ├── .claude-plugin/
│       │   └── plugin.json
│       ├── bin/
│       │   └── aical             # Pre-built arm64 binary (auto-added to PATH)
│       └── skills/ical/
│           └── SKILL.md
├── cmd/                          # amail cobra commands
├── ical/                         # aical binary entrypoint + cobra commands
├── internal/
│   ├── mail/                     # AppleScript runners + typed ops for Mail.app
│   └── ical/                     # AppleScript runners + typed ops for Calendar.app
└── Makefile
```

To rebuild the bundled binaries after source changes:

```sh
make skill
```
