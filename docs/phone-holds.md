# Phone holds: a phone line's month in credits

A phone line (tafs's phone door, design §0b) costs the account its month in credits:
KIFF's own price for the line's country and type, in
`api/internal/handlers/phone_lines.json`. The claim's `credits` argument must name that
price; any other figure, or a line with no price there, is blocked before anything is
held, so an agent can't set its own month. KIFF holds that month from the balance **before** the
claim's permit is minted, so no line is claimed on credits the account doesn't have.
This page is KIFF's half. tafs cloud's relay claims only on a permit that names the
hold.

## At the decision

- **A balance that can't pay the month claims nothing.** Before the decision, a
  `phone_number_claim` whose `credits` the balance can't pay is blocked with reason
  `phone_credits`, and its message gives the shortfall: "Add credits to get this line:
  N more credits are needed for its month. Nothing was claimed." No Card is drawn, no
  approval is used, no permit is minted. The same applies with no plan, or when a claim
  has no whole `credits` above 0.
- **An allowed claim holds its month, then gets its permit.** Under the account's credit
  lock (the same lock voice and browser holds take), KIFF checks the balance again and
  keeps a hold of the month (`phone_holds`, one per approval). The permit's detail names
  it (`hold`). If the hold can't be made, the decision stays allowed but has no permit,
  so the relay claims nothing (fail closed).
- **Open phone holds count as held on the balance**, beside voice and browser holds
  (`heldCredits`), so two holds never take the same credits.
- **A deployment without phone holds wired claims no line.** The claim is blocked.

## After the claim

The watch (`handlers.PhoneHoldWatch`, every 30 seconds) reads each open hold's claim
outcome as the gateway recorded it at the relay:

| The claim's outcome | The hold |
|---|---|
| done | charged once: a `billable_runs` row (trigger `phone`, source `line`) for the month's credits |
| refused by the tool (Connect refused or failed, or the number couldn't be made the door) | released |
| never sent | released |
| sending, or its answer lost | left open; the sweep releases it at its bound (10 minutes), never charged, and the watch logs a warning naming the account, the hold and the operation (never the number), with `event=phone_claim_answer_lost`, which the ops alarm matches, so a line claimed with its month uncharged can be looked up |

A hold settles once. A settled hold is kept 30 days (`PrunePhone`), and an account's
erasure deletes its holds.
