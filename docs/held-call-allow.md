# Held calls that offer "Allow this from now on"

"Allow this from now on" on a held call is a lasting change to its Card, so that a call like
it goes on by itself. Whether a held call offers it is KIFF's to say, by one rule
(`handlers.heldAllowable`), from KIFF's own facts about the hold: whether `mandate.Allow`
finds a change to its Cards that lets it go on its own, whether it's a purchase or a sealed
fill, Coach's install, or a Card's unit count. The card exceptions serve that answer so an
app draws **Allow this from now on** from it and keeps no copy of the rule, and
`POST /v1/me/card-exceptions/{id}/allow-draft` drafts by the same rule, so the button never
offers what the draft refuses.

## What the card exceptions serve

`GET /v1/me/card-exceptions` and `GET /v1/me/card-exceptions/{id}` carry, on each held call:

- `allowable`: `true` when `mandate.Allow` finds the change: each breach is a per-call amount
  passed, a total reached (not one counted per item) or a value outside a Card's scope, on an
  active Card the held agent alone holds, at the limit the hold saw;
- `allowable_reason`: only when `allowable` is `false`, one of:

| `allowable_reason` | The held call |
|---|---|
| `not_held` | is answered already, past its time, or isn't the account's |
| `unit` | is a Card's unit count (`kind: card_unit`): Coach fixes the Card, not the owner |
| `install` | is Coach's install, answered once and never by a standing rule |
| `no_breach` | was held by no Card's limit, so no Card change lets it through |
| `not_liftable` | has no change to its Cards that lets it go on its own: a per-call count, a total counted per item, a scope breach with no value, a limit that moved since, a Card shared with another holder or no longer in force, or a trial's hold |
| `asks_each_time` | asks its owner whatever its Cards count, so it would still be held after any change |
| `phone_only` | is a purchase (bought once, within the Card's limits) or a sealed fill (opened by the phone's release) |
| `unchecked` | couldn't be checked, so KIFF doesn't say it can be allowed |

## What it doesn't say

`allowable` says the button is offered, not which change. The change itself is
`mandate.Allow`'s, worked out from what the hold recorded, and allow-draft shows it.
