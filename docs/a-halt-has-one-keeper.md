# A halt has one keeper

KIFF keeps the halt: a person halts and resumes there, and a resume takes their signature. The agents' runtime holds a copy, so that no
run starts, and tafs cloud keeps the two in step. Before, only the app that asked for a resume told tafs cloud, in a call of its own: a
person who said yes on their phone and closed their computer found nothing running.

## What a halt says

`GET /v1/agents/{id}/halt` and `GET /v1/halt` say where it stands (`running`, `halting`, `halted`), `halted_at`, and when each halt was
last lifted: `own_resumed_at` for the agent's own, `account_resumed_at` for the account's. "Running" with no such hour isn't
"resumed": KIFF may never have held that halt.

## KIFF tells tafs cloud

When a resume is stored, KIFF sends `POST KIFF_RESUME_TAFS_URL` with its own step for it (`permit.ResumeStep`): one account, one agent
or all of them, one receiver, good for a minute. The body names the same. The step says no hour and is no order: tafs cloud reads
`GET /v1/resume-steps/{tenant}` back with it, which answers as the halt's own `GET` does, and acts on that.

One that isn't taken (no 2xx) is sent again each minute, for a day. After that it's settled when somebody opens the agent: nothing starts
by itself days after a yes. One halted again meanwhile isn't told. The resumes from before this are marked as told. With no address set,
nobody is told, and the apps' own call goes on as before.
