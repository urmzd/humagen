package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/spec"
	"github.com/urmzd/saige/orchestration/runtime"
)

const (
	a2aVersion   = "1.0"
	a2aRPCPath   = "/api/a2a"
	a2aTagPrefix = "a2a-"
	a2aMediaType = "text/plain"
	a2aWaitMax   = 25 * time.Second
	a2aTextMax   = 64 << 10
)

func (s *Server) a2aCard(w http.ResponseWriter, _ *http.Request) {
	if !s.validA2A() {
		notFound(w)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	ok(w, http.StatusOK, map[string]any{
		"name":        "Humagen Agent",
		"description": "Submits text requests to a configured Humagen agent and returns task status and results.",
		"version":     "1.0.0",
		"supportedInterfaces": []map[string]string{{
			"url": strings.TrimSuffix(s.A2APublicURL, "/") + a2aRPCPath, "protocolBinding": "JSONRPC", "protocolVersion": a2aVersion,
		}},
		"capabilities": map[string]bool{},
		"securitySchemes": map[string]any{
			"bearer": map[string]any{"httpAuthSecurityScheme": map[string]string{"scheme": "bearer", "bearerFormat": "JWT"}},
		},
		"securityRequirements": []map[string]any{{"schemes": map[string]any{"bearer": map[string]any{"list": []string{}}}}},
		"defaultInputModes":    []string{a2aMediaType},
		"defaultOutputModes":   []string{a2aMediaType},
		"skills": []map[string]any{{
			"id": "text-task", "name": "Text task", "description": "Run the configured agent on a text request.", "tags": []string{"text"},
		}},
	})
}

// validA2A also protects callers composing a Server directly, independently
// of deployment config validation.
func (s *Server) validA2A() bool {
	return s.A2A != (spec.A2A{}) && s.A2A.Check(s.A2APublicURL, "oidc") == nil &&
		s.Authn != nil && s.Authn.Dev == nil && s.Authn.Verifier != nil && s.Authn.proxy == nil
}

type a2aRequest struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type a2aError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type a2aResponse struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *a2aError       `json:"error,omitempty"`
}

type a2aTextPart struct {
	Text      *string         `json:"text"`
	Raw       *string         `json:"raw,omitempty"`
	URL       *string         `json:"url,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	MediaType string          `json:"mediaType,omitempty"`
	Metadata  map[string]any  `json:"metadata,omitempty"`
}

type a2aMessage struct {
	ID        string         `json:"messageId"`
	Role      string         `json:"role"`
	Parts     []a2aTextPart  `json:"parts"`
	ContextID string         `json:"contextId,omitempty"`
	TaskID    string         `json:"taskId,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

type a2aSend struct {
	Message       a2aMessage     `json:"message"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	Configuration struct {
		ReturnImmediately   bool            `json:"returnImmediately"`
		AcceptedOutputModes []string        `json:"acceptedOutputModes"`
		HistoryLength       *int32          `json:"historyLength"`
		PushNotification    json.RawMessage `json:"taskPushNotificationConfig"`
	} `json:"configuration"`
}

type a2aTaskRequest struct {
	ID            string         `json:"id"`
	HistoryLength *int32         `json:"historyLength,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
}

type a2aStatus struct {
	State     string    `json:"state"`
	Timestamp time.Time `json:"timestamp"`
}

type a2aArtifact struct {
	ID    string        `json:"artifactId"`
	Parts []a2aTextPart `json:"parts"`
}

type a2aTask struct {
	ID        string        `json:"id"`
	ContextID string        `json:"contextId"`
	Status    a2aStatus     `json:"status"`
	Artifacts []a2aArtifact `json:"artifacts,omitempty"`
}

var a2aTaskNotFound = &a2aError{-32001, "Task not found"}

func (s *Server) a2aRPC(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	if !s.validA2A() || who.Kind != auth.Machine || who.Tenant != s.A2A.Tenant || who.Subject != s.A2A.MachineSubject ||
		!strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		notFound(w)
		return
	}
	// Extra scopes on a token cannot widen this integration. In particular,
	// projects:govern must not stand in for the configured project's grant.
	who.Scopes = []auth.Permission{auth.A2AUse}
	who.AuditRead = nil
	if s.P.MayFileIn(who, s.A2A.Project) != nil {
		notFound(w)
		return
	}
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "A2A JSON-RPC requests use application/json")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fail(w, http.StatusRequestEntityTooLarge, "request body is too large")
			return
		}
		a2aReply(w, nil, nil, &a2aError{-32700, "Invalid JSON payload"})
		return
	}
	if !json.Valid(body) {
		a2aReply(w, nil, nil, &a2aError{-32700, "Invalid JSON payload"})
		return
	}
	var req a2aRequest
	if !a2aDecode(body, &req) || req.Version != "2.0" || req.Method == "" || !a2aValidID(req.ID) {
		a2aReply(w, nil, nil, &a2aError{-32600, "Invalid request"})
		return
	}
	version := r.Header.Get("A2A-Version")
	w.Header().Set("A2A-Version", a2aVersion)
	if version != a2aVersion {
		a2aReply(w, req.ID, nil, &a2aError{-32009, "This endpoint requires A2A-Version: 1.0"})
		return
	}

	var task a2aTask
	var problem *a2aError
	ctx := auth.With(r.Context(), who)
	switch req.Method {
	case "SendMessage":
		task, problem = s.a2aSendMessage(ctx, who, req.Params)
		if problem == nil {
			a2aReply(w, req.ID, map[string]a2aTask{"task": task}, nil)
			return
		}
	case "GetTask", "CancelTask":
		task, problem = s.a2aReadTask(ctx, who, req.Method, req.Params)
		if problem == nil {
			a2aReply(w, req.ID, task, nil)
			return
		}
	case "SendStreamingMessage", "SubscribeToTask", "ListTasks":
		problem = &a2aError{-32004, "Operation is not supported"}
	case "CreateTaskPushNotificationConfig", "GetTaskPushNotificationConfig", "ListTaskPushNotificationConfigs", "DeleteTaskPushNotificationConfig":
		problem = &a2aError{-32003, "Push notifications are not supported"}
	case "GetExtendedAgentCard":
		problem = &a2aError{-32007, "Extended card is not configured"}
	default:
		problem = &a2aError{-32601, "Method not found"}
	}
	a2aReply(w, req.ID, nil, problem)
}

