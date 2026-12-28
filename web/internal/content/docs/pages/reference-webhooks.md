# Webhooks

An alert target is a URL KIFF posts to when a call is held or a Card warns.
For developers who want held calls and warnings in their own app.
Create one with `POST /v1/me/alert-targets` and check each delivery's signature.

## Held calls

A target with outcome `owner_required` receives each held call: `hold`
with its `id`, `review_url` and `expires_at`, and the tool's `title`, what
people call it, when KIFF knows one: show that and not `action`, the tool's
name in KIFF. Add `hold_answered` to also get `kiff.hold.answered` with the
new `status`. Payloads never carry the call's arguments; read them through
[API fields](/docs/reference-api-fields#held-calls).

## A computer's ask

A phone app's target may add `ask_waiting`: it gets `kiff.ask.waiting`
with the ask's `id`, the phone's device and the person, once per ask, when
a computer that phone paired asks it to approve an act. The payload never
carries the request; the phone reads it with `GET /v1/me/asks?for=me`
([Device signatures](/docs/reference-device-signatures)).

Answer `ask_waiting` with `{"sent": <how many phones took it>, "quiet": <how
many of those show no alert>, "phone": "known"}`, and the computer that asks can
say that no phone was told. `"not_known"` is that you can't say which of them is
the phone asked. Any other answer says nothing of it.

With `ask_passed` it gets `kiff.ask.passed` when an ask that ran out went on
to another of the person's phones, picked on the computer: `ask` has its `id`,
the `phone` it went to, `computer_name`, `phone_name` and `phone_added_at`. Tell
the person's other phones, each in its language, with a way to say that it
wasn't them. However that ask ends before its time, `kiff.ask.ended` has
`passed: true`: take the alert off each of them.

## Somebody joined

A target may add `member_joined`: it gets `kiff.member.joined` within a
minute of somebody coming into an account that already had somebody, by an
invitation accepted or a suspension lifted. `member.subject` is who joined.

## Card warnings

A target opts in to [budget warnings](/docs/card-limits#budget-warnings):

```json
{"url": "https://example.com/kiff-warnings", "action": "card_budget", "outcomes": ["card_warning"]}
```

## Signing

Creating a target returns its `signing_secret` once. Each request
carries `KIFF-Signature: t=<unix seconds>,v1=<hex>`, the HMAC-SHA256 of
`<t>.<body>`. Recompute it, compare in constant time, and refuse an old
`t`. `POST /v1/me/alert-targets/{id}/rotate-secret` replaces the secret.

## Retries

A failed delivery is retried for about a day, then the target is
switched off; `POST /v1/me/alert-targets/{id}/enable` turns it back on.
Drop duplicates by `event_id`.

A phone app registers its own target; see
[Device signatures](/docs/reference-device-signatures#7-held-call-alerts-for-a-phone-app).
