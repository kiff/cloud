package handlers

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
)

// An ask that ran out goes on to another phone of its person's, by their own pick on the computer: they may have changed phones, with
// the old one signed in, in a drawer. It's the same request, held to its bytes, and only an ask nobody answered goes on, once (WentOn):
// a No is a No on every phone, and for each ask that came before it. KIFF picks none and marks none as likely, since a phone added by somebody with the password would be the newest.
// Each other phone of the person's is told (alert.AskPassed), and "This wasn't me" on any of them ends it (decline).

// newPhoneFor is how long a phone counts as new: it's said so where it's picked, and its yes answers that one ask and no more. The
// computer goes on asking the phone it asked before.
const newPhoneFor = 7 * 24 * time.Hour

// otherPhoneView is a phone that an ask may go on to, as the computer lists it.
type otherPhoneView struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	AddedAt time.Time `json:"added_at"`
	New     bool      `json:"new,omitempty"`
}

func isNewPhone(d auth.ApprovalDevice, now time.Time) bool {
	return now.Sub(d.CreatedAt) < newPhoneFor
}

// goesOn says a may go on to another phone: it ran out with no answer, within the hour, and hasn't gone on yet.
func (h *AsksHandler) goesOn(ctx context.Context, a asks.Ask) (bool, error) {
	if a.Status != asks.StatusExpired || a.EndedAt == nil || h.now().Sub(*a.EndedAt) >= asks.MissWindow {
		return false, nil
	}
	went, err := h.store.WentOn(ctx, a.ID, a.Tenant, a.Computer)
	return err == nil && !went, err
}

// otherPhones are the person's phones that can answer a now, but for the one that didn't, by name and then by day: an order that
// says nothing of which is likely.
func (h *AsksHandler) otherPhones(ctx context.Context, a asks.Ask) ([]auth.ApprovalDevice, error) {
	phones, err := auth.AskedPhones{Devices: h.devices, Sessions: h.sessions}.Answering(ctx, a.Tenant, a.Subject, h.now())
	if err != nil {
		return nil, err
	}
	phones = slices.DeleteFunc(phones, func(d auth.ApprovalDevice) bool { return d.ID == a.Phone })
	slices.SortFunc(phones, func(x, y auth.ApprovalDevice) int {
		return cmp.Or(strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), x.CreatedAt.Compare(y.CreatedAt), strings.Compare(x.ID, y.ID))
	})
	return phones, nil
}

// otherPhoneViews are otherPhones as the computer that asked a lists them, each name told apart among all of the person's.
func (h *AsksHandler) otherPhoneViews(r *http.Request, a asks.Ask, all []auth.ApprovalDevice) ([]otherPhoneView, error) {
	phones, err := h.otherPhones(r.Context(), a)
	if err != nil {
		return nil, err
	}
	out := make([]otherPhoneView, 0, len(phones))
	for _, d := range phones {
		out = append(out, otherPhoneView{ID: d.ID, Name: askedPhoneName(r, d, all), AddedAt: d.CreatedAt.UTC(), New: isNewPhone(d, h.now())})
	}
	return out, nil
}

