# API fields

The fields an app reads to show Cards, held calls and activity in KIFF's own words.
For developers building an app on the KIFF API.
Show these fields as given rather than writing your own text; the API calls a Card a **mandate**.

## Cards

`GET /v1/me/mandates?include=use` lists the Cards with their `limits`;
`GET /v1/me/mandates/{id}/statement` returns one Card's statement. Each
limit, in the current window, has:

- `limit`, `used`, `remaining` (extra room included) and `window_started`;
- `window_end`, for a day's limit only;
- `quantity` (`"sum(amount_cents)"`) and `quantity_of: {kind, parameter}`;
- for a summed limit, `unit` and `scale`: `20000`, `EUR`, `2` reads €200.00.

`GET /v1/me/agents/{agent}/card-lines?include=use` says what an agent may do
by all its Cards in force: `category_lines`, each with its `group`,
`group_words` and `words`, and those Cards' `limits`. In the reader's
language, and only where they're so:

- `asks_none`: nothing it does asks its person first. Where KIFF's own stop
  for an agent that loops would ask, the sentence says so;
- `only_reads`: in its apps it only reads, whatever asks;
- `left_words` on a limit: "14 of 20 left today". A limit with none has no one
  rest to show: one for each item, one that couldn't be read, or KIFF's own.
- `of_words` on a limit: of what it is, the Card's own line for it as it
  stands among `category_lines`.

`unread` in place of the lines is why there are none, and never that nothing
asks; `unread_words` says it in a sentence.

When reissuing with `POST /v1/me/mandates`, send each grant's
`resources` as it stands: leaving it out removes the limit. `title` is
the Card's name (60 characters at most); `PUT /v1/me/mandates/{id}/title`
renames it.

Each Card also has `revision`, its latest revision number, and two
answers KIFF decides so no client decides them for itself: `active`
(the Card takes calls now) and `changeable` (a change can still be made:
not revoked by now, not archived, not ended; a Card that starts later is
changeable before it starts). Send `expected_revision` with
`POST /v1/me/mandates` to change a Card only as you read it: `0` for a
new Card, else the `revision` you read. If the Card moved on, or is no
longer changeable, nothing is issued and KIFF answers `412`. With `code`
`card_revised`, read the Card again and make the change from its current
terms; with `card_not_changeable`, no change can be made to it, so issue
a new Card instead. A change made this way keeps the Card's start when it
leaves `valid_from` out, and a revoke set for later. A change neither sets
nor clears a revoke: revoking is its own route.

`draft_id` names the [agent draft](/docs/reference-agent-drafts) whose
confirmation or trial issued the Card's current terms, to group Cards by
draft; a Card last issued directly has none.

## The Card grammar

`GET /v1/contract/card-grammar` returns what a Card may say, the same for
every caller: the quantity forms (`count`, `sum`), the windows a total
resets over (`calendar_day`, `rolling_1h`, `rolling_24h`, `rolling_7d`,
`lifetime`), what a total measures, what a call past a total does
(`on_exceed`: `owner` holds it for the owner, `refuse` refuses it), KIFF's
own safety ceiling (`guard`) and every bound a Card is held to (`bounds`,
such as `opens_max` and `hold_expiry_max_seconds`). A length bound's key
says its unit: `title_max_characters` counts characters, while
`resource_value_max_bytes` and `opening_value_max_bytes` count UTF-8 bytes
(an "é" is two). A count of 0 asks every call only on the `on_exceed` that
`zero_count_asks_every_call_on` names; under any other it refuses every
call. It carries ids and numbers only: read a window's name from the
Card's lines, never from its id.
`KIFF-Grammar-SHA256` (also the `ETag`) is the SHA-256 of the body's
RFC 8785 form, so a client that keeps a copy sees when it changes. KIFF
refuses a Card outside it whatever a client draws.

## Held calls

`GET /v1/me/card-exceptions` lists an account's held calls, or with
`status` those of one state. `status=expired&since=<RFC 3339 time>` lists
only the ones whose wait ended, unanswered, from that time on.

It and `/{id}` describe a held call:

- `summary`: the name its person signed the tool by, else the tool's
  title ("Refund a payment");
