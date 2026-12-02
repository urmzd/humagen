// Package auth decides who is calling and what they may do.
//
// # Two kinds of caller, one check
//
// A person signs in through the identity provider and gets roles from the
// policy's grants, which match their verified claims. A machine presents a client-credentials token and gets exactly the
// scopes it was issued. Both become a Principal, and every handler asks the
// Principal one question: Can(permission).
//
// # Default deny
//
// The zero Principal can do nothing. An unknown role grants nothing, and an
// unknown scope grants nothing. What a role allows is decided by a Policy,
// written in the language of package authz. The built-in one is
// DefaultPolicy. Tenant never comes from the request: it comes
// from the deployment or from a verified claim.
package auth

import (
	"context"
	"errors"
	"slices"

	"github.com/urmzd/humagen/pkg/authz"
)

// Sentinel errors. Handlers map ErrUnauthenticated to 401 and ErrForbidden to 403.
var (
	ErrUnauthenticated = errors.New("auth: unauthenticated")
	ErrForbidden       = errors.New("auth: forbidden")
)

// Kind separates people from automation, for audit and for the UI.
type Kind string

const (
	User    Kind = "user"
	Machine Kind = "machine"
)

// Permission is one thing a caller may do.
type Permission string

const (
	AgentsRead     Permission = "agents:read"
	AgentsWrite    Permission = "agents:write"
	RunsRead       Permission = "runs:read"
	RunsWrite      Permission = "runs:write"
	SchedulesRead  Permission = "schedules:read"
	SchedulesWrite Permission = "schedules:write"
	AlertsRead     Permission = "alerts:read"
	AlertsWrite    Permission = "alerts:write"
	KnowledgeRead  Permission = "knowledge:read"
	KnowledgeWrite Permission = "knowledge:write"
	// KnowledgeImport is writing a document with the structure of the
	// session it was imported from (`humagen import sessions`). The server
	// keeps the structure as this caller's assertion, naming them: it cannot
	// verify that the session came from the tool it names.
	KnowledgeImport Permission = "knowledge:import"
	EvalsRead       Permission = "evals:read"
	EvalsWrite      Permission = "evals:write"
	BillingRead     Permission = "billing:read"
	BillingWrite    Permission = "billing:write"
	ArtifactsRead   Permission = "artifacts:read"
	// ArtifactsWrite is deleting published files. Publishing is something an
	// agent does in a run, which runs:write already covers.
	ArtifactsWrite Permission = "artifacts:write"
	// ClientsRead is seeing the workspace's external clients: which Slack
	// apps and GitHub installations it answers through, never their secrets.
	ClientsRead Permission = "clients:read"
	// ClientsWrite is creating, changing and removing them, which is giving
	// the workspace's agents a credential to act with.
	ClientsWrite Permission = "clients:write"
	// ProjectsRead is seeing the workspace's projects: the tree, what each
	// holds, its instructions, its history and its shared memory.
	ProjectsRead Permission = "projects:read"
	// ProjectsWrite is creating, changing and deleting projects, and writing
	// their shared memory.
	ProjectsWrite Permission = "projects:write"
	// ProjectsGovern is break-glass over the tree: the workspace itself,
	// company projects, and reusing the name of a deleted project, which
	// adopts its old conversations. It grants nothing on its own: each route
	// still checks its own permission first.
	ProjectsGovern Permission = "projects:govern"
	// PeopleRead is seeing the workspace's directory of people: names,
	// handles, pictures and roles. Never an email address.
	PeopleRead Permission = "people:read"
	// SpeechWrite is sending a recording to be transcribed, which spends
	// the deployment's speech provider. Voice notes posted from a surface
	// are transcribed as the message is posted, under the poster's
	// runs:write.
	SpeechWrite Permission = "speech:write"
)

