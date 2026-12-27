package kiffapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// A decided purchase's execution (Thune), as the gateway drives it with the
// agent's key; each call is bound to the pay's own call (holder), whose id
// names its case.

// PurchaseLease is the lease KIFF took for a pay: the case's state, until
// when it may execute, and issue_card's arguments as KIFF signs them.
type PurchaseLease struct {
	State      string          `json:"state"`
	ValidUntil time.Time       `json:"valid_until"`
	CardArgs   json.RawMessage `json:"card_args"`
}

// PurchaseSubmission is a submitted pay to pull.
type PurchaseSubmission struct {
	CaseID      string    `json:"case_id"`
	Version     int       `json:"version"`
	Holder      string    `json:"holder"`
	Grant       string    `json:"grant"`
	Assignment  string    `json:"assignment"`
	SubmittedAt time.Time `json:"submitted_at"`
}

// PurchasePulled is what planque answered the pull.
type PurchasePulled struct {
	Outcome  string `json:"outcome"`
	Last4    string `json:"last4,omitempty"`
	OrderRef string `json:"order_ref,omitempty"`
	// Ended is the step a not_ordered pay ended at, from contract's list
	// (contract.PayEndedStep), or "".
	Ended string `json:"ended,omitempty"`
}

func (c *Client) purchase(ctx context.Context, key, caseID, step string, body map[string]any, want int, out any) error {
	status, raw, err := c.do(ctx, key, http.MethodPost, "/v1/purchases/"+url.PathEscape(caseID)+"/"+step, body)
	if err != nil {
		return err
	}
	if status != want {
		return apiError(status, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("kiffapi: purchase %s: %w", step, err)
		}
	}
	return nil
}

// PurchaseLease takes the case's one execution for the pay holder.
func (c *Client) PurchaseLease(ctx context.Context, key, caseID string, version int, holder string) (PurchaseLease, error) {
	var l PurchaseLease
	err := c.purchase(ctx, key, caseID, "lease", map[string]any{"version": version, "holder": holder}, http.StatusOK, &l)
	return l, err
}

// PurchaseCard records the card planque issued for the case.
func (c *Client) PurchaseCard(ctx context.Context, key, caseID string, version int, holder, card string) error {
	return c.purchase(ctx, key, caseID, "card", map[string]any{"version": version, "holder": holder, "card_id": card}, http.StatusNoContent, nil)
}

// PurchaseCall is a call KIFF minted from the case: its exact arguments and
// its one permit.
type PurchaseCall struct {
	Arguments json.RawMessage `json:"arguments"`
	Permit    string          `json:"permit"`
}

// PurchaseCardPermit is the case's issue_card call, minted by KIFF.
func (c *Client) PurchaseCardPermit(ctx context.Context, key, caseID string, version int, holder string) (PurchaseCall, error) {
	var out PurchaseCall
	err := c.purchase(ctx, key, caseID, "card-permit", map[string]any{"version": version, "holder": holder}, http.StatusOK, &out)
	return out, err
}

// PurchasePay is the case's executing pay, minted by KIFF: the whole
// arguments, {url, ref, planque_op, purchase}, and its permit.
func (c *Client) PurchasePay(ctx context.Context, key, caseID string, version int, holder string) (PurchaseCall, error) {
	var out PurchaseCall
	err := c.purchase(ctx, key, caseID, "pay", map[string]any{"version": version, "holder": holder}, http.StatusOK, &out)
	return out, err
}

// PurchaseSubmitted records the assignment planque-pay answered.
func (c *Client) PurchaseSubmitted(ctx context.Context, key, caseID string, version int, holder, grant, assignment string) error {
	return c.purchase(ctx, key, caseID, "submitted", map[string]any{"version": version, "holder": holder, "grant": grant, "assignment": assignment}, http.StatusNoContent, nil)
}

// PurchaseRefused brings the connection server's signed word that it refused the case's pay with nothing sent, as it gave it.
func (c *Client) PurchaseRefused(ctx context.Context, key, caseID string, version int, holder string, refusal json.RawMessage) error {
	return c.purchase(ctx, key, caseID, "refused", map[string]any{"version": version, "holder": holder, "refusal": refusal}, http.StatusNoContent, nil)
}

// PurchasePulled reports what planque answered for a submission, and gets
// KIFF's verdict.
func (c *Client) PurchasePulled(ctx context.Context, key string, s PurchaseSubmission, p PurchasePulled) (string, error) {
	var out struct {
		Verdict string `json:"verdict"`
	}
	body := map[string]any{"version": s.Version, "holder": s.Holder, "assignment": s.Assignment,
		"outcome": p.Outcome, "last4": p.Last4, "order_ref": p.OrderRef}
	// Sent only when there's one, so a pull with none is the body KIFF took
	// before it knew the field.
	if p.Ended != "" {
		body["ended"] = p.Ended
	}
	err := c.purchase(ctx, key, s.CaseID, "pulled", body, http.StatusOK, &out)
	return out.Verdict, err
}

// PurchaseSubmissions lists the account's submitted pays.
func (c *Client) PurchaseSubmissions(ctx context.Context, key string) ([]PurchaseSubmission, error) {
	status, raw, err := c.do(ctx, key, http.MethodGet, "/v1/purchases/submitted", nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, apiError(status, raw)
	}
	var out struct {
		Submitted []PurchaseSubmission `json:"submitted"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Submitted, nil
}
