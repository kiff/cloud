# A change says what changes

Whoever drafts for an owner used to write all of an agent's rules again at each change, and what it got wrong of what nobody had
mentioned became the change. So a draft may say what changes, and KIFF keeps every other rule from the Cards in force.

`POST /v1/me/agent-drafts/preview` and `POST /v1/me/agent-drafts` take `change` in place of `rules`:

```json
{"agent_id": "refunds", "label": "Refunds",
 "change": {"from": "<as the preview said it>",
            "put": [{"tool": "refund_charge", "limits": [{"of": "sum(amount)", "most": 10000, "currency": "EUR", "window": "calendar_day", "past": "asks"}]}],
            "away": [{"tool": "read_charge"}, {"tool": "refund_charge", "limit": {"of": "count", "window": "calendar_day", "past": "asks"}}]},
 "actions": [{"tool": "refund_charge", "on": "Shop", "action": "refund_charge_k3f9"}, {"tool": "read_charge", "on": "Shop", "action": "read_charge_k3f9"}]}
```

- **`put`** has each tool that something changes on, with the fields that change and no other. A limit takes the place of the one with
  its name, or is one more; what it leaves out (its figure, its currency, the tools it counts `with`) stays. A new sum of money
  says its currency, or it's refused: without one, nobody can tell what the figure is in. `"with": []` makes a
  total count its own tool alone. A tool that has no rule has its whole one here.
- **`away`** has each tool that goes and, with `limit`, one limit of a tool that stays. A total over several tools stays over the others
  when one goes.
- **A limit's name** is what it counts, over which time, what happens past it, and for each of what (`of`, `window`, `past`, `per`).
  The figure is no part of it: of two limits on the money of one day, one asks and the other refuses.
- **`actions`** has every tool that the agent's connections give it, by the name its owner reads and by KIFF's. A tool in force that it
  doesn't name goes by KIFF's.
- **A new address, or that one was given (`deliver_to`, `delivers`),** is a change by itself: `change` is then `{}`, with `from`.

## What it answers

Beside what any draft of rules answers:

| Field | What it says |
|---|---|
| `rules`, `rules_digest`, `actions` | the whole list as it would stand |
| `from` | the Cards it was read over, each at its revision. The draft has to carry it |
| `stays` | in the rules' order, what stays as its owner signed it: `each_call` for the rule but for its limits (whether it runs, how long it waits, what it buys), `limits` by their places, and `kept`, since KIFF put it there itself. On the draft too |
| `widens` | on the preview too: the lines that stand above the yes |
| `not_connected` | the tools whose app isn't connected now, on the draft too, as long as it waits. Each stays as it was signed |

Only a Card that comes out otherwise with the change than without it is drafted. Every other one stands, with its signature and what it
counted. What the draft says of `stays` is in the version that its owner signs, and `suggested`
may call none of it the assistant's. A mark with its owner's own words is taken there too: people often name the old figure beside
the new one. A term that the change names again as it stands is one that stays. A `most` left out keeps the figure in force; one of
0 is refused, with `each_call` as what to say in its place.

## What it refuses

| Answer | When |
|---|---|
| 422 `rules_not_held`, with `problems` | all that's wrong, at once. `code` is `not_there` (`can` has what's there), `two_fit` (`can` tells them apart), `twice` or `not_connected`; with no code, a rule that KIFF can't hold, as for whole rules |
| 409 `rules_moved` | a Card was signed, changed or ended since `from` was read. Nothing is drafted |
| 409 `nothing_to_sign` | these rules are in force already |
| 409 `no_rules_yet` | the agent has none: send `rules` |
| 409 `card_not_a_rule` | a Card of its says something that no rule does |
| 400 `from_missing`, `rules_alone` | a draft without `from`; a change beside rules or Cards |

A sum on a tool whose app isn't connected can't be told, since its currency comes from the tool: that Card stays untouched, and a
change of it is `not_connected`.

Whole `rules` go on as before, with `left_out`, for whoever still sends them. Where the agent has Cards in force they're answered
with `stays` too, without `kept`: what's the same as in force is said, so that nobody asks its owner again whose idea it was, and a
mark on it is still taken.
