// Command archive-docs captures a dated revision of the public technical
// documentation and the security page (#1073).
//
// Build from a clean checkout of the deployed commit:
//
//	cd web && go build -buildvcs=true -o /tmp/kiff-archive-docs ./cmd/archive-docs
//	/tmp/kiff-archive-docs -commit "$(git rev-parse HEAD)"
//
// It renders every /docs page and the /security body from this checkout,
// points their own links into the revision, copies the images they show,
// writes internal/content/archive/revisions/<date>/ with a manifest of
// SHA-256 sums, and prints the line to add to internal/content/archive/
// pinned.go. It never overwrites a revision: capture from the commit that
// is deployed, so the revision says what the service does.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"mime"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kiff/cloud/web/internal/content/archive"
	"github.com/kiff/cloud/web/internal/content/docs"
	"github.com/kiff/cloud/web/internal/pages"
)

var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

func main() {
	now := time.Now().UTC()
	rev := flag.String("rev", now.Format("2006-01-02"), "revision id: the capture date, YYYY-MM-DD")
	commit := flag.String("commit", "", "the full git commit the pages are captured from (required)")
	out := flag.String("out", "internal/content/archive/revisions", "where revisions are written")
	static := flag.String("static", "internal/assets", "the directory /static is served from")
	only := flag.String("pages", "", "the docs pages to capture, by slug, comma-separated; empty is every page (/security is always captured)")
	flag.Parse()
	if err := capture(*rev, *commit, *out, *static, *only, now); err != nil {
		fmt.Fprintln(os.Stderr, "archive-docs:", err)
		os.Exit(1)
	}
}

type body struct {
	page archive.Page
	html string
}

func capture(rev, commit, out, static, only string, now time.Time) error {
	if !archive.RevisionPattern.MatchString(rev) {
		return fmt.Errorf("revision %q is not YYYY-MM-DD", rev)
	}
	if !commitPattern.MatchString(commit) {
		return errors.New("-commit must be a full 40-character git commit")
	}
	if err := validateSource(commit); err != nil {
		return err
	}
	dir := filepath.Join(out, rev)
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("revision %s already exists; a revision is never rewritten", rev)
	}

	var bodies []body
	captured := map[string]bool{archive.SecuritySlug: true}
	chosen, err := choosePages(docs.Pages(), only)
	if err != nil {
		return err
	}
	for _, p := range chosen {
		html, ok, err := docs.HTML(p.Slug)
		if err != nil || !ok {
			return fmt.Errorf("render docs %s: %v", p.Slug, err)
		}
		captured[p.Slug] = true
		bodies = append(bodies, body{archive.Page{Slug: p.Slug, Title: p.Title, Kind: archive.KindDocs, Current: "/docs/" + p.Slug}, string(html)})
	}
	var sec bytes.Buffer
	if err := pages.SecurityBody().Render(context.Background(), &sec); err != nil {
		return fmt.Errorf("render security: %w", err)
	}
	bodies = append(bodies, body{archive.Page{Slug: archive.SecuritySlug, Title: "Security & posture", Kind: archive.KindSecurity, Current: "/security"}, sec.String()})

	// The images the pages show, copied so the revision does not change
	// when they do.
	images := map[string]string{}
	var assets []archive.Asset
	imgRe := regexp.MustCompile(`\bsrc="(/static/img/[^"]+)"`)
	for _, b := range bodies {
		for _, m := range imgRe.FindAllStringSubmatch(b.html, -1) {
			src := m[1]
			if _, done := images[src]; done {
				continue
			}
			name := path.Base(src)
			for _, other := range images {
				if other == name {
					return fmt.Errorf("two images are named %s", name)
				}
			}
			images[src] = name
		}
	}

	// Read and compare every image before creating the revision directory.
	imageBytes := map[string][]byte{}
	for src, name := range images {
		b, err := captureImage(".", commit, src, filepath.Join(static, filepath.FromSlash(src)))
		if err != nil {
			return err
		}
		imageBytes[name] = b
	}
	if err := validateSource(commit); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "pages"), 0o755); err != nil {
		return err
	}
	if len(images) > 0 {
		if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
			return err
		}
	}
	for name, b := range imageBytes {
		file := "assets/" + name
		if err := os.WriteFile(filepath.Join(dir, file), b, 0o644); err != nil {
			return err
		}
		assets = append(assets, archive.Asset{File: file, SHA256: archive.Digest(b), ContentType: mime.TypeByExtension(path.Ext(name))})
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i].File < assets[j].File })

	m := archive.Manifest{Revision: rev, CapturedAt: now.Truncate(time.Second), SourceCommit: commit, Assets: assets}
	for _, b := range bodies {
		html := []byte(archive.Rewrite(b.html, rev, captured, images))
		b.page.File = "pages/" + b.page.Slug + ".html"
		b.page.SHA256 = archive.Digest(html)
		if err := os.WriteFile(filepath.Join(dir, b.page.File), html, 0o644); err != nil {
			return err
		}
		m.Pages = append(m.Pages, b.page)
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o644); err != nil {
		return err
	}
	fmt.Printf("captured revision %s from %s: %d pages, %d images\n", rev, commit[:12], len(m.Pages), len(assets))
	fmt.Printf("pin it in internal/content/archive/pinned.go:\n\t%q: %q,\n", rev, archive.Digest(raw))
	return nil
}

// choosePages is the docs pages a revision captures: every page when only is
// empty, else exactly the slugs it names, in the docs' order. A slug no page
// has, or one named twice, is refused, so a revision never silently leaves out
// a page it was meant to hold. A page left out stays linked to its live page.
func choosePages(all []docs.Page, only string) ([]docs.Page, error) {
	if strings.TrimSpace(only) == "" {
		return all, nil
	}
	want := map[string]bool{}
	for _, slug := range strings.Split(only, ",") {
		slug = strings.TrimSpace(slug)
		if slug == "" {
			continue
		}
		if want[slug] {
			return nil, fmt.Errorf("-pages names %s twice", slug)
		}
		want[slug] = true
	}
	var out []docs.Page
	for _, p := range all {
		if want[p.Slug] {
			out = append(out, p)
			delete(want, p.Slug)
		}
	}
	if len(want) > 0 {
		missing := make([]string, 0, len(want))
		for slug := range want {
			missing = append(missing, slug)
		}
		sort.Strings(missing)
		return nil, fmt.Errorf("-pages names no docs page: %s", strings.Join(missing, ", "))
	}
	return out, nil
}
