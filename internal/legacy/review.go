package legacy

import (
	"bytes"
	"encoding/json"
	"strings"
)

// ReviewFormatV2 is the id of the review format an agent wrote as its final
// answer, before reviews were submitted with the submit_review tool. Stored
// runs answered in it, and in the two ids before it (ReviewFormatV1 and
// ReviewFormat), and those answers stay readable here and only here. No
// new answer is read as a review: a review is a tool call.
const ReviewFormatV2 = "humagen.review.v2"

// IsReviewFormat reports whether format is one of the review answer
// formats.
func IsReviewFormat(format string) bool {
	return format == ReviewFormatV2 || IsFirstReviewFormat(format)
}

// IsFirstReviewFormat reports whether format is the first review format,
// under either of its ids.
func IsFirstReviewFormat(format string) bool {
	return format == ReviewFormatV1 || format == ReviewFormat
}

// NamesReviewFormat reports whether text mentions an id of the review
// answer formats, as a stored review answer does.
func NamesReviewFormat(text string) bool {
	return strings.Contains(text, ReviewFormatV2) || strings.Contains(text, ReviewFormatV1) || strings.Contains(text, ReviewFormat)
}

// ReviewJSON returns a stored answer with surrounding space and one
// Markdown code fence removed, since models often wrapped the report in
// ```json ... ```. A fence still streaming has no closing line yet.
func ReviewJSON(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "```") {
		return text
	}
	open, body, ok := strings.Cut(text, "\n")
	if !ok || strings.Contains(open[3:], "`") {
		return text
	}
	body = strings.TrimSpace(body)
	body = strings.TrimSuffix(body, "```")
	return strings.TrimSpace(body)
}

// ReviewAnswer reads a stored answer as a review report: the JSON object it
// holds, with a fence removed and a report in the first format that sits
// under its id as the object's one key unwrapped, when its format is one of
// the review formats. ok is false for anything else.
func ReviewAnswer(text string) (report []byte, ok bool) {
	data := unwrapFirstReviewFormat([]byte(ReviewJSON(text)))
	var head struct {
		Format string `json:"format"`
	}
	if json.Unmarshal(data, &head) != nil || !IsReviewFormat(head.Format) {
		return nil, false
	}
	return data, true
}

// unwrapFirstReviewFormat is a report in the first format written as an
// object whose one key is the format's id, as a model told to answer in
// that format may write it: {"humagen.github.review.v1": {...}}. It returns
// the inner report, with its format set. Anything else is returned as it
// is, including an inner report that names another format.
func unwrapFirstReviewFormat(data []byte) []byte {
	var outer map[string]json.RawMessage
	if json.Unmarshal(data, &outer) != nil || len(outer) != 1 {
		return data
	}
	for id, body := range outer {
		var inner map[string]json.RawMessage
		if !IsFirstReviewFormat(id) || !bytes.HasPrefix(bytes.TrimSpace(body), []byte("{")) || json.Unmarshal(body, &inner) != nil {
			return data
		}
		if named, ok := inner["format"]; ok {
			var format string
			if json.Unmarshal(named, &format) != nil || format != id {
				return data
			}
		}
		inner["format"], _ = json.Marshal(id)
		out, err := json.Marshal(inner)
		if err != nil {
			return data
		}
		return out
	}
	return data
}