// Permissions lists every permission, for validating configured scopes.
func Permissions() []Permission {
	return []Permission{
		AgentsRead, AgentsWrite, RunsRead, RunsWrite, SchedulesRead, SchedulesWrite,
		AlertsRead, AlertsWrite, KnowledgeRead, KnowledgeWrite, KnowledgeImport, EvalsRead, EvalsWrite,
		BillingRead, BillingWrite, ArtifactsRead, ArtifactsWrite,
		ClientsRead, ClientsWrite, ProjectsRead, ProjectsWrite, ProjectsGovern,
		PeopleRead, SpeechWrite,
	}
}

// Role is a named set of permissions granted to a person.
type Role string

const (
	// Viewer reads everything in the tenant and changes nothing.
	Viewer Role = "viewer"
	// Operator runs agents, manages schedules, acknowledges alerts and sets
	// their rules, and makes and changes projects.
	Operator Role = "operator"
	// Manager is an operator who also defines and revises agents, their call
	// policies among them, and decides what they may be grounded in. It is
	// the natural approver of calls between agents.
	Manager Role = "manager"
	// Admin also sets limits and billing, manages the workspace's clients,
	// and governs the project tree.
	Admin Role = "admin"
)

// ParseRole reports whether s names a role in the built-in policy.
func ParseRole(s string) (Role, bool) {
	r := Role(s)
	return r, defaultPolicy.HasRole(r)
}

// Principal is an authenticated caller.
type Principal struct {
	// AuditRead is installed by the server to record exceptional reads once per request.
	AuditRead func(subject, project, thread string) bool `json:"-"`
	// Subject is the provider's stable identifier for the caller.
	Subject string `json:"subject"`
	// Tenant is the authorization scope every read and write is confined to.
	Tenant string `json:"tenant"`
	Kind   Kind   `json:"kind"`
	Name   string `json:"name,omitempty"`
	Email  string `json:"email,omitempty"`
	// Roles apply to people.
	Roles []Role `json:"roles,omitempty"`
	// Scopes apply to machines. A machine has no roles.
	Scopes []Permission `json:"scopes,omitempty"`

	// policy decides what Roles allow. Nil means DefaultPolicy. It is set
	// by whoever authenticated the caller, and is never serialized.
	policy *Policy
	// held is Roles with the grant of policy that gave each, kept from the
	// sign-in so Explain can name it. It is all that is kept of the claims:
	// the grant is the policy's own statement, not anything from the token.
	// Empty when the roles were not derived from claims.
	held []authz.HeldRole
	// verified is what the sign-in verified that a grant can match, kept with
	// the person so a check made with no sign-in matches the same grants.
	verified authz.Attributes
}

// WithVerified returns the caller with these verified attributes, as an
// authenticator sets them. Roles are not recomputed.
func (p Principal) WithVerified(a authz.Attributes) Principal {
	p.verified = a.Clone()
	return p
}

// Verified is what the caller's sign-in verified that a grant can match:
// email, groups and the claims a grant names. Empty for a machine.
func (p Principal) Verified() authz.Attributes { return p.verified.Clone() }

// WithPolicy returns the caller decided by pol instead of the built-in policy.
// Nil restores the built-in one.
func (p Principal) WithPolicy(pol *Policy) Principal {
	p.policy = pol
	return p
}

// Policy is what decides the caller's roles.
func (p Principal) Policy() *Policy {
	if p.policy == nil {
		return defaultPolicy
	}
	return p.policy
}

// Can reports whether the caller holds a permission: a machine through a
// scope on its token, a person through what the policy says their roles
// allow.
func (p Principal) Can(perm Permission) bool {
	if p.Subject == "" || p.Tenant == "" {
		return false
	}
	if slices.Contains(p.Scopes, perm) {
		return true
	}
	return p.Policy().allows(p.Roles, perm)
}

// Granted lists what the caller may do, for the UI to hide what it cannot.
func (p Principal) Granted() []Permission {
	var out []Permission
	for _, perm := range Permissions() {
		if p.Can(perm) {
			out = append(out, perm)
		}
	}
	return out
}

type ctxKey struct{}

// With returns a context carrying the caller.
func With(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// From returns the caller, if the request was authenticated.
func From(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok && p.Subject != ""
}