// passedOn is the phone that a computer's ask goes on to: one of its person's own, picked by them, for the ask from that ran out and
// that asked for exactly what sent does. ok is false for anything else, which is said in one way.
func (h *AsksHandler) passedOn(ctx context.Context, id auth.Identity, from, phone string, sent asks.Ask) (p auth.ApprovalDevice, ok bool, err error) {
	was, err := h.store.Get(ctx, from, h.now())
	if errors.Is(err, asks.ErrNotFound) {
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	if was.Tenant != id.Tenant || was.Subject != id.Subject || was.Computer != id.DeviceID || !was.Same(sent) {
		return p, false, nil
	}
	if on, err := h.goesOn(ctx, was); err != nil || !on {
		return p, false, err
	}
	phones, err := h.otherPhones(ctx, was)
	if err != nil {
		return p, false, err
	}
	i := slices.IndexFunc(phones, func(d auth.ApprovalDevice) bool { return d.ID == phone })
	if i < 0 {
		return p, false, nil
	}
	return phones[i], true, nil
}

func cantGoOn(w http.ResponseWriter) {
	writeJSON(w, http.StatusConflict, map[string]string{"error": "cant_go_on",
		"detail": "other_phone sends the same request again, once, when its ask ran out with no answer, to one of the phones that the ask lists in other_phones"})
}

// passedNotice tells the app backend that a went on to phone, so it tells each other phone of the person's.
func (h *AsksHandler) passedNotice(a asks.Ask, computer, phone auth.ApprovalDevice, now time.Time) {
	if h.alerts == nil {
		return
	}
	notify := []string{a.Subject}
	h.alerts.Notify(alert.Event{TenantID: a.Tenant, EntityID: a.ID, EntityType: "ask", Outcome: alert.AskPassed, DecidedAt: now,
		EventID: "ask-passed:" + a.ID, Notify: &notify, Ask: &alert.Ask{ID: a.ID, Phone: a.Phone, Subject: a.Subject, ExpiresAt: a.ExpiresAt.UTC().Format(time.RFC3339),
			ComputerName: saidName(computer), PhoneName: saidName(phone), PhoneAddedAt: phone.CreatedAt.UTC().Format(time.RFC3339)}})
}

// passedView is an ask that went on to another phone, as the person's others read it: which computer sent it, which phone was
// picked and when it was added, and nothing of what's asked.
type passedView struct {
	statusView
	ComputerName string     `json:"computer_name"`
	PhoneAddedAt *time.Time `json:"phone_added_at,omitempty"`
	Passed       bool       `json:"passed"`
	// Unpaired is there for a computer no phone paired: "This wasn't me" signs that one out.
	Unpaired *unpairedView `json:"unpaired,omitempty"`
}

// toldOf says id is a device of the person's that heard of a, which went on to another phone: it may read who asked and where, and
// say "This wasn't me".
func toldOf(a asks.Ask, id auth.Identity) bool {
	return a.From != "" && a.Tenant == id.Tenant && a.Subject == id.Subject && a.Computer != id.DeviceID && !id.ViewOnly()
}

func (h *AsksHandler) passedViewOf(ctx context.Context, a asks.Ask) passedView {
	v := passedView{statusView: statusOf(a), ComputerName: a.ComputerName, Passed: true}
	if a.UnpairedSince != nil {
		v.Unpaired = &unpairedView{Since: a.UnpairedSince.UTC()}
	}
	if d, err := h.devices.Get(ctx, a.Phone); err == nil && d.Tenant == a.Tenant {
		added := d.CreatedAt.UTC()
		v.PhoneName, v.PhoneAddedAt = saidName(d), &added
	}
	return v
}

// platformNames are what a device is, by its maker's own word, for one that has no name.
var platformNames = map[string]string{"ios": "iPhone", "ipados": "iPad", "macos": "Mac", "android": "Android", "windows": "Windows", "linux": "Linux", "web": "tafs"}

// saidName is d's name, or what d is where its name shows nothing: a notice with no name is one that the backend refuses each time
// it's sent, and a target that refuses for a day is switched off.
func saidName(d auth.ApprovalDevice) string {
	if strings.ContainsFunc(d.Name, func(c rune) bool { return unicode.IsLetter(c) || unicode.IsNumber(c) }) {
		return d.Name
	}
	return platformNames[d.Platform]
}

// PassedEnded is what the app backend is told once an ask that went on to another phone ends (asks.Telling): each phone of the
// person's that heard of it takes its alert away.
func PassedEnded(alerts alert.Notifier, now func() time.Time) func(asks.Ask) {
	return func(a asks.Ask) {
		notify := []string{a.Subject}
		alerts.Notify(alert.Event{TenantID: a.Tenant, EntityID: a.ID, EntityType: "ask", Outcome: alert.AskEnded, DecidedAt: now(),
			EventID: "ask-ended:" + a.ID, Notify: &notify, Ask: &alert.Ask{ID: a.ID, Phone: a.Phone, Subject: a.Subject, ExpiresAt: a.ExpiresAt.UTC().Format(time.RFC3339), Passed: true}})
	}
}
