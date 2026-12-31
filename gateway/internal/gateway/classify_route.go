package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"
)

// The connection service needs a tool's class before KIFF connects it: its
// catalog search and app guides mark reads, a setup read is refused unless
// it is one, and the tools request declares read_only at connect. It asks
// here, and KIFF answers with the class record it would store at connect
// (Tool.ClassRecord), so what the service marks before connect is what KIFF
// keeps after. Answering classes nothing, stores nothing and allows nothing.

// ClassifyPath is where the connection service asks for classes.
const ClassifyPath = "/v1/classify"

// maxClassifyBody bounds a request's body, and maxClassifyTools the tools
// one request may ask for.
const (
	maxClassifyBody  = 4 << 20
	maxClassifyTools = 1000
)

// classifyIDPrefix is put before the request's id in what the service signs,
// so a signature over a refund event is never one over a request here.
const classifyIDPrefix = "classify:"

// ClassifyTool is a tool as the connection service asks for it: its name at
// the vendor (the answer's key), the name it connects under when that
// differs, its app, the vendor's words and schemas, the vendor's read-only
// and destructive marks, the profile's money mark, and the vendor operation
// a narrowed tool pins.
type ClassifyTool struct {
	VendorTool      string          `json:"vendor_tool"`
	Name            string          `json:"name,omitempty"`
	App             string          `json:"app,omitempty"`
	Description     string          `json:"description,omitempty"`
	InputSchema     json.RawMessage `json:"input_schema,omitempty"`
	OutputSchema    json.RawMessage `json:"output_schema,omitempty"`
	ReadOnlyHint    bool            `json:"read_only_hint,omitempty"`
	DestructiveHint bool            `json:"destructive_hint,omitempty"`
	Money           bool            `json:"money,omitempty"`
	Operation       string          `json:"operation,omitempty"`
	// Calls is where its calls would go, on a person's own key. A row that rests on a fixed argument holds only once it's fixed.
	Calls *VendorCall `json:"calls,omitempty"`
}

// ClassifyAnswer is one tool's class record (ClassRecord), by its name at
// the vendor.
type ClassifyAnswer struct {
	VendorTool string          `json:"vendor_tool"`
	Class      string          `json:"class"`
	Opens      json.RawMessage `json:"opens"`
	// Conditioned: a call of the tool can take another class than Class,
	// by what it sends: its table's condition (ClassRecord.Conditioned), or
	// an argument its app's rules say hands out access (HandsOut some), as
	// Wrike's withUrls. Class is then what a call that sends neither takes,
	// never what every call takes: KIFF classes each call again.
	Conditioned bool   `json:"conditioned"`
	Unknown     bool   `json:"unknown"`
	Unproved    bool   `json:"unproved"`
	Floor       string `json:"floor"`
	Known       bool   `json:"known"`
	HandsOut    string `json:"hands_out"`
	// Sheds: a call that sends only harmless arguments is a plain change
	// (ClassRecord.Sheds). Class is what the others take.
	Sheds bool `json:"sheds,omitempty"`
	// RunsWith are the arguments a call of the tool may send and still be a
	// plain change, which asks nobody: an event with none that invites, a sheet
	// with its title alone. It is there only where the tool takes another too,
	// so whoever asks for it can leave the rest out of what the taf may send.
	RunsWith []string `json:"runs_with,omitempty"`
	// ByItself is whether a call of the tool may ever run with nobody asked, and by what (ClassRecord.ByItself): what whoever sets a
	// taf up can offer its person before the app is signed in to.
	ByItself string `json:"by_itself"`
}

// ClassifyResponse is the route's answer: each tool asked for, in order,
// and the version of what classed them (ClassesVersion), which a cache of
// the answers keys on.
type ClassifyResponse struct {
	ClassesVersion string           `json:"classes_version"`
	Tools          []ClassifyAnswer `json:"tools"`
}

// RegisterPlanqueRoutes serves what the connection service sends KIFF,
// signed with eventSecret, its signing secret for KIFF: refund events
// (RegisterRefundEvents) and the classify route (RegisterClassify).
// classifyTestSecret, the test stack's classify-only key, goes to the
// classify route alone: a request it signs is refused everywhere else.
func (g *Gateway) RegisterPlanqueRoutes(mux *http.ServeMux, eventSecret, classifyTestSecret, build string) {
	g.RegisterRefundEvents(mux, eventSecret)
	g.RegisterClassify(mux, eventSecret, classifyTestSecret, build)
}

// RegisterClassify serves the classify route when secret, the connection's
// signing secret for KIFF, is set. testSecret, the test stack's own key for
// this route (KIFF_CLASSIFY_TEST_SECRET), signs here too, and nowhere else:
// classifying reads no account and writes nothing, so it gives the test
// stack only what the rules in this repository already say. Unset, or the
// same as secret, only secret signs; unsetting it and deploying revokes it.
// build is the commit the gateway was built from, or "": it is part of
// ClassesVersion, since the rules are code.
func (g *Gateway) RegisterClassify(mux *http.ServeMux, secret, testSecret, build string) {
	if secret == "" {
		return
	}
	signers := []string{secret}
	if ClassifyTakesTestKey(secret, testSecret) {
		signers = append(signers, testSecret)
	}
	mux.HandleFunc("POST "+ClassifyPath, func(w http.ResponseWriter, r *http.Request) { g.classify(w, r, signers, build) })
}

