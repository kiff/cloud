package pages

import (
	"context"
	"io"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/content/desktop"
)

// downloadWords are /tafs/download's words in one language. English is
// downloadEN; each other language has its own download_words_<lang>.go, a
// translation held to the English by TestTranslationsKeepTheEnglishPage.
// Product, store and system names stay as they are.
type downloadWords struct {
	Lang string
	// Title and Description are the page's head. Description is the phones'
	// two sentences; the computers' come from the release data (description).
	Title, Description string
	// DescAvailable ("Download tafs for %s."), DescComingOne ("The app for %s
	// is coming soon.") and DescComingMany ("The apps for %s are coming
	// soon.") end the description with the computers, %s being their names
	// joined by list. And is the language's "and" for that list.
	DescAvailable, DescComingOne, DescComingMany, And string
	// Head and Lead open the page.
	Head, Lead string
	// StartHere tags the phones' section, which every visitor sees first;
	// PhoneTitle heads it and PhoneBody follows.
	StartHere, PhoneTitle, PhoneBody string
	// WatchTitle, ComputerTitle and BrowserTitle head the watches', the
	// computers' and the Chrome extension's sections.
	WatchTitle, ComputerTitle, BrowserTitle string
	// ForYou names the visitor's computer beside the computers' heading:
	// "Looks like you're on {os}", {os} being Mac, Windows or Linux.
	ForYou string
	// Beta tags Windows' card while its installer isn't signed.
	Beta string
	// Chrome is the extension's line, the Chrome Web Store listing's own
	// short description, word for word.
	Chrome string
	// NotYet stands for a computer's app that has no file yet: it's coming,
	// with no download.
	NotYet string
	// NotAvailable stands for a computer's app the site says isn't available
	// (KIFF_DESKTOP_NOT_AVAILABLE).
	NotAvailable string
	// AvailableVersion, AvailableSize and AvailableSHA describe a released
	// computer's file: "Version %s", "%s" (its size, worded by sizeText), and
	// the SHA-256's label. CheckHow says how to check the file against it.
	// Empty in a language, the English stands until its translation comes.
	AvailableVersion, AvailableSize, AvailableSHA, CheckHow string
	// DownloadFor is the button for a computer's app: "Download for %s".
	DownloadFor string
	// UnsignedWindows stands under Windows' download while its installer
	// isn't signed (WindowsSigned off): a public beta, as every desktop beta
	// may ship, and what Windows asks before it runs. It's the release notes'
	// own line (kiff/tafs-windows release-notes), word for word.
	// NotarizedMac stands under macOS 12's download: signed and notarized by
	// Apple. Libfido2Linux stands under Linux's: what approving on it needs.
	// UpgradeLinux follows it from v1.1.0 on: a computer added before v1.1.0
	// gets its security key by being added again (tafs-linux's v1.1.0 notes).
	// SignedWindows stands there instead once it's signed (WindowsSigned on):
	// who signed it, by the name Windows shows as its publisher, as
	// NotarizedMac says it for macOS 12.
	UnsignedWindows, SignedWindows, NotarizedMac, Libfido2Linux, UpgradeLinux string
	// SignedBy and TheKey are Linux's signature line, in the file's details:
	// "SHA256SUMS is signed with the release key" (then the fingerprint and
	// the two files) and the key's link.
	SignedBy, TheKey string
	// QRAlt and QRCaption are the QR code a computer sees.
	QRAlt, QRCaption string
	// ChromeAlt and AppStoreAlt name the Chrome Web Store's and the App
	// Store's badges to a screen reader, in the page's language. The images
	// are the stores' own.
	ChromeAlt, AppStoreAlt string
	// MacAppStore is the macOS 13 row's button while it links the App Store
	// listing (MacAppStore): the store it opens, as Apple's own badge names it.
	MacAppStore string
	// FootVersions, FootNotes and FootCost are the footer's links: to each
	// file's version, size and SHA-256 further down (FootVersions also heads
	// them), to the release notes, and to the prices.
	FootVersions, FootNotes, FootCost string
	// ComingAppStore stands for the App Store badge until the listing is live.
	ComingAppStore string
	// IPhoneIPad names Apple's devices before their requirement: "iPhone and iPad, %s".
	IPhoneIPad string
	// Needs is each app's requirement, by OS: "android", "ios", "macos13" (the
	// Catalyst Mac app), "macos" (tafs-macos, for macOS 12), "windows",
	// "linux". The versions are the builds' own (download.templ).
	Needs map[string]string
}

