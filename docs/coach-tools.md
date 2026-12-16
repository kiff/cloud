# Coach's own tools, on by default

Coach's own tools are on by default. They aren't a yes to give again each time Coach grows. The account's first consent
(the phone's one fingerprint over Coach's first batch and its Cards) gives Coach its tools. After that, KIFF connects a
tool on its own fixed list with no new signature. Anything else stays a person's yes, behind the fingerprint.

## The list (`contract/coach.json`)

- It's KIFF's list, shared by the gateway and apps/api (`contract.CoachListed`). A tool goes on it only by a pull request
  to that file with the Security read, so tafs cloud alone can never widen it.
- Only Coach's helping kinds are on it, each with its reason:
  - `read`: it reads the account's tafs, runs, plans or a public page, and acts in nothing;
  - `draft`: it drafts a change, a door, labels, missions or the business notes, and nothing goes live without the person;
  - `trial`: it tries a version and sends nothing;
  - `reduce`: it stops a run or pauses a schedule. Its Card asks the owner on every call, and lowering that is a widening.
- **Never on it:** a tool that sends outside, moves money, deletes, shares data, acts in an app or makes a version live
  (`version_install`, `taf_task`, `taf_results`, `app_act`).

## Connecting a listed tool: `POST /v1/connections/coach` (gateway)

The body is the same as `POST /v1/connections/batch`'s. Each connection must be:
- on the list, connected as the tool of that name, with the list's read mark (read only for `read`);
- the account's control server, in verify mode, never by a connector key;
- at the one address where the account's listed Coach tools already are, on one of the platform's control hosts
  (`KIFF_CONTROL_HOSTS`). An account with none there has given no first consent, and nothing is connected.

A phone's session writes the contract and permit targets only with apps/api's grant for exactly them (below). A
person's own session writes them as its batch does.

## The grant: `POST /v1/me/coach-grant` (apps/api)

- The gateway sends the contract and the permit targets it would write, with the phone's session.
- apps/api compares them with the account's now, and grants them only when they **add or replace Coach's listed tools,
  as the gateway writes a control tool** (no parameters, its own permission, `requires_authority: true`,
  `approval: never`), and change nothing else:
  - no other action changes, and nothing is removed;
  - every role keeps exactly its permissions, apart from the listed tools' own;
  - every other section of the contract is the same;
  - each listed tool's permits go only to the address the account's Coach tools already have.
- **The grant (`kcg_`) is bound to its content:** it admits that contract (`PUT /v1/me/domains/gateway`) and those
  targets (`PUT /v1/me/permit-targets`), each once, for the session it was issued to, within a minute. Another body, another
  session or a second use is refused.
- Each grant logs `coach's tools updated` with `event=coach_tools_updated` and the tools' names, never the grant.

## Coach's Cards: the signed ceiling

- **Signed once.** At the first consent, Coach's Card can carry `ceiling: "coach_listed"`. The Card shows what that
  means in the owner's language ("Coach's own tools": the kinds it may hold, and what Coach never does with them), and
  the owner signs it with the Card. Giving an existing Card the ceiling is a widening: it needs the approval key.
- **Checked where it's signed** (`mandate.Validate`): a Card with the ceiling holds only tools on the list, and a
  `reduce` tool only on a Card that asks the owner on every call (a count of 0, held for the owner).
- **Grown with no new signature: `POST /v1/me/coach-cards` (apps/api).** No body, and nothing in it names a tool. The
  gateway calls it after `POST /v1/connections/coach` connects a tool. For each Card in force with the ceiling, apps/api
  adds every tool that is:
  - on the list as deployed, of a kind the ceiling allows;
  - declared by the account's contract (connected);
  - on no other Card for the same agent, whether in force, revoked or ended, and on no earlier revision of this Card.
    So a tool the owner took away, or revoked with its Card, stays theirs to give again.
- **Under the Card's lock** (`ReissueInCeiling`), the store reads the Card and refuses with `ErrCardRevised` unless its
  latest revision is the one the caller read. `CheckCeilingReissue` refuses unless the Card is in force (not revoked,
  ended or archived) and the change only appends bare grants of tools the ceiling allows. Everything else stays as
  signed: counts and the uses already spent, windows, expiry, title, holders, policy and the ceiling itself. A revoke
  takes the same lock, so a revoke that commits first leaves nothing to add to.
- **In plain sight.** The revision is recorded as made by `kiff:coach-listed`. The Card's statement shows each tool it
  added, in the reader's words ("KIFF added … to Coach's own tools, …, with no new signature"). Each re-issue logs
  `event=coach_card_reissued` with the Card and the tools.

## Not here yet

- The Record line "Coach's tools updated".
- Disconnecting a tool taken off the list.
- tafs cloud drafting Coach's Card with the ceiling, and asking for `/v1/connections/coach` from `coachTools`.

Each comes in the next pull request.