// ClassifyTakesTestKey says whether the classify route takes testSecret
// beside secret: only when both are set and they differ.
func ClassifyTakesTestKey(secret, testSecret string) bool {
	return secret != "" && testSecret != "" && testSecret != secret
}

// signedByOne is signedByConnection for any one of secrets.
func signedByOne(secrets []string, id, timestamp, signature string, body []byte, now time.Time) bool {
	for _, s := range secrets {
		if signedByConnection(s, id, timestamp, signature, body, now) {
			return true
		}
	}
	return false
}

func (g *Gateway) classify(w http.ResponseWriter, r *http.Request, signers []string, build string) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxClassifyBody+1))
	if err != nil || len(raw) > maxClassifyBody {
		http.Error(w, "the request is over its limit", http.StatusRequestEntityTooLarge)
		return
	}
	id, ts := r.Header.Get("Planque-Request-Id"), r.Header.Get("Planque-Request-Timestamp")
	if id == "" || !signedByOne(signers, classifyIDPrefix+id, ts, r.Header.Get("Planque-Request-Signature"), raw, g.now()) {
		http.Error(w, "the request's signature is invalid or expired", http.StatusUnauthorized)
		return
	}
	if err := ClassTablesErr(); err != nil {
		http.Error(w, "KIFF can't read its class tables now", http.StatusServiceUnavailable)
		return
	}
	var asked []ClassifyTool
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&asked) != nil || dec.More() || len(asked) == 0 || len(asked) > maxClassifyTools {
		http.Error(w, "the request isn't a list of 1 to 1000 tools KIFF reads", http.StatusUnprocessableEntity)
		return
	}
	out := ClassifyResponse{ClassesVersion: ClassesVersion(build), Tools: make([]ClassifyAnswer, 0, len(asked))}
	for _, a := range asked {
		if a.VendorTool == "" {
			http.Error(w, "every tool needs its vendor_tool", http.StatusUnprocessableEntity)
			return
		}
		rec := a.tool().ClassRecord()
		opens := json.RawMessage(rec.Opens)
		if len(opens) == 0 {
			opens = json.RawMessage("[]")
		}
		out.Tools = append(out.Tools, ClassifyAnswer{VendorTool: a.VendorTool, Class: rec.Class, Opens: opens, Conditioned: rec.Conditioned || rec.HandsOut == HandsOutSome,
			Unknown: rec.Unknown, Unproved: rec.Unproved, Floor: rec.Floor, Known: rec.Known, HandsOut: rec.HandsOut, Sheds: rec.Sheds, RunsWith: a.tool().runsWith(), ByItself: rec.ByItself})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

// tool is a as the gateway would hold it once connected through one of the
// connection's grants. The vendor's read-only mark counts only when nothing
// about the tool says it can change things (MayChange), by either name: a
// word in its name holds no tool somebody read (onlyLooks), as anywhere else,
// and its description and arguments still do.
func (a ClassifyTool) tool() Tool {
	name := a.Name
	if name == "" {
		name = a.VendorTool
	}
	names := []string{a.VendorTool, name}
	if listedLook(a.App, a.VendorTool) {
		names = []string{""}
	}
	readOnly := a.ReadOnlyHint && !slices.ContainsFunc(names, func(n string) bool { return MayChange(n, a.Description, a.InputSchema) })
	t := Tool{Name: name, VendorTool: a.VendorTool, App: a.App, Description: a.Description, InputSchema: a.InputSchema,
		OutputSchema: a.OutputSchema, ReadOnly: readOnly, DestructiveHint: a.DestructiveHint, Money: a.Money,
		Mode: ModeRelay, Calls: a.Calls, asked: true}
	if a.Operation != "" {
		t.FixedArgs, _ = json.Marshal(map[string]string{operationArgs[0]: a.Operation})
	}
	return t
}

var (
	classesDigestOnce sync.Once
	classesDigest     string
)

// ClassesVersion names what classes a tool: the reviewed tables
// (classes/*.json, each file's name and bytes, in name order) and build, the
// commit of the rules that read them. An answer cached under another
// version is read again.
func ClassesVersion(build string) string {
	classesDigestOnce.Do(func() { classesDigest = tablesDigest(classFS) })
	sum := sha256.Sum256([]byte(classesDigest + "\x00" + build))
	return hex.EncodeToString(sum[:16])
}

// tablesDigest is the hex SHA-256 over every table file's name and bytes,
// or "" when they can't be read (ClassTablesErr then refuses the request).
func tablesDigest(fsys fs.FS) string {
	entries, err := fs.ReadDir(fsys, "classes")
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		b, err := fs.ReadFile(fsys, "classes/"+n)
		if err != nil {
			return ""
		}
		h.Write([]byte(n))
		h.Write([]byte{0})
		var size [8]byte
		for i, l := 0, uint64(len(b)); i < 8; i++ {
			size[i] = byte(l >> (8 * i))
		}
		h.Write(size[:])
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}
