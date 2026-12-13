// Package thumb fetches one small picture of a product from its shop, for
// the purchase companion's product cards: one small picture per product,
// fetched by KIFF, used once, never kept; tafs cloud passes it through.
//
// The picture's address comes from a shop's page or feed, so it is
// untrusted. Without a guard, it could point KIFF at its own network, at
// cloud metadata, or at a page that isn't a picture. What this package
// holds to:
//
//   - https only, on the default port, with no user or password in it;
//   - the host is one of the shop's own hosts (or a subdomain of one), as
//     KIFF's shop list holds them, never as a caller names them;
//   - every connection is checked on the address actually dialed, so a
//     name that resolves to a private, loopback, link-local, metadata or
//     reserved address is refused, DNS rebinding included;
//   - no redirect is followed, no proxy is used, and no cookie is sent: the
//     shop never sees the person;
//   - the download has a time limit and a byte cap;
//   - the bytes must be a JPEG, PNG, GIF or WebP by their own signature,
//     whatever the response says it is; the picture's size is read before
//     it's decoded, so a small file that unpacks huge is refused;
//   - only the picture's pixels go out: shrunk to at most Side pixels and
//     re-encoded as a JPEG, so nothing else in the file (metadata, a second
//     frame, a script) leaves;
//   - nothing is kept: no store, no cache.
package thumb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // registers GIF for image.Decode
	"image/jpeg"
	_ "image/png" // registers PNG for image.Decode
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers WebP for image.Decode
)

// Why a picture was refused. The handler answers these codes; none names
// the address.
const (
	ReasonBadURL       = "bad_url"         // not an absolute https address on the default port
	ReasonOffShop      = "not_shop_host"   // the host isn't one of the shop's
	ReasonBlocked      = "blocked_address" // the host is, or resolves to, a private or reserved address
	ReasonFetchFailed  = "fetch_failed"    // no answer, a redirect, or not a 200
	ReasonShopBusy     = "shop_busy"       // the shop answered 429 or 503, or didn't answer in time
	ReasonTooBig       = "too_big"         // more bytes or pixels than allowed
	ReasonNotAPicture  = "not_a_picture"   // the bytes aren't a JPEG, PNG, GIF or WebP
	ReasonUnreadable   = "unreadable"      // the picture's bytes don't decode
	ReasonBadShopHosts = "bad_shop_hosts"  // no shop host, or one that isn't a plain host name
	ReasonNotThisPage  = "not_this_page"   // no live registration of the account holds the host (row 24)
)

// Refused is a picture KIFF won't fetch or pass on. RetryAfter is set only
// with ReasonShopBusy, from the shop's Retry-After when it gave one.
type Refused struct {
	Reason     string
	RetryAfter time.Duration
}

func (r *Refused) Error() string { return "thumb: refused: " + r.Reason }

func refused(reason string) error { return &Refused{Reason: reason} }

// Defaults, from the commerce contract's "one small thumbnail": a card's
// picture is drawn at most a few hundred points wide.
const (
	DefaultSide      = 256
	DefaultMaxBytes  = 5 << 20 // 5 MiB downloaded at most
	DefaultMaxPixels = 16 << 20
	DefaultTimeout   = 8 * time.Second
	maxShopHosts     = 10
	userAgent        = "KIFF-thumb/1 (+https://kiff.dev)"
)

// Fetcher fetches and re-encodes pictures. The zero value isn't usable:
// build it with New.
type Fetcher struct {
	client    *http.Client
	side      int
	maxBytes  int64
	maxPixels int
	// allowPrivate is the local-development and test escape hatch: plain
	// http and private addresses. Always false in production.
	allowPrivate bool
	timeout      time.Duration
	// dial is the guarded dialer; a test wraps it to point a shop's name at
	// its own server, still through the guard.
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Option changes a Fetcher.
type Option func(*Fetcher)

// WithAllowPrivate allows http and private addresses, for tests and local
// development only.
func WithAllowPrivate() Option { return func(f *Fetcher) { f.allowPrivate = true } }

// WithLimits sets the side, byte and pixel caps (tests).
func WithLimits(side int, maxBytes int64, maxPixels int) Option {
	return func(f *Fetcher) { f.side, f.maxBytes, f.maxPixels = side, maxBytes, maxPixels }
}

// WithTimeout sets how long a shop has to answer (tests).
func WithTimeout(d time.Duration) Option { return func(f *Fetcher) { f.timeout = d } }

// New builds a Fetcher with its own guarded client.
func New(opts ...Option) *Fetcher {
	f := &Fetcher{side: DefaultSide, maxBytes: DefaultMaxBytes, maxPixels: DefaultMaxPixels, timeout: DefaultTimeout}
	for _, o := range opts {
		o(f)
	}
	dialer := &net.Dialer{Timeout: f.timeout, Control: f.dialControl}
	f.dial = dialer.DialContext
	f.client = &http.Client{
		Timeout: f.timeout,
		Transport: &http.Transport{
			Proxy:                  nil, // a proxy would dial for us, past the address check
			DialContext:            func(ctx context.Context, network, addr string) (net.Conn, error) { return f.dial(ctx, network, addr) },
			TLSHandshakeTimeout:    f.timeout,
			ResponseHeaderTimeout:  f.timeout,
			MaxResponseHeaderBytes: 64 << 10,
			DisableKeepAlives:      true,
			ForceAttemptHTTP2:      true,
		},
		// A redirect could lead off the shop's hosts: it's never followed.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Jar:           nil,
	}
	return f
}

var blockedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
		"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"::/128", "::1/128", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001:db8::/32",
		"fc00::/7", "fe80::/10", "ff00::/8",
		// 6to4 can carry a private IPv4 address; site-local is deprecated but still private.
		"2002::/16", "fec0::/10",
		// Teredo carries an IPv4 address too.
		"2001::/32",
	} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