func a2aDecode(body []byte, out any) bool {
	body = bytes.TrimSpace(body)
	if len(body) == 0 || body[0] != '{' {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	return dec.Decode(out) == nil
}

func a2aValidID(id json.RawMessage) bool {
	if len(id) == 0 {
		return false
	}
	if id[0] == '"' {
		return true
	}
	var number json.Number
	return !bytes.Equal(id, []byte("null")) && json.Unmarshal(id, &number) == nil
}

func a2aReply(w http.ResponseWriter, id json.RawMessage, result any, err *a2aError) {
	ok(w, http.StatusOK, a2aResponse{Version: "2.0", ID: id, Result: result, Error: err})
}

func (s *Server) a2aSendMessage(ctx context.Context, who auth.Principal, params json.RawMessage) (a2aTask, *a2aError) {
	var in a2aSend
	if !a2aDecode(params, &in) || !a2aMessageID(in.Message.ID) || in.Message.Role != "ROLE_USER" ||
		(in.Configuration.HistoryLength != nil && *in.Configuration.HistoryLength < 0) {
		return a2aTask{}, &a2aError{-32602, "A user message with a valid messageId is required"}
	}
	if len(in.Configuration.PushNotification) > 0 && string(in.Configuration.PushNotification) != "null" {
		return a2aTask{}, &a2aError{-32003, "Push notifications are not supported"}
	}
	modes := in.Configuration.AcceptedOutputModes
	if len(modes) != 0 && !slices.Contains(modes, a2aMediaType) && !slices.Contains(modes, "text/*") && !slices.Contains(modes, "*/*") {
		return a2aTask{}, &a2aError{-32005, "Output is available as text/plain"}
	}
	text, valid := a2aText(in.Message.Parts)
	if !valid {
		return a2aTask{}, &a2aError{-32005, "Send nonempty text/plain message parts"}
	}

	// This binding maps one task to one governed run. A client cannot
	// redirect its request to a native run or impersonate a local person.
	if in.Message.TaskID != "" || in.Message.ContextID != "" {
		return a2aTask{}, &a2aError{-32004, "This endpoint accepts new independent tasks"}
	}
	if s.P.MayAskForNobody(who) != nil {
		return a2aTask{}, &a2aError{-32004, "This machine cannot submit A2A tasks"}
	}
	tag := a2aTag(s.A2A, in.Message.ID)
	runID := runtime.RunID(who.Tenant, tag)
	run, err := s.P.Runs.Get(who.Tenant, runID)
	if errors.Is(err, runs.ErrNotFound) {
		run, err = s.P.Converse(ctx, who.Tenant, platform.Turn{
			ID: tag, Agent: s.A2A.Agent, Text: text, Project: s.A2A.Project,
			Actor: platform.ActorOf(who), Sees: s.P.Seer(who).Agent, ForceAsk: true,
		})
	}
	if err != nil {
		return a2aTask{}, &a2aError{-32603, "The task could not be admitted"}
	}
	if !s.a2aOwns(who, run) {
		return a2aTask{}, a2aTaskNotFound
	}
	if run.Text != text {
		return a2aTask{}, &a2aError{-32602, "messageId was already used for a different message"}
	}
	if !in.Configuration.ReturnImmediately {
		return s.a2aWait(ctx, who, run)
	}
	return s.a2aTask(who, run)
}

func a2aMessageID(id string) bool {
	return id != "" && len(id) <= 256 && id == strings.TrimSpace(id) && !strings.ContainsAny(id, "\r\n\t")
}

func a2aText(parts []a2aTextPart) (string, bool) {
	if len(parts) == 0 || len(parts) > 64 {
		return "", false
	}
	var text strings.Builder
	for i, part := range parts {
		if part.Text == nil || part.Raw != nil || part.URL != nil || len(part.Data) != 0 ||
			(part.MediaType != "" && part.MediaType != a2aMediaType) {
			return "", false
		}
		if i > 0 {
			text.WriteByte('\n')
		}
		text.WriteString(*part.Text)
		if text.Len() > a2aTextMax {
			return "", false
		}
	}
	out := text.String()
	return out, strings.TrimSpace(out) != ""
}

func a2aTag(bound spec.A2A, messageID string) string {
	// JSON encoding frames each field unambiguously before hashing, and
	// keeps request-controlled strings out of event IDs and journal keys.
	data, _ := json.Marshal([5]string{bound.Tenant, bound.MachineSubject, bound.Agent, bound.Project, messageID})
	return fmt.Sprintf("%s%x", a2aTagPrefix, sha256.Sum256(data))
}

func (s *Server) a2aReadTask(ctx context.Context, who auth.Principal, method string, params json.RawMessage) (a2aTask, *a2aError) {
	var in a2aTaskRequest
	if !a2aDecode(params, &in) || in.ID == "" || len(in.ID) > 128 || (in.HistoryLength != nil && *in.HistoryLength < 0) {
		return a2aTask{}, &a2aError{-32602, "A task id is required"}
	}
	run, err := s.P.Runs.Get(who.Tenant, in.ID)
	if errors.Is(err, runs.ErrNotFound) || (err == nil && !s.a2aOwns(who, run)) {
		return a2aTask{}, a2aTaskNotFound
	}
	if err != nil {
		return a2aTask{}, &a2aError{-32603, "The task could not be read"}
	}
	if method == "CancelTask" {
		if run.Status.Terminal() {
			return a2aTask{}, &a2aError{-32002, "Task is already in a terminal state"}
		}
		run, err = s.P.StopRun(ctx, who, run.ID)
		if err != nil {
			return a2aTask{}, &a2aError{-32002, "Task could not be canceled"}
		}
	}
	return s.a2aTask(who, run)
}

func (s *Server) a2aOwns(who auth.Principal, run runs.Run) bool {
	if run.Origin != runs.OriginAPI || run.Parent != "" || !strings.HasPrefix(run.TagID, a2aTagPrefix) ||
		!run.Actor.Bot || run.Actor.ID != who.Subject || run.Agent != s.A2A.Agent ||
		run.Project != s.A2A.Project || s.P.RunPlace(who.Tenant, run).Project != s.A2A.Project {
		return false
	}
	seer := s.P.Seer(who)
	return seer.Agent(run.Agent) && seer.Run(run) && s.P.MayFileIn(who, s.A2A.Project) == nil
}

func (s *Server) a2aWait(ctx context.Context, who auth.Principal, run runs.Run) (a2aTask, *a2aError) {
	ctx, cancel := context.WithTimeout(ctx, a2aWaitMax)
	defer cancel()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		if run.Status.Terminal() || (run.Status == runs.Parked && len(run.Waits()) > 0) {
			return s.a2aTask(who, run)
		}
		select {
		case <-ctx.Done():
			return a2aTask{}, &a2aError{-32603, "Task is still running. Retry with the same messageId and returnImmediately to get its id"}
		case <-tick.C:
			var err error
			run, err = s.P.Runs.Get(who.Tenant, run.ID)
			if err != nil {
				return a2aTask{}, &a2aError{-32603, "The task could not be read"}
			}
		}
	}
}

func (s *Server) a2aTask(who auth.Principal, run runs.Run) (a2aTask, *a2aError) {
	if !s.a2aOwns(who, run) {
		return a2aTask{}, a2aTaskNotFound
	}
	state := "TASK_STATE_WORKING"
	switch run.Status {
	case runs.Accepted:
		state = "TASK_STATE_SUBMITTED"
	case runs.Parked:
		if len(run.Waits()) > 0 {
			state = "TASK_STATE_INPUT_REQUIRED"
		}
	case runs.Completed:
		state = "TASK_STATE_COMPLETED"
	case runs.Failed:
		state = "TASK_STATE_FAILED"
	case runs.Stopped:
		state = "TASK_STATE_CANCELED"
	}
	task := a2aTask{ID: run.ID, ContextID: run.Thread, Status: a2aStatus{State: state, Timestamp: run.UpdatedAt}}
	if run.Status == runs.Completed {
		if answer := s.P.ShownRunAs(who, run).Answer; answer != "" {
			task.Artifacts = []a2aArtifact{{ID: "answer", Parts: []a2aTextPart{{Text: &answer, MediaType: a2aMediaType}}}}
		}
	}
	return task, nil
}
