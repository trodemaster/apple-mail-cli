# Cleaning out mail by relevance

Goal: shrink big mailboxes by deleting mail that no longer matters, and
keep everything the user cares about. Work in passes: measure, propose,
get a yes, act, check. Nothing is deleted without the user's yes for that
exact selection.

`amail messages delete` moves messages to Trash, so a mistake can be undone
in Mail until Trash is emptied. It skips messages already in a trash mailbox
(deleting those would be permanent) and refuses accounts whose "Move deleted
messages to Trash" setting is off. Never select from Trash or Deleted
Messages. Never empty Trash; tell the user when a pass
is done so they can review Trash and empty it themselves.

## 1. Measure (read-only)

```
amail mailboxes --counts                                    # sizes (~10 s)
amail stats senders --mailbox INBOX --by base --top 100     # who fills it
amail stats senders --mailbox INBOX --by base --sort stale --top 100   # senders gone quiet
amail rules audit --usage                                   # what rules already file
```

Run stats on one mailbox at a time for the big ones (INBOX, and any
mailbox over 10k messages); each takes seconds.

## 2. Classify each sender group

Use the stats fields, not guesses from the domain name alone.

| Signal | Means |
|---|---|
| `replied` > 0 | The user corresponds with them. **Keep.** |
| `flagged` > 0 | The user marked something important. **Keep those messages.** |
| A person's name in `names`, at a personal-mail domain | Probably personal. Keep unless the user says otherwise. |
| High `unread` / `count` | The user doesn't read them: low relevance. |
| Many messages, no replies, display names like "Team X", "X HQ", "Newsletter" | Bulk: marketing, fundraising, notifications. |
| Old `lastDate` (`--sort stale`) | Sender gone quiet: old notifications and campaigns. |

Treat these as **keep by default** and only propose deleting them if the
user asks: receipts, orders, bank, tax, insurance, medical, school,
government, travel bookings, legal, and anything in a folder the user made
for a topic (Medical, School, Travel, ...).

Shared sending platforms (gmail.com, icloud.com, outlook.com, comcast.net,
substack.com, ccsend.com, mailchimp, sendgrid ...) group unrelated senders.
Never propose deleting a whole platform domain; break it down with
`amail stats senders --mailbox M --by address` first.

## 3. Propose a plan, then get a yes

Show the user a table, largest first, one row per sender group:

| Sender | Messages | Unread | Replied | Last | Proposal |
|---|---|---|---|---|---|
| campaign.example.org | 640 | 310 | 0 | 2026-11-30 | delete older than 30 days; add to a rule |

Proposals are one of: **keep**, **delete all**, **delete older than DATE**,
**move to FOLDER** (filing, not purging), or **ask**. Say how many messages
each would remove and the total. Let the user edit the plan. Their yes
covers only the rows they approved.

## 4. Act, one approved row at a time

Select with column-only search (fast, whole mailbox), always excluding
flagged and replied-to messages:

```
amail messages search --mailbox INBOX --from campaign.example.org --before 2026-11-01 \
  --ids-only --limit 0 --max-scan 0 --not-flagged --not-replied --format json > "$TMPDIR/amail-sel.json"
jq '{n: (.data.results | length), truncated: .data.truncated, reasons: .data.truncatedReasons}' "$TMPDIR/amail-sel.json"
jq -r '.data.results[].id' "$TMPDIR/amail-sel.json" | amail messages delete - --dry-run --format json \
  | jq '.data | {ok, missing, failed, skipped}'
```

- `--from` is a case-insensitive substring of the sender ("Name
  <addr>"). Check a sample of the selection (`jq '.data.results[:10]' "$TMPDIR/amail-sel.json"`) for
  senders the user didn't mean.
- If the selection count differs much from the plan, or `truncated` is
  true, stop and tell the user.
- Run the same pipeline without `--dry-run` only after the dry run matches
  what the user approved. Deletes run 500 ids per Mail call (~10 ms per
  message); keep one run to at most ~5000 messages and run `amail doctor`
  between big runs.
- Report each row's result (`ok`, `missing`, `failed`) as you go. Stop on
  failures.

## 5. Stop the mail coming back

For senders the user wants gone but still receives, offer either a rule
(see rules-design.md) or unsubscribing themselves. amail never
unsubscribes, forwards or replies.

## 6. Check

```
amail mailboxes --counts
amail stats senders --mailbox INBOX --by base --top 30
```

Tell the user how many messages each pass moved to Trash and that they can
review and empty Trash in Mail.
