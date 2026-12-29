package contract

import "time"

// ClassSpan is a class that KIFF gave a tool for a while, before it knew better: from when, or since KIFF first knew the tool where
// From is zero, until another took its place.
type ClassSpan struct {
	Class string    `json:"class"`
	From  time.Time `json:"from,omitzero"`
	Until time.Time `json:"until"`
}

// ClassSpansMax is how many of a tool's earlier classes are kept, the newest. Of a day before the oldest one's start nobody says
// anything.
const ClassSpansMax = 20

// ClassOn is the class a tool had at a moment, by its earlier classes in order: "" for one after them all, when it had the class it
// has now, and for one that no span covers.
func ClassOn(was []ClassSpan, at time.Time) string {
	if at.IsZero() {
		return ""
	}
	for _, s := range was {
		if !at.Before(s.From) && at.Before(s.Until) {
			return s.Class
		}
	}
	return ""
}

// ReadClassSpans is was if it can be read as one tool's earlier classes: each a class KIFF has, each ended, one after the other. Else
// none: what isn't clear says nothing of what somebody signed.
func ReadClassSpans(was []ClassSpan) []ClassSpan {
	if len(was) > ClassSpansMax {
		return nil
	}
	for i, s := range was {
		switch s.Class {
		case ClassRead, ClassWrite, ClassDelete, ClassMoney, ClassIrreversible:
		default:
			return nil
		}
		if s.Until.IsZero() || !s.From.Before(s.Until) || i > 0 && s.From.Before(was[i-1].Until) {
			return nil
		}
	}
	return was
}