var downloadEN = downloadWords{
	Lang:           "en",
	Title:          "Get tafs — KIFF",
	Description:    "Get tafs on Google Play for Android, and on the App Store for iPhone and iPad.",
	DescAvailable:  "Download tafs for %s.",
	DescComingOne:  "The app for %s is coming soon.",
	DescComingMany: "The apps for %s are coming soon.",
	And:            "and",
	Head:           "Get tafs",
	Lead:           "AI teammates for your business's routine jobs. Start on your phone: that's where you approve anything bigger.",
	StartHere:      "Start here",
	PhoneTitle:     "On your phone and tablet",
	PhoneBody:      "Set up your first taf in a few minutes. Approve, pause or change any of them from anywhere.",
	WatchTitle:     "On your watch",
	ComputerTitle:  "On your computer",
	ForYou:         "Looks like you're on {os}",
	Beta:           "Beta",
	BrowserTitle:   "In your browser",
	Chrome:         "Let your tafs work in your own Chrome, only on the sites you allow, with every risky step approved on your phone.",
	NotYet:         "Coming soon",
	NotAvailable:   "Not available",
	// The released file's lines.
	AvailableVersion: "Version %s",
	AvailableSize:    "%s",
	AvailableSHA:     "SHA-256:",
	CheckHow:         "Check that the file's SHA-256 matches before you open it.",
	DownloadFor:      "Download for %s",
	UnsignedWindows:  "This beta isn't signed yet. Windows may say it's from an unknown publisher: choose More info, then Run anyway. A signed version follows.",
	SignedWindows:    "Signed by Kiff Agents OÜ, with Microsoft-verified code signing.",
	NotarizedMac:     "Signed with Apple's Developer ID and notarized by Apple.",
	Libfido2Linux:    "To approve with a security key, Linux needs libfido2. Without it, you view on this computer and approve on your phone.",
	UpgradeLinux:     "Used tafs on this computer before? To approve with a security key, sign out in Account, then add this computer again from your phone with the key plugged in.",
	SignedBy:         "SHA256SUMS is signed with the release key",
	TheKey:           "the key",
	QRAlt:            "QR code that opens kiff.dev/tafs/download",
	QRCaption:        "On a computer? Scan with your phone's camera.",
	ChromeAlt:        "Available in the Chrome Web Store",
	AppStoreAlt:      "Download on the App Store",
	MacAppStore:      "Download on the Mac App Store",
	FootVersions:     "All versions, sizes and SHA-256",
	FootNotes:        "Release notes",
	FootCost:         "What it costs",
	ComingAppStore:   "Coming to the App Store",
	IPhoneIPad:       "iPhone and iPad, %s",
	Needs: map[string]string{
		"android": downloadAndroidNeeds,
		"ios":     downloadIOSNeeds,
		"macos13": "macOS 13 or later",
		"macos":   "macOS 12 (Monterey) only",
		"windows": "Windows 10 or 11",
		"linux":   "Ubuntu 24.04 or later",
	},
}

// needs is an app's requirement in this language, or the build's own words.
func (w downloadWords) needs(os, fallback string) string {
	if n, ok := w.Needs[os]; ok {
		return n
	}
	return fallback
}

// or is w's word, or the English when this language has none yet.
func or(w, en string) string {
	if w != "" {
		return w
	}
	return en
}

func (w downloadWords) notAvailable() string { return or(w.NotAvailable, downloadEN.NotAvailable) }

func (w downloadWords) version(v string) string {
	return strings.Replace(or(w.AvailableVersion, downloadEN.AvailableVersion), "%s", v, 1)
}

func (w downloadWords) size(n int64) string {
	return strings.Replace(or(w.AvailableSize, downloadEN.AvailableSize), "%s", sizeText(n), 1)
}

func (w downloadWords) chromeAlt() string { return or(w.ChromeAlt, downloadEN.ChromeAlt) }

func (w downloadWords) appStoreAlt() string { return or(w.AppStoreAlt, downloadEN.AppStoreAlt) }

// macAppStore is the macOS 13 row's button while it links the App Store.
func (w downloadWords) macAppStore() string { return or(w.MacAppStore, downloadEN.MacAppStore) }

// comingAppStore stands for the App Store badge until the listing is live.
func (w downloadWords) comingAppStore() string {
	return or(w.ComingAppStore, downloadEN.ComingAppStore)
}

func (w downloadWords) sha() string { return or(w.AvailableSHA, downloadEN.AvailableSHA) }

func (w downloadWords) checkHow() string { return or(w.CheckHow, downloadEN.CheckHow) }

