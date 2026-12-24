# Keys

Which key does what: an agent's key, a read-only account key, and when keys expire.
For admins creating keys for agents and scripts.
Give each agent its own key; use a read-only account key for reports.

## Which key can use a Card

A key issued for an agent acts only as that agent: a proposal naming
anyone else in `actor_id` is refused with `actor_not_key_holder`. Drawing
on a [Card](/docs/kiff-cards) needs such a key; a key bound to no agent
is refused with `key_not_bound_to_agent`.

**Create a key for this agent**, on a Card's page, issues the right key.
To add a role to an existing key, use `PATCH /v1/keys/{id}` with
`{"add_roles": [...]}`. Roles can't be removed: revoke the key and issue
another.

## Read-only account key

For a script or report that reads the account: on **API keys**, choose
**Create API key**, then **Read-only account key**. It is shown once and
reads only `GET /v1/me`, `/v1/me/activity`, `/v1/me/card-exceptions`,
`/v1/me/mandates` (with statements) and `/v1/me/stream`. Anything else
answers `403 read_only_key`.

Over the API: `POST /v1/keys {"label": "…", "roles": ["viewer"]}` with
no `agent_id`.

## Connector key (for planque)

For an admin connecting planque to an account by hand: on **API keys**,
choose **Create API key**, then **Connector key (for planque)**. Only an
admin is offered it, and only an admin's request mints it. It is shown once.
Give it to planque within 15 minutes: a connector key never used stops
working after that.

An account that uses tafs has one already, named "planque": KIFF makes it when
a device that approves signs its first request there. If you revoke it, it
doesn't come back by itself.

It holds the `connector` role alone and is bound to no agent. It reaches
only what planque needs: to connect tools (the gateway's domains and permit
targets, profile words and the owner's approvals of them, Setup's read Card
on the owner's signed approval, a vendor's sign-out, and the hosts a page's
pictures came from); to check a device's signature, the owner's and each
agent's halt, and KIFF's kill switches; and to hold a hosted browser
session's credits, which that session then spends. Every other route
refuses it.

## Key expiry

Account keys always expire: in 90 days by default, at most a year. An
agent's key doesn't expire unless you set `expires_at`. An expired key
answers `401`.
