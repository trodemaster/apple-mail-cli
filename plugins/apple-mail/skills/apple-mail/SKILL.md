---
name: apple-mail
description: "Read and manage Apple Mail.app on macOS. Use when the user asks about their email, wants to read or find messages, check unread mail, triage (mark read, flag, move, archive, delete), list accounts or mailboxes, save attachments, draft an email, see who sends them the most mail, clean out or purge old mail, route a domain to a folder, or audit, design, create, edit or apply filter rules in Mail.app. Requires: macOS 13+."
argument-hint: "email task — e.g. 'show unread', 'find emails from X', 'draft a reply to Y', 'route example.com to Services'"
allowed-tools: Bash(amail *), Bash(jq *)
---

# apple-mail

`amail` drives Mail.app through Apple Events (JXA). No credentials, IMAP or
network access of its own. The plugin puts `amail` on PATH. Mail.app must be
running; on first use macOS asks for automation permission (tell the user to
click Allow).

In Claude Code's sandbox, Apple Events are blocked ("privilege violation
(-10004)" or "Connection Invalid"), so run `amail` commands that reach Mail
with the sandbox disabled.

## Hard rules

- **Never send email.** Do not run `amail send` (it also refuses to run
  without `--confirm-send`; never add that flag). Use `amail draft`, which
  opens a filled-in compose window; the user presses Send.
- **Never change real messages without the user's explicit yes** for that
  change: `mark`, `flag`, `move`, `archive`, `delete`, `mailboxes mark-read`
  and `rules apply` without `--dry-run`. Run the same command with
  `--dry-run` first and show the user what it would do.
- **Never run an unbounded search.** Keep `messages search` defaults
  (60 s budget, 20000 newest per mailbox); body search (`--query --body`)
  only with `--mailbox` on mailboxes the user names, never on huge ones
  (INBOX, All Mail and other 10k+ mailboxes) without asking.
- **Leave existing rules as they are** (enabled, unchanged) unless the
  user asks for a specific rule change. Build new rules `--disabled`.
- If a command times out or Mail stops answering, run `amail doctor` and
  stop; don't retry heavier queries.

## Workflows

- Cleaning out old mail by relevance: read [cleanup.md](cleanup.md) first.
- Designing or rebuilding filter rules: read [rules-design.md](rules-design.md) first.
- Routing one domain to a folder: see "Routing a domain" below.

## IDs

`id` is Mail's numeric message id. It is global across accounts, so `show`,
`open`, `mark`, `flag`, `move`, `archive`, `delete` and `attachments` need
only ids, never `--account`/`--mailbox`. **Moving, archiving or deleting a
message gives it a new id**; re-list the destination to act on it again.
`messageId` is the RFC Message-ID header (stable; `messages open` and
`messages show --mailbox M` accept it too).

## JSON

Output is a table on a terminal and a JSON envelope when piped or with
`--format json`: `{"ok", "data", "error", "meta"}`. Check `ok`; on failure
show `error.message` and stop. `meta.cachedAt` is set when data came from
amail's cache. `amail schema` prints every command and flag.

## Health

```
amail doctor            # is Mail running and answering? (10 s timeout)
amail --version
```

## Accounts and mailboxes

```
amail accounts                       # cached 24 h; --force-refresh to update
amail mailboxes [--account A]        # names + unread counts, live, ~0.1 s
amail mailboxes --counts             # + total counts (~10 s)
```

Check `amail mailboxes` for a mailbox named after a person or topic before
searching: listing that mailbox is much faster than a search.

## List messages (newest first)

```
amail messages list --mailbox INBOX [--limit 25] [--offset N] \
  [--unread] [--flagged] [--since 7d|YYYY-MM-DD] [--before DATE] [--summary]
```

- `--account` only if the mailbox name exists in several accounts.
- Data: `{total, matched, offset, messages: [{id, messageId, subject, sender, dateReceived, dateSent, read, flagged, mailbox, account}]}`.
- Costs on a 45k-message INBOX: page of 25 ~6 s; each of `--unread`,
  `--since` adds ~3 s. Small mailboxes: under 1 s.