// Blocked reports whether ip must never be dialed. IPv4-mapped IPv6
// addresses are checked as IPv4.
func Blocked(ip netip.Addr) bool {
	if !ip.IsValid() {
		return true
	}
	ip = ip.Unmap()
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

var errBlocked = errors.New("thumb: blocked address")

// dialControl runs on every connection, on the address actually dialed.
func (f *Fetcher) dialControl(_, address string, _ syscall.RawConn) error {
	if f.allowPrivate {
		return nil
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return errBlocked
	}
	if Blocked(ap.Addr()) || ap.Port() != 443 {
		return errBlocked
	}
	return nil
}

// ShopHosts checks the shop's hosts the caller names: 1 to 10 plain,
// lowercase DNS names (no scheme, port, path, IP address or wildcard).
func ShopHosts(hosts []string) ([]string, error) {
	if len(hosts) == 0 || len(hosts) > maxShopHosts {
		return nil, refused(ReasonBadShopHosts)
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if !plainHost(h) {
			return nil, refused(ReasonBadShopHosts)
		}
		out = append(out, h)
	}
	return out, nil
}

func plainHost(h string) bool {
	if len(h) == 0 || len(h) > 253 || strings.ToLower(h) != h || !strings.Contains(h, ".") || allDigits(h[strings.LastIndexByte(h, '.')+1:]) {
		return false
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func allDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// onShop reports whether host is one of the shop's hosts or a subdomain of
// one.
func onShop(host string, shopHosts []string) bool {
	for _, s := range shopHosts {
		if host == s || strings.HasSuffix(host, "."+s) {
			return true
		}
	}
	return false
}

// checkURL parses the picture's address and holds it to the rules above.
func (f *Fetcher) checkURL(raw string, shopHosts []string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Host == "" || u.User != nil || u.Opaque != "" {
		return nil, refused(ReasonBadURL)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && f.allowPrivate:
	default:
		return nil, refused(ReasonBadURL)
	}
	if p := u.Port(); p != "" && !(p == "443" && u.Scheme == "https") && !f.allowPrivate {
		return nil, refused(ReasonBadURL)
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		// A shop's host is a name, never an address: an address is refused,
		// as blocked when it's a private or reserved one.
		if Blocked(ip) {
			return nil, refused(ReasonBlocked)
		}
		return nil, refused(ReasonOffShop)
	}
	// A plain DNS name only: an IP in another notation (2130706433, 0x7f.1),
	// a non-ASCII name (a shop's host is kept in punycode) or a name with no
	// letter in its last label is refused, before any lookup.
	if !plainHost(host) || allDigits(host[strings.LastIndexByte(host, '.')+1:]) {
		return nil, refused(ReasonOffShop)
	}
	if !onShop(host, shopHosts) {
		return nil, refused(ReasonOffShop)
	}
	u.Fragment = ""
	return u, nil
}

// Host is the address's host alone, for a log line: never the path or
// query, which can carry a person's search.
func Host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// Check is Fetch's address check alone: a URL it refuses would be refused
// by Fetch without any request.
func (f *Fetcher) Check(imageURL string, shopHosts []string) error {
	hosts, err := ShopHosts(shopHosts)
	if err != nil {
		return err
	}
	_, err = f.checkURL(imageURL, hosts)
	return err
}

// Fetch gets the picture at imageURL from one of the shop's hosts and
// answers it re-encoded as a JPEG of at most the Fetcher's side. Any
// refusal is a *Refused.
func (f *Fetcher) Fetch(ctx context.Context, imageURL string, shopHosts []string) ([]byte, error) {
	hosts, err := ShopHosts(shopHosts)
	if err != nil {
		return nil, err
	}
	u, err := f.checkURL(imageURL, hosts)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, refused(ReasonBadURL)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "image/jpeg, image/png, image/gif, image/webp")
	resp, err := f.client.Do(req)
	if err != nil {
		if errors.Is(err, errBlocked) {
			return nil, refused(ReasonBlocked)
		}
		if timedOut(ctx, err) {
			return nil, &Refused{Reason: ReasonShopBusy}
		}
		return nil, refused(ReasonFetchFailed)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		return nil, &Refused{Reason: ReasonShopBusy, RetryAfter: retryAfter(resp.Header.Get("Retry-After"))}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, refused(ReasonFetchFailed)
	}
	if resp.ContentLength > f.maxBytes {
		return nil, refused(ReasonTooBig)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes+1))
	if err != nil {
		if errors.Is(err, errBlocked) {
			return nil, refused(ReasonBlocked)
		}
		return nil, refused(ReasonFetchFailed)
	}
	if int64(len(body)) > f.maxBytes {
		return nil, refused(ReasonTooBig)
	}
	return f.reencode(body)
}

// timedOut is a shop that didn't answer in time. When the caller's own
// context has ended (cancelled, or its own deadline passed), it's the
// caller giving up, not the shop being busy, and no shop is paused for it.
func timedOut(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return false
	}
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout()
}

