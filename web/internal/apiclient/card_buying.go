package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// CardBuying is whether a Card that buys by itself was stopped from it, and by whom.
type CardBuying struct {
	Stopped bool `json:"stopped"`
	ByOwner bool `json:"by_owner"`
}

// CardBuyingBearer reads it; a not-found error for a Card that buys nothing by itself.
func (c *Client) CardBuyingBearer(ctx context.Context, bearer, id string) (CardBuying, error) {
	var out CardBuying
	raw, err := c.do(ctx, bearer, http.MethodGet, "/v1/me/mandates/"+url.PathEscape(id)+"/buying", nil)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(raw, &out)
}

// StopCardBuyingBearer has the Card ask before every purchase.
func (c *Client) StopCardBuyingBearer(ctx context.Context, bearer, id string) error {
	_, err := c.do(ctx, bearer, http.MethodPost, "/v1/me/mandates/"+url.PathEscape(id)+"/buying/stop", nil)
	return err
}
