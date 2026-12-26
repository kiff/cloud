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
- **It didn't:** the earlier one is closed as not bought, for good, with its room back: it never runs again, whatever time it had
  left. The new one is decided as any purchase: by its Card, or by its person on a hold of its own.

The hold isn't the order's: the order can't be approved on it.

Who answers is who's asked: a member answers for the tafs in their part of the account, as the list shows them.

## Asked again at each step

A purchase can have its yes before the earlier one goes out, and two can be decided in the same moment. So the pay's one
execution (`Store.Lease`) asks again, one lease of a shop at a time, and so do its card's permit and its pay's: beside another of
the same that's under way or unknown each is refused, and nothing is sent. The refused one stays approved and runs out in its 15
minutes, unless the earlier one is settled first.

## What the connection server is told

It holds the same purchase back too. The permit of a pay, and of its describe, names in `settled_pays` the account's pays
that their person said ordered nothing, in the last seven days: each by its own call (`op`, the case's lease holder) with
`outcome` `not_ordered`. It lifts the hold for those and for no other. "It happened" is never sent: KIFF ends the second
one itself. Where KIFF can't read them it tells none, and the hold stays. Both sides test the cases in
`contract/testdata/settled-pays.json`.

## How its end is known

The gateway asks the connection server 45 seconds, 3 minutes and 12 minutes after a pay goes, until KIFF has its answer: an
order counts only with the bank's money beside it, and a pay still at work is left at work. The taf's own runtime reads the end
at `GET /v1/me/pays/{proposal}` with the taf's key, for its own agent's pays alone: `sending`, `done`, `refused_by_tool` or
`unknown`. Beside a `money` it says what was `paid`: the sum in the currency's smallest unit, how many decimals that has, the currency,
and the shop's name as its order was drawn. The sum is the card's own events', and where KIFF can't say all of it, it says none.
Reading settles nothing, and a taf's key never answers "Did this happen?".

## The same twice in one run

A purchase that went through holds nothing back: one more of the same, asked for in another message or by the job's next turn, is
decided as any other. **In one run it asks:** the same things, at the same shop, for the same address, that the taf has already
ordered in this run, or has a yes for, wait for the owner, inside the Card's figure too (`Store.boughtInThisRun`). One request is one
purchase. For another of the Card's addresses it's another purchase.

The run is the one the agent's runtime names (`KIFF-Run`), kept with the case when it's opened. A call that names none is decided as
before. The hold says this reason and no other, to the agent and on the order.

## A pay that never went out

An execution can stop before its pay: no card could be made, or KIFF gave no permit for the pay. The connection server takes no pay
without that permit, and KIFF knows whether it gave one. Past its lease such a purchase ends as not bought, with its room back
(`Store.EndUnsent`): nobody is asked whether it happened, and the same things can be bought. One whose permit was given, or with
money on its card, has no known end until somebody says.

**Refused before anything left.** The connection server can also refuse a pay it was given the permit for: the checkout changed, or
the pay is off there. It signs that word for the case and its lease (`planque/pay-refused/v1`, `contract.PayRefused`), and the
gateway brings it as it is to `POST /v1/purchases/{case_id}/refused`. KIFF takes it from the lease's holder alone, and the bank's
word stands above it: a case with an authorization or a capture is never ended by it. Kept, it does two things. Nothing is
authorized on the case any more, and at its lease's end the purchase is not bought, with its room back, unless the bank said
otherwise by then. With no such word the end stays unknown, and its person is asked.

## A charge that comes after a purchase was over

A shop can still take money for a purchase that KIFF has as not bought. KIFF can't stop that, so it says it, and its Card buys
nothing more by itself until its person says so:

- **On the purchase:** `GET /v1/me/pays/{proposal}` has `charged`, as `paid` is written, and `charged_words`, the same in the
  reader's language. The account's activity and the receipt say it too. Where it stands, nothing says that nothing was charged.
  Money given back is taken off, and with all of it back nothing stands.
- **On the account:** `GET /v1/me`, `purchases.exceptions`, each with `words`: `title`, `line`, `paused`, `ask` and `resume`. A charge on
  a card that no purchase is tied to is there as well, and pauses every Card of the account.
- **By mail,** once, to the people who answer for the account, within a day at most and seconds as a rule. It waits for no app. Where a day's
  mails all fail, KIFF's log says so, once.
- **Buying goes on again** with `POST /v1/me/purchases/resume` and `{card, exceptions}`, the ids that its person was shown, signed with
  the approval key. A charge that came since refuses it (409 `charge_unseen`), so nobody goes on past one they haven't read. It
  doesn't end the stop that an owner made on a Card themselves. For `*`, every Card, it takes who runs the account.

Only a capture pauses, and once: a refund, or the same event told again, pauses nothing that was let go on.
