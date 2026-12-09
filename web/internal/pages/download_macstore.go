package pages

// MacAppStore is whether the macOS 13 app is offered through tafs's App Store
// listing (KIFF_APP_STORE_LIVE=on). The listing is one for iPhone, iPad and
// Mac: on a Mac it opens the Mac App Store, which sells the current build. On,
// the macOS 13 row links AppStoreURL, with no file's version, size or digest,
// and the Catalyst dmg on kiff/tafs leaves the page. Off, the row stays as its
// release gives it.
var MacAppStore = false
