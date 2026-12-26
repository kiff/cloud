# A purchase whose end isn't known

A pay can go out and its answer be lost: the shop may have taken the order, or not. While nobody knows, KIFF lets
nothing buy the same again (`purchase.UnsettledBefore`).

**The same** is the same names, as many times, at the same shop, on the same account: whatever they cost now, whatever
address the shop gives the cart, whichever Card or agent bought them, and however long ago. Time says nothing.

| The earlier pay | A new one for the same |
|---|---|
| Went out in the last 15 minutes (`executing`): KIFF may still hear of it | Refused, `purchase_unsettled`: look again in 15 minutes. Nobody is asked |
| Has no known end (`unknown`) | Held and unsent, whatever the Card lets go by itself. The person is asked about the **earlier** one, with its shop and what it came to: "Did this happen?" (`GET /v1/me/did-this-happen`) |
| Had no known end, and this one was approved before that | Refused, `purchase_unsettled`: that yes wasn't to buying twice |

The person's word is `POST /v1/me/did-this-happen/{proposal}`, signed:

- **It happened:** the earlier purchase is done, and the new one ends. The agent is told that the first one went through.
- **It didn't:** the earlier one is closed as not bought, and the new one is decided as any purchase: by its Card, or by its
  person on a hold of its own.

The hold isn't the order's: the order can't be approved on it.

## What the connection server is told

It holds the same purchase back too. The permit of a pay, and of its describe, names in `settled_pays` the account's pays
that their person said ordered nothing, in the last seven days: each by its own call (`op`, the case's lease holder) with
`outcome` `not_ordered`. It lifts the hold for those and for no other. "It happened" is never sent: KIFF ends the second
one itself. Where KIFF can't read them it tells none, and the hold stays. Both sides test the cases in
`contract/testdata/settled-pays.json`.
