package cardrules

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/permit"
)

// digestDomain names what the bytes of a digest are, so no other digest's can stand for them.
const digestDomain = "kiff.rules.v1\n"

// InOrder puts a tool's limits in the one order a digest has them in, and what KIFF says its Cards hold.
func InOrder(limits []Limit) {
	slices.SortFunc(limits, Order)
}

// Order is that order.
func Order(a, b Limit) int {
	return cmp.Or(strings.Compare(a.Of, b.Of), strings.Compare(a.Per, b.Per), strings.Compare(a.Window, b.Window), strings.Compare(a.Past, b.Past), cmp.Compare(a.Most, b.Most), slices.CompareFunc(a.With, b.With, orderOther))
}

func orderOther(a, b Other) int {
	return cmp.Or(strings.Compare(a.Tool, b.Tool), strings.Compare(a.On, b.On))
}

// Digest is the rules a person agreed as one line anybody can make for themselves: the SHA-256 of digestDomain and the rules
// as canonical JSON (RFC 8785), the rules and each one's limits in one order whatever order they came in, a currency in
// capitals, a field they gave no answer for left out. contract/testdata/rules.json holds every maker of it to the same bytes.
func Digest(rules []Rule) (string, error) {
	in := make([]Rule, len(rules))
	for i, r := range rules {
		r.Limits = slices.Clone(r.Limits)
		for j := range r.Limits {
			r.Limits[j].Currency = strings.ToUpper(r.Limits[j].Currency)
			r.Limits[j].With = slices.SortedFunc(slices.Values(r.Limits[j].With), orderOther)
		}
		InOrder(r.Limits)
		if r.Purchase != nil {
			p := *r.Purchase
			p.Currency = strings.ToUpper(p.Currency)
			// Which kinds of shop is a set. The ways to pay are in their owner's order, and stay in it.
			p.Categories = slices.Sorted(slices.Values(p.Categories))
			p.Shops = slices.Sorted(slices.Values(p.shops()))
			r.Purchase = &p
		}
		in[i] = r
	}
	slices.SortStableFunc(in, func(a, b Rule) int { return cmp.Or(strings.Compare(a.Tool, b.Tool), strings.Compare(a.On, b.On)) })
	raw, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	canonical, err := permit.Canonicalize(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(append([]byte(digestDomain), canonical...))
	return hex.EncodeToString(sum[:]), nil
}
