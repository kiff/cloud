// Package contract is what a connector sends KIFF to connect a tool, and the
// rules KIFF checks it by that need no network and no store. KIFF's gateway
// calls these rules, and a connector imports this module at a pinned commit, so
// both sides run the same copy. The vector files in testdata are the cases both
// sides test against.
//
// It depends on the standard library only (TestStandardLibraryOnly).
package contract
