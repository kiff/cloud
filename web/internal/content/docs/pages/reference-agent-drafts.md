# Agent drafts

A draft is a new agent and its [Cards](/docs/kiff-cards), submitted for a person to confirm.
For runtimes that start agents and must not hold a key that issues Cards.
Submit the draft, have a person confirm it, then claim the agent's key; nothing is granted before that.

## Submit, confirm, claim

1. **Submit.** `POST /v1/me/agent-drafts` with `{"agent_id", "label",
   "cards": [...]}`. Any credential on the account can submit. The
   answer carries the draft's `version` and a `claim_secret`, shown once.
2. **Confirm.** A person who may issue Cards and mint keys confirms the
   version they saw: `POST /v1/me/agent-drafts/{id}/confirm` with
   `{"version"}`. This issues the Cards.
3. **Claim.** `POST /v1/agent-drafts/{id}/claim` with
   `Authorization: Bearer <claim_secret>`. KIFF returns the agent's
   gateway key once.

A draft expires after 24 hours. `DELETE /v1/me/agent-drafts/{id}`
discards one not yet claimed and revokes any Cards it issued.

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

## One signature for tools and Cards

A phone can connect the account's own tools and put a draft's Cards in
force with one signature: `POST /v1/connections/batch` with
`{connections, draft, notice}`, signed over the whole body.

- `draft` is the body `POST /v1/me/agent-drafts` takes. Word it first
  with `POST /v1/connections/batch/preview` and send its
  `contract_digest` and `openings_digest`.
- `connections` may be `[]` when every tool is already there.
- `notice` is optional: `{v, digest}`, the version of a notice the person
  read with the Cards and the sha256 of its words as shown, in lowercase
  hex. KIFF keeps it on the draft and serves it on the draft's read.
  Each Card the draft issues names the draft (`draft_id`).

The tools are connected first. KIFF then submits the draft from the
signed bytes themselves, as the key that signed them would submit it:
the approval key's signature confirms it at once, and the device key's
alone gives no agent a key and widens no Card. A signature made inside
an approval window doesn't submit a draft.

The answer is the batch's (`connected`, `already`, `replaced`) with
`draft`, KIFF's answer to the submit. If the draft is refused, the
answer has its status and the tools stay connected. Sign the batch
again: KIFF finds the tools `already` there and submits the draft.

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

A draft may also carry `lines` at the top level of its body, next to
`cards`: what its owner reads, by category. Each line has a `group`
(`goes_ahead`, `asks_first`, `hands_to_you` or `cant`), a `category`
(`read`, `search`, `change`, `send`, `identity`, `data_out`, `money`,
`closed` or `unclear`), its `words` (one line of up to 300 characters),
and for a replying door's line, the `door` it's for. There are at most 30;
any other shape is refused with `400`.
They're part of the draft's version, so what the person confirms is what
they read, and the draft answers them back. They never change what a Card
enforces. KIFF checks one thing: every category its Cards open, by the
class KIFF enforces for each tool, is drawn as one the agent may do. A tool
KIFF has no class for counts as `unclear`, and one whose calls hand out
access (`gate_why` `access`) as `data_out`; where only some calls do, the
others count in the tool's own category too. A line puts any category under
`asks_first` or `hands_to_you` only where the Cards stop every call of it
before it runs: KIFF asks its owner each call or doesn't open it, or the
Card allows none a day. `identity` under `hands_to_you` is the one
exception, since the person does it themselves. A draft whose lines leave a category out, put it
under `cant`, or promise an ask KIFF won't make is refused with
`422 lines_understate`. If the account's tools can't be read to check
that, it's refused with `503`. A draft with no lines is drawn from its
Cards as before.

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
