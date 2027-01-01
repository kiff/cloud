# Agent drafts

A draft is a new agent and its [Cards](/docs/kiff-cards), submitted for a person to confirm.
For runtimes that start agents and must not hold a key that issues Cards.
Submit the draft, have a person confirm it, then claim the agent's key; nothing is granted before that.

## Submit, confirm, claim

1. **Submit.** `POST /v1/me/agent-drafts` with `{"agent_id", "label",
   "cards": [...]}`. Any credential on the account can submit. The
   answer carries the draft's `version` and a `claim_secret`, shown once.
   `label` is the agent's name as its person reads it, at the head of the card
   they approve. A new agent's draft needs one; where KIFF keeps a name for
   the agent already, that one stands.
2. **Confirm.** A person who may issue Cards and mint keys confirms the
   version they saw: `POST /v1/me/agent-drafts/{id}/confirm` with
   `{"version"}`. This issues the Cards.
3. **Claim.** `POST /v1/agent-drafts/{id}/claim` with
   `Authorization: Bearer <claim_secret>`. KIFF returns the agent's
   gateway key once.

A draft expires after 24 hours. `DELETE /v1/me/agent-drafts/{id}`
discards one not yet claimed and revokes any Cards it issued.
Setup's own key can take back a draft it submitted, for as long as
nobody has confirmed it: `204`, and `404` for any draft it didn't submit.
Once a confirmation has started, or its approval is signed and on its
way, it's `409`: a yes wins.

## Coach on a computer that can't approve

