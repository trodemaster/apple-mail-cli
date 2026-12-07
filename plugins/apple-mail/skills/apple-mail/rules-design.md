# Designing filter rules

Goal: a small, predictable rule set that files incoming mail into folders,
built from evidence of what actually arrives. Existing rules stay enabled
and unchanged until the user says to replace them.

## How Mail runs rules (what the design must respect)

- Rules run top to bottom on each new message. Every matching rule acts
  unless an earlier matching rule has "stop evaluating rules".
- Conditions compare plain strings, case-insensitively: `ends with
  ample.com` also matches `example.com`. Use the full domain, and prefer
  `ends with domain.com` over `contains domain`.
- "Any" (`--any`, the default) rules match if one condition matches.
- Rules only see new mail. Mail already sitting in a mailbox is filed
  with `amail rules apply --rule NAME` (after `--dry-run`).
- amail keeps rules to 80 conditions; the 81st goes into a numbered
  sibling (`services2`).
- `remove-condition` rebuilds the rule, which moves it to the end of the
  rule list. Rule edits are refused for ~2 minutes after Mail starts.

## Conventions for the rule set

1. **One rule per destination folder**, named after the folder in lower
   case (`services` → Services), plus numbered siblings when full. All
   "any", all `from ends-with DOMAIN`, move only.
2. **One home per sender.** A domain appears in exactly one rule. `rules
   audit` reports conflicts (same condition, different folders) and
   overlaps (a broader condition elsewhere catches it).
3. **Never route a shared platform domain** (gmail.com, icloud.com,
   outlook.com, yahoo.com, comcast.net, substack.com, ccsend.com,
   mailchimp, sendgrid, github.com notifications for several projects):
   use the full sender address (`--qualifier equals`), or a subject
   condition in its own "all" rule.
4. **Specific before general.** If a rule matches one address on a domain
   that another rule routes as a whole, put it earlier and give it
   `--stop`.
5. **No dead weight.** Drop conditions `rules audit --usage` reports as
   unused (nothing in the source or destination) only after showing the
   user the list; some senders are seasonal.
6. Folders hold one kind of mail (Services, Bands, Politics, Travel ...).
   Personal correspondents stay in INBOX: no rules for people the user
   replies to, unless asked.

## Process

1. **Evidence.**
   ```
   amail rules audit --usage
   amail stats senders --mailbox INBOX --by base --top 150
   amail stats senders --mailbox FOLDER --by base --top 100   # each destination folder
   ```
   A folder's sender stats show what the folder really holds. INBOX groups
   with `rules: []`, many messages and `replied: 0` are routing candidates.

2. **Draft the rule set as a table** for the user: folder, rule name(s),
   domains (count of messages each matches), and what changes from the
   current rules (added, moved between folders, dropped). Include audit
   errors and warnings and how the draft resolves them.

3. **Build new rules disabled**, after the user approves the table. Use
   new names (e.g. `services-v2`) so nothing existing changes:
   ```
   amail rules create --name services-v2 --disabled --move Services --expression first-domain.com
   amail rules add-condition --rule services-v2 --expression next-domain.com --overflow
   ```
   The `create` output lists conditions; show the user the final rules
   with `amail rules show NAME`.

4. **Dry-run** each new rule against INBOX and against the folder it
   files to (it should match most of what's there):
   ```
   amail rules apply --rule services-v2 --mailbox INBOX --dry-run --show 20
   amail rules apply --rule services-v2 --mailbox Services --dry-run --show 5
   ```
   Report matched counts and a sample. Look for messages from people the
   user replies to; they mean a condition is too broad.

5. **Switch over**, only on the user's yes, in this order: enable the new
   rules, then disable (not delete) the old ones. Keep the old rules
   disabled until the user confirms new mail is filing correctly, then
   delete them with `amail rules delete` (it prints the full rule, so keep
   that output).

6. **File the backlog** with `amail rules apply --rule NAME --mailbox
   INBOX`, after a dry run and the user's yes, one rule at a time.

7. **Re-audit**: `amail rules audit` should report no errors.