- `amount` (`{minor, unit, scale}`) and `amount_text` ("$45");
- `moves`, on a call of class money only: what it moves, as KIFF read it. `{read: true, minor, currency, scale, text}` when KIFF read the call's amount in a currency (`currency` is the ISO 4217 code, `text` is `amount_text`), or `{read: false}` when it couldn't, so an app shows no amount for it. It never comes from the agent's words. Absent for any other call;
- `reason_text`: why it's held ("$45 is over the $40 limit for one call");
- `details`: every argument written out in full, never shortened: a plain value on its line (`charge: ch_1`), a list's items (`1`, `2`, ...) and an object's fields below its name, two spaces deeper each level, keys sorted. A line break in a value is a space. A held browser call's steps are listed one by one;
- `mail`: a held mail send in its parts, from the call's own arguments, so the card shows the message as it will leave:
  `to`, and when the call has them `cc`, `bcc`, `from` and `subject` (one line); `body` (its line breaks kept; any disclosure line is part of it); `format` (`text`, or `html`, shown as written and never rendered); `attachments` (each file's fields as the call writes them: `name`, `s3key`, and `mimetype` and `size` when given; `name` is the call's own label for the file and is never read from the file, and `s3key` is the file the mail app attaches, so show both and label the name as the agent's); and the flags `signature` (the mailbox's signature is added below), `reply` (it answers a thread) and `draft` (it saves a draft and sends nothing). Addresses read as the string the mail app gets, with a look-alike letter escaped (`\u0435`). `mail` is there only when all of the call can be drawn: a mail tool KIFF knows, a To, every argument it doesn't name absent or null, the ones that change nothing at their usual value (`user_id: "me"`, `save_to_sent_items: true`), and each file with a name, a reference and no other field. Otherwise show `details` and `reason_text`;
- `expires_at`, `answer_url` and `owner_answer`;
- `taf_about` and `taf_reason`: the agent's own words. Label them as the
  agent's, never in place of KIFF's text;
- `kind`: `hold`, or `card_unit` for calls refused because the Card has
  no limit in their unit. A `card_unit` can't be approved once: change
  the Card or dismiss it.
- `askable`: whether a computer may ask the person's phone to approve
  the call once (`POST /v1/me/asks`), by the rule the ask is held to.
  Show "Ask your phone" from it alone. When it's `false`,
  `askable_reason` says why: `not_held`, `expired`,
  `not_approvable_once`, `install` (a held version of an agent, and the
  phone doesn't show one a computer asks for yet: it's answered there, in
  Needs you), `phone_only` (a purchase or a sealed fill, answered on the
  phone) or `unchecked`.
- `allowable`: whether the call offers "Allow this from now on", a
  lasting change to its Card. It's `true` only when KIFF can draft that
  change: each breach is a per-call amount passed, a total reached or a
  value outside the Card's scope, on an active Card the agent alone holds.
  `allow-draft` drafts by the same rule. Show "Allow this from now on"
  from it alone.
  When it's `false`, `allowable_reason` says why: `not_held`, `unit`,
  `install`, `no_breach`, `not_liftable` (no Card change lets it go on
  its own), `asks_each_time` (the call asks
  its owner whatever its Cards count), `phone_only` (a purchase or a sealed
  fill) or `unchecked`.

## Activity

In `GET /v1/me/activity`, each call has `name`, `kind` (`done`,
`approved`, `not_done`, `sending`, `unknown`, `held` or `refused`),
`detail` and `amount_text`. `tool_outcome` is what the tool reported;
with `refused_by: "connection"`, nothing reached the tool, but for the
code `site_refused`: a site turned the browser away, and got the page's
address at most. With `status:
"held_for_person"` (code `held_send`), the connection held the call's send
and handed it to the person, who sends it from its view exactly as held, or
not: its `kind` is `held`, and it still counts. Once planque says how the
hand ended, `tool_outcome.ended` is `sent` (its `kind` is then `done`),
`declined` or `expired` (its `kind` is then `not_done`, and the Card gives
its room back); it's absent while the hand waits. Show `detail`.
`tool_outcome.counted` is `false` when the tool refused the call (or it was
never sent) and the Card gave its room back, so the call does not count
toward the day's limit. It is absent for every other call and when KIFF
can't say: treat absent as "counts".

## Allow this from now on

`POST /v1/me/card-exceptions/{id}/allow-draft` with `{}` drafts the
narrowest Card change that would have let a held call through, with
`before` and `after` for each change. Nothing changes until the owner
confirms the [draft](/docs/reference-agent-drafts). It answers
`{"none": ...}` when nothing narrow fits. A confirm can also answer the
held call; see
[One fingerprint for an install](/docs/reference-agent-drafts#one-fingerprint-for-an-install).
