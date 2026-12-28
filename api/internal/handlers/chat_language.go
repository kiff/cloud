package handlers

import (
	"log/slog"
	"net/http"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/words"
)

// A Card is read in one language: the one its person was answered in as it was drafted, on the approval and once it's in force,
// whatever their phone is set to. It's said with the draft's last words (completeDraft's chat_lang), on that person's own session,
// and kept beside its version: what's signed is each line's facts. Anybody else on the account reads in their own app's language,
// so nobody approves what they can't read.

// readerSaid is who completes a draft, as the one whose chat was in tag: none where tag isn't a language KIFF has lines in, or
// where nobody's own session says it. The lines are then in the app's language, as they are with none.
func readerSaid(id auth.Identity, tag string) agentdrafts.Reader {
	lang := words.LinesIn(tag)
	if lang == "" || !id.IsPerson() || id.IsVoice() || id.Subject == "" {
		return agentdrafts.Reader{}
	}
	return agentdrafts.Reader{Lang: string(lang), User: id.Subject}
}

// inChatsLanguage is r as reader's own person reads it: in their chat's language. It's r itself for anybody else, and where
// nobody said one.
func inChatsLanguage(r *http.Request, reader agentdrafts.Reader) *http.Request {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || reader.Lang == "" || !id.IsPerson() || id.IsVoice() || id.Subject == "" || id.Subject != reader.User {
		return r
	}
	r = r.Clone(r.Context())
	r.Header.Set("Accept-Language", reader.Lang)
	return r
}

// inAgentsLanguage is r in the language of the chat that agent's Cards were last approved in, for that person (inChatsLanguage).
// Where it can't be read, the app's stands.
func (h *MandatesHandler) inAgentsLanguage(r *http.Request, tenantID, agent string) *http.Request {
	if h.drafts == nil {
		return r
	}
	readers, err := h.drafts.SignedReaders(r.Context(), tenantID)
	if err != nil {
		h.logger.WarnContext(r.Context(), "agent drafts: the language its Cards were approved in couldn't be read", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		return r
	}
	return inChatsLanguage(r, readers[agent])
}
