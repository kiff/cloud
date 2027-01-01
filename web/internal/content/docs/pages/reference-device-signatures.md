# Device signatures

How a phone or computer signs its answers to [held calls](/docs/approvals) with a key only that device can use.
For developers of an app that answers held calls or issues Cards.
Bind a P-256 key at sign-in, then sign each answer and grant; a stolen sign-in token then approves nothing.

The key lives in the device's secure hardware (Secure Enclave, Android
Keystore, a Windows TPM). A device signed in without a key can read held
calls but not answer them (`device_required`). In the tafs app, see
[Approving on your phone](/docs/tafs-approving-on-your-phone).

## 1. Binding the key at sign-in

Start the device sign-in (`POST /v1/auth/device/start`) with
`public_key` (P-256, base64 SPKI DER), `device_name` and `platform`
(`ios`, `ipados`, `macos`, `android`, `windows` or `linux`), and optionally
`kind` (`iphone`, `ipad`, `android_phone`, `android_tablet` or `other`).
Approving the sign-in in the browser binds the key to that session.

## 2. Signing an answer

Approve once, reject and change Card need
`"signature": {"signed_at", "value"}` in the body. `value` is a base64
DER ECDSA P-256 signature over the SHA-256 of these lines:

```
kiff.answer.v1
<tenant_id>
<exception_id>
<answer>                approve-once, reject or change-card
<next_step>             empty unless a refusal names one
<sha256 of the note>    hex; empty when there is no note
<accounting_version>    the hold's, from GET /v1/me/card-exceptions/{id}
<signed_at>             RFC 3339, the same string as in the body
```

