package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
)

// problemType is where the type URI of every problem starts: its code ends
// it. The URI names the kind of failure; nothing needs to fetch it.
const problemType = "https://withhumagen.com/problems/"

// problemMediaType is the media type of every error the API answers.
const problemMediaType = "application/problem+json"

// The codes a program acts on. A code names one kind of failure, always with
// the same status, and does not change once published; the words of detail
// are for a person and may.
const (
	// codeVersionConflict is a change refused because what it changes was
	// changed since it was read: read it again and retry.
	codeVersionConflict = "version_conflict"
	// codeThreadBeforeSessions is the conflict POST /api/sessions answers
	// for a surface thread that started as a conversation: the chat service
	// posts the message to POST /api/threads instead.
	codeThreadBeforeSessions = "thread_before_sessions"
	// codeFileNotText is the refusal to read or save as text a working file
	// whose bytes are not text. The console draws such a file as a document,
	// and must not take another refusal for it: the words quote the file's
	// path.
	codeFileNotText = "file_not_text"
	// codeInvalidJSON is a request body that is not the JSON the route takes.
	codeInvalidJSON = "invalid_json"
	// codePermissionRequired is a caller without the route's permission.
	codePermissionRequired = "permission_required"
	// codeNoSuchRoute is a path under /api that no route serves.
	codeNoSuchRoute = "no_such_route"
	// codePolicyLimit is a run a policy's count limit refused (429): runs or
	// tokens in the period, or runs in flight.
	codePolicyLimit = "policy_limit"
	// codeSpendLimit is a run a money limit refused (402): spend in the
	// period, or a call's lease.
	codeSpendLimit = "spend_limit"
	// codeRoomLimit is a run the deployment's own limits refused (429): a
	// conversation's rate or a person's runs in flight.
	codeRoomLimit = "room_limit"
)

// statusCodes is the code of a failure that names no kind of its own: the
// one its status says.
var statusCodes = map[int]string{
	http.StatusBadRequest:            "invalid_request",
	http.StatusUnauthorized:          "unauthorized",
	http.StatusPaymentRequired:       "payment_required",
	http.StatusForbidden:             "forbidden",
	http.StatusNotFound:              "not_found",
	http.StatusMethodNotAllowed:      "method_not_allowed",
	http.StatusConflict:              "conflict",
	http.StatusGone:                  "gone",
	http.StatusRequestEntityTooLarge: "request_too_large",
	http.StatusUnsupportedMediaType:  "unsupported_media_type",
	http.StatusUnprocessableEntity:   "unprocessable",
	http.StatusTooManyRequests:       "too_many_requests",
	statusClientClosed:               "request_cancelled",
	http.StatusInternalServerError:   "internal_error",
	http.StatusNotImplemented:        "not_implemented",
	http.StatusBadGateway:            "bad_gateway",
	http.StatusServiceUnavailable:    "unavailable",
	http.StatusGatewayTimeout:        "gateway_timeout",
}

// statusCode is the code a status says, for a failure with none of its own.
func statusCode(status int) string {
	if code, known := statusCodes[status]; known {
		return code
	}
	return strings.ReplaceAll(strings.ToLower(problemTitle(status)), " ", "_")
}

// problemTitle is the short summary of a problem: the status's own words.
func problemTitle(status int) string {
	if status == statusClientClosed {
		return "Client Closed Request"
	}
	if text := http.StatusText(status); text != "" {
		return text
	}
	return "Error"
}

// writeProblem answers a failure as RFC 9457 problem details: type, title,
// status, detail and code, and error, equal to detail, for the clients that
// read it before problem details. ext adds members, such as a refusal's
// limit; it never replaces one of those six.
func writeProblem(w http.ResponseWriter, status int, code, detail string, ext map[string]any) {
	body := make(map[string]any, len(ext)+6)
	for k, v := range ext {
		body[k] = v
	}
	body["type"] = problemType + code
	body["title"] = problemTitle(status)
	body["status"] = status
	body["detail"] = detail
	body["code"] = code
	body["error"] = detail
	w.Header().Set("Content-Type", problemMediaType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// fail answers a failure the status alone tells, with words for a person.
func fail(w http.ResponseWriter, status int, msg string) {
	writeProblem(w, status, statusCode(status), msg, nil)
}

// failCode is fail with a code that names which failure it is.
func failCode(w http.ResponseWriter, status int, code, msg string) {
	writeProblem(w, status, code, msg, nil)
}
