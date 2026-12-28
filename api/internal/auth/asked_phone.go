package auth

import (
	"context"
	"errors"
	"time"
)

// ErrNoPhoneAnswers is a person with no phone that a computer of theirs can ask.
var ErrNoPhoneAnswers = errors.New("auth: no phone of this person's can answer a computer")

// AskedPlatforms are the phones a computer asks.
var AskedPlatforms = map[string]bool{"ios": true, "android": true}

// AskedPhones says which phone a computer of a person's asks. It is the one place that does: the ask, the lift of a computer's
// pause, its row in Devices and the mode of its session all read it.
type AskedPhones struct {
	Devices  DeviceStore
	Sessions DeveloperSessionStore
}

// PhoneStands is how a computer's own phone stands.
type PhoneStands int

const (
	// PhoneGone: it was removed, or approves nothing. Its person's own phone is asked in its place.
	PhoneGone PhoneStands = iota
	// PhoneSignedOut: somebody signed it out. Its person's own phone is asked in its place too; with none, it's where to sign in
	// again, since it still has its key and its place on the account.
	PhoneSignedOut
	// PhoneRanOut: its sign-in ended by its time alone, and nobody ended it. The computer stays with it and asks nobody: time
	// moves no computer to another phone.
	PhoneRanOut
	// PhoneAnswers: it can answer now.
	PhoneAnswers
)

// Stands says how d, a phone of subject's on tenant, stands to a computer of theirs.
func (a AskedPhones) Stands(ctx context.Context, d ApprovalDevice, tenant, subject string, now time.Time) (PhoneStands, error) {
	if !approvesFor(d, tenant, subject) {
		return PhoneGone, nil
	}
	in, err := a.signedIn(ctx, tenant, subject, now)
	if err != nil {
		return PhoneGone, err
	}
	if in[d.ID] {
		return PhoneAnswers, nil
	}
	out, err := a.Sessions.DeviceSignedOut(ctx, d.ID)
	if err != nil {
		return PhoneGone, err
	}
	if out {
		return PhoneSignedOut, nil
	}
	return PhoneRanOut, nil
}

// Own is the person's own phone: what a computer asks that nobody paired, or whose phone can't answer any more. It's theirs, on
// the same account, can answer, and has an app that says who asks. Of several it's the one that has been on the account the
// longest (CreatedAt: a phone's approval key comes with its sign-in), and never the newest by itself: whoever gets in with somebody's password has the newest. ErrNoPhoneAnswers when
// there's none.
func (a AskedPhones) Own(ctx context.Context, tenant, subject string, now time.Time) (ApprovalDevice, error) {
	devices, err := a.Devices.ListActive(ctx, tenant, subject)
	if err != nil {
		return ApprovalDevice{}, err
	}
	var in map[string]bool
	var own ApprovalDevice
	for _, d := range devices {
		if !approvesFor(d, tenant, subject) || !d.SaysWhoAsks || own.ID != "" && !d.CreatedAt.Before(own.CreatedAt) {
			continue
		}
		if in == nil {
			if in, err = a.signedIn(ctx, tenant, subject, now); err != nil {
				return ApprovalDevice{}, err
			}
		}
		if in[d.ID] {
			own = d
		}
	}
	if own.ID == "" {
		return own, ErrNoPhoneAnswers
	}
	return own, nil
}

// Answering are the person's phones that can answer a computer now, whoever let it in: each theirs, on the same account, signed in,
// with an app that says who asks.
func (a AskedPhones) Answering(ctx context.Context, tenant, subject string, now time.Time) ([]ApprovalDevice, error) {
	devices, err := a.Devices.ListActive(ctx, tenant, subject)
	if err != nil {
		return nil, err
	}
	in, err := a.signedIn(ctx, tenant, subject, now)
	if err != nil {
		return nil, err
	}
	var out []ApprovalDevice
	for _, d := range devices {
		if approvesFor(d, tenant, subject) && d.SaysWhoAsks && in[d.ID] {
			out = append(out, d)
		}
	}
	return out, nil
}

func approvesFor(d ApprovalDevice, tenant, subject string) bool {
	return d.Tenant == tenant && d.Subject == subject && !d.IsRevoked() && d.HasApprovalKey && d.KeyStore != KeyStoreSoftware && AskedPlatforms[d.Platform]
}

// signedIn are the devices of subject's on tenant with a session that hasn't ended, by id.
func (a AskedPhones) signedIn(ctx context.Context, tenant, subject string, now time.Time) (map[string]bool, error) {
	sessions, err := a.Sessions.ListActiveForSubject(ctx, subject, now)
	if err != nil {
		return nil, err
	}
	in := map[string]bool{}
	for _, s := range sessions {
		if s.Tenant == tenant && s.DeviceID != "" && !s.IsRevoked() && s.Purpose == "" {
			in[s.DeviceID] = true
		}
	}
	return in, nil
}