// note is the line under a computer's download, if it has one: macOS 12's,
// and Linux's, with the upgrade line once its release is v1.1.0 or later
// (before, there's no security key to add again).
func (w downloadWords) note(os, version string) string {
	switch {
	case os == "windows" && !windowsSigned():
		return or(w.UnsignedWindows, downloadEN.UnsignedWindows)
	case os == "windows":
		return or(w.SignedWindows, downloadEN.SignedWindows)
	case os == "macos":
		return or(w.NotarizedMac, downloadEN.NotarizedMac)
	case os == "linux" && version != "" && !strings.HasPrefix(version, "v1.0."):
		return or(w.Libfido2Linux, downloadEN.Libfido2Linux) + " " + or(w.UpgradeLinux, downloadEN.UpgradeLinux)
	case os == "linux":
		return or(w.Libfido2Linux, downloadEN.Libfido2Linux)
	}
	return ""
}

func (w downloadWords) signedBy() string { return or(w.SignedBy, downloadEN.SignedBy) }
func (w downloadWords) theKey() string   { return or(w.TheKey, downloadEN.TheKey) }

// description is the page's meta, og and twitter description: the phones'
// sentences, then the computers whose release is out, then those still to
// come, each named from apps (the same release data the rows read). A
// computer that isn't available is in neither, and an empty group says
// nothing.
//
// A computer with more than one download (the Mac) is named once, by its
// Family: out if any of its downloads is, else coming if any is coming.
func (v DownloadView) description() string {
	w := v.words()
	var order []string
	state := map[string]string{}
	for _, a := range v.Desktop {
		name := a.Family
		if name == "" {
			name = a.Name
		}
		cur, seen := state[name]
		if !seen {
			order = append(order, name)
		}
		switch {
		case a.State == desktop.StateAvailable:
			state[name] = desktop.StateAvailable
		case a.State == desktop.StateComingSoon && cur != desktop.StateAvailable:
			state[name] = desktop.StateComingSoon
		case !seen:
			state[name] = a.State
		}
	}
	var avail, coming []string
	for _, name := range order {
		switch state[name] {
		case desktop.StateAvailable:
			avail = append(avail, name)
		case desktop.StateComingSoon:
			coming = append(coming, name)
		}
	}
	out := w.Description
	if len(avail) > 0 {
		out += " " + strings.Replace(or(w.DescAvailable, downloadEN.DescAvailable), "%s", w.list(avail), 1)
	}
	switch {
	case len(coming) == 1:
		out += " " + strings.Replace(or(w.DescComingOne, downloadEN.DescComingOne), "%s", coming[0], 1)
	case len(coming) > 1:
		out += " " + strings.Replace(or(w.DescComingMany, downloadEN.DescComingMany), "%s", w.list(coming), 1)
	}
	return out
}

// list joins names the way the language does: "A", "A and B", "A, B and C".
func (w downloadWords) list(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " " + or(w.And, downloadEN.And) + " " + names[len(names)-1]
}

// sizeText is a file's size as the page says it: "15 MB", "850 KB".
func sizeText(n int64) string {
	switch {
	case n >= 1_000_000:
		return strconv.FormatInt((n+500_000)/1_000_000, 10) + " MB"
	case n >= 1_000:
		return strconv.FormatInt((n+500)/1_000, 10) + " KB"
	}
	return strconv.FormatInt(n, 10) + " B"
}

func (w downloadWords) downloadFor(name string) string {
	return strings.Replace(w.DownloadFor, "%s", name, 1)
}

func (w downloadWords) iPhoneIPad() string {
	return strings.Replace(w.IPhoneIPad, "%s", w.needs("ios", downloadIOSNeeds), 1)
}

// pricingHref is the pricing page in w's language: /tafs/pricing, or
// /<lang>/tafs/pricing on a translated page.
func (w downloadWords) pricingHref() string {
	return components.LangPath(w.Lang, "/tafs/pricing")
}

type deviceKey struct{}

// WithDevice carries the device asking ("ios", "android", "macos",
// "windows", "linux" or "") to a page rendered without its request.
func WithDevice(ctx context.Context, device string) context.Context {
	return context.WithValue(ctx, deviceKey{}, device)
}

// DeviceFrom is the device WithDevice carried, or "".
func DeviceFrom(ctx context.Context) string {
	d, _ := ctx.Value(deviceKey{}).(string)
	return d
}

// downloadIn is /tafs/download in a language, for the device the request
// carried (WithDevice).
func downloadIn(w downloadWords, o OfferLinks) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, out io.Writer) error {
		v := DownloadView{PlayURL: o.PlayURL, AppStoreLive: o.AppStoreLive, Device: DeviceFrom(ctx), Desktop: DesktopApps(), W: w}
		return Download(v).Render(ctx, out)
	})
}