// retryAfter reads a Retry-After in seconds; a date or anything else is 0,
// and the pacer's own back-off applies.
func retryAfter(v string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return 0
	}
	if n > 3600 {
		n = 3600
	}
	return time.Duration(n) * time.Second
}

// Kind names the raster the bytes are by their own signature, or "".
func Kind(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "jpeg"
	case len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}):
		return "png"
	case len(b) >= 6 && (bytes.Equal(b[:6], []byte("GIF87a")) || bytes.Equal(b[:6], []byte("GIF89a"))):
		return "gif"
	case len(b) >= 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "webp"
	}
	return ""
}

// reencode checks the bytes, decodes them within the pixel cap, shrinks
// them and writes a fresh JPEG.
func (f *Fetcher) reencode(b []byte) ([]byte, error) {
	kind := Kind(b)
	if kind == "" {
		return nil, refused(ReasonNotAPicture)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != kind {
		return nil, refused(ReasonUnreadable)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, refused(ReasonUnreadable)
	}
	if cfg.Width > f.maxPixels/cfg.Height {
		return nil, refused(ReasonTooBig)
	}
	// A WebP's canvas size (what DecodeConfig reads) isn't the size its
	// decoder allocates: that's each frame's own. Every frame is read and
	// held to the same cap, and an animated WebP is refused.
	if kind == "webp" {
		if err := webpFrames(b, f.maxPixels); err != nil {
			return nil, err
		}
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, refused(ReasonUnreadable)
	}
	w, h := fit(src.Bounds().Dx(), src.Bounds().Dy(), f.side)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// A transparent picture goes on white, as a card draws it.
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82}); err != nil {
		return nil, fmt.Errorf("thumb: encode: %w", err)
	}
	return out.Bytes(), nil
}

// fit shrinks w×h to fit in side×side, keeping its shape; never enlarges.
func fit(w, h, side int) (int, int) {
	if w <= side && h <= side {
		return w, h
	}
	if w >= h {
		return side, max(1, h*side/w)
	}
	return max(1, w*side/h), side
}

// webpFrames walks a WebP's chunks and holds every VP8 or VP8L frame's own
// size to maxPixels. An animation (ANIM or ANMF) is refused: a card shows
// one still picture.
func webpFrames(b []byte, maxPixels int) error {
	if len(b) < 12 {
		return refused(ReasonUnreadable)
	}
	frames := 0
	for off := 12; off+8 <= len(b); {
		id := string(b[off : off+4])
		n := int(uint32(b[off+4]) | uint32(b[off+5])<<8 | uint32(b[off+6])<<16 | uint32(b[off+7])<<24)
		data := off + 8
		if n < 0 || data+n > len(b) || data+n < data {
			return refused(ReasonUnreadable)
		}
		chunk := b[data : data+n]
		var w, h int
		switch id {
		case "ANIM", "ANMF":
			return refused(ReasonNotAPicture)
		case "VP8 ":
			// A 3-byte frame tag, the start code 9d 01 2a, then 14-bit sizes.
			if len(chunk) < 10 || chunk[3] != 0x9d || chunk[4] != 0x01 || chunk[5] != 0x2a {
				return refused(ReasonUnreadable)
			}
			w = int(uint16(chunk[6])|uint16(chunk[7])<<8) & 0x3fff
			h = int(uint16(chunk[8])|uint16(chunk[9])<<8) & 0x3fff
		case "VP8L":
			// The signature 0x2f, then 14-bit width-1 and height-1.
			if len(chunk) < 5 || chunk[0] != 0x2f {
				return refused(ReasonUnreadable)
			}
			bits := uint32(chunk[1]) | uint32(chunk[2])<<8 | uint32(chunk[3])<<16 | uint32(chunk[4])<<24
			w = int(bits&0x3fff) + 1
			h = int(bits>>14&0x3fff) + 1
		}
		if id == "VP8 " || id == "VP8L" {
			frames++
			if w <= 0 || h <= 0 || w > maxPixels/h {
				return refused(ReasonTooBig)
			}
		}
		off = data + n + n%2 // chunks are padded to an even size
	}
	if frames != 1 {
		return refused(ReasonUnreadable)
	}
	return nil
}
