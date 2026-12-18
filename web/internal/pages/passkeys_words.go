package pages

import (
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// passkeyName is a passkey's name as the person gave it, or what it is.
func passkeyName(p apiclient.Passkey) string {
	if p.Name != "" {
		return p.Name
	}
	return "Passkey"
}

// passkeyAdded says when and where a passkey was added.
func passkeyAdded(p apiclient.Passkey) string {
	day := p.CreatedAt
	if t, err := time.Parse(time.RFC3339, p.CreatedAt); err == nil {
		day = t.UTC().Format("2 Jan 2006")
	}
	if p.AddedBy != "" {
		return "Added " + day + " in a browser"
	}
	return "Added " + day + " from the tafs app"
}

// passkeyHeldLine says when a passkey added by an email code starts to
// approve.
func passkeyHeldLine(p apiclient.Passkey) string {
	at := p.ApprovesFrom
	if t, err := time.Parse(time.RFC3339, p.ApprovesFrom); err == nil {
		at = t.UTC().Format("2 Jan 2006 15:04 UTC")
	}
	return "Approves from " + at + ". Until then it approves nothing, and any owner or admin can remove it."
}
