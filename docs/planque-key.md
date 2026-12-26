# planque's key for an account

planque works for an account with one connector key (`auth.RoleConnector`). With it, it asks KIFF whether a signature is a
device's of theirs, and registers the tools their person approved. It does nothing else.

An app can make that key and hand it over (`POST /v1/keys`, then planque's enrolment). **planque can also be given it at the first
signature of a device of the account's,** so an account that no app set up isn't stopped before its first yes.

## `POST /v1/planque/connector-key`

Signed by planque alone: `Planque-Request-Id`, `Planque-Request-Timestamp` and `Planque-Request-Signature`, which is
`v1,` and the base64 of HMAC-SHA256 with planque's signing secret over `connector-key:<id>.<timestamp>.<body>`. The route is
there only where `KIFF_PLANQUE_EVENT_SECRET` is set.

| In | |
|---|---|
| `account` | whose key |
| `device_id`, `message`, `signature` | a request to planque's own API that a device signed, as it signed it: `message` is the base64 of the bytes |

| Out | |
|---|---|
| 201 `{key}` | the account's first connector key, shown once |
| 401 | planque's signature isn't one, or is more than a minute from KIFF's clock |
| 403 `{error}` | no key, and why: below |
| 409 `key_just_made` | one was given a moment ago and may still be on its way: ask again |
| 503 | something couldn't be read: nothing was made |

**What makes a key is the signed message,** held to what making one takes on `POST /v1/keys`. planque's signature by itself gives
nothing, and neither does an agent's key or a person's session.

| `error` | |
|---|---|
| `not_this_account` | the message isn't a request to a planque of ours, for that account |
| `signed_at_out_of_range` | it's dated more than a minute before or after KIFF's clock. planque asks as it receives the request, so a real one is seconds old |
| `unknown_device`, `signature_invalid` | the device isn't the account's, or didn't sign it |
| `not_a_member`, `not_allowed` | its person may not connect tools, or may not make keys |
| `view_only` | no session of the device approves anything itself |
| `signature_replayed` | the message was sent before |
| `key_before` | the account has a connector key, or had one that was used or taken away |
| `account_deleted` | the account is being deleted, or is |

**One for an account.** The check and the making are one step. One that planque never got, since its answer was lost, goes as the
next is made, and its row stays, as "planque, never received". One that somebody took away isn't followed by another: an app hands the next one over.

It's in the account's own list of keys, as "planque", with the person whose device signed. The account's record says each key given,
for which device, and which it took the place of (`account.planque_key_given`). One that can't be written there isn't given.
