// Package contract is what a connector sends KIFF to connect a tool, and the
// rules KIFF checks it by that need no network and no store. KIFF's gateway
// calls these rules, and a connector imports this module at a pinned commit, so
// both sides run the same copy. The vector files in testdata are the cases both
// sides test against.
//
// Every browser tool name a connector registers has a class in KIFF's table, never the "unknown is closed" fallback,
// with one exception on purpose: browse_act (filling in and clicking on a page) has no rule of its own, so it stays
// closed on the universal classes until the owner opens irreversible. Its case says so (unknown_on_purpose); any
// other name falling to unknown fails the gateway's test. Each browser case also marks its tool as KIFF classes it:
// a write registered without read_only and listed without readOnlyHint, a read with both, since a connector builds
// its registrations from these cases and a Card is drafted from the mark (the gateway's
// TestTheContractsBrowserCasesMarkEachToolAsKIFFClassesIt).
//
// It depends on the standard library only (TestStandardLibraryOnly).
package contract
