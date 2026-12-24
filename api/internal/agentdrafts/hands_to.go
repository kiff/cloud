package agentdrafts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// HandsTo is another agent of the same account that gets this one's work: part of the version its person signs
// (VersionHandingTo), so nobody changes who gets it without a new signature. KIFF holds no call by it: whoever runs the two
// reads it from the draft that was signed, before each hand-off, and hands work to nobody it doesn't name. What the other
// then does is its own Card's to allow.
type HandsTo struct {
	// AgentID is who gets it: another agent made later under the same name isn't the one that was signed.
	AgentID string `json:"agent_id"`
	// Name is what that agent was read by when the draft was made: what's read is what's signed.
	Name string `json:"name"`
	// What is what's handed over, and nothing else goes with it: HandsResult.
	What string `json:"what"`
}

// HandsResult is what the agent says at the end of its work.
const HandsResult = "result"

// MaxHandsTo is the most agents one hands its work to.
const MaxHandsTo = 2

// CheckHandsTo says why agent can't hand its work to hs, or nil. known are the account's agents at work, by id, with the name
// each is read by.
func CheckHandsTo(agent string, hs []HandsTo, known map[string]string) error {
	if len(hs) > MaxHandsTo {
		return errors.New("hands_to names at most " + strconv.Itoa(MaxHandsTo))
	}
	for i, h := range hs {
		name, ok := known[h.AgentID]
		switch {
		case h.What != HandsResult:
			return errors.New("hands_to is {agent_id, what}, and what is " + HandsResult)
		case !ok || h.AgentID == "":
			return errors.New("hands_to names " + strconv.Quote(h.AgentID) + ", which is no agent at work on this account")
		case h.AgentID == agent:
			return errors.New("an agent doesn't hand its work to itself")
		case strings.TrimSpace(name) == "" || !plain(name, 200):
			return errors.New("the agent " + strconv.Quote(h.AgentID) + " has no name its person could read")
		case slices.ContainsFunc(hs[:i], func(x HandsTo) bool { return x.AgentID == h.AgentID }):
			return errors.New("hands_to names " + strconv.Quote(h.AgentID) + " twice")
		}
	}
	return nil
}

// VersionHandingTo is version for a draft whose agent hands its work to hs, so its person signs that too.
func VersionHandingTo(version string, hs []HandsTo) string {
	if len(hs) == 0 {
		return version
	}
	h := sha256.New()
	put := func(s string) {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	put(version)
	put("hands_to.v1")
	put(strconv.Itoa(len(hs)))
	for _, x := range hs {
		put(x.AgentID)
		put(x.Name)
		put(x.What)
	}
	return hex.EncodeToString(h.Sum(nil))
}
