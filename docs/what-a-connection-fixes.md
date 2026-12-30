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