- `--summary` reads each listed body (slow; can stall Mail on bodies that
  aren't downloaded). Prefer `show` on the few messages that matter.
- Lists are cached 5 minutes; amail's own changes clear the cache.

## Show / open

```
amail messages show ID [--no-body] [--mail-text]
amail messages open ID          # opens it in a Mail viewer window
```

`show` returns headers (to, cc, replyTo, inReplyTo, references), attachments
and `body`: plain text rendered locally from the HTML part (no remote
content is fetched). `--no-body` is fast and never triggers a download.

## Search (bounded)

```
amail messages search [--from X] [--subject X] [--query X [--body]] \
  [--mailbox M ...] [--account A] [--since D] [--before D] [--unread] \
  [--not-flagged] [--not-replied] [--ids-only] \
  [--limit 25] [--max-scan 20000] [--body-limit 200] [--timeout 60s]
```

- `--from`, `--subject`, `--query` (subject or sender) match
  case-insensitively against bulk-read columns (~0.1 ms per message each).
- Without `--mailbox`: all mailboxes except Trash, Junk, Sent, Drafts and
  All Mail, INBOX first.
- `--body` adds body search for `--query`; it needs `--mailbox` and reads at
  most `--body-limit` bodies per mailbox, newest first.
- `--ids-only` builds results from bulk columns (id, sender, subject,
  date): a 45k-message mailbox in ~3 s. Use it with `--limit 0` (no
  limit, at most 50000) and `--max-scan 0` (whole mailbox) to select
  messages for a bulk action.
- `--not-flagged`, `--not-replied` drop messages the user flagged or
  answered. Always use both when selecting messages to delete.
- Data: `{results, mailboxes: [{mailbox, total, scanned, matched, skipped}], truncated, truncatedReasons, warnings}`.
  **If `truncated` is true, say so** and quote the reasons; don't present
  the results as complete.

## Triage (only with the user's yes; `--dry-run` first)

```
amail messages mark ID... [--unread] [--dry-run]
amail messages flag ID... [--color red|orange|yellow|green|blue|purple|gray] [--clear]
amail messages move ID... --to MAILBOX [--to-account A]
amail messages archive ID...          # to the account's "Archive" mailbox
amail messages delete ID...           # to Trash; skips messages already in Trash
amail mailboxes mark-read --mailbox M | --trash | --junk | --archive | --all [--dry-run]
amail sync [--account A]              # check for new mail
```

All ids go in one call. Pass `-` to read ids from stdin. Data:
`{results: [{id, status: ok|missing|failed|skipped, mailbox, subject, to, error}], ok, missing, failed, skipped}`;
`ok` is false in the envelope if any message failed or was missing.

## Statistics (read-only)

```
amail stats senders [--mailbox M ...] [--by domain|base|address] \
  [--sort count|unread|stale] [--top 50] [--since D] [--before D] [--timeout 2m]
```

Groups messages by sender. Each group has `count`, `unread`, `flagged`,
`replied` (messages the user answered), `firstDate`, `lastDate`, top
display `names`, `mailboxes` (count per mailbox), and `rules` (rules whose
from-conditions catch the group's latest sender). Without `--mailbox` it
covers every mailbox except Trash, Junk, Sent, Drafts and All Mail and may
skip big ones within `--timeout` (reported; `truncated: true`).
`--by base` folds subdomains (`e.shop.com` → `shop.com`). Shared sending
platforms (gmail.com, icloud.com, substack.com, ccsend.com, ...) mix
unrelated senders: drill into them with `--by address`.

## Attachments

```
amail attachments list ID
amail attachments save ID [NAME|INDEX...] -o PATH   # never overwrites
```

## Draft (never send)

```
amail draft --to a@example.com --subject "Re: ..." --body "..." \
  [--cc ...] [--bcc ...] [--from my-address] [--attachment /path]
```

Opens a compose window in Mail; the user reviews and sends it. Show the user
the draft's recipients, subject and body in chat too.

## Rules

```
amail rules list                          # all rules, numbered conditions
amail rules audit [--usage] [--source INBOX]   # read-only health check
amail rules show NAME
amail rules create --name N --expression example.com [--type from] [--qualifier ends-with] \
  [--condition type:qualifier:expression ...] [--all] [--disabled] ACTIONS
amail rules set-actions NAME ACTIONS      # only the flags given change
amail rules add-condition --rule NAME --expression X [--type T] [--qualifier Q] [--overflow]
amail rules remove-condition NAME --index N [--expression X]   # or --type/--qualifier/--expression
amail rules enable|disable NAME
amail rules rename OLD NEW
amail rules set-match NAME --all|--any
amail rules delete NAME                   # prints the full rule so it can be recreated
amail rules apply --rule NAME [--mailbox INBOX] --dry-run
```

ACTIONS: `--move MAILBOX` / `--no-move`, `--copy MAILBOX` / `--no-copy`,
`--mark-read[=false]`, `--flag COLOUR|none`, `--delete[=false]`,
`--color COLOUR|none [--color-text]`, `--stop[=false]`. Several per rule.
amail never sets forward, redirect, reply or run-script actions.

Types: `from to cc to-or-cc subject any-recipient header (with --header) every junk body account`.
Qualifiers: `contains not-contains begins-with ends-with equals`.

Notes:
- `rules audit` reports errors (move destination missing; one condition in
  rules with different destinations), warnings (duplicates, overlap where
  a broader condition in another rule catches it, "ends with" values with
  no dot, stray spaces) and info (disabled, redundant). `--usage` (~1 min)
  adds per-condition counts in `--source` and the destination: `unused`
  conditions match nothing anywhere; `unfiled` means matching messages are
  still sitting in the source.
- Rules are found by exact name; duplicates are refused.
- `remove-condition` rebuilds the rule (deleting a condition through
  scripting crashes Mail), which moves it to the end of Mail's rule list.
- For about two minutes after Mail starts, rule edits are refused: Mail
  overwrites edits made while it is still loading rules.
- `rules apply --rule NAME` evaluates the rule in amail (sender, subject and
  junk in bulk; to/cc per message up to `--recipient-limit`) and performs its
  move/copy/delete/mark/flag/colour actions. Always `--dry-run` first; it
  lists matches with ids. Body, header, contacts and VIP conditions can't be
  evaluated and are reported. `--dry-run` without `--rule` reports every
  enabled rule.

### Routing a domain

The user's pattern: one rule per destination, match any, `from ends-with domain`.

1. Find the rule(s) moving to the folder and their sizes:
   `amail rules list --format json | jq '.data[] | select(.actions.moveToMailbox == "Services") | {name, n: (.conditions | length)}'`
2. Add the condition with overflow: `amail rules add-condition --rule services --expression example.com --overflow`.
   Rules hold at most 80 conditions; `--overflow` uses or creates the
   numbered sibling (`services2`, `services3`, ...). Exact duplicates are
   reported, not added.
3. Preview: `amail rules apply --rule services --dry-run` (and the sibling
   that took the condition). Apply only after the user agrees.
