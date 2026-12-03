package legacy_test

import (
	"encoding/json"
	"testing"

	"github.com/urmzd/humagen/internal/legacy"
)

// Stored runs answered with a review in one of three formats before
// reviews were submitted with submit_review. Each stays readable, fenced or
// not, and the first under its id as the object's one key; nothing else is
// read as a review.
func TestStoredReviewAnswersStayReadable(t *testing.T) {
	if legacy.ReviewFormatV2 != "humagen.review.v2" || legacy.ReviewFormatV1 != "humagen.github.review.v1" || legacy.ReviewFormat != "warp.github.review.v1" {
		t.Fatalf("review answer format ids changed: %q, %q, %q", legacy.ReviewFormatV2, legacy.ReviewFormatV1, legacy.ReviewFormat)
	}
	body := `"summary":"Adds a retry.","findings":[]`
	for name, answer := range map[string]string{
		"the last format":             `{"format":"humagen.review.v2","title":"Review","verdict":"comment",` + body + `}`,
		"the first format":            `{"format":"humagen.github.review.v1",` + body + `}`,
		"the id from before renames":  `{"format":"warp.github.review.v1",` + body + `}`,
		"fenced":                      "```json\n{\"format\":\"humagen.review.v2\"," + body + "}\n```",
		"under the first format's id": `{"humagen.github.review.v1":{` + body + `}}`,
	} {
		data, ok := legacy.ReviewAnswer(answer)
		var head struct {
			Format  string `json:"format"`
			Summary string `json:"summary"`
		}
		if !ok || json.Unmarshal(data, &head) != nil || !legacy.IsReviewFormat(head.Format) || head.Summary != "Adds a retry." {
			t.Errorf("%s: read %s, %v", name, data, ok)
		}
	}
	for name, answer := range map[string]string{
		"prose":                       "The retry looks right.",
		"another format":              `{"format":"custom.data",` + body + `}`,
		"a wrapper of another format": `{"humagen.review.v2":{` + body + `}}`,
	} {
		if _, ok := legacy.ReviewAnswer(answer); ok {
			t.Errorf("%s was read as a review", name)
		}
	}
}
