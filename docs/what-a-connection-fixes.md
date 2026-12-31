# What a tool's connection fixes

A person can connect a tool narrowed to one job: a discount of 50% for two months, one folder, one currency. The relay that
makes the call holds those values and sets them in what the vendor gets, after KIFF has decided. So KIFF is told each one,
shows it to whoever is asked about a call, and signs it.

- **The relay says each value** when it registers or updates the tool, in `vendor_pins`:
  `{"path": "parameters.percent_off", "value": 50, "fixed": true}`. `path` is the vendor's own, its names joined by dots, at
  most four deep. `value` is any JSON but null: a number stays as it's written, and one that JSON can't carry exactly goes as
  text. At most 32 pins a tool, and 4 KB for all of them together, since a permit travels in a header
  (`contract.VendorPinsRefusal`). What KIFF has among the tool's `fixed_arguments` isn't said again here.
- **A pin without `fixed`** is the relay's own (the account a call acts in, a mark that takes the operation's id): signed, and
  shown to nobody.
- **The permit signs them all, on every account**, in its `pins`, by path. The relay sends only what matches them.
- **A held call shows the fixed ones**, as they were bound to it when it was asked: among its `arguments`, each by the last
  name of its path, or by the whole path where that name is taken, so every app draws them; and last in KIFF's own `details`,
  under who set them (`api/internal/handlers/held_fixed.go`). A call that was asked without them says that there are some it
  can't show. **`reason_text` says both too**, which of the values were set then and that some can't be shown: an app that
  writes the arguments out itself shows the reason, and not `details`. Where they can't be read, neither can the call's arguments.
- **A yes is for what was shown.** If a fixed value is changed, added or taken away before the call is sent, that yes sends
  nothing, and the call is asked anew (`permit.Binding.Same`).
- **A call can't set one itself:** it's refused, with the path (`Tool.setsPinned`).
- **They lower no call's class.** One that says otherwise than the call does can only keep it from being lowered.
- **The receipt keeps a code of them, `fixed_hash`,** and not the values, since a receipt can't be erased and a fixed value can
  be somebody's address. It's an HMAC-SHA-256 of `{path: value}` in RFC 8785 form, under a key made for that call and kept
  beside the values (`permit.FixedMAC`): with the two, a receipt can be checked, and once they're erased nobody can find a
  value by trying.

## A held call that uses a record made before

A taf makes a coupon by itself, 50% for two months, and later asks to put it on a customer's subscription. That call names the
coupon by its id, and an id tells its person nothing. So the card says what the coupon was made with:

> coupon VqNeYlyu · Made by this taf on 31 Dec 2026, 06:40, with these values set when the app was connected: duration_in_months 2, percent_off 50

- **When a call makes a record,** the gateway keeps a hash of the record's id, `made`, that's the account's own
  (`contract.MadeRecord`), and nothing else of the answer, which is dropped after some days. The id is the answer's own `id`, at
  its top or one level down under `response_data`, `data` or `result`. A look and a delete make none, and neither does a call
  that named that id itself: it changed the record (`gateway/internal/gateway/made.go`).
- **When a held call is read,** the values in its arguments that can be an id are looked for among those hashes
  (`api/internal/tooloutcome/made.go`). One is said only where a single call answered it: made by the same agent, to the same
  audience, let through by KIFF, and whose step a Card in force still grants that agent.
- **The values are those KIFF bound and signed for the call that made it,** never what the app answered. Where its connection fixed
  none, the card names the step, and says that its values can't be shown.
- **It says "made with", and not "is":** a record can be changed after. The values stand in `reason_text` and in `details`,
  beside the argument that names the record, and never among the `arguments`, since they aren't sent.
- **It decides nothing.** The class, the Card and the yes are what they were. What can't be read or told for sure isn't said, and
  the card reads as it did.

Held by `TestWhatACallMade`, `TestAHeldCallSaysWhatItsRecordWasMadeWith` and, end to end,
`TestAHeldCallSaysWhatTheRecordItNamesWasMadeWith`.
