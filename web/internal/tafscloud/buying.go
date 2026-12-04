package tafscloud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// BuyingAddress is one delivery or invoice address (tafs' Buying page).
type BuyingAddress struct {
	Name       string `json:"name,omitempty"`
	Line1      string `json:"line1"`
	Line2      string `json:"line2,omitempty"`
	PostalCode string `json:"postal_code"`
	City       string `json:"city"`
	Region     string `json:"region,omitempty"`
	Country    string `json:"country"`
}

// BuyingBuyer is who orders are in the name of, and where shops write.
type BuyingBuyer struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone,omitempty"`
}

// BuyingInvoice is what invoices say.
type BuyingInvoice struct {
	Name      string        `json:"name"`
	Address   BuyingAddress `json:"address"`
	VATNumber string        `json:"vat_number,omitempty"`
}

// BuyingDocuments is where the shop's documents go: files, drive (a
// connection and a folder), accounting (a connection) or taf (another taf).
type BuyingDocuments struct {
	Kind       string `json:"kind"`
	Connection string `json:"connection,omitempty"`
	Folder     string `json:"folder,omitempty"`
	Taf        string `json:"taf,omitempty"`
}

// BuyingProfile is the account's buying profile, as PUT /v1/me/buying takes
// it.
type BuyingProfile struct {
	Buyer       BuyingBuyer     `json:"buyer"`
	DeliverTo   []BuyingAddress `json:"deliver_to"`
	Invoice     *BuyingInvoice  `json:"invoice,omitempty"`
	DocumentsTo BuyingDocuments `json:"documents_to"`
}

// Buying is the profile as tafs cloud keeps it: none yet, or the profile,
// with the version a change is drafted on.
type Buying struct {
	Profile *BuyingProfile `json:"profile,omitempty"`
	Version int            `json:"version"`
}

// Taf is one of the account's live tafs, for "which taf".
type Taf struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// BuyingConnection is one of the account's app connections that holds a
// sign-in, by its grant, with the app's name and the taf it's for. Nothing
// says whether it's a drive or an accounting app: the go-live check (its
// tool granted on the buying taf's Cards) is what decides.
type BuyingConnection struct {
	Grant string `json:"grant"`
	Name  string `json:"name"`
	Taf   string `json:"taf,omitempty"`
}

// BuyingPlaces is where the shop's documents may go, as tafs cloud accepts
// them (GET /v1/me/buying/places): the tafs the profile may name, the app
// connections by grant, and whether the account is a company's. Connections
// is nil when tafs cloud couldn't read them and empty when there are none,
// so a list that couldn't be read is never shown as an empty one.
type BuyingPlaces struct {
	Tafs        []Taf              `json:"tafs"`
	Connections []BuyingConnection `json:"connections"`
	Company     *bool              `json:"company,omitempty"`
}

// BuyingRefusal is a change tafs cloud didn't keep: 400 with the rule's code,
// 403 (forbidden: not who manages billing), or 409 (stale: it changed since
// it was read, with Current as it stands now). It is an ErrRefused.
type BuyingRefusal struct {
	Code    string
	Current *Buying
}

func (e *BuyingRefusal) Error() string        { return "tafscloud: buying refused: " + e.Code }
func (e *BuyingRefusal) Is(target error) bool { return target == ErrRefused }

// Buying reads the account's buying profile (billing.manage only: a 403 is a
// BuyingRefusal "forbidden").
func (c *Client) Buying(ctx context.Context, bearer string) (Buying, error) {
	var v struct {
		Buying Buying `json:"buying"`
	}
	err := c.buying(ctx, http.MethodGet, bearer, nil, &v)
	return v.Buying, err
}

// SetBuying changes it, drafted on version, and answers it as now kept.
func (c *Client) SetBuying(ctx context.Context, bearer string, p BuyingProfile, version int) (Buying, error) {
	var v struct {
		Buying Buying `json:"buying"`
	}
	err := c.buying(ctx, http.MethodPut, bearer, struct {
		Profile BuyingProfile `json:"profile"`
		Version int           `json:"version"`
	}{p, version}, &v)
	return v.Buying, err
}

// BuyingPlaces reads where the shop's documents may go (billing.manage
// only), a read with no side work.
func (c *Client) BuyingPlaces(ctx context.Context, bearer string) (BuyingPlaces, error) {
	var v struct {
		Places BuyingPlaces `json:"places"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/me/buying/places", bearer, nil, &v)
	return v.Places, err
}

// buying is do for /v1/me/buying, whose refusals carry a code (and, on 409,
// the profile as it stands) that the page words.
func (c *Client) buying(ctx context.Context, method, bearer string, body, out any) error {
	const path = "/v1/me/buying"
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrSignedOut
	case resp.StatusCode == http.StatusForbidden:
		return &BuyingRefusal{Code: "forbidden"}
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusConflict:
		// The code only, and the profile on a 409: tafs cloud's error text
		// is for people, never shown or logged.
		var refused struct {
			Code   string  `json:"code"`
			Buying *Buying `json:"buying"`
		}
		_ = json.Unmarshal(raw, &refused)
		if resp.StatusCode == http.StatusConflict {
			return &BuyingRefusal{Code: "stale", Current: refused.Buying}
		}
		return &BuyingRefusal{Code: refused.Code}
	case resp.StatusCode/100 != 2:
		return fmt.Errorf("tafscloud: %s %s: %d", method, path, resp.StatusCode)
	}
	return json.Unmarshal(raw, out)
}
