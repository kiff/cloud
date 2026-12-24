# Coach's own tools

**An account's yes covers the tools it was shown, and none that come later.** Its first consent (the phone's one
fingerprint over Coach's first batch and its Cards) gives Coach its tools. After that, KIFF renews those with no new
signature, as when one takes another argument. A tool Coach gains later is asked for, behind the fingerprint, at the
first thing that needs it. Each tool's Card is the person's to sign, always.

A job's one yes can be that first consent ([below](#with-a-jobs-one-yes)).

## The list (`contract/coach.json`)

- **Being on it gives no right.** It says which tools may be renewed, and how each is written; what an account gave is
  what it has connected.
- It's KIFF's list, shared by the gateway and apps/api (`contract.CoachListed`). A tool goes on it only by a pull request
  to that file with the Security read, so tafs cloud alone can never widen it.
- `with_job` marks the ones a job's yes gives, with each one's Card, its count a day, and what happens past it.
- Each is on it with its reason and its kind:
  - `read`: it reads the account's tafs, runs, plans or a public page, and acts in nothing;
  - `draft`: it drafts a change, a door, labels, missions or the business notes, and nothing goes live without the person;
  - `trial`: it tries a version and sends nothing;
  - `reduce`: it stops a run or pauses a schedule;
  - `act`: it hands a taf a task, resumes one, puts a version live, or sets where results go (`taf_task`, `taf_resume`,
    `version_install`, `taf_results`).
- The Card of a `reduce` or an `act` asks the owner on every call, and lowering that is a widening.
- **Never on it:** a tool that sends outside, moves money, deletes, shares data or acts in an app (`app_act`).

## With a job's one yes

For a new job, with an app or with none, on an account that has none of Coach's tools, where KIFF knows their address
(`KIFF_COACH_URL`, on one of the platform's control hosts):
1. **The card shows them.** `GET /v1/me/agent-drafts/{id}?coach=1` adds `coach`: one line, what goes ahead with its count a
   day, what asks first, and a `digest` of the whole list. An app that doesn't ask isn't offered it, and an account's or an
   agent's key never is.
2. **The confirm names it.** `coach: <digest>` in the confirm's body, which the approval key signs. A digest of any other list
   answers `409 coach_changed`, and nothing is confirmed. Without it, the yes is to the job alone.
3. **KIFF keeps the list as it was signed,** on the draft. `GET /v1/me/coach-given` answers the tools still to connect.
4. **KIFF goes on by itself** when it's asked to: `POST /v1/connections/coach` with `{}`. The caller names no tool, address or
   term. The gateway writes each connection from the kept list, at `KIFF_COACH_URL`, then has their Cards issued
   (`POST /v1/me/coach-given/cards`) on the terms in that list. A Card the account has already stays as it is. Where a part
   of it fails, the same call does what's left.
   An account with nothing connected has no contract yet: the grant then admits making the first one, the gateway's own with
   these tools and no more, and only while there's still none.
5. **Then it's carried out,** once. What the person takes away later never comes back by it, and a tool that joins KIFF's list
   later isn't covered.
6. **One yes at a time.** While one waits, no card offers the tools. Once one is carried out, a card made before that offers
   them no more, and a yes signed on it meanwhile gives Coach nothing.

## Renewing what was given: `POST /v1/connections/coach` (gateway)

The body is the same as `POST /v1/connections/batch`'s. Each connection must be:
- on the list, and one the account gave: refused by name otherwise, and nothing else in the call is connected;
- connected as the tool of that name, with the list's read mark (read only for `read`);
- the account's control server, in verify mode, never by a connector key;
- at the one address where the account's listed Coach tools already are, on one of the platform's control hosts
  (`KIFF_CONTROL_HOSTS`). An account with none there has given no first consent, and nothing is connected.

A phone's session writes the contract and permit targets only with apps/api's grant for exactly them (below). A
person's own session writes them as its batch does.

## The grant: `POST /v1/me/coach-grant` (apps/api)

- The gateway sends the contract and the permit targets it would write, with the phone's session.
- apps/api compares them with the account's now, and grants them only when they **renew Coach tools the account has,
  as the gateway writes a control tool** (no parameters, its own permission, `requires_authority: true`,
  `approval: never`), **or add the ones a job's signed yes gave** while that yes isn't carried out, and change nothing else:
  - no other action changes, and nothing is added or removed, but for a phone line's two tools (docs/phone-holds.md);
  - every role keeps exactly its permissions, apart from the listed tools' own;
  - every other section of the contract is the same;
  - each listed tool's permits go only to the address the account's Coach tools already have.
- A renewal of a tool's arguments alone leaves the contract as it was, and is granted.
- **The grant (`kcg_`) is bound to its content:** it admits that contract (`PUT /v1/me/domains/gateway`) and those
  targets (`PUT /v1/me/permit-targets`), each once, for the session it was issued to, within a minute. Another body, another
  session or a second use is refused.
- Each grant logs `coach's tools updated` with `event=coach_tools_updated` and the tools' names, never the grant.
