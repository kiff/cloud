package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// GET /v1/me/export/mine is a person's own part of KIFF in "Download my
// data": what KIFF keeps about them, not the account's. Anyone signed in to
// an account may take it, whatever their role, because none of it is anyone
// else's: the holds they answered, and their approval devices. The account's
// export (GET /v1/me/export) stays the admins'.
//
// It carries no key of any kind: a device's public key and a signed answer's
// signature stay out, as the account's export leaves out API keys' secrets.
// The device and the time say which phone answered.

// ExportMineSchemaVersion identifies the shape of a person's own part.
const ExportMineSchemaVersion = "kiff.export.mine.v1"

// MineAnswers reads the holds one person answered (membership's stores).
type MineAnswers interface {
	HoldAnswersBy(ctx context.Context, tenantID, answerer string, limit int) ([]membership.HoldAnswer, error)
}

// MineDevices reads one person's approval devices, removed ones too.
type MineDevices interface {
	ListBySubject(ctx context.Context, tenant, subject string) ([]auth.ApprovalDevice, error)
}

// WithExportMine serves a person's own part: the holds they answered, and
// their approval devices. Either may be nil; its list is then empty.
func (h *AccountHandler) WithExportMine(answers MineAnswers, devices MineDevices) *AccountHandler {
	h.mineAnswers, h.mineDevices = answers, devices
	return h
}

// exportMine is the body of GET /v1/me/export/mine.
type exportMine struct {
	SchemaVersion string    `json:"schema_version"`
	GeneratedAt   time.Time `json:"generated_at"`
	Subject       string    `json:"subject"`
	// Answers are the holds this person answered, newest first, up to
	// exportReceiptCap.
	Answers []exportMineAnswer `json:"answers"`
	// Devices are this person's approval devices on the account, removed
	// ones too, newest first.
	Devices []exportMineDevice `json:"devices"`
	// Truncated says the answers stopped at the cap with more left.
	Truncated *exportMineTruncated `json:"truncated,omitempty"`
}

type exportMineTruncated struct {
	Answers bool `json:"answers"`
	Limit   int  `json:"limit"`
}

// exportMineAnswer is one hold the person answered: how, in which role,
// when, and from which phone when they signed it there.
type exportMineAnswer struct {
	HoldID             string    `json:"hold_id"`
	Answer             string    `json:"answer"`
	Role               string    `json:"role,omitempty"`
	SeparationOfDuties bool      `json:"separation_of_duties"`
	Signed             bool      `json:"signed"`
	Device             string    `json:"device,omitempty"`
	DeviceID           string    `json:"device_id,omitempty"`
	At                 time.Time `json:"at"`
}

// exportMineDevice is one of the person's approval devices, without its key.
type exportMineDevice struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Platform   string     `json:"platform"`
	Kind       string     `json:"kind,omitempty"`
	KeyStore   string     `json:"key_store,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"removed_at,omitempty"`
}

// exportMineHandler handles GET /v1/me/export/mine. Read-only.
func (h *AccountHandler) exportMineHandler(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	if id.Tenant == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "identity has no tenant"})
		return
	}
	// A key isn't a person: what it answered is the account's, in the
	// account's export.
	if id.APIKey || id.Method == auth.MethodAPIKey {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "a person's own export is taken from their own sign-in, not a key",
		})
		return
	}

	out := exportMine{
		SchemaVersion: ExportMineSchemaVersion,
		GeneratedAt:   time.Now().UTC(),
		Subject:       id.Subject,
		Answers:       []exportMineAnswer{},
		Devices:       []exportMineDevice{},
	}

	if h.mineAnswers != nil {
		// One past the cap tells whether more are left. A hold's answerer
		// is the identity that answered it (hold_gate: id.ActorID()).
		rows, err := h.mineAnswers.HoldAnswersBy(r.Context(), id.Tenant, id.ActorID(), exportReceiptCap+1)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "your answers could not be read"})
			return
		}
		if len(rows) > exportReceiptCap {
			rows = rows[:exportReceiptCap]
			out.Truncated = &exportMineTruncated{Answers: true, Limit: exportReceiptCap}
		}
		for _, a := range rows {
			// The store reads by answerer; a row that isn't theirs never
			// goes out, whatever the store returned.
			if a.TenantID != id.Tenant || a.Answerer != id.ActorID() {
				continue
			}
			e := exportMineAnswer{HoldID: a.HoldID, Answer: a.Answer, Role: string(a.Role),
				SeparationOfDuties: a.SeparationOfDuties, At: a.At.UTC()}
			if d := a.Device; d != nil {
				e.Signed, e.Device, e.DeviceID = true, d.Name, d.KeyID
			}
			out.Answers = append(out.Answers, e)
		}
	}

	if h.mineDevices != nil {
		ds, err := h.mineDevices.ListBySubject(r.Context(), id.Tenant, id.Subject)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "your devices could not be read"})
			return
		}
		for _, d := range ds {
			if d.Tenant != id.Tenant || d.Subject != id.Subject {
				continue
			}
			out.Devices = append(out.Devices, exportMineDevice{ID: d.ID, Name: d.Name, Platform: d.Platform,
				Kind: d.Kind, KeyStore: d.KeyStore, CreatedAt: d.CreatedAt.UTC(), LastUsedAt: d.LastUsedAt, RevokedAt: d.RevokedAt})
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="kiff-my-data.json"`)
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}
