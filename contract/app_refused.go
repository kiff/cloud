package contract

import "slices"

// AppRefused is what a relay says of a call it sent and the app refused, in its answer's structuredContent beside
// refused_by "app": facts alone. Whether nothing happened is KIFF's to decide (NothingHappened).
type AppRefused struct {
	// Status is the HTTP status the app itself answered.
	Status int `json:"status"`
	// Whole says the relay read the app's answer to its end, and it reads as the JSON it should be.
	Whole bool `json:"whole"`
	// One says the call asked for one thing: its body holds no list of things, any of which could have been done.
	One bool `json:"one"`
}

// RefusedByApp is AppRefused's refused_by.
const RefusedByApp = "app"

// refusals are the statuses by which an app says it didn't do what one request asks: what was asked is wrong, isn't
// allowed, isn't there, is too much, or wasn't paid. Not here, since the thing may have been done: 408 and 425 (it's
// about time, not about the request), 409 (it can be there already), 423 and 424 (something else is under way), and
// every 3xx and 5xx.
var refusals = []int{400, 401, 402, 403, 404, 405, 406, 410, 411, 413, 414, 415, 422, 429}

// NothingHappened says whether an app's refusal proves that its call did nothing: a definite no, read whole, to a
// request for one thing. A list of things answered 400 may have done some of them, so its status proves nothing.
func (a AppRefused) NothingHappened() bool {
	return a.Whole && a.One && slices.Contains(refusals, a.Status)
}
