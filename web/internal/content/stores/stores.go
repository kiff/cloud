// Package stores says where tafs's apps stand in the app stores, from data: the
// file stores.json that kiff/tafs's store-state workflow writes from Google
// Play's and App Store Connect's own answers, read only, and attaches to the
// fixed prerelease "store-state". The site reads it every 10 minutes, as it
// reads the computers' releases (package desktop), so a store's change reaches
// the page with no code change and no deploy.
//
// Until a first good read, nothing is known (Known is false) and the page says
// nothing a store could make wrong: no "soon", no country count. A read that
// fails, or a file that isn't whole and well formed, keeps the last good state.
package stores

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Repo and Tag are where stores.json is attached: a prerelease, so it's never
// a repository's latest release and no download channel picks it up.
const (
	Repo  = "kiff/tafs"
	Tag   = "store-state"
	File  = "stores.json"
	maxIn = 64 << 10
)

// App is one app in one store.
type App struct {
	// Live is whether people can get it there now: Play's track "completed"
	// for its production release, App Store's READY_FOR_SALE.
	Live bool `json:"live"`
	// Version is the version the store offers, as the store names it.
	Version string `json:"version,omitempty"`
}

// Play is Google Play: the phone app, the Wear OS app and the countries
// production reaches.
type Play struct {
	// ReadAt is when Play was last read. A read skipped while a release's edit
	// was open leaves it as it was.
	ReadAt    time.Time `json:"read_at"`
	Phone     App       `json:"phone"`
	Wear      App       `json:"wear"`
	Countries int       `json:"countries"`
}

// AppStore is Apple's App Store: the iPhone and iPad app (with the Apple Watch
// app inside it) and the Mac App Store's.
type AppStore struct {
	ReadAt time.Time `json:"read_at"`
	IPhone App       `json:"iphone"`
	Mac    App       `json:"mac"`
}

// State is stores.json.
type State struct {
	// Version is the file's form, 1.
	Version  int       `json:"version"`
	ReadAt   time.Time `json:"read_at"`
	Play     Play      `json:"play"`
	AppStore AppStore  `json:"app_store"`
}

