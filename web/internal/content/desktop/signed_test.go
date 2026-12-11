package desktop

import (
	"context"
	"encoding/json"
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
		file       string
		withFile   bool
		offHost    bool
		wantSigned bool
		wantSigner string
	}{
		"signed":                  {signed, true, false, true, "Kiff Agents OÜ"},
		"Linux's fingerprint":     {`{"signed": true, "signer": "73BC 9445 0F18 1366 FE44  3DCB 2845 162C 93DB BCA1"}`, true, false, true, "73BC 9445 0F18 1366 FE44  3DCB 2845 162C 93DB BCA1"},
		"not signed":              {`{"signed": false, "signer": null}`, true, false, false, ""},
		"signed with no signer":   {`{"signed": true, "signer": null}`, true, false, false, ""},
		"a signer that isn't one": {`{"signed": true, "signer": "<script>"}`, true, false, false, ""},
		"not json":                {`signed`, true, false, false, ""},
		"no release.json":         {"", false, false, false, ""},
		"a link off the API":      {signed, true, true, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			g, srv := newGitHub(t)
			link := ""
			if c.withFile {
				link = srv.URL + "/repos/kiff/tafs-windows/releases/assets/9"
				if c.offHost {
					link = "https://example.com/repos/kiff/tafs-windows/releases/assets/9"
				}
			}
			g.set("kiff/tafs-windows", 200, windowsRelease(link, len(c.file)+1))
			g.set("kiff/tafs-windows/releases/assets/9", 200, c.file)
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
