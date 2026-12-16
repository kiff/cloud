package gateway

import "testing"

// Mailchimp's batch reads answer each batch's response_body_url, in
// Mailchimp's own guide "the URL where you can download the gzipped archive of
// the results of all the operations": a signed storage link, valid for ten
// minutes, that opens with no sign-in on every operation's answer, subscriber
// records included. The list answers that link for every batch of the last
// seven days at once.
func TestAMailchimpBatchListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "mailchimp", "MAILCHIMP_LIST_BATCH_REQUESTS", "answers each batch's results URL", map[string]any{"count": 10})
}

func TestAMailchimpBatchStatusAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "mailchimp", "MAILCHIMP_GET_BATCH_OPERATION_STATUS", "answers the batch's results URL", map[string]any{"batch_id": "b1"})
}
