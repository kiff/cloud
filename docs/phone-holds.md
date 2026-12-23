# Phone holds: a phone line's month in credits

A phone line (tafs's phone door, design §0b) costs the account its month in credits:
KIFF's own price for the line's country and type, in
`api/internal/handlers/phone_lines.json`. The claim's `credits` argument must name that
price; any other figure, or a line with no price there, is blocked before anything is
held, so an agent can't set its own month. KIFF holds that month from the balance **before** the
claim's permit is minted, so no line is claimed on credits the account doesn't have.
This page is KIFF's half. tafs cloud's relay claims only on a permit that names the
hold.

## What the person reads and signs

A number is a line on a draft of the taf's own: one Card that claims it, one that gives it
back, and the draft's one signature for both.

- **The claim's line** (`cardwords`, `PhoneClaim`) says the number, its month in credits, that
  it goes on until it's given back, and that the yes claims it once, its first month held and
  charged only when it's theirs. It's said only of a Card it's true of: one number, its credits
  capped, one call in the Card's whole life, and a claim that goes ahead: where it would ask
  again (a count `per` number, a money opening without `within`, a count of 0 beside it), the
  Card says that it asks.
- **What callers must be told** (`PhoneNotice`) is under every grant that can claim a number,
  whatever else its Card says. Its version (`cardwords.PhoneNoticeVersion`) is kept with the
  draft's lines, so it's in what is signed. A draft kept under another version shows no lines,
  and KIFF refuses its confirm (409): it's drafted again. New words are a new version.
- **Giving it back** asks each time, whatever its Card holds: no figure bounds it
  (`TestANumberIsClaimedOnceAndNeverGivenBackUnasked`).

## The two tools

`phone_number_claim` and `phone_number_release` are connected with no signature
(`POST /v1/connections/coach`), once the account has given Coach its tools with one. That
allows nothing: KIFF refuses both until a Card is signed. They're on a list of their own
(`contract.PhoneListed`), apart from Coach's, where nothing moves money. Each is connected only
as KIFF writes it there, and only at tafs cloud's phone address, on the host where the
account's Coach tools are (`contract.PhoneAddress`).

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
