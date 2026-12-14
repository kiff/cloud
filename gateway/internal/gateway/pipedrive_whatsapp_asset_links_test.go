package gateway

import "testing"

// readHandsOutAsksEveryCall says the call asks its owner every call, with an
// ask no Card's count answers and a class no signed kind lowers.
func readHandsOutAsksEveryCall(t *testing.T, app, name, does string, args map[string]any) {
	t.Helper()
	for _, readOnly := range []bool{false, true} {
		tool := realTool{app, name, does}.managed()
		tool.ReadOnly = readOnly
		p, err := tool.params(args)
		if err != nil {
			t.Fatal(err)
		}
		class, _, by := tool.CallClassBy(args)
		if floor := tool.ClassFloor(class, by); p[OwnerAskParam] != OwnerAskEachCall || floor != ClassIrreversible {
			t.Errorf("%s %v (readOnly %v): class %v, floor %v, ask %v: a no-sign-in link runs with no ask", name, args, readOnly, class, floor, p[OwnerAskParam])
		}
	}
}

// Pipedrive's product image read answers each image's public_url, which in
// the tool's own words (Pipedrive's reference, repeated) is a public URL with
// "a limited lifetime of 7 days": anyone holding it opens the account's
// product image with no sign-in for a week. Pipedrive's file download, which
// answers a no-sign-in link, asks every call; this read classes as a plain
// read and runs free.
func TestAPipedriveProductImageReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "pipedrive", "PIPEDRIVE_GET_PRODUCT_IMAGES", "answers a 7-day public image URL", map[string]any{"id": 7})
}

// WhatsApp's Flow assets read answers each asset's download_url, in Meta's
// reference an scontent.xx.fbcdn.net CDN link to the Flow's flow.json, which
// opens with no token while it lasts. The Flow read whose preview link needs
// no login asks every call; this read classes as a plain read and runs free.
func TestAWhatsAppFlowAssetsReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "whatsapp", "WHATSAPP_GET_FLOW_ASSETS", "answers a CDN download URL to the Flow's JSON", map[string]any{"flow_id": "f"})
}
