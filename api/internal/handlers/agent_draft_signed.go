package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/kiff/cloud/api/internal/agentdrafts"
)

// signedDraft serves POST /v1/me/agent-drafts/signed (auth.SignedDraftRoute):
// the agent draft a signed batch carries. The gateway's POST
// /v1/connections/batch {connections, draft, notice} is one signature over
// the tools it connects, the draft's Cards and the notice its signer read,
// so one approval connects them and puts the Cards in force. The gateway
// sends the batch's bytes, exactly as signed, with the grant that
// signature earned; the route policy admits them only when they are that
// request's body, and says which key signed it. The draft and the notice
// are read from those bytes, never from anything beside them. The draft is
// then submitted as it would be signed on its own submit by that key
// (createDraft): the approval key's signature confirms it at once, and the
// device key's alone never widens a Card in force. The notice is kept on
// the draft (agentdrafts.Notice), and served on it.
func (h *MandatesHandler) signedDraft(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 512<<10))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, draftError("the body is the signed batch, as the device signed it"))
		return
	}
	var batch struct {
		Connections json.RawMessage `json:"connections"`
		Draft       json.RawMessage `json:"draft"`
		Notice      *signedNotice   `json:"notice"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&batch); err != nil {
		writeJSON(w, http.StatusBadRequest, draftError("the body is the signed batch, {connections, draft, notice}, as the device signed it"))
		return
	}
	draft := bytes.TrimSpace(batch.Draft)
	if len(draft) == 0 || draft[0] != '{' {
		writeJSON(w, http.StatusBadRequest, draftError("the signed batch carries no draft: its Cards are submitted on their own"))
		return
	}
	var notice *agentdrafts.Notice
	if batch.Notice != nil {
		if why := batch.Notice.check(); why != "" {
			writeJSON(w, http.StatusBadRequest, draftError(why))
			return
		}
		notice = &agentdrafts.Notice{V: batch.Notice.V, Digest: batch.Notice.Digest}
	}
	sub := r.Clone(withDraftNotice(r.Context(), notice))
	sub.Body = io.NopCloser(bytes.NewReader(draft))
	sub.ContentLength = int64(len(draft))
	h.createDraft(w, sub)
}

// signedNotice is a signed batch's notice: the version of the words its
// signer read and the sha256 of them as shown (lowercase hex).
type signedNotice struct {
	V      int    `json:"v"`
	Digest string `json:"digest"`
}

func (n signedNotice) check() string {
	if n.V < 1 {
		return "notice.v is the version of the notice read, 1 or more"
	}
	if !sha256Hex.MatchString(n.Digest) {
		return "notice.digest is the sha256 of the notice's words as shown, in lowercase hex"
	}
	return ""
}

type draftNoticeKey struct{}

// withDraftNotice carries a signed batch's notice to newDraft, as
// withDraftLines carries a submit's lines.
func withDraftNotice(ctx context.Context, n *agentdrafts.Notice) context.Context {
	if n == nil {
		return ctx
	}
	return context.WithValue(ctx, draftNoticeKey{}, n)
}

// draftNotice is the notice a signed batch confirmed with the draft being
// made, or nil.
func draftNotice(r *http.Request) *agentdrafts.Notice {
	n, _ := r.Context().Value(draftNoticeKey{}).(*agentdrafts.Notice)
	return n
}
