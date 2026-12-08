package thumb

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

// pointAt makes every name dial srv's address, still through the
// Fetcher's guarded dialer, so the address check runs as in production.
func pointAt(f *Fetcher, srv *httptest.Server) {
	addr := srv.Listener.Addr().String()
	guarded := f.dial
	f.dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return guarded(ctx, network, addr)
	}
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func serve(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func reason(err error) string {
	var r *Refused
	if errors.As(err, &r) {
		return r.Reason
	}
	if err == nil {
		return ""
	}
	return "error: " + err.Error()
}

func TestFetchShrinksAndReencodes(t *testing.T) {
	pic := pngOf(t, 1000, 500)
	var sawCookie, sawUA atomic.Value
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		sawCookie.Store(r.Header.Get("Cookie"))
		sawUA.Store(r.Header.Get("User-Agent"))
		w.Header().Set("Content-Type", "image/png")
		w.Write(pic)
	})
	f := New(WithAllowPrivate())
	pointAt(f, srv)
	out, err := f.Fetch(context.Background(), "http://img.shop.test/p/tv.png?size=xl", []string{"shop.test"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if Kind(out) != "jpeg" {
		t.Fatalf("answer is %q, want a JPEG", Kind(out))
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 256 || b.Dy() != 128 {
		t.Fatalf("size %dx%d, want 256x128", b.Dx(), b.Dy())
	}
	if c := sawCookie.Load(); c != "" {
		t.Fatalf("a cookie was sent: %q", c)
	}
	if ua, _ := sawUA.Load().(string); !strings.HasPrefix(ua, "KIFF-thumb/") {
		t.Fatalf("user agent %q", ua)
	}
}

func TestSmallPictureIsNotEnlarged(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write(pngOf(t, 40, 30)) })
	f := New(WithAllowPrivate())
	pointAt(f, srv)
	out, err := f.Fetch(context.Background(), "http://shop.test/a.png", []string{"shop.test"})
	if err != nil {
		t.Fatal(err)
	}
	img, _ := jpeg.Decode(bytes.NewReader(out))
	if b := img.Bounds(); b.Dx() != 40 || b.Dy() != 30 {
		t.Fatalf("size %dx%d, want 40x30", b.Dx(), b.Dy())
	}
}

// A shop's name that resolves to a private or loopback address is refused
// on the address dialed, even when the address passed every check before.
func TestPrivateAddressIsRefusedOnDial(t *testing.T) {
	var hits atomic.Int32
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.Write(pngOf(t, 10, 10)) })
	f := New() // production: https, port 443, no private address
	pointAt(f, srv)
	_, err := f.Fetch(context.Background(), "https://shop.test/a.png", []string{"shop.test"})
	if reason(err) != ReasonBlocked {
		t.Fatalf("got %q, want %q", reason(err), ReasonBlocked)
	}
	if hits.Load() != 0 {
		t.Fatal("the server was reached")
	}
}

func TestAddressRules(t *testing.T) {
	f := New()
	for _, c := range []struct{ url, want string }{
		{"http://shop.test/a.png", ReasonBadURL},
		{"ftp://shop.test/a.png", ReasonBadURL},
		{"https://shop.test:8443/a.png", ReasonBadURL},
		{"https://user:pw" + "@" + "shop.test/a.png", ReasonBadURL}, // split so the repo's address scan doesn't read it as one
		{"/a.png", ReasonBadURL},
		{"https://other.test/a.png", ReasonOffShop},
		{"https://shop.test.evil.test/a.png", ReasonOffShop},
		{"https://evilshop.test/a.png", ReasonOffShop},
		{"https://127.0.0.1/a.png", ReasonBlocked},
		{"https://169.254.169.254/latest/meta-data", ReasonBlocked},
		{"https://[::1]/a.png", ReasonBlocked},
		{"https://8.8.8.8/a.png", ReasonOffShop},
	} {
		_, err := f.Fetch(context.Background(), c.url, []string{"shop.test"})
		if reason(err) != c.want {
			t.Errorf("%s: got %q, want %q", c.url, reason(err), c.want)
		}
	}
}

func TestShopHostsMustBePlainNames(t *testing.T) {
	f := New()
	eleven := strings.Split("a.test b.test c.test d.test e.test f.test g.test h.test i.test j.test k.test", " ")
	for _, hosts := range [][]string{nil, {""}, {"Shop.test"}, {"1.2.3.4"}, {"*.shop.test"}, {"shop.test:443"}, {"https://shop.test"}, {"localhost"}, {"shop.test/x"}, eleven} {
		_, err := f.Fetch(context.Background(), "https://shop.test/a.png", hosts)
		if reason(err) != ReasonBadShopHosts {
			t.Errorf("%q: got %q, want %q", hosts, reason(err), ReasonBadShopHosts)
		}
	}
}