var versionRE = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.() -]{0,31}$`)

// Decode reads stores.json. Anything but a whole, well-formed file of form 1
// is an error: a time missing, a version that isn't one, a count out of
// range, a time that isn't one or is in the future.
func Decode(raw []byte, now time.Time) (State, error) {
	var s State
	// Fields the site doesn't know are let through, so the writer can add one
	// before the site reads it; a field it needs that's missing fails below.
	if err := json.Unmarshal(raw, &s); err != nil {
		return State{}, fmt.Errorf("stores.json: %w", err)
	}
	if s.Version != 1 {
		return State{}, fmt.Errorf("stores.json: form %d, not 1", s.Version)
	}
	soon := now.Add(5 * time.Minute)
	for name, t := range map[string]time.Time{"read_at": s.ReadAt, "play.read_at": s.Play.ReadAt, "app_store.read_at": s.AppStore.ReadAt} {
		if t.IsZero() || t.After(soon) {
			return State{}, fmt.Errorf("stores.json: %s isn't a time that has been", name)
		}
	}
	for name, a := range map[string]App{"play.phone": s.Play.Phone, "play.wear": s.Play.Wear, "app_store.iphone": s.AppStore.IPhone, "app_store.mac": s.AppStore.Mac} {
		if a.Live && !versionRE.MatchString(a.Version) {
			return State{}, fmt.Errorf("stores.json: %s is live with no version", name)
		}
		if a.Version != "" && !versionRE.MatchString(a.Version) {
			return State{}, fmt.Errorf("stores.json: %s's version isn't one", name)
		}
	}
	if s.Play.Phone.Live && (s.Play.Countries < 1 || s.Play.Countries > 250) {
		return State{}, fmt.Errorf("stores.json: play.countries %d is out of range", s.Play.Countries)
	}
	if !s.Play.Phone.Live && s.Play.Countries != 0 {
		return State{}, errors.New("stores.json: countries without a live phone app")
	}
	return s, nil
}

type held struct {
	state  State
	known  bool
	readAt time.Time // when the site last read it well
}

var (
	current    atomic.Pointer[held]
	generation atomic.Uint64
)

func init() { current.Store(&held{}) }

// Now is the state the site holds, and whether it has read one yet.
func Now() (State, bool) {
	h := current.Load()
	return h.state, h.known
}

// LastRead is when the site last read stores.json well; zero before the first.
func LastRead() time.Time { return current.Load().readAt }

// Generation changes each time the state does.
func Generation() uint64 { return generation.Load() }

// Hold makes s the state, read at at. For the site's reader, the download
// check and tests.
func Hold(s State, at time.Time) {
	prev := current.Load()
	current.Store(&held{state: s, known: true, readAt: at})
	if !prev.known || prev.state != s {
		generation.Add(1)
	}
}

// Reset forgets the state, as at start.
func Reset() {
	current.Store(&held{})
	generation.Add(1)
}

// Source reads stores.json and keeps the state current.
type Source struct {
	// API is GitHub's API root; empty is https://api.github.com.
	API string
	// Client reads it; nil is a client with a 5-second timeout.
	Client *http.Client
	// Every is how often it's read again; 0 is 10 minutes.
	Every time.Duration
	// Token, when set, is sent to GitHub's API for its higher rate limit.
	Token string
	// Logf reports a read that failed; nil is silent.
	Logf func(format string, args ...any)
	// Now is the clock; nil is time.Now.
	Now  func() time.Time
	once sync.Once
}

func (s *Source) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Source) api() string {
	if api := strings.TrimRight(s.API, "/"); api != "" {
		return api
	}
	return "https://api.github.com"
}

func (s *Source) get(ctx context.Context, u, accept string) ([]byte, error) {
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "kiff.dev")
	if s.Token != "" {
		// Go drops it on a redirect to another host, so the file's storage
		// host never sees it.
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxIn+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxIn {
		return nil, errors.New("answer too large")
	}
	return raw, nil
}

// Read reads stores.json once. A good read becomes the state; anything else
// is an error and the last good state stands.
func (s *Source) Read(ctx context.Context) error {
	api := s.api()
	raw, err := s.get(ctx, api+"/repos/"+Repo+"/releases/tags/"+Tag, "application/vnd.github+json")
	if err != nil {
		return fmt.Errorf("stores: the %s release: %w", Tag, err)
	}
	var rel struct {
		TagName    string `json:"tag_name"`
		Prerelease bool   `json:"prerelease"`
		Draft      bool   `json:"draft"`
		Assets     []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(raw, &rel); err != nil {
		return fmt.Errorf("stores: the %s release: %w", Tag, err)
	}
	if rel.TagName != Tag || !rel.Prerelease || rel.Draft {
		return fmt.Errorf("stores: %s isn't the prerelease it should be", Tag)
	}
	base, err := url.Parse(api)
	if err != nil {
		return err
	}
	for _, a := range rel.Assets {
		if a.Name != File {
			continue
		}
		u, err := url.Parse(a.URL)
		// The file must be this repository's own asset, on the API's own host.
		if err != nil || u.Scheme != base.Scheme || u.Host != base.Host || u.User != nil ||
			!strings.HasPrefix(u.Path, base.Path+"/repos/"+Repo+"/releases/assets/") || a.Size <= 0 || a.Size > maxIn {
			return fmt.Errorf("stores: %s's link isn't the repository's own", File)
		}
		body, err := s.get(ctx, a.URL, "application/octet-stream")
		if err != nil {
			return fmt.Errorf("stores: %s: %w", File, err)
		}
		st, err := Decode(body, s.now())
		if err != nil {
			return fmt.Errorf("stores: %w", err)
		}
		Hold(st, s.now())
		return nil
	}
	return fmt.Errorf("stores: %s has no %s", Tag, File)
}

// Start reads now, then every Every until ctx ends. It returns after the
// first read, whatever it answered.
func (s *Source) Start(ctx context.Context) {
	s.once.Do(func() {
		every := s.Every
		if every <= 0 {
			every = 10 * time.Minute
		}
		s.readLogged(ctx)
		go func() {
			t := time.NewTicker(every)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					s.readLogged(ctx)
				}
			}
		}()
	})
}

func (s *Source) readLogged(ctx context.Context) {
	if err := s.Read(ctx); err != nil && s.Logf != nil {
		s.Logf("stores: not read, the page keeps what it had: %v", err)
	}
}
