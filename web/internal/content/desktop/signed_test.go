package desktop

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// windowsRelease is a Windows release with its x64 setup and, when file is
// set, a release.json whose API link is link.
func windowsRelease(link string, size int) string {
	const repo, tag = "kiff/tafs-windows", "v1.2.16"
	assets := []map[string]any{{"name": "tafs-setup-1.2.16-x64.exe", "size": 1000, "digest": "sha256:" + sha,
		"browser_download_url": "https://github.com/" + repo + "/releases/download/" + tag + "/tafs-setup-1.2.16-x64.exe"}}
	if link != "" {
		assets = append(assets, map[string]any{"name": "release.json", "size": size, "url": link,
			"browser_download_url": "https://github.com/" + repo + "/releases/download/" + tag + "/release.json"})
	}
	b, _ := json.Marshal(map[string]any{"tag_name": tag, "assets": assets})
	return string(b)
}

func TestTheReleaseSaysWhetherItsSigned(t *testing.T) {
	const signed = `{"signed": true, "signer": "Kiff Agents OÜ"}`
	for name, c := range map[string]struct {
		file     string
		withFile bool
		// where the release.json link points: "" the release's own asset on the API, "host" the same
		// path on another host (the same scheme as the fake API, so only the host check stops it), "repo"
		// the API's own host with another repository's asset.
		where      string
		wantSigned bool
		wantSigner string
	}{
		"signed":                    {signed, true, "", true, "Kiff Agents OÜ"},
		"Linux's fingerprint":       {`{"signed": true, "signer": "73BC 9445 0F18 1366 FE44  3DCB 2845 162C 93DB BCA1"}`, true, "", true, "73BC 9445 0F18 1366 FE44  3DCB 2845 162C 93DB BCA1"},
		"not signed":                {`{"signed": false, "signer": null}`, true, "", false, ""},
		"signed with no signer":     {`{"signed": true, "signer": null}`, true, "", false, ""},
		"a signer that isn't one":   {`{"signed": true, "signer": "<script>"}`, true, "", false, ""},
		"not json":                  {`signed`, true, "", false, ""},
		"no release.json":           {"", false, "", false, ""},
		"a link off the API":        {signed, true, "host", false, ""},
		"another repository's":      {signed, true, "repo", false, ""},
		"another owner's":           {signed, true, "other", false, ""},
		"not signed, with a signer": {`{"signed": false, "signer": "73BC 9445 0F18 1366 FE44  3DCB 2845 162C 93DB BCA1"}`, true, "", false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			g, srv := newGitHub(t)
			link := ""
			if c.withFile {
				switch c.where {
				case "host":
					link = strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/repos/kiff/tafs-windows/releases/assets/9"
				case "repo":
					link = srv.URL + "/repos/kiff/tafs/releases/assets/9"
				case "other":
					link = srv.URL + "/repos/other/repo/releases/assets/1"
				default:
					link = srv.URL + "/repos/kiff/tafs-windows/releases/assets/9"
				}
			}
			g.set("kiff/tafs-windows", 200, windowsRelease(link, len(c.file)+1))
			// Every one of these links would be served, so only the reader's own checks keep them out.
			g.set("kiff/tafs-windows/releases/assets/9", 200, c.file)
			g.set("kiff/tafs/releases/assets/9", 200, c.file)
			g.set("other/repo/releases/assets/1", 200, c.file)
			if err := (&Source{API: srv.URL}).Read(context.Background()); err != nil {
				t.Fatal(err)
			}
			s, r := Of("windows")
			if s != StateAvailable || r.Version != "v1.2.16" || r.Signed != c.wantSigned || r.Signer != c.wantSigner {
				t.Fatalf("%s %+v", s, r)
			}
		})
	}
}

// A release.json that can't be read keeps the computer as it was: never a new
// version shown without its signed line.
func TestAnUnreadSignedFileKeepsWhatThePageHad(t *testing.T) {
	g, srv := newGitHub(t)
	link := srv.URL + "/repos/kiff/tafs-windows/releases/assets/9"
	g.set("kiff/tafs-windows", 200, windowsRelease(link, 50))
	g.set("kiff/tafs-windows/releases/assets/9", 200, `{"signed": true, "signer": "Kiff Agents OÜ"}`)
	src := &Source{API: srv.URL}
	if err := src.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, before := Of("windows")
	g.set("kiff/tafs-windows/releases/assets/9", 500, "")
	if err := src.Read(context.Background()); err == nil {
		t.Fatal("an unread release.json read as good")
	}
	if s, r := Of("windows"); s != StateAvailable || r != before || !r.Signed {
		t.Fatalf("%s %+v", s, r)
	}
}

// In a list of releases (the Catalyst Mac's, on kiff/tafs), release.json is
// read only from the published release the download is: a draft with the same
// tag listed before it is never the one read, so its file can't say signed.
func TestADraftWithTheSameTagNeverLendsItsSignedFile(t *testing.T) {
	g, srv := newGitHub(t)
	draft := tafsRelease("mac-v1.0.0", true, false, "tafs-mac-1.0.0.dmg")
	draft["assets"] = append(draft["assets"].([]map[string]any), map[string]any{"name": SignedFile, "size": 64,
		"url": srv.URL + "/repos/kiff/tafs/releases/assets/5"})
	g.set("kiff/tafs/releases", 200, list(draft, tafsRelease("mac-v1.0.0", false, false, "tafs-mac-1.0.0.dmg")))
	g.set("kiff/tafs/releases/assets/5", 200, `{"signed": true, "signer": "Kiff Agents OÜ"}`)
	if err := (&Source{API: srv.URL}).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, r := Of("macos13"); s != StateAvailable || r.Version != "mac-v1.0.0" || r.Signed || r.Signer != "" {
		t.Fatalf("macos13: %s %+v", s, r)
	}
}