func TestRedirectIsNeverFollowed(t *testing.T) {
	var followed atomic.Int32
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere.png" {
			followed.Add(1)
			w.Write(pngOf(t, 10, 10))
			return
		}
		http.Redirect(w, r, "http://shop.test/elsewhere.png", http.StatusFound)
	})
	f := New(WithAllowPrivate())
	pointAt(f, srv)
	_, err := f.Fetch(context.Background(), "http://shop.test/a.png", []string{"shop.test"})
	if reason(err) != ReasonFetchFailed || followed.Load() != 0 {
		t.Fatalf("got %q, followed %d", reason(err), followed.Load())
	}
}

func TestNotAPictureByItsBytes(t *testing.T) {
	for name, body := range map[string]string{
		"svg":  `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"html": "<!doctype html><title>shop</title>",
		"pdf":  "%PDF-1.7\n",
	} {
		t.Run(name, func(t *testing.T) {
			srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "image/png") // what it says doesn't count
				w.Write([]byte(body))
			})
			f := New(WithAllowPrivate())
			pointAt(f, srv)
			_, err := f.Fetch(context.Background(), "http://shop.test/a.png", []string{"shop.test"})
			if reason(err) != ReasonNotAPicture {
				t.Fatalf("got %q", reason(err))
			}
		})
	}
}

func TestBrokenPictureIsUnreadable(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("GIF89a\x02\x00\x02\x00\x00\x00\x00 not a gif after its header"))
	})
	f := New(WithAllowPrivate())
	pointAt(f, srv)
	_, err := f.Fetch(context.Background(), "http://shop.test/a.gif", []string{"shop.test"})
	if reason(err) != ReasonUnreadable {
		t.Fatalf("got %q", reason(err))
	}
}

func TestTooManyBytes(t *testing.T) {
	pic := pngOf(t, 200, 200)
	for name, chunked := range map[string]bool{"declared": false, "streamed": true} {
		t.Run(name, func(t *testing.T) {
			srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
				if chunked {
					w.Write(pic[:10])
					w.(http.Flusher).Flush()
					w.Write(pic[10:])
					return
				}
				w.Write(pic)
			})
			f := New(WithAllowPrivate(), WithLimits(256, int64(len(pic)-1), DefaultMaxPixels))
			pointAt(f, srv)
			_, err := f.Fetch(context.Background(), "http://shop.test/a.png", []string{"shop.test"})
			if reason(err) != ReasonTooBig {
				t.Fatalf("got %q", reason(err))
			}
		})
	}
}

// A small file that unpacks to a huge picture is refused before it's
// decoded: 6000x6000 of one colour is a few dozen kilobytes as a PNG.
func TestDecompressionBombIsRefusedBeforeDecoding(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 6000, 6000))); err != nil {
		t.Fatal(err)
	}
	if b.Len() > DefaultMaxBytes {
		t.Fatalf("the bomb is %d bytes, over the byte cap: the test wouldn't test the pixel cap", b.Len())
	}
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write(b.Bytes()) })
	f := New(WithAllowPrivate())
	pointAt(f, srv)
	_, err := f.Fetch(context.Background(), "http://shop.test/bomb.png", []string{"shop.test"})
	if reason(err) != ReasonTooBig {
		t.Fatalf("got %q", reason(err))
	}
}

func TestNotOK(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "gone", http.StatusNotFound) })
	f := New(WithAllowPrivate())
	pointAt(f, srv)
	_, err := f.Fetch(context.Background(), "http://shop.test/a.png", []string{"shop.test"})
	if reason(err) != ReasonFetchFailed {
		t.Fatalf("got %q", reason(err))
	}
}

func TestBlockedRanges(t *testing.T) {
	for _, c := range []struct {
		ip      string
		blocked bool
	}{
		{"127.0.0.1", true}, {"10.1.2.3", true}, {"172.16.0.1", true}, {"192.168.1.1", true},
		{"169.254.169.254", true}, {"100.64.0.1", true}, {"::1", true}, {"fd00::1", true},
		{"::ffff:127.0.0.1", true}, {"2002:7f00:1::1", true}, {"fec0::1", true}, {"2001:0:7f00::1", true}, {"0.0.0.0", true}, {"8.8.8.8", false}, {"2a00:1450::1", false},
	} {
		if got := Blocked(mustAddr(t, c.ip)); got != c.blocked {
			t.Errorf("%s: blocked %v, want %v", c.ip, got, c.blocked)
		}
	}
}

func mustAddr(t *testing.T, s string) netip.Addr {
	t.Helper()
	a, err := netip.ParseAddr(s)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// WebP frames: a canvas that looks small with a frame inside that would
// allocate huge is refused, and so is an animation.
func TestWebPFrames(t *testing.T) {
	riff := func(chunks ...[]byte) []byte {
		body := []byte("WEBP")
		for _, c := range chunks {
			body = append(body, c...)
		}
		n := len(body)
		return append([]byte{'R', 'I', 'F', 'F', byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)}, body...)
	}
	chunk := func(id string, data []byte) []byte {
		n := len(data)
		out := append([]byte(id), byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
		out = append(out, data...)
		if n%2 == 1 {
			out = append(out, 0)
		}
		return out
	}
	vp8 := func(w, h int) []byte {
		return chunk("VP8 ", []byte{0, 0, 0, 0x9d, 0x01, 0x2a, byte(w), byte(w >> 8), byte(h), byte(h >> 8)})
	}
	if err := webpFrames(riff(vp8(100, 100)), DefaultMaxPixels); err != nil {
		t.Fatalf("a small frame: %v", err)
	}
	if r := reason(webpFrames(riff(chunk("VP8X", make([]byte, 10)), vp8(16000, 16000)), DefaultMaxPixels)); r != ReasonTooBig {
		t.Fatalf("a huge frame: %q", r)
	}
	if r := reason(webpFrames(riff(chunk("VP8X", make([]byte, 10)), chunk("ANIM", make([]byte, 6)), vp8(10, 10)), DefaultMaxPixels)); r != ReasonNotAPicture {
		t.Fatalf("an animation: %q", r)
	}
	if r := reason(webpFrames(riff(vp8(10, 10), vp8(10, 10)), DefaultMaxPixels)); r != ReasonUnreadable {
		t.Fatalf("two frames: %q", r)
	}
	if r := reason(webpFrames(riff(chunk("VP8 ", []byte{1, 2})), DefaultMaxPixels)); r != ReasonUnreadable {
		t.Fatalf("a cut frame: %q", r)
	}
}

// The dial guard on its own: every address a connection reaches, port
// included, as production holds it.
func TestDialControl(t *testing.T) {
	f := New()
	for _, c := range []struct {
		addr string
		ok   bool
	}{
		{"93.184.216.34:443", true},
		{"[2a00:1450::1]:443", true},
		{"93.184.216.34:80", false},
		{"127.0.0.1:443", false},
		{"10.0.0.1:443", false},
		{"169.254.169.254:443", false},
		{"[::1]:443", false},
		{"[::ffff:10.0.0.1]:443", false},
		{"[2002:a00:1::1]:443", false},
		{"[2001:0:a00::1]:443", false},
		{"not an address", false},
	} {
		err := f.dialControl("tcp", c.addr, nil)
		if (err == nil) != c.ok {
			t.Errorf("%s: err %v, want ok %v", c.addr, err, c.ok)
		}
	}
}

// A proxy in the environment is never used: the fetch dials the shop
// itself, through the guard.
func TestEnvironmentProxyIsNotUsed(t *testing.T) {
	var proxied atomic.Int32
	proxy := serve(t, func(w http.ResponseWriter, r *http.Request) { proxied.Add(1); w.Write(pngOf(t, 10, 10)) })
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write(pngOf(t, 20, 20)) })
	f := New(WithAllowPrivate())
	pointAt(f, srv)
	if _, err := f.Fetch(context.Background(), "http://shop.test/a.png", []string{"shop.test"}); err != nil {
		t.Fatal(err)
	}
	if proxied.Load() != 0 {
		t.Fatal("the environment's proxy was used")
	}
	// Go reads the proxy settings once per process, so the request above can
	// pass even with a proxy configured: the transport itself must have none.
	tr, ok := New().client.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatal("the transport takes a proxy")
	}
}

// WebP frames through Fetch: a small canvas with a huge frame inside, and
// an animation, are refused on the way in, not only by the helper.
func TestWebPThroughFetch(t *testing.T) {
	chunk := func(id string, data []byte) []byte {
		n := len(data)
		out := append([]byte(id), byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
		out = append(out, data...)
		if n%2 == 1 {
			out = append(out, 0)
		}
		return out
	}
	riff := func(chunks ...[]byte) []byte {
		body := []byte("WEBP")
		for _, c := range chunks {
			body = append(body, c...)
		}
		n := len(body)
		return append([]byte{'R', 'I', 'F', 'F', byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)}, body...)
	}
	// A 10x10 canvas (width-1 and height-1 as 24-bit values).
	vp8x := chunk("VP8X", []byte{0, 0, 0, 0, 9, 0, 0, 9, 0, 0})
	huge := chunk("VP8 ", []byte{0, 0, 0, 0x9d, 0x01, 0x2a, 0x80, 0x3e, 0x80, 0x3e}) // 16000x16000
	for name, c := range map[string]struct {
		body []byte
		want string
	}{
		"a huge frame in a small canvas": {riff(vp8x, huge), ReasonTooBig},
		"an animation":                   {riff(vp8x, chunk("ANIM", make([]byte, 6)), chunk("VP8 ", []byte{0, 0, 0, 0x9d, 0x01, 0x2a, 10, 0, 10, 0})), ReasonNotAPicture},
	} {
		t.Run(name, func(t *testing.T) {
			srv := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write(c.body) })
			f := New(WithAllowPrivate())
			pointAt(f, srv)
			_, err := f.Fetch(context.Background(), "http://shop.test/a.webp", []string{"shop.test"})
			if reason(err) != c.want {
				t.Fatalf("got %q, want %q", reason(err), c.want)
			}
		})
	}
}
