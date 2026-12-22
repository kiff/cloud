package contract

import (
	"encoding/json"
	"slices"
)

// PermitClass is the claim, in an execution permit's authorization detail, that
// says what KIFF decided the call is: one of the classes (ClassRead and the
// rest). PermitApproval is the claim beside it that names the held call its person
// was asked about and allowed, absent when nobody was asked. KIFF signs both, and
// a relay goes by them, never by what a tool was the day it was connected.
const (
	PermitClass    = "class"
	PermitApproval = "approval"
)

// Look is what a permit says of its call: whether it only looks, and ran with
// nobody asked.
type Look string

const (
	// LookYes: a read that ran unasked.
	LookYes Look = "yes"
	// LookNo: a change, or a call its person was asked about and allowed.
	LookNo Look = "no"
	// LookUnknown: the permit doesn't say, or says a class with no name here.
	LookUnknown Look = "unknown"
)

// PermitLook reads class and approval as a permit carries them.
func PermitLook(class, approval string) Look {
	switch {
	case !slices.Contains(classes, class):
		return LookUnknown
	case class == ClassRead && approval == "":
		return LookYes
	}
	return LookNo
}

// PermitVector is one case both sides test: the claims KIFF signs, and what a relay
// reads from them.
type PermitVector struct {
	ID     string `json:"id"`
	Detail struct {
		Class    string `json:"class"`
		Approval string `json:"approval"`
	} `json:"detail"`
	Look Look `json:"look"`
}

// PermitVectors is the permit cases.
func PermitVectors() ([]PermitVector, error) {
	b, err := vectorFiles.ReadFile("testdata/permits.json")
	if err != nil {
		return nil, err
	}
	var out []PermitVector
	return out, json.Unmarshal(b, &out)
}