Refusals: `signature_required`, `signature_invalid`, and
`signed_at_out_of_range` (more than 5 minutes from KIFF's clock). The
receipt keeps the signed text and signature, so anyone can check it.

**A held call that fills a sign-in saved on the owner's phone** (one step of
its own is `{"saved": [{"ref", "part"}]}`, one or two fields, a username and
a password at most) is allowed only by `approve-once` carrying the phone's
release beside its signature: `"release": {"v": 2, "chrome_id", "op",
"origin", "read_id", "fields": [{"field_ref", "part", "seal_sha256"}],
"nonce", "exp", "sig", "seals"}`, the phone's approval key over
`tafs-chrome/release/v2`. Each seal is the value sealed to the owner's
Chrome, which alone opens it, and `seal_sha256` (SHA-256 of the seal's bytes,
base64url) is inside what the phone signs, so a seal the phone didn't make
fails. KIFF refuses an allow without one, from any client
(`release_required`, 400: also a release over 3,072 bytes, one that isn't
`v` 2, a missing field, an origin that isn't https, fields that aren't one
or two distinct parts, a seal that isn't the one its `seal_sha256` names, a
nonce under 16 bytes, an `exp` past or more than 2 minutes ahead, or a
Chrome, step, site, read or fields other than the hold's block shows), and
never lets one go by a lasting answer: `change-card` and an approver's
approve are `sealed_fill_once` (409), and "Allow this from now on" offers no
change. KIFF never writes a seal back in an answer or a log line. Refusing
it needs nothing more. A call written for the earlier sealed handle
(`"sealed": "sec_…:password"`) still waits for its owner, and is refused,
never sent. A hold whose call KIFF can't read to check is answered 503, and stays held.

`change-card` lasts when a per-action limit or resource scope was in the
way; for a reached total it adds room for this period only. A call that
hit both is held again after the first answer. A call held outside
Setup's read Card (`setup-reads-…`) is approved once or refused:
`change-card` there is `setup_reads_reserved` (403), and neither the
Card nor the hold changes.

## 3. What a phone's session may do

Read Cards and held calls, answer, revoke a Card, read receipts, list
agent drafts, and list or sign out devices. Anything else is refused
with `phone_session_forbidden`.

## 4. Signed requests

Creating an agent, issuing a Card, minting a key and giving extra room
need `KIFF-Device-Signature: t=<signed_at>,v1=<signature>` from a phone,
over the SHA-256 of:

```
kiff.request.v1
<tenant_id>
<METHOD>
<path and query, as sent>
<sha256 of the body>    hex
<signed_at>             RFC 3339, the same string as in the header
```

Refusals: `signature_required`, `signed_at_out_of_range`,
`signature_replayed`. A phone can mint only keys bound to an agent.

## 5. The approval key

An approval key needs Face ID or the passcode before it signs. Send it at
sign-in as `approval_public_key`, or register it once with
`POST /v1/me/device/approval-key`, signed by the device key. Once set,
approve once, change Card, issuing a Card, extra room, draft submit and
confirm, and resume count only with its signature
(`approval_key_required` otherwise).

## 6. The approval window

`POST /v1/me/window`, signed by the approval key, opens a window for
routine actions: a new Card, a narrower revision, and a draft's submit and
confirm. Inside it, sign with the device key as `t=…,v2=…,w=<window id>`.
The window ends after 5 minutes with no use, with no other cap: each
routine action KIFF accepts inside it, and each device-signed
`POST /v1/me/window/{id}/renew` (empty body; send it while the person uses
the app, at most every 30 seconds), moves its end to 5 minutes later. A
renewal for a window that has ended, or from another session on the device
that opened it, answers `409 window_required` and reopens nothing. An
unknown window, or another device's, answers `404 no_such_window`.
The window also ends on sign-out, a halt, a revoked device or session, and `POST /v1/me/window/{id}/close`
(the screen locked). Widening a Card, extra room, resume and sharing are
never routine (`critical_key_required`), inside a window or not.

## 7. Held-call alerts for a phone app

A signed `POST /v1/me/alert-targets` registers the app's backend, if
KIFF lists it for phone apps, as the account's alert target for
`owner_required` and `hold_answered`, and, if it asks for them, `ask_waiting`
and `ask_ended` (a computer's ask, section 9; the event carries the ask's id
and when it runs out, never its request). See [Webhooks](/docs/reference-webhooks).

## 8. Passkeys and security keys

A computer with no secure key store of its own, such as an older Mac or
Linux, approves with a **passkey**: the phone's own passkey through a QR
code, or a FIDO2 security key. It sends an assertion in place of a device
signature:

```
KIFF-Passkey-Assertion: t=<signed_at>,a=<assertion>
```

`a` is the base64url of `{"credential_id", "client_data_json",
"authenticator_data", "signature"}`. The assertion's challenge **is** the
action's digest: the base64url of the SHA-256 of the same `kiff.request.v1`
message a device key signs, with the same `signed_at`. So a passkey approves
exactly one action, as a device signature does, and each challenge is used
once.

KIFF accepts an assertion only when every check below holds:

- `clientDataJSON.type` is `webauthn.get`;
- the origin is `https://kiff.dev`, never inside another site's frame (`crossOrigin`), and `rpIdHash` is the SHA-256 of `kiff.dev`;
- the challenge equals the action's digest, byte for byte;
- the user was present and verified (the UP and UV flags);
- the signature verifies over `authenticatorData ‖ sha256(clientDataJSON)` with the passkey's registered P-256 key;
- the sign counter never goes backwards (an authenticator that keeps no counter reports 0 every time);
- the passkey is registered to this account and this person, and a computer's own passkey to this computer, never synced.

**An account's passkeys.** `POST /v1/me/passkeys` registers one, signed by
an existing approval device's approval key (never a passkey, a window or a
device key alone), by an owner or admin. `GET /v1/me/passkeys` lists them;
`DELETE /v1/me/passkeys/{id}` removes one, itself an approval. A passkey
synced to the computer's own cloud account never counts as the second
device that payments need.

**A passkey added on kiff.dev.** An owner or admin who doesn't use the tafs
app adds one on the Account page, in the browser (RP ID `kiff.dev`, origin
`https://app.kiff.dev`, user verified, ES256), within 10 minutes of signing
in. `POST /v1/me/passkeys/browser/start` starts it and says how it's
approved; `POST /v1/me/passkeys/browser` adds it, once per start:

- with one of the person's own account passkeys signing the add request
  (`KIFF-Passkey-Assertion`), when they have one;
- else, only when nobody on the account can sign (no owner or admin with an
  approval key or an account passkey), with a code sent to the account's own
  email: 10 minutes, five tries, one use. A passkey added so approves
  **nothing for 24 hours**, and any owner or admin can remove it meanwhile
  (`DELETE /v1/account/passkeys/held/{id}`), as can the link in the email
  that tells of it, once (`POST /v1/passkeys/cancel`).

A person whose only key is a phone's adds a passkey from the tafs app
(`use_phone`); where another owner or admin can sign, no code is sent
(`ask_admin`). One add a day per person and three per account. Every owner
and admin is emailed at each add. Listed passkeys carry `added_by`
(`passkey` or `email`) and, while held, `approves_from`.

