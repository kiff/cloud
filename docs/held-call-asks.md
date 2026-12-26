# Held calls a computer may ask a phone about

A computer that holds a call for its owner can ask the owner's phone to approve it once
(`POST /v1/me/asks`). Whether it may is KIFF's to say, by one rule
(`handlers.heldAskable`). The card exceptions serve that answer so an app draws
**Ask your phone** from it and keeps no copy of the rule.

## What the card exceptions serve

`GET /v1/me/card-exceptions` and `GET /v1/me/card-exceptions/{id}` carry, on each
held call:

- `askable`: `true` when an approve-once ask of it would be taken;
- `askable_reason`: only when `askable` is `false`, one of:

| `askable_reason` | The held call |
|---|---|
| `not_held` | is answered already (or isn't the account's) |
| `expired` | is past its time |
| `not_approvable_once` | can't be approved once (`can_approve_once` false: it's at KIFF's own ceiling, or its Card has no limit in the call's unit): only a change to the Card lets it through |
| `install` | is a held version of a taf, and the phone this computer would ask doesn't draw one yet: its person answers it on the phone, in Needs you |
| `phone_only` | is a purchase or a sealed fill, answered on the phone over what it drew |
| `unchecked` | couldn't be checked, so KIFF doesn't say it can be asked |

## A held version of a taf

Coach's held `version_install` is asked like any other held call, of a phone whose app
draws it: the phone says so as it reads its asks, `GET /v1/me/asks?for=me&says=who_asks&says=held_version`.
KIFF keeps it on that phone, and clears it when a read comes without it.

- **The ask names the held call and nothing else.** The phone reads the version from tafs
  cloud and its Card from KIFF. A version that changed since is read again, never signed.
- **One yes answers all of it.** When the version brings a Card, the phone sends the draft's
  confirm with its `hold` and `Kiff-Ask`: the Card is confirmed, the hold approved, and the
  ask closed (`Kiff-Ask-Status: done`), as if the hold had been approved by itself. A version
  with no new Card is approved once, as any held call. Switching to it and going live are
  tafs cloud's, under the same fingerprint, for that taf alone.
- An ask that names another held call stays open: `changed`.

## The ask is held to the same rule

An approve-once ask is taken only when the held call its path names is `askable`, and the
ask carries no body. A list read and an ask made a moment apart can still differ (the
call was answered or ran out of time in between); the ask is then refused, and the app
reads the list again.
