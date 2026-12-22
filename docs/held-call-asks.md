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
| `install` | is Coach's install, which the phone reads and answers itself |
| `phone_only` | is a purchase or a sealed fill, answered on the phone over what it drew |
| `unchecked` | couldn't be checked, so KIFF doesn't say it can be asked |

## The ask is held to the same rule

An approve-once ask is taken only when the held call its path names is `askable`, and the
ask carries no body. A list read and an ask made a moment apart can still differ (the
call was answered or ran out of time in between); the ask is then refused, and the app
reads the list again.