A view-only session (a computer whose key can't sign approvals) may
submit one draft only: Setup's `no_tools` draft, while Setup has never
held a key, signed with its device key. Any other draft from it answers
`403 view_only`. Its answer never carries `claim_secret`. It carries
`sealed_claim` instead: the claim secret sealed to tafs cloud, which
alone can open it and claim the key.

- **Seal:** HPKE (RFC 9180), base mode, with a fresh ephemeral key for
  each seal. KEM DHKEM(X25519, HKDF-SHA256), KDF HKDF-SHA256, AEAD
  AES-256-GCM. `info` is `kiff/sealed-claim/v1 ` followed by the key id.
- **Wire:** `<kid>.<b64>`, where `b64` is base64url without padding of
  `enc` (32 bytes) followed by the ciphertext.
- **Plaintext:** JSON `{"v": 1, "kid", "tenant_id", "draft_id",
  "agent_id", "claim_secret", "expires_at"}`. `agent_id` is Setup's.
  `expires_at` is RFC 3339 UTC and is the draft's own expiry. The opener
  refuses a blob for another account, draft or agent, a blob past its
  expiry, or one under another key id.

## One fingerprint for an install

When a held call installs the version this draft describes
(`version_install`), a phone can answer both with one signature: add
`"hold": {"id", "accounting_version"}` to the confirm, signed with its
approval key ([Device signatures](/docs/reference-device-signatures)).
The answer's `hold.status` is `approved` when the call was approved;
any other status means answer the hold the usual way.

When another service puts the version at work, a phone can sign that
service's request and this confirm together. Add `"after_with": true` to the
confirm: it then counts only after KIFF has checked the other request for
that service, in the same session. Send the other request first.

- `403 signed_together_required`: the confirm was signed alone.
- `409 other_request_first`: KIFF hasn't checked the other request, or it was
  refused. Nothing was confirmed. Sign the two again.
- `503 signature_check_unavailable`: KIFF couldn't look. Sign the two again.

`after_with` goes with a plain confirm. With `"as": "trial"` or a `hold` it's
a `400`.

## From rules, in place of Cards

A draft, or a preview, can take `rules`: what the person agreed, one rule
for each tool. KIFF writes the Cards. Send `rules` and `actions`, and no
`cards`:

```json
{"agent_id": "refunds", "label": "Refunds",
 "rules": [
   {"tool": "refund_charge", "each_call": "runs", "limits": [
     {"of": "sum(amount)", "most": 5000,  "currency": "EUR", "window": "each",         "past": "asks"},
     {"of": "sum(amount)", "most": 20000, "currency": "EUR", "window": "calendar_day", "past": "refused"}]},
   {"tool": "read_charge", "each_call": "runs"}],
 "actions": [
   {"tool": "refund_charge", "action": "refund_charge_k3f9"},
   {"tool": "read_charge",   "action": "read_charge_k3f9"}]}
```

- **A rule:** `each_call` is `runs` or `asks`. A limit counts `count` or
  `sum(<argument>)`, over `each` call or one of the Card's windows, and past
  it a call `asks` or is `refused`. `per` counts apart for each value of an
  argument. `wait` is how long a question waits (`2h`). Leave out what the
  person didn't say.
- **One total over several tools** is said once, on one of their rules: `with`
  names the other rules' tools it counts, each with its `on` where two
  connections have it (`"with": [{"tool": "send_invoice"}]`). It's one count,
  on one Card, and each tool's own limits stay its own. A tool in `with` needs
  a rule, the amount under the same name and in the same known currency, and
  can't be one that buys. A figure for `each` call and a total `per` item have
  no `with`. A tool taken out leaves what it spent in the count.
- **`actions`** says which of the account's tools each rule is for. With
  the same tool on two connections, `on` names one. A limit over a time
  that would cover both is refused, since it would count on each apart.
- **A tool that pays a shop's checkout** (`browse_pay`) has a `purchase` in
  its rule, and no other tool does: `{"currency": "EUR", "ways":
  ["card_on_page"], "categories": [...]}`, the ways to pay in the person's
  order and the kinds of shop, 1 to 20 of the 42 that KIFF has, by the card
  issuer's codes; a kind it hasn't is refused, and the answer's `can` lists
  them all. Its limits are `sum(total)` over `each`,
  `calendar_day`, `rolling_7d` or `rolling_30d`, and `count` over
  `calendar_day` or `rolling_1h`. One Card
  buys for an agent. **Every purchase asks,** whatever `each_call` says, and
  one past a figure on the Card is refused. So a figure past which the person
  wants to be asked isn't on the Card, and `holds` leaves it out. A Card whose
  purchase rule buys any of it without asking (`within_limits`, or
  `asks_above` with `alone_up_to`) is refused by name, but on the accounts
  KIFF pays what a Card decides for, test accounts alone today. There, the
  first purchase at a shop its owner hasn't bought from still asks, and so
  does one past KIFF's own stop for the day; both are on the line they sign.
  They're emailed each purchase it makes, and have it ask every time with
  `POST /v1/me/mandates/{id}/buying/stop`, which needs no signature. Signing
  the Card again lets it buy by itself again.
- **The rules are the whole of what the agent may do.** A Card whose terms
  stand isn't written or signed again, a changed figure keeps what it has
  counted, and a Card no rule needs ends with the yes (`retires`).
- **What the person said themselves stays:** what they signed that a tool
  does, and the room they gave a total. A Card written before with several
  limits of one tool is changed where it is, and a total of it that takes
  another answer goes to a Card of its own.
- **What was counted already stays counted.** A total begins with the calls
  its tools have had inside its window, also where a change counts tools
  together, takes them apart, or goes back to an older version. Its line has
  another under it: "Already counted: 6 of 3, so the next call is refused".
  A call whose amount KIFF doesn't know isn't in a sum, and the line says so.
  A limit for each item can't take its count to another Card, so a change
  that would need it is refused, by name.
- **A Card of the platform's own tools stands,** as the one an email door
  sends by. The person signs it on its own, so no rule is about it, and
  `holds` doesn't list it.
- **A rule KIFF can't hold** answers `422 rules_not_held`, with every one in
  `problems`: its `tool`, its `field`, `why`, and what KIFF `can` hold.
  `409 nothing_to_sign` means these rules are in force already, and
  `409 card_not_a_rule` that one of the agent's Cards says something no rule
  does, so it isn't written over.

The answer has the `rules`, their `rules_digest`, and `holds`: for each tool
of the agent, what its Cards do once the draft is confirmed, those that stand
included. `each_call` is `runs`, `asks`, `some` (KIFF asks about some of its
calls) or `refused`. `limits` are the figures, each with the
`wait_seconds` of its own questions where past it a call asks. One that
counts several tools is on each of them, and `with` lists the others by their
`action`: say it as one figure in all, never as that tool's own. The tool's
`wait_seconds` is the shortest, and `opens` and `ceiling` what KIFF added.
On the tool that pays, `purchase` and `deliver_to` are what the Card says. `holds` is read
from the Cards, never from the rules, so compare the two before you take a
yes. When it isn't there, KIFF couldn't say it: don't take one.

**A tool that asks though its rule says it runs** is in `asks_anyway`, on the
answer to whoever sends the rules: its `tool`, `on` and `action`, and `why`
KIFF asks before every call: `lets_somebody_in` (each answer carries what lets
whoever holds it in), `not_known` (KIFF doesn't know what it does),
`no_currency` (it's about money, and says no amount in a currency KIFF
knows), `moves_money`, `cant_be_undone` or `reaches_anyone` (nothing binds who
it reaches, and its rule refuses past a figure: it asks each time, and the
figure still stops it). A purchase that asks each time
though its rule says it runs is there too: `buys` (it goes by itself inside a
total over a time, past which it asks, and up to a figure for each where the
person gives one),
`refused_past` (a total or a count past which it's refused, and with one each
purchase asks) or `not_paid_alone` (KIFF pays no purchase on this account that
its owner didn't approve). `needs` is what would let it run by
itself, inside it: a `total` of its amount over a time, a `count` of its
calls over a time, or `count_alone`: such a count and no other figure, so
don't ask again for one that was given; for a purchase, `each` is a lower
figure for one purchase, where the one given is more than the total or more
than what's never to be paid. Empty, no figure does: ask the person for none.
For `not_known`, their saying what the tool does may.

**A figure that no Card holds** is in `on_no_card`, on the same answer: the
`tool`, `on` and `action`, and its `limits`, each as the rule said it. Past each it
asks, and every call of that tool asks before that, whether its rule says so or
KIFF does. Tell whoever gave one that it isn't on the Card. A figure past which a
call is refused still holds, and stays.

**What was the assistant's idea is said by the person's side.** A draft an
agent submits answers `missing: ["suggested"]`, and isn't confirmed or tried
before that's said. On the person's own session,
`POST /v1/me/agent-drafts/{id}/complete` takes `{version, suggested}`:
`suggested` lists each `tool` (with its `on`), or one `limit` of its rule by
its place, that they didn't ask for themselves. An empty list says nothing
was. It's said once, and answers the draft at a new version, whose lines and
`holds` are marked `suggested`. With
`kinds: true`, on a rule that buys, it says that the kinds of shop were the
assistant's pick, and the draft's lines say so. With `for: {tool, on}`, on a
tool's own mark, it names the rule that tool was chosen for: the look that finds
a payment, for the refund they asked for. Its line then says "Needed for what you
asked" where KIFF's own lines say that it only looks, and the tool it's for is on
the draft's Card and wasn't the assistant's idea. Anything else stays a
suggestion, and `holds` marks both. An agent's key can't call it, and a
`suggested` it sends in a draft is dropped. Someone who may confirm sends
`suggested` with the draft itself. A mark that none of the draft's Cards
holds is refused, `422 suggested_not_held`, and named in `unheld`: a limit
that asks, on a tool whose every call asks already, is on no Card. Say the
others again without it.

**The language it's read in** may be said there too, in `chat_lang`: the one the
person was answered in as the draft was made (`fr`, `pt-BR`). They then read the
draft's lines, and the Card's once it's in force, in that language on any device.
Anybody else on the account, and any key, reads them by their own
`Accept-Language`, as everybody does where none is said. It isn't in the
`version`: what's signed is each line's facts, and never its sentence. It's said
once: a draft that has one says `chat_lang_kept` `true`. One that needs nothing
else said, a taf with no app or a change that came with its marks, takes it by
`/complete` alone, with `suggested` `[]`, at the same `version`.

**What the taf is for** may be said with the draft, in `job`: one plain line of
at most 140 characters, in the owner's words. It's part of the `version`, so the
owner signs it, and it's answered as `job` and quoted in `card_title`. It's on no
Card, and no call is judged by it. A quotation mark, a second line, a link, an
address or a phone number is refused, `400`; an apostrophe inside a word isn't.
A later draft that says no `job` leaves the one last signed. A call that waits
for its owner has it too, as `job`: show it once the app is open, and put it in no
push.

**Where a purchase goes is said there too.** A draft that buys answers
`missing: ["suggested", "deliver_to"]`, and `/complete` takes `deliver_to`, one
address (`name`, `line1`, `line2`, `postal_code`, `city`, `region`,
`country`), in full on the line the person signs. Once signed, it stays on
the Card until another is said. When the person says another in a chat, the
agent sends `"delivers": true` beside the rules: that they said where, and
never where. The Card that buys is then drafted with no address, `missing`
names `deliver_to`, and the one in force stands until the yes. If `/complete`
gives the address signed already and nothing else changes, it answers
`409 nothing_to_sign`: discard the draft. An agent's key can't send the
address, and reads
"the address you saved" in its place, in a draft and in another agent's Card. A
Card's `buyer` and `invoice` read "the details you saved" there.

**When its taf works is said there too,** in `starts`, and it's part of the
`version`: the owner signs it. It's one of `once`, a day and an hour on the
zone's own clock (`2027-01-14T09:00`), `cron`, five fields, both with
`time_zone`; or `none`, `true`, for one that something else starts. Beside `cron`,
or alone, `at_setup: {on}` says that it works as soon as it's set up, and on
what, in one plain line held to what a `job` may hold. `suggested`, `true`, on the
hours or on `at_setup`, marks the assistant's idea. The draft's `category_lines`
then say it, last under `goes_ahead` with the `category` `starts`: "Weekdays at
09:00 · Paris time". A timetable that no sentence says whole says its next three
times. KIFF keeps no timetable, starts nothing and judges no call by it: `starts`
is read back with `checked_by: "runtime"`, and whoever runs the taf makes none
with other hours than the signed ones. An hour that never comes, or that can't be
read, is refused, `400 starts_unread`. Nobody has to say it: a draft without it is
confirmed as before, and its card says nothing of hours. A draft with no rules
takes `/complete` for `starts` alone, once, with `suggested` empty.

**A phone is asked only for a complete draft.** An ask for the confirm of one
that still has something `missing` answers `400 not_askable`, with the `code`
`draft_incomplete` and `words` to show whoever asked.

**So is where the person is.** `/complete` takes `time_zone`, an IANA name such
as `Europe/Paris`, and so does a body with `rules` on their own session. A new
Card counts its day there. Left out, it's the account's time zone, and UTC where
the account has none. A line with a limit for a calendar day says which: "3 calls
a day, Paris time". A Card in force keeps its own time zone whatever is said, and
a new Card of the same agent takes that one. An agent's key can't send it: in a
draft it's dropped. A name KIFF doesn't know is refused, `400 time_zone_unread`.

`rules_digest` is SHA-256 over `kiff.rules.v1`, a line break, and the rules
as canonical JSON (RFC 8785): sorted by `tool`, then `on`; each rule's
limits by `of`, `per`, `window`, `past`, `most`, `with`, and a `with` by
`tool`, then `on`; a currency in capitals; a
purchase's `categories` sorted, its `ways` in the person's order; a field
with no answer left out. It's in the version the person confirms.

## What the owner reads

Each Card in a draft has `lines` in the owner's words, such as "Refund a
payment: up to $40 each". `POST /v1/me/agent-drafts/preview` takes a
submit body and returns how it would read, storing nothing.

A preview also answers `contract_digest`, the tool contract its Cards were
worded over. A draft submitted with it is taken only while that contract
is still in force. If the account's tools changed in between, it's refused
(`409 contract_changed`), so what the person read is what KIFF checks.

A preview also answers `openings_digest`: the openings KIFF filled into the
Cards' grants (each filled grant's Card, action, and each opening's class,
argument and value, in the body's order), hashed. Nothing filled has a
digest too. A submit that confirms (from a person who may confirm it)
carries it at the top level of its body, next to `cards`. KIFF fills the
openings again and takes the draft only if they're the same. Otherwise,
or if the digest is missing while KIFF would fill something, it refuses
with `409 read_again`, and the person reads the Cards again. A draft an
agent submits needs no digest: the person reads its openings in the draft
before they confirm it.

Where an agent has the same tool of one app on two accounts, each is
titled with its account on the draft ("List charges · Demo Shop"). The
`version` holds those names, a call that waits is shown by them, and the
agent is told which tool is which by them. Two that would still read the
same are refused with `422`, naming them: give each tool a title that
says whose it is.

A draft's read carries `category_lines`: what its owner reads, by
category, drawn by KIFF from the draft's Cards in the reader's language
(`Accept-Language`). Each line has a `group` (`goes_ahead`, `asks_first`,
`hands_to_you` or `cant`), a `category` (`read`, `search`, `change`,
`send`, `identity`, `data_out`, `money`, `limit`, `closed`, `unclear`,
`starts` or `hands_to`), its
`words`, and for a replying door's line, the `door` it's for. Its `words`
name the apps it's about, listed in `apps`, where KIFF knows the name of
each. A change that takes something away is a line of its own, with `act`
`delete`. Apps whose tools the Cards treat differently are told apart, and
where one app's own tools differ, each tool has its line. A `data_out`
line is about the few calls of a tool that would let something or
somebody out, and names their app alone, since the tool has a line of its
own. Where they're refused there's none: the last line, `closed`, says that
of everything not listed. A tool with no other calls is always named. A line that stands under Details on the card
before a yes has `folded` `true`: only the step KIFF can't tell where it
isn't done; a line on money, a change, a send, a share or what's closed
never has it. An app that doesn't know `folded` shows the line, so no line
is ever hidden by an app that's older than the field. A line that goes ahead
up to its figure and asks past it ("up to €20.00 each; more asks you first")
has `asks_past` `true`, so an app that lists what asks can list it too. The `closed` line
says "anything" only for a new taf whose every line reads or searches and
that hands nothing on, and "anything else" everywhere else. KIFF draws
each category the Cards open in the one group they make true, from the
class it enforces for each tool and its own gate, read beside the
agent's other Cards and the Cards in force, so no line says more or less
than the Cards. Each limit a Card holds is a line too, `limit`, in the
Card's own words: a cap on a call, a total, a count, what a tool is kept
to, an opening for one value alone, a purchase's rule with where it
delivers, how long a question waits, KIFF's own stop. A tool's limit stands in the
group of the tool's calls, a total with the calls it counts (`goes_ahead`
where any of them does), and what's said of the whole Card in the group its
calls go to past it. Where each tool of the `money` line that goes ahead has
a limit there that says how much money, by its name, that line isn't shown.
`terms` says which of them each Card's
person must have read: by the Card's `id`, the `words` of each of its
terms, as drawn (two Cards that say the same share one line, and each
lists it). Hold every one of them as drawn before you take a yes. A Card
that isn't listed couldn't be put into words: don't sign it. A door's line comes from the submit's `doors`: each of
the taf's doors that replies, with its `id` and `replies` (`auto`
or `ask`). The lines are part of the draft's version, so what the person
confirms is what they read. A `lines` field in a submit is accepted and
never read: KIFF draws the lines itself. A draft whose Cards let a tool
KIFF can't class run with no Card holding it is refused with `422`
`unclear_unheld`: no line could say what it does, so it goes on a Card
that holds it, or off. When the account's tools can't be read, the draft
carries no `category_lines` rather than guessed ones, and isn't refused.

A change to an agent that's at work says all that the yes changes, in the
same list. First, `more`: what it lets the agent do beyond before, each
entry of `widens` in the same words ("Lets refund charge go by itself,
where each over €80 asked you first: €200 in total a day"), also where no
Card is written and a limit only ends. That line is about the calls that
asked until now, each of them, some, or those past a limit, and never
about one that went ahead already. Then `changed`, a figure as it
stands and as it would, which is that entry's line where a limit is
raised; `no_longer`, what goes, a call that asked and is refused now
among it; and, after the Cards' own lines,
`as_before`, what stays. Draw a category you don't know by its `group` and
`words`. Where any of it can't be read, the change isn't served.

A draft with `connections` has a line for each, first, under
`goes_ahead` with the `category` `connection`: the app, the account it's
signed in as (or that the app doesn't say which), and what the agent gets
to use there, each tool by its title, or by what it does where it
has none. A title is the app's own, so a tool KIFF says does more than
read has what it does beside it: "Tidy up (Delete something)". An app that doesn't know that category still shows the
line. The draft's version holds each connection, so what the person reads
is what they sign. A preview takes `connections` too and shows the same
lines. A draft with `connections` that KIFF has no lines for is refused
with `409`: nobody could read what they'd approve.

A draft never counts an action that changes something over its whole life
across every item: `count`, `lifetime`, with no `per`. Signed that way, "one
reply per ticket, ever" would stop the agent after its first ticket. It's
refused with the total to draft instead: `count` `per` the action's
resource argument, beside the day's total. If the action names no single
item, the limit belongs in the agent's instructions. A lifetime budget (a
sum), a count per item, and a read's lifetime count are drafted as asked.

## Changing an agent's Cards

A draft for an agent that already holds Cards is a revision
(`"revision": true`): a Card with an id the agent holds gets its next
revision and keeps its usage. A `409` with `"reason": "card_revised"`
means the Card changed since the draft was made: draft it again. To go
back to earlier terms, use `POST /v1/me/agent-drafts/restore`.

## Testing a version

To test a revision before installing it, confirm with
`{"version", "as": "trial"}`. KIFF issues **test Cards** with their own
counters; the live Cards stay. Only gateway calls with the header
`KIFF-Trial: <draft id>` use them. Confirm with `{"version"}` to install
it, or `DELETE /v1/me/agent-drafts/{id}/trial` to end the test. Read the
results with `GET /v1/me/agent-drafts/{id}/trial`.
