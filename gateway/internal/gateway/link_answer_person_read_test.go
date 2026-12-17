package gateway

import "testing"

// A read whose answer is a link that opens a file or media item with no
// sign-in hands out that link, as a file download does: an embeddable
// preview URL, a rendered file, a media item's baseUrl. The person can't
// say it only reads: it gets no read floor and asks every call.
func TestAOneDrivePreviewGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "one-drive", "ONE_DRIVE_PREVIEW_DRIVE_ITEM")
}

func TestASevDeskRenderedInvoiceGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "sevdesk", "SEVDESK_RENDER_INVOICE")
}

func TestAGooglePhotosMediaItemGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "googlephotos", "GOOGLEPHOTOS_BATCH_GET_MEDIA_ITEMS")
}

func TestAGoogleSuperMediaItemGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "googlesuper", "GOOGLESUPER_BATCH_GET_MEDIA_ITEMS")
}

// Google's Maps Embed API takes the API key in the embed URL itself
// (maps/embed/v1/MODE?key=…), so a tool that answers that URL answers the
// connection's key: it hands out a credential, gets no read floor and asks
// every call.
func TestAMapsEmbedURLGetsNoPersonRead(t *testing.T) {
	for _, c := range []struct{ app, name string }{
		{"google-maps", "GOOGLE_MAPS_MAPS_EMBED_API"},
		{"googlesuper", "GOOGLESUPER_MAPS_EMBED_API"},
	} {
		tool := realTool{c.app, c.name, ""}.managed()
		tool.ReadOnly = true
		got, by := tool.ClassBy()
		if tool.PersonMaySayRead(got, by) {
			t.Errorf("%s (%s by %q): the person may say it only reads, but its answer carries the API key", c.name, got, by)
		}
	}
}

// A link to what anyone can already open hands out nothing the person
// holds: a place's photo, a public map tile and a public bucket's image stay
// readable by the rules, with no row.
func TestAPublicFilesLinkNeedsNoRow(t *testing.T) {
	for _, c := range []struct{ app, name string }{
		{"google-maps", "GOOGLE_MAPS_PLACE_PHOTO"},
		{"googlesuper", "GOOGLESUPER_PLACE_PHOTO"},
		{"google-maps", "GOOGLE_MAPS_GET2D_TILE"},
		{"googlesuper", "GOOGLESUPER_GET2D_TILE"},
		{"supabase", "SUPABASE_RENDER_PUBLIC_IMAGE"},
	} {
		if _, ok := tableEntry(c.app, c.name); ok {
			t.Errorf("%s has a row, but a link to public content hands out nothing the person holds", c.name)
		}
	}
}
