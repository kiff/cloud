package pages

// Content for the /agent canonical machine-entry page. Kept as Go
// constants (rendered as text or via templ.Raw) because the request/
// response examples and JSON-LD contain "{", which templ would parse as
// a Go expression. Every value here matches the real API contract
// (POST /v1/proposals/decide; outcomes allowed|approval_required|
// blocked|invalid) — do not drift from apps/api.
