# A yes is told by KIFF

A person approves a draft on whatever device is in their hand. What that sets going, the agent itself or its new version, is made by
tafs cloud. Before, only the app that took the yes told tafs cloud, so where it was closed nothing was made until somebody opened the
chat again. KIFF verified the yes and put the Cards in force, so KIFF tells it.

## The word

Once a draft's Cards are in force, KIFF sends `POST KIFF_YES_TAFS_URL` with `{"tenant", "draft"}` and its own step for it
(`permit.ApprovedStep`): one account, one draft, one receiver, good for a minute, and of its own kind, so a resume's step is never taken
for a yes. It says that there's something to read, and it's no order.

tafs cloud reads `GET /v1/approved-steps/{tenant}` back with the same step: the draft's `status`, `version`, `rules_digest`, `agent_id`,
`confirmed_by`, `confirmed_at` and what it `retires`. Never its Cards, or a word of what its person read. What it makes is what goes
with that version, and nothing where they differ.

## Until it's taken

A 2xx is taken, also where there was nothing to do. Anything else is sent again each minute, for a day; after that it's settled when
somebody opens the chat, since nothing is to start days after a yes. Those from before this are marked as told as the column is added.
With no address set nobody is told, and the app's own call goes on as before. Setting it sends the last day's that are owed, so the
receiver answers one that it made already as taken.
