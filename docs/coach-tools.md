# Coach's own tools

**An account's yes covers the tools it was shown, and none that come later.** Its first consent (the phone's one
fingerprint over Coach's first batch and its Cards) gives Coach its tools. After that, KIFF renews those with no new
signature, as when one takes another argument. A tool Coach gains later is asked for, behind the fingerprint, at the
first thing that needs it. Each tool's Card is the person's to sign, always.

## The list (`contract/coach.json`)

- **Being on it gives no right.** It says which tools may be renewed, and how each is written; what an account gave is
  what it has connected.
- It's KIFF's list, shared by the gateway and apps/api (`contract.CoachListed`). A tool goes on it only by a pull request
  to that file with the Security read, so tafs cloud alone can never widen it.
- Only Coach's helping kinds are on it, each with its reason:
  - `read`: it reads the account's tafs, runs, plans or a public page, and acts in nothing;
  - `draft`: it drafts a change, a door, labels, missions or the business notes, and nothing goes live without the person;
  - `trial`: it tries a version and sends nothing;
  - `reduce`: it stops a run or pauses a schedule. Its Card asks the owner on every call, and lowering that is a widening.
- **Never on it:** a tool that sends outside, moves money, deletes, shares data, acts in an app or makes a version live
  (`version_install`, `taf_task`, `taf_results`, `app_act`).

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
  `approval: never`), and change nothing else:
  - no other action changes, and nothing is added or removed, but for a phone line's two tools (docs/phone-holds.md);
  - every role keeps exactly its permissions, apart from the listed tools' own;
  - every other section of the contract is the same;
  - each listed tool's permits go only to the address the account's Coach tools already have.
- A renewal of a tool's arguments alone leaves the contract as it was, and is granted.
- **The grant (`kcg_`) is bound to its content:** it admits that contract (`PUT /v1/me/domains/gateway`) and those
  targets (`PUT /v1/me/permit-targets`), each once, for the session it was issued to, within a minute. Another body, another
  session or a second use is refused.
- Each grant logs `coach's tools updated` with `event=coach_tools_updated` and the tools' names, never the grant.