**A computer's own security key.** A computer whose device key is in
software pairs (section 9) with `kind: "passkey"`, `key_store: "software"`,
its security key's `credential` and `credential_proof`. That key alone then
approves for it, with its PIN every time (UV), one request at a time.
Refusals: `passkey_required` (a device key's signature alone),
`user_verification_required` (no UV), `passkey_not_this_device` (an account
passkey), `security_key_each_request` (two requests at once, or a window),
and `security_key_only` (registering an approval key, which would be in
software too). Without a security key, it pairs to view only, or, when a
phone pairs it, to ask that phone (section 9).

## 9. Pairing a computer from a phone

A computer shows its keys, a nonce and an expiry as a QR code. The phone
sends the QR's JSON to `POST /v1/me/pairings`, signed by its approval key
(a window never covers it), and gets `201 {"pairing": {"id", "code",
"expires"}}`. Refusals carry `words` for the person: `invalid_pairing`,
`pairing_expired`, `pairing_used`, `key_registered`.

When the QR's own device key is already one of the person's devices, not
removed, the phone gets `200 {"status": "already_paired", "device": {"id",
"name"}}` instead: the computer is already connected, and nothing is
written (no device, key, name or platform comes from the QR). A removed
computer's key pairs anew. A QR whose approval key or passkey is a device's,
but whose own key isn't, still answers `key_registered`.

The computer polls `POST /v1/pair/claim` with no auth, every 3 seconds or
more, with `{"nonce", "pub", "proof"}`: `proof` is its device key's
signature over `kiff.pair.claim.v1`, the nonce and the SHA-256 of `pub`.
It answers `authorization_pending`, `slow_down`, `expired_token` or
`invalid_proof`, then, once, a session bound to the keys the phone
approved, with its `device_id`. KIFF takes the phone's yes until the code's
expiry, and the computer can claim it for a minute from that yes even when the
code has run out meanwhile, so go on asking for a few seconds past the expiry.
KIFF doesn't know a code before a phone approves it: one nobody approved goes on
answering `authorization_pending`, and the computer ends it itself. For an already-paired computer, a claim
proving its key answers `409 already_paired`, with no new session: the
computer goes on as the device it is.

**A claim whose answer was lost.** When a computer's claim was answered
but the answer never reached it, it shows a new code with the same key,
and the phone's approve answers `already_paired`. The computer's next
claim on that new code, proving the same key, then finishes the first
pairing once: `200` with the same `device_id` and a fresh session, and
the lost answer's session is revoked. This holds only within the first
pairing's code window, only once, only for the same person while
they're still an active member of the account (else `403
member_removed`), and only while the device that approved is still
theirs (else `403 approver_removed`). A computer removed in the
meantime gets no session: the claim answers `409 already_paired`, and
the next code pairs it anew. A device that was ever used got its
answer, so its claim answers `409 already_paired` and the device is left
as it is.
Past the window, the claim answers `409 already_paired` and the device
the lost claim made, never used, is removed, so the next code pairs anew.

**A computer that asks its phone.** A computer whose device key is in
software, with no security key, that a phone pairs (its approval key in
hardware, iOS, iPadOS or Android) gets `approval_mode: "phone"`. Other
computers stay `view`, and so does the browser extension. It approves
nothing itself: its own signature on an approval route answers `403
view_only`, as a view device's does, and it never takes an approval key.

`GET /v1/me` also says `can_approve` for a device's session: whether it
has what it approves with: an approval key, a passkey KIFF would take
from it now, or the device key of a phone from before approval keys. `approval_mode` says how a session approves, and stays
`passkey` where the passkey is gone. A session without `can_approve`, or
with it false, can't approve.

Any paired computer, whatever its approval mode, may ask the phone whose
approval paired it: a computer with a security key or a passkey that can't
use it right now asks too. The phone asked is the pairing's approver, when
that device is a phone of the same person, still on the account. Once it's
removed or signed out, the computer asks another phone of the same person, by
the rule for a computer that no phone paired (below), and that phone says which
computer asks. Its first yes makes it the computer's phone. A new pairing
chooses again. Where the approver's sign-in ran out by its time, the computer
stays with it and gets `403 no_phone_to_ask` with `phone_name`: its person signs
in again there. Where somebody signed that phone out, and the person has no other
that can answer, `phone_name` says which one it was, beside `go_on: add_phone`: to
sign in again there is the shorter way. A phone that was removed is never named, nor
is another person's. A computer paired by another computer, or whose person has no
phone that can answer, gets `403 no_phone_to_ask`.

**What a refusal says about going on.** To a device's session, KIFF's `403` for want of
a signature (`view_only`, `approval_key_required`, `critical_key_required`,
`signature_required`) carries `go_on`, whichever route refused:

| `go_on` | The act |
|---|---|
| `sign` | is signed by this device |
| `ask` | is asked of the person's phone: `POST /v1/me/asks` |
| `add_phone` | needs a phone that approves, and they have none this computer can ask. `403 no_phone_to_ask` carries it too |
| `not_yet` | may be asked, and the app on their phone doesn't show it yet: it's done on the phone |
| `on_phone` | is never asked for from a computer: it's done on the phone |

A device that can't approve, whose own signature was taken and whose request is still refused,
isn't told `sign` again.

An app reads `go_on` and keeps no list of its own. With no `go_on`, KIFF couldn't tell, and
the app says only that the act didn't go through. An ask can still be refused for what its
body says, `400 not_askable`.

- `POST /v1/me/asks`, signed by its device key, with `{"method", "url",
  "body"}` and an optional earlier `until`, answers `201 {"id", "status":
  "open", "expires_at", "phone_name"}`. It may ask only for the acts it would
  send itself: confirming an agent's draft, a Card and its extra room,
  approving a held call once, tafs cloud's version switch, go-live
  and trial install, and Coach's tools step: the batch that connects the
  account's control server's tools at the gateway (`POST
  /v1/connections/batch` on the gateway's host), and a Coach connection's
  approval at planque (below). Never for a draft's
  submit (`POST /v1/me/agent-drafts`), whose Cards the phone's signature
  would issue: the computer submits the draft and asks for its confirm. Never for a pairing, a
  device, a key, a passkey, a member, sign-in, an account's data or its
  deletion: `400 not_askable`. The url carries no query, since none of these
  acts reads one: a query answers `400 not_askable` too. Refusals: `409 ask_open` (one at a time),
  `403 asks_paused` with `phone_name` (three asks declined, expired or
  cancelled within an hour; the
  phone lifts the pause with `POST /v1/me/devices/{id}/lift-ask-pause`,
  signed by its approval key; any other device, the person's other phones
  included, gets `403 not_its_phone`), `429 asks_stale` (five asks of a
  computer's ended stale within an hour of the first of them: it can ask
  again an hour after that first one), and `403 view_only` for any other
  session.
  The phone learns which computer is paused from its devices read (`GET /v1/me/devices`):
  each computer that asks this phone now carries `ask_paused` (`true` or `false`),
  from the same pause, so the phone offers the lift exactly where it would be taken. No
  other device's read carries it, and a pause KIFF can't read leaves it off.
- **Approving a Coach connection** (planque's `POST
  /v1/accounts/{tenant}/grants/{id}/approve`, on planque's host) is asked
  only for one of the account's own grants, with the grant's digest and, for
  a grant with a profile, the profile's digest, and nothing else:
  `{"digest"}` or `{"digest","kiff_profile":{"profile_sha256"}}`, lowercase
  hex SHA-256 values in their JCS bytes (keys sorted, no whitespace), so the
  computer can't show the phone words of its own. The profile's words are in
  the phone's language, which the computer can't know: the phone reads the
  grant from planque and the words from `POST /v1/profiles/words` itself,
  checks both digests against the ask, and signs planque's whole approve
  body with the words it read, `{"digest","kiff_profile":{"profile_sha256",
  "words_lang"?,"words_sha256"}}` in JCS (`words_sha256` is the SHA-256 of
  the JCS bytes of the `words` object, `words_lang` left out for English).
  When either digest differs, it signs nothing and ends the ask with `POST
  /v1/me/asks/{id}/decline` and `{"reason": "stale"}`: the ask reads
  `stale`, which the pause doesn't count, since the owner declined nothing.
  Only such an ask can end stale. planque closes the ask when it checks the
  phone's signature with KIFF: it sends the request's method, path and
  signing time with the ask's id and the body signed (`body`, base64), never
  a message. KIFF matches that body to the ask by its two digests, hashes
  it, and rebuilds planque's signed message itself, with planque's host as
  the ask keeps it. The ask closes only when the phone's approval key signed
  that request; any other answer fails the check, so nothing runs under a
  wrong ask. One signature closes one ask: a second ask for the same request
  answered with the same signature reads `valid: false` with
  `signature_replayed`, and that ask stays open until the phone signs it. planque then applies the profile only on KIFF's check of the
  signed words against it, as for an approve with no ask. No site change,
  scope or Setup's kinds is ever asked: those are the phone's own approve.
- **Approving a held call once** (`POST /v1/me/card-exceptions/{id}/approve-once`)
  is asked with an empty `body`, `""`: the phone reads the held call itself
  and signs its own answer over KIFF's record of it. The ask is taken only
  when the held call is the account's, still held, and can be approved once.
  A purchase and a sealed fill are answered on the phone itself, over what
  it shows, so they are never askable, and neither is a held call KIFF can't
  check. A held version of an agent is asked only of a phone that says it
  shows one (`says=held_version` on its read of its asks), and the phone's
  confirm of the version's draft, naming the held call, answers the ask too. Changing the Card, allowing a draft and
  reading the held call are never askable.
- **Coach's tools batch** is asked only as the account's control server's
  tools: every connection `control: true`, and no key named twice anywhere
  in the body. Any other batch is `400 not_askable`, so the phone is never
  shown one that connects another server. The phone sends the batch to the
  gateway with `Kiff-Ask`, and Coach's draft after it under the same
  signature, as its own act, drawn from its own read of the step.
- **A computer signed in through the browser,** which no phone paired, asks
  its person's own phone: the same person's, on the same account, not
  removed, signed in, holding an approval key: of several, the one on the account
  the longest. Only a phone whose app
  says who asks: it reads its asks with
  `GET /v1/me/asks?for=me&says=who_asks`, and one that reads them without it
  isn't asked by such a computer. With no such phone the ask is
  `403 no_phone_to_ask`. The phone reads `unpaired: {since}` on that ask, with
  `computer_name`: KIFF's own record of the sign-in, never the ask's words.
  An ask that moved to another phone has it too. "This wasn't me" is the
  decline with `{"reason": "not_me"}`: the ask is
  declined, that computer is removed and its sessions end, and the answer
  carries `signed_out: true` only when they did. A computer's ask to the phone
  that paired it has neither: remove that computer in Devices.
- A paired computer's misses count by themselves, whichever phone it asks. The
  misses of a person's unpaired computers on an account count together, a
  new computer's with the others. After one they wait a minute, after two in
  a row ten (`429 asks_wait`, with `retry_at`), and the third pauses them
  (`403 asks_paused`) until the phone they ask lifts it. One of their asks the
  phone signs starts the count again, and time never does. One such ask is
  open at a time.
- **Resuming, and "No" to "Did this happen?",** are asked only of a phone whose app
  says that it shows them, as it reads its asks: `says=resume` for `POST
  /v1/agents/{id}/resume` and `POST /v1/resume`, each with no body, and
  `says=did_happen` for `POST /v1/me/did-this-happen/{proposal}` with exactly
  `{"answer":"no"}`. KIFF keeps what the phone's last read said. A phone that didn't
  say it isn't asked: `400 not_askable` with `go_on: "not_yet"`.
- **Removing a taf for good, and sending the reply that one of its cases
  holds,** are tafs cloud's, and asked the same way: `says=remove_taf` for
  `DELETE /v1/tafs/{taf}` with no body, and `says=case_send` for `POST
  /v1/tafs/{taf}/cases/{case}/actions` with exactly
  `{"action":"send","reply_sha256":"<hex>"}`, the hash of the reply as it
  would go out, recipients included. A hash and no text: the phone reads the
  reply itself, and shows no words of the computer's. Of each such thing one
  ask is open at a time, whichever computer asks (`409 ask_open`). After one
  that was declined, taken back or ran out, that computer can't ask for the
  same again for ten minutes (`429 asks_wait`, with `retry_at`); a reply that
  changed since is another question.
- **A version to try, and the install of one that brings no Card,** are asked the
  same way: `says=try_version` for a draft's confirm whose body has `"as":
  "trial"`, and `says=install_try` for `POST /v1/tafs/{taf}/trial/install`. The
  plain confirm of a draft needs nothing said.
- **A fresh sign-in of a connection that signed out** is planque's, and asked
  the same way: `says=connect_fresh` for `POST
  /v1/accounts/{tenant}/grants/{id}/connect-fresh`. Its body is an approve's
  with one field more, `with_sha256`: the hash of the list of connections that
  come back with that one sign-in, never their names. The phone draws the list
  it reads at planque, works the hash out from what it drew, and signs that. A
  phone that drew another list doesn't answer the ask. An ask with no
  `with_sha256`, or an ordinary approve with one, is `400 not_askable`.
- **The account a new sign-in landed on** is a yes of its own, where planque
  holds that sign-in for one, before any tool works on it:
  `says=connect_landed` for `POST
  /v1/accounts/{tenant}/grants/{id}/connect-landed`. Its body is an approve's
  with `landed_sha256`: the hash of the vendor's own id for the account, its
  mode and the list of connections that go back to work on it, never the
  account's name. The
  phone draws the account and the list it reads at planque, works the hash out
  from what it drew, and signs that. Each of the two routes takes its own hash
  and not the other's.
- **A new Card, and more room on one,** too: `says=new_card` for `POST
  /v1/me/mandates`, and `says=more_room` for `POST
  /v1/me/mandates/{id}/extra-room`.
- An act that no computer asks its phone for is `400 not_askable` too, and
  `go_on` says how it's done: `sign` with this computer's own key, `on_phone`,
  or `add_phone` when there's none. An act of tafs cloud's or the gateway's
  that isn't askable is `on_phone`. One KIFF doesn't know has no `go_on`.
- **Confirming a draft** is asked only while the draft waits, at the version
  the body names, and by somebody who may confirm it: they manage Cards, and
  an editor only a taf they made. Any other is `400 not_askable`.
- An ask lasts 5 minutes at most. The phone hears of it once (`ask_waiting`,
  with the ask's id and its `expires_at`, never its request), and hears
  again only if the computer cancels it (`ask_ended`). It reads it with `GET /v1/me/asks?for=me`: the request, its
  `body_sha256` and the computer's name. `GET /v1/me/asks/{id}` gives the
  phone the ask and the computer its status and `phone_name`: `open`,
  `declined`, `expired`, `done`, `ended` or `cancelled`. No other device finds
  it, but for one that went on to another phone (below).
  The computer reads `told` too, once the app's backend said whether a phone
  took the alert: `false` is that no phone was told. Without it nothing is
  known, and the computer says nothing of it.
- **An ask that ran out may go on to another phone, by its person's own pick.**
  For an hour after it `expired`, `GET /v1/me/asks/{id}` gives the computer
  `other_phones`: the person's own phones that can approve now, each with its
  `id`, `name` and `added_at`, and `new: true` for one added in the last 7
  days. They come by name, and nothing says which is likely: the computer
  offers them, and sends nothing before its person picks one. It then asks
  again with the same `method`, `url` and `body` and `"other_phone": {"ask":
  "<the one that ran out>", "phone": "<id>"}`. An ask goes on once: after that
  the one it went on as may, once it ran out as well, so an answer there ends it
  for them all. Another request, an ask that went on already or was
  declined, or a phone that isn't on the list is `409 cant_go_on`. It doesn't
  wait as the same ask made again would; a pause holds it.
  - The person's other phones are told (`ask_passed`). Each reads it with `GET
    /v1/me/asks/{id}`: `passed: true`, its status, `computer_name`,
    `phone_name` and `phone_added_at`, and nothing of what's asked. Any of them
    ends it with `{"reason": "not_me"}`, which signs a computer that no phone
    paired (`unpaired`) out.
  - The picked phone's yes makes it the one that computer asks from then on. A
    `new` phone's yes answers that ask alone.
- The computer cancels its own ask with `POST /v1/me/asks/{id}/cancel`,
  signed by its device key, no body: `200` with `status: "cancelled"`. It's
  final, and it counts as one miss toward the pause. Another device gets
  `404 no_such_ask`; an ask that isn't open, `409 ask_not_open`. A phone's
  request that names a cancelled ask is refused before it runs, `409
  ask_cancelled`, and a signature check here that names one grants nothing.
  The phone's answer takes the ask before it acts, so a cancel and an answer
  never both win: a cancel that lands after the answer took it gets `409
  ask_not_open`, and the ask reads `open` until the answer ends it.
- The phone declines with `POST /v1/me/asks/{id}/decline`, or approves by
  sending the request itself, signed by its approval key, with `Kiff-Ask:
  <id>`. KIFF closes the ask as `done` when the method, path and body are
  the ask's, and answers `Kiff-Ask-Status: done`. An approve-once closes it
  when its approval key approves the held call the ask names, since the
  answer's body is the phone's own signature. A draft's confirm may have
  `coach` added to the asked body, and nothing else changed. A different
  request that names an ask still open never runs: `409 ask_other_request`,
  and the ask stays open. Once the ask has ended, it runs as the phone's own
  act and answers `changed`. A
  service that checks a signature here (tafs cloud, the gateway) passes the
  header on as `ask`, and the answer carries `ask`. The ask closes only under
  the service the request's route belongs to. `done` means signed, not ran.
- Removing the phone, or the computer, ends their open asks (`ended`), and
  the computer reads as `view` from then on. A new phone pairs the computer
  again. The ask's body is deleted when it ends.

## 10. A voice call's session

A voice call acts with a session of its own. While the person starts a
call, the service running it sends `POST /v1/me/sessions/voice
{"taf", "agent"}` with the person's device session, and gets `201
{"access_token", "token_type", "session_id", "expires_in", "expires_at",
"taf", "agent"}`.

That session:

- is view-only: nothing it signs approves, and it never takes an approval
  key;
- lives 11 minutes at most, and never longer than the session it was asked
  on;
- ends with that session: a sign-out, a removed device or a revoked session
  ends it at its next use;
- reaches only these routes, and answers `403 voice_session_scope` on every
  other, asking for another voice session included:
  - `GET /v1/me`, `/v1/me/access`, `/v1/me/agents`, `/v1/me/mandates`,
    `/v1/me/card-exceptions`, `/v1/me/did-this-happen`,
    `/v1/me/agent-drafts` and `/v1/me/agent-drafts/{id}`,
    `/v1/me/usage/credits/runs` and `/v1/halt`;
  - `GET /v1/agents/{agent}/halt` and `POST /v1/me/run-grants`, for its
    own `agent` only;
  - `POST /v1/auth/device/logout`, for itself only, never with `all`.
- reads its own `agent`'s Cards, holds and drafts only: `/v1/me/mandates`,
  `/v1/me/card-exceptions` and `/v1/me/agent-drafts` list nothing else,
  and another agent's draft answers `404`;
- asks for a run grant that ends when it does, never later; once it has
  ended, `POST /v1/me/run-grants` answers `401 session_ended`. A grant it
  asked for before a sign-out isn't ended by the sign-out: it lasts until
  the voice session's own end, and each use still checks that the person
  may use the agent.
- lives 11 minutes from when it was made, or from its last renewal. Each
  extend of the call's hold renews it (below), never past the end of the
  session it was asked on, and never past a minute after the time the
  call's hold has paid for. One that has ended isn't renewed.

`GET /v1/me` answers `session_purpose: "voice"`, `session_taf` and
`session_agent` for it. A person has one call at a time: asking from
another device while one is live answers `409 voice_session_open`, and
asking again from the same device ends the earlier one. A request on
anything but a device's session answers `403 device_session_required`; a
missing or malformed `taf` or `agent` answers `400 invalid_taf`; and a
session with less than a minute left answers `401 session_ended`.

### The call's hold

The session comes with the call's hold, made with it in one step. The
request may carry `max_seconds`, the longest the service lets the call last
at first; the hold caps it at 10 minutes and at what the account has left.
A longer call extends its hold (below). It takes the plan's included voice
seconds for the period first: 600 on Solo, 1,800 on Solo Plus and 7,200 on Solo Max, none on
Company. Credits cover the rest, at 20 a minute. On Company, a call uses
the pooled credits and stops where they end, unless the account's billing
admin has let calls go past them (below). Then it can go on up to the
monthly spend limit, never past it. The answer's `hold`
carries:

- `id`, and `key`, given only here. Keep `key` with the call and never show
  it to the person's device: it's the hold's only credential, and KIFF
  keeps only its hash.
- `max_seconds`, the most the call may last, and `included_seconds`, how
  much of that comes from the included seconds.
- `held_credits`, held for the rest. The balance counts them as used until
  the call settles.
- `included_seconds_left` and `period_ends`, the period's included seconds
  before this call and when they renew.
- `credits_per_minute`.

A call that couldn't last a minute (or `max_seconds`, when that's less)
answers `402 voice_credits`, or `402 no_plan`, and makes neither a hold nor
a session. A Company account whose calls go past the credits answers `402
company_limit` once the spend limit is reached.

**Company: calls past the credits.** `PUT /v1/me/usage/voice
{"into_limit": true}` lets a Company account's calls go past the pooled
credits, up to the spend limit. It's for people who manage billing, and
it's signed (section 4). `DELETE /v1/me/usage/voice` stops them at the
credits again, which is the default. It needs billing, but no signature.
A call reads the setting when it starts, so a change applies from the next
call. `GET /v1/me/usage` answers `voice_into_limit {"on", "at"}` on
Company, and `by`, who changed it, to people who manage billing. Any other plan answers `409 no_spend_limit`.

**Who let the account spend more.** Each raise of the spend limit (`PUT
/v1/me/usage/limit`) and each turn of this setting is recorded with it, in
one step: a change is never stored without its record. `GET
/v1/me/billing/changes` lists the last 50, newest first, to people who
manage billing. Each has `id`, `kind` (`spend_limit` or
`voice_into_limit`), `at`, `by` (the person's id; the app names them from
the account's members), `via` (the name of the device it came from, absent
from the web), `from_cents` and `to_cents` for the limit (a limit never set
reads as the €50 it stands for) or `from_on` and `to_on` for the setting,
`period_start`, and `beyond_cents`: what that period had been billed past
the included credits when the change was made (open calls' held credits
aren't billed yet, so they aren't in it). Turning the setting to what it
already is changes nothing and records nothing. `via` is a name a person
gave their device: draw it as plain text, isolated from the text around it.
The records go when the account is deleted.

A raise of the limit, or the setting turned on, is also emailed to each of
the account's admins, the one who made it included, in their own language:
who made it, from which device or the web, and what changed. The raise's
email says to ask that person if it wasn't expected (nothing lowers the
limit); the setting's says any admin can turn it back off in Plan & usage
in the app. Turning it off sends nothing.

Only the hold's key reaches its routes, as `Authorization: Bearer <key>`.
The path's id must be that key's hold. A session of any kind answers `401
voice_hold_key_required`, and another hold's id or key answers `404
voice_hold_not_found`.

- `POST /v1/voice/holds/{id}/open`: the call has started. Its clock starts
  here.
- `POST /v1/voice/holds/{id}/check {"seconds"}`: the call's count so far.
  It's kept within the cap and the time since the call opened. Before the
  open it answers `409 voice_hold_not_open`.
- `POST /v1/voice/holds/{id}/settle {"seconds"}`: the call has ended.
  - It settles once; sending it again answers the same settle.
  - The unused included seconds go back to the period the call opened in.
  - The paid seconds become one counted run, `voice:<id>`, using 20 credits
    a minute rounded up once per call, and it counts in that same period.
  - A check after the settle answers `409 voice_hold_settled`.
- `POST /v1/voice/holds/{id}/extend`, with an `Idempotency-Key` header of
  at most 128 characters: the open call goes on. The hold grows by up to 5
  minutes, the period's included seconds left first, then what the credits
  pay for. It answers the hold as it now is.
  - It's taken only as the hold runs low: while the hold still covers more
    than 2 minutes past the call's last count, it answers `409
    voice_extend_early` and takes nothing.
  - Sending it again with the same `Idempotency-Key` takes nothing more and
    answers the hold.
  - It renews the call's voice session. If that session has ended, it
    answers `409 voice_session_ended`.
  - Credits that can't pay for another minute answer `402
    voice_hold_credits` and change nothing: the call ends where its hold
    does.
  - Without the header it answers `400 idempotency_key_required`. Before
    the open it answers `409 voice_hold_not_open`, and after the settle
    `409 voice_hold_settled`.

A hold that hears nothing for 90 seconds is settled for the account:

- at 0 if its call never opened;
- at 30 seconds if no check reached it;
- otherwise at its last count plus 15 seconds.

It's never settled past the time since the call opened, or past the cap.
Each call's seconds are deleted 30 days after it's settled, and a period's
count of included seconds 62 days after the period starts. `GET
/v1/me/usage` answers `voice_included_left` and `voice_period_ends` for
the current period.

## Your devices

`GET /v1/me/devices` lists them, each with its `kind` and a
`display_name` drawn from it in the request's `Accept-Language` (`name`
is what the device sent; `display_name` is it for kind `other`);
`DELETE /v1/me/devices/{id}` removes one and ends its sign-ins.
