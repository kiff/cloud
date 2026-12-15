# Browser holds: a hosted browser session's credits

planque's hosted browser costs the account **1 credit per browser minute**. KIFF
holds a session's credits before it starts and counts them once when it closes, so a
session never runs on credits the account doesn't have. The design is planque's
`docs/browser-scale-out.md` §8. This page is KIFF's half: what it serves and what it
keeps.

## The routes

| Route | Credential | What it does |
|---|---|---|
| `POST /v1/browser/holds/check` `{bounds}` | the account's connector key | Says whether a session may join the line. `bounds` holds this session's bound first, then each waiting session's, in seconds. The credits left, with open holds already taken off, must pay for each bound, each rounded up to a whole credit on its own. Nothing is held. `200 {ok: true}`, or `402 {ok: false, error: "browser_credits", why}`. |
| `POST /v1/browser/holds` `{session, bound_seconds, run}` | the account's connector key | `run` is the run the session's call was made in, as KIFF signed it into the call's permit; leave it out for a session in no run (a sign-in view). Holds the session's whole bound (1 to 600 seconds: 5 minutes for a call, 10 for a sign-in view or a handed send) before the session starts. `201 {id, key, bound_seconds, held_credits}`. The `kbh_` key is answered once, and KIFF keeps only its hash. Errors: `402 {error: "browser_credits", why}`; `409 browser_hold_taken` (the session has a hold already); `400` (a bad bound); `503 browser_hold_unavailable` (the credits couldn't be read: nothing is held, and the session doesn't start). |
| `POST /v1/browser/holds/{id}/settle` `{seconds}` | `Bearer kbh_…`, the hold's own key | Settles the hold at the session's seconds from lease to close. It counts at most the bound, and never more than the clock since the hold was made, plus 5 seconds. The hold settles once: a second settle answers the first one's count. `200 {id, seconds, credits, settled}`, and `run` for a run's session, whose own `credits` are then 0 (its seconds are charged with the run's). |

`why` uses the balance's own codes, so planque says it in the same words as any
credit refusal: `no_plan`, `credits_used_up`, or (Company) `limit_reached`.

Only a connector key reaches the check and the hold (`auth.ConnectorRouteAllowed`),
and the account is always the key's own. A person's session, an agent key and any
other key are refused.

## What holds the credits

- **One at a time per account.** A hold is worked out and kept in one transaction under
  the account's credit lock, the same lock voice calls' holds take. So two holds, a
  browser one and a voice one included, never hold the same credits. Open browser holds
  count as held on the balance, beside voice's (`heldCredits`).
- **Fail closed.** If KIFF can't read the credits, or waits more than 5 seconds on
  another server's hold of the same account, nothing is held and the session doesn't
  start.
  - Each server lets one hold per account wait on the lock at a time. A waiting hold
    keeps a database connection, and the hold holding the lock needs another to read
    the credits.
- **Settled once.** A session in no run becomes one counted run in `billable_runs`
  (trigger `browser`, run `browser:<id>`), rounded up on its own, in the period the
  hold was made in.
- **Never left open.** A hold that gets no settle by 60 seconds past its bound's end is
  settled to its whole bound by the sweep, every 30 seconds.

## A run's sessions are rounded once, with its AI

The owner's rate: 1 credit a browser minute, counted by the second, rounded up once
per run with its AI credits; and the owner's yes: browser time counts on every run,
except a run that failed on our side.

- **A run's session adds its seconds to the run's** (`cloud_meta.run_browser`, per
  account and run). The hold itself charges nothing.
- **When the run's report is kept** (the runtime's usage report, `billable_runs`' row of
  the same run in the same account), the run uses `ceil(AI + browser seconds / 60)`
  credits in all (`meter.RunCredits`). The report's row keeps its AI credits, and the
  browser's part is the rest, kept as a row `browser-run:<run>:<total>`. Twenty
  five-second calls with half a credit of AI use 3 credits, not 21.
  - The AI counted is the run's counted cost: 0 when its AI is free (a trial, Coach
    within its fair use), so its browser time is still counted.
  - A run that failed on our side (`failed`) uses nothing for its browser time.
- **A session that settles after the report** adds only what the run's total grew by,
  as another row. A total never shrinks, and a row is never changed once written.
- **Until the report comes, the run's seconds count as held** (`heldCredits`, rounded as
  the run alone).
- **A report that never comes:** two hours after the run's first hold's period has ended
  (past the runtime's last retry of a usage report), the sweep charges its seconds on their
  own, rounded once. A run that failed on our side reports too, so it is free by its report,
  even one that came on a retry after the period. A report that arrives after the charge adds
  its AI credits only; the browser's are never charged twice or given back.
- **One account only.** Seconds are kept and matched by account and run, so another
  account's run of the same id neither takes them nor rounds with them. The run's id
  is the agent's own word (KIFF signs it and checks only its form), which is why
  nothing outside its own account is read.
- **A hold and a report of the same run** take a lock on the run, so whichever comes
  second sees the other.

## What is kept

`cloud_meta.browser_holds`, one row per hold, kept **30 days** after it settles and then
pruned:
- the account;
- planque's session id;
- the period;
- when it was made;
- its bound and held credits;
- its run, if any;
- the hash of its key;
- when it settled, with the seconds and credits counted.

`cloud_meta.run_browser`, one row per run that browsed: the account, the run, its first
hold's period, its first and last second, its seconds and the credits charged for them.
Pruned 30 days after that period ends; an account's erasure deletes it.

No page, URL or picture of the session reaches KIFF.
