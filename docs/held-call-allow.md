# Held calls that offer "Allow this from now on"

"Allow this from now on" on a held call is a lasting change to its Card, so that a call like
it goes on by itself. Whether a held call offers it is KIFF's to say, by one rule
(`handlers.heldAllowable`), from KIFF's own facts about the hold: its breaches, whether it's
a purchase or a sealed fill, Coach's install, or a Card's unit count. The card exceptions
serve that answer so an app draws **Allow this from now on** from it and keeps no copy of
the rule.

## What the card exceptions serve

`GET /v1/me/card-exceptions` and `GET /v1/me/card-exceptions/{id}` carry, on each held call:

- `allowable`: `true` when every breach is one a change to a Card lifts (`per_action_exceeded`,
  `limit_reached`, `resource_not_on_card`);
- `allowable_reason`: only when `allowable` is `false`, one of:

| `allowable_reason` | The held call |
|---|---|
| `not_held` | is answered already, past its time, or isn't the account's |
| `unit` | is a Card's unit count (`kind: card_unit`): Coach fixes the Card, not the owner |
| `install` | is Coach's install, answered once and never by a standing rule |
| `no_breach` | was held by no Card's limit, so no Card change lets it through |
| `not_liftable` | has a breach no change to a Card lifts |
| `asks_each_time` | asks its owner whatever its Cards count, so it would still be held after any change |
| `phone_only` | is a purchase (bought once, within the Card's limits) or a sealed fill (opened by the phone's release) |
| `unchecked` | couldn't be checked, so KIFF doesn't say it can be allowed |

## What it doesn't say

`allowable` says the button is offered, not which change. The change itself is
`mandate.Allow`'s, worked out from what the hold recorded. It can still find none: a
breach whose limit no longer reads as the hold saw it, or a Card shared with another
holder. The app then says nothing was changed, as it does today.
