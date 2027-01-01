// Humagen's agent document: the shape its API and files carry. A stored
// agent is an SDK definition (pkg/agents); this is converted to and from
// one at the store (agents.go).

package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	sdkeval "github.com/urmzd/humagen-sdk/eval"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"

	"github.com/urmzd/humagen/internal/legacy"
	"github.com/urmzd/humagen/pkg/approve"
	"github.com/urmzd/humagen/pkg/orchestration"
)

// ErrInvalidAgent reports a definition that will not be accepted. Callers match with
// errors.Is.
var ErrInvalidAgent = errors.New("agentspec: invalid")

// FirstRev is the revision number a new agent's first definition takes.
// Revisions count from one so that a zero Rev is unmistakably "unset" rather
// than an off-by-one that reads as the first revision.
const FirstRev = 1

// MaxNameLen bounds an agent name. A name becomes a topic segment, which
// becomes part of a stream key and of a URL path, so it is bounded here rather
// than discovered as a limit by whichever transport truncates first.
const MaxNameLen = 64

// Providers the built-in runtime can resolve.
//
// The names mirror pkg/agentrt's, and are declared rather than imported so that
// validating a definition costs no LLM client. The set is open in the same way:
// a deployment that registers its own provider validates against it with
// ValidateWith, because a definition that cannot be stored is a worse failure
// than one that fails at build time with a message listing what exists.
const (
	// ProviderAnthropic is the hosted Anthropic API.
	ProviderAnthropic = "anthropic"
	// ProviderOpenAI is the OpenAI API or any server compatible with it.
	ProviderOpenAI = "openai"
	// ProviderOffline replays a canned script instead of calling a model.
	// It is what makes a deployment demonstrable with no API key.
	ProviderOffline = "offline"
)

// MCPGroupPrefix marks an entry of Tools as a tool group: "mcp:urmzd"
// grants the accepted read tools of the MCP provider named urmzd as one name,
// and "mcp:urmzd:write" its read and write tools (see ParseMCPGrant). It
// mirrors pkg/agentrt's. Which tools a group holds is a property of a
// deployment (which tools an admin accepted), so a group is expanded when an
// agent is built, never here.
const MCPGroupPrefix = "mcp:"

// SkillFileRead is the tool a run is offered to read the supporting files of
// the skills it uses. It is not a grant: an agent's tools and a skill's tool
// list may not name it.
const SkillFileRead = "skill_file_read"

// MaxFallbacks bounds how many models an agent may fall back to. Every
// fallback is a client built with the agent and a model that may answer for
// it, so the list is a policy, not a search: a short one an operator can
// reason about. Four alternates is already five models a run may land on.
const MaxFallbacks = 4

// Conditions a spec's FallbackOn may name: the classes of model error that
// move a call on to the next fallback model. Cancellation, invalid requests,
// unavailable media, and budget errors stop the default error rule.
const (
	// FallbackOnAny is the default fallback rule, which includes local model
	// configuration errors. It stands alone and is the rule for an empty
	// FallbackOn.
	FallbackOnAny = "any"
	// FallbackOnUnavailable is an outage: a 5xx, an overloaded provider.
	FallbackOnUnavailable = "unavailable"
	// FallbackOnRateLimit is a rate limit or an exhausted quota.
	FallbackOnRateLimit = "rate_limit"
	// FallbackOnTransient is any error a retry could fix: a timeout, a reset
	// connection, and also a rate limit or an outage.
	FallbackOnTransient = "transient"
	// FallbackOnAuth is a refused or missing credential.
	FallbackOnAuth = "auth"
	// FallbackOnContextLength is a prompt too long for the model.
	FallbackOnContextLength = "context_length"
	// FallbackOnContentFilter is a request or response a provider's safety
	// system blocked.
	FallbackOnContentFilter = "content_filter"
)

// FallbackConditions returns every condition FallbackOn may name, sorted. It
// returns a fresh slice so a caller cannot edit this package's answer.
func FallbackConditions() []string {
	return []string{
		FallbackOnAny, FallbackOnAuth, FallbackOnContentFilter, FallbackOnContextLength,
		FallbackOnRateLimit, FallbackOnTransient, FallbackOnUnavailable,
	}
}

// KnownProviders returns the built-in provider names, sorted. It returns a
// fresh slice so a caller extending it cannot edit this package's answer.
func KnownProviders() []string {
	return []string{ProviderAnthropic, ProviderOffline, ProviderOpenAI}
}

// PackageBase identifies the package version a revision is based on.
type PackageBase struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// AgentPackage includes the currently available package version.
type AgentPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Latest  string `json:"latest"`
}

// AgentSpec is an agent definition and its package provenance.
type AgentSpec struct {
	Package      *PackageBase `json:"package,omitempty"`
	Name         string       `json:"name"`
	Description  string       `json:"description,omitempty"`
	Model        string       `json:"model"`
	Provider     string       `json:"provider"`
	SystemPrompt string       `json:"system_prompt"`
	Tools        []string     `json:"tools,omitempty"`
	Sources      []Source     `json:"sources,omitempty"`
	Access       Access       `json:"access,omitzero"`
	// Fallbacks are the models tried, in order, when a model call to the
	// primary (Provider and Model) fails with an error another model could
	// fix, such as an outage, a rate limit, a refused credential, or a local
	// model configuration rejection before output. If a provider rejects
	// its configuration during construction, FallbackOn decides whether to
	// advance. Other construction errors fail the build. Empty means the
	// primary alone, as in revisions written before fallbacks existed.
	Fallbacks []ModelRef `json:"fallbacks,omitempty"`
	// FallbackOn is when a call moves on to the next fallback: the error
	// classes, from FallbackConditions, that fall through. Empty means
	// FallbackOnAny. It is a set, sorted by Normalize, and naming it without
	// any Fallbacks is invalid: there is nothing to fall back to.
	FallbackOn []string `json:"fallback_on,omitempty"`
	// Effort is the reasoning effort the agent's own primary model is asked
	// for, such as low, medium or high. Empty leaves the model's default. It
	// reaches the primary only, and only when that model takes it: a run
	// moved to a fallback, or on a model that takes no such effort, runs at
	// the model's default.
	Effort string `json:"effort,omitempty"`
	// MaxSteps is the most model calls one turn of the agent makes while it
	// calls tools: 1 to MaxStepsLimit. 0 leaves the platform's default. An
	// agent that reaches it answers from what it has, with its tools
	// withheld, and its answer is marked as stopped at its step limit.
	MaxSteps int `json:"max_steps,omitempty"`
	// Approvals names the tools whose every call waits for a person to
	// approve it. Each must be a tool the agent is granted: one in Tools, one
	// in a tool group Tools grants (see MCPGroupPrefix), the agent tool when
	// Access.Spawn names an agent, or "tag_<agent>" for the calls to one
	// agent in Access.Spawn. A run
	// parks on the call and resumes with the person's decision; see the
	// runtime's "Parking a run on a person".
	Approvals []string `json:"approvals,omitempty"`
	// Approvers, when set, are the only people who may answer an approval:
	// principals as the host names them ("ana", "slack:U1"), or roles as
	// "role:<name>", which the host resolves (the runtime's WithRoles).
	// Empty lets anyone in the tenant approve, except the person whose
	// request raised the call.
	Approvers []string `json:"approvers,omitempty"`
	// SelfApproval lets the person whose request raised a call approve it.
	// Off by default: an approval is a second pair of eyes.
	SelfApproval bool `json:"self_approval,omitempty"`
	// Answerers, when set, are the only people who may answer a choice or
	// a reply the agent asks with ask_person, named as Approvers are. Empty
	// lets anyone in the tenant answer, the requester included.
	Answerers []string `json:"answerers,omitempty"`
	// TaggedOnly keeps the agent out of messages that do not name it: a
	// host that lets agents decide for themselves whether to take an
	// untagged message never asks this one, so it runs only when a person,
	// a default or another agent names it. Off by default.
	TaggedOnly bool `json:"tagged_only,omitempty"`
	// Output, when set, is the shape of the agent's answer: the runtime asks
	// the model for structured output under its schema, and a model that
	// cannot give it fails the run rather than answering in free text. The
	// answer, checked against the schema, is kept on the run as structured
	// data. Nil is an answer in free text, as every revision written before
	// it existed answers.
	Output *Output `json:"output,omitempty"`
	// Review is how the agent's pull request reviews decide. The zero value
	// never approves and requests changes on a finding that must be fixed.
	Review Review `json:"review,omitzero"`
	// Skills is what the agent may do with the skill library beyond the
	// skills a person names. Nil loads none.
	Skills *Skills `json:"skills,omitempty"`
	// Workflows are the operator-authored graphs and swarms this revision may run.
	Workflows []orchestration.Workflow `json:"workflows,omitempty"`
}

// The values Review.Approve takes.
const (
	// ReviewApproveNever never approves: a clean review is a comment. It
	// is the default.
	ReviewApproveNever = "never"
	// ReviewApproveWhenClean approves when the host finds the review clean:
	// the verdict approves, no finding blocks, every check on the reviewed
	// commit passed, the author is not the app, and the run was an
	// automatic review, a review request, or asked by a mapped person.
	ReviewApproveWhenClean = "when_clean"
)

// ReviewSeverities are the severities Review.BlockOn names, most urgent
// first, as a review report's findings carry them.
var ReviewSeverities = []string{"error", "warning", "info"}

// Review is how an agent's reviews decide. The model never chooses the
// event: the host does, from the report and this policy.
type Review struct {
	// Approve is ReviewApproveNever ("" too) or ReviewApproveWhenClean.
	Approve string `json:"approve,omitempty"`
	// BlockOn is the least severity whose findings request changes: error
	// ("" too), warning or info.
	BlockOn string `json:"block_on,omitempty"`
}

// Skills is what an agent may do with the skill library.
type Skills struct {
	// Loadable limits the skills the agent may load with load_skill: skill
	// names, or "*" for any library skill of the run's project chain. Empty
	// is any library skill too, since loading one is a tool every agent
	// has. A repository's skills are loaded only when the list names them
	// (RepositorySkillPrefix). With any, a run a person asked for may also
	// load that person's own skills.
	Loadable []string `json:"loadable,omitempty"`
}

// AnySkill in Skills.Loadable lets an agent load any library skill of its
// run's project chain, as an empty list does. Beside a repository's skills it
// says the library's are loaded too.
const AnySkill = "*"

// RepositorySkillPrefix separates repository skill names from library names.
const RepositorySkillPrefix = "repo:"

// AnyRepositorySkill opts into any model-invoked skill from a repository
// whose settings offer skills.
const AnyRepositorySkill = RepositorySkillPrefix + "*"

// MaxLoadableSkills bounds Skills.Loadable.
const MaxLoadableSkills = 32

// loadable is what the spec's skills.loadable holds.
func (s AgentSpec) loadable() []string {
	if s.Skills == nil {
		return nil
	}
	return s.Skills.Loadable
}

// Loads reports whether the agent may load the skill name with load_skill.
func (s AgentSpec) Loads(name string) bool {
	if name == "" {
		return false
	}
	if strings.HasPrefix(name, RepositorySkillPrefix) {
		return slices.Contains(s.loadable(), AnyRepositorySkill) || slices.Contains(s.loadable(), name)
	}
	return s.LoadsAnySkill() || slices.Contains(s.loadable(), name)
}

// LoadsAnySkill reports whether the agent may load any library skill where it
// runs: its list is empty, or says so (AnySkill).
func (s AgentSpec) LoadsAnySkill() bool {
	return len(s.loadable()) == 0 || slices.Contains(s.loadable(), AnySkill)
}

// loadableSkill is a skill's name as the library takes it (projects.ValidSkill).
var (
	loadableSkill       = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	repositorySkillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// ValidRepositorySkill reports whether name names one repository skill.
func ValidRepositorySkill(name string) bool {
	slug, ok := strings.CutPrefix(name, RepositorySkillPrefix)
	return ok && len(slug) <= 64 && repositorySkillName.MatchString(slug)
}

// validSkills checks Skills.Loadable: "*" alone, or distinct skill names.
func validSkills(c AgentSpec) error {
	if c.Skills == nil {
		return nil
	}
	names := c.Skills.Loadable
	if len(names) > MaxLoadableSkills {
		return fmt.Errorf("%w: agent %q may load at most %d skills by name; use %q for any", ErrInvalidAgent, c.Name, MaxLoadableSkills, AnySkill)
	}
	if err := uniqueNonEmpty("loadable skill", c.Name, names); err != nil {
		return err
	}
	for _, name := range names {
		repo := strings.HasPrefix(name, RepositorySkillPrefix)
		switch {
		case name == AnySkill:
			for _, other := range names {
				if other != AnySkill && !strings.HasPrefix(other, RepositorySkillPrefix) {
					return fmt.Errorf("%w: agent %q names %q with other library skills", ErrInvalidAgent, c.Name, AnySkill)
				}
			}
		case name == AnyRepositorySkill:
		case repo && !ValidRepositorySkill(name):
			return fmt.Errorf("%w: agent %q may load %q, which is not a repository skill name", ErrInvalidAgent, c.Name, name)
		case !repo && (len(name) > 64 || !loadableSkill.MatchString(name)):
			return fmt.Errorf("%w: agent %q may load %q, which is not a skill name", ErrInvalidAgent, c.Name, name)
		}
	}
	return nil
}

func normalizeSkills(s *Skills) *Skills {
	if s == nil {
		return nil
	}
	loadable := normalizeSet(s.Loadable, true)
	if len(loadable) == 0 {
		return nil
	}
	return &Skills{Loadable: loadable}
}

// Output is what an agent's answer must be.
type Output struct {
	// Schema is a JSON Schema for an object. It is kept in a canonical form
	// (Normalize), so the same schema written another way is the same
	// definition.
	Schema json.RawMessage `json:"schema"`
}

// MaxOutputSchema bounds an output schema, in bytes.
const MaxOutputSchema = 16 << 10

// ModelRef names one model behind one provider: a fallback for the agent's
// primary model. The two fields mean exactly what AgentSpec.Provider and
// AgentSpec.Model mean.
type ModelRef struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Effort is the reasoning effort this model is asked for, as
	// AgentSpec.Effort is the primary's; empty runs it at its default.
	// Models take different efforts, so each fallback carries its own.
	Effort string `json:"effort,omitempty"`
}

// Source is one retrieval corpus the agent may ground answers in. Options are
// connector-specific and this package does not interpret them; it only insists
// that they hash deterministically.
type Source struct {
	Name    string            `json:"name"`
	URI     string            `json:"uri"`
	Options map[string]string `json:"options,omitempty"`
}

// Access is what the agent may do beyond talking, as two closed allowlists:
// everything not listed is denied. Spawn and WorkspaceAreas are separate
// because delegation and storage are separate hazards, and an agent that may
// write to a workspace area has not thereby earned the right to start other
// agents.
type Access struct {
	// Spawn names the agents this agent may delegate to.
	Spawn []string `json:"spawn,omitempty"`
	// WorkspaceAreas are the shared-workspace key prefixes it may use.
	WorkspaceAreas []string `json:"workspace_areas,omitempty"`
}

// Revision is one immutable version of an agent: the definition, which version
// it is, and the evidence that it has not changed since.
type Revision struct {
	Package         *AgentPackage `json:"package,omitempty"`
	Customized      bool          `json:"customized"`
	UpdateAvailable bool          `json:"update_available"`
	Spec            AgentSpec     `json:"spec"`
	Rev             int           `json:"rev"`
	Hash            string        `json:"hash"`
	CreatedAt       time.Time     `json:"created_at"`
	CreatedBy       string        `json:"created_by"`
}

// NewRevision canonicalizes spec, validates it, and stamps it as revision rev.
//
// It is the only supported way to build a Revision, because the three steps are
// one step: a Revision whose Spec was not canonicalized would carry a hash of
// content it does not hold, and a store that skipped validation would accept an
// agent name that cannot be addressed on the bus.
func NewRevision(spec AgentSpec, rev int, by string, at time.Time) (Revision, error) {
	return NewRevisionWith(spec, rev, by, at, KnownProviders())
}

// NewRevisionWith is NewRevision for a deployment whose provider table is not
// the built-in one.
func NewRevisionWith(spec AgentSpec, rev int, by string, at time.Time, providers []string) (Revision, error) {
	return NewRevisionAccepting(spec, rev, by, at, providers, nil)
}

// NewRevisionAccepting is NewRevisionWith that also admits any provider
// accept reports, such as one an administrator added while the server runs.
func NewRevisionAccepting(spec AgentSpec, rev int, by string, at time.Time, providers []string, accept func(string) bool) (Revision, error) {
	if rev < FirstRev {
		return Revision{}, fmt.Errorf("%w: revision number %d is below %d; revisions count from %d", ErrInvalidAgent, rev, FirstRev, FirstRev)
	}
	canonical := spec.Normalize()
	if err := canonical.ValidateAccepting(providers, accept); err != nil {
		return Revision{}, err
	}
	return Revision{
		Spec:       canonical,
		Rev:        rev,
		Hash:       canonical.Hash(),
		CreatedAt:  at.UTC(),
		CreatedBy:  by,
		Customized: by != "platform",
	}, nil
}

// Validate reports whether r is a well-formed revision of a valid definition,
// including that its recorded hash is the hash of its own content.
//
// The hash check is not redundant with the one pkg/runtime makes. That one
// compares two revisions that claim to be the same revision; this one catches a
// single revision that is internally inconsistent, decoded from a corrupted
// record, or built by a store that mutated the spec after hashing it.
func (r Revision) Validate() error {
	if r.Rev < FirstRev {
		return fmt.Errorf("%w: revision number %d is below %d", ErrInvalidAgent, r.Rev, FirstRev)
	}
	if err := r.Spec.Validate(); err != nil {
		return fmt.Errorf("%w (revision %d)", err, r.Rev)
	}
	if want := r.Spec.Hash(); r.Hash != "" && r.Hash != want {
		return fmt.Errorf("%w: agent %q revision %d records hash %s but its content hashes to %s; an immutable revision changed",
			ErrInvalidAgent, r.Spec.Name, r.Rev, r.Hash, want)
	}
	return nil
}

// Clone returns a deep copy. A Revision carries slices and a map, so handing
// one to a caller without copying would let that caller edit a store's
// immutable history by accident.
func (r Revision) Clone() Revision {
	if r.Package != nil {
		pkg := *r.Package
		r.Package = &pkg
	}
	r.Spec = r.Spec.Clone()
	return r
}

// Clone returns a deep copy of the definition.
func (s AgentSpec) Clone() AgentSpec {
	if s.Package != nil {
		base := *s.Package
		s.Package = &base
	}
	s.Tools = slices.Clone(s.Tools)
	s.Workflows = orchestration.Clone(s.Workflows)
	s.Fallbacks = slices.Clone(s.Fallbacks)
	s.FallbackOn = slices.Clone(s.FallbackOn)
	s.Approvals = slices.Clone(s.Approvals)
	s.Approvers = slices.Clone(s.Approvers)
	s.Answerers = slices.Clone(s.Answerers)
	s.Access.Spawn = slices.Clone(s.Access.Spawn)
	s.Access.WorkspaceAreas = slices.Clone(s.Access.WorkspaceAreas)
	if s.Output != nil {
		s.Output = &Output{Schema: slices.Clone(s.Output.Schema)}
	}
	if s.Skills != nil {
		s.Skills = &Skills{Loadable: slices.Clone(s.Skills.Loadable)}
	}
	if s.Sources != nil {
		sources := make([]Source, len(s.Sources))
		for i, src := range s.Sources {
			src.Options = maps.Clone(src.Options)
			sources[i] = src
		}
		s.Sources = sources
	}
	return s
}

// NormalizeName is the canonical form of an agent name, and the key an agent is
// looked up by. It is exported because a store must resolve Get("Docs-Bot") to
// the agent it created as "docs-bot", and it must not reimplement the rule to
// do so.
func NormalizeName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// Normalize returns the canonical form of the definition: names lower-cased,
// free text trimmed, set-valued fields sorted, and empty collections collapsed
// to nil so that a spec decoded from JSON with "tools": [] is the same
// definition as one without the field. Fallbacks are a sequence, not a set:
// their order is the order they are tried in, so it is kept.
//
// It never reports an error and never drops content, including content
// Validate will reject. Dropping an empty tool name here would make the
// definition valid by deletion, which is exactly the kind of silent repair that
// leaves an operator wondering where their tool went.
func (s AgentSpec) Normalize() AgentSpec {
	out := AgentSpec{
		Package:      s.Clone().Package,
		Name:         NormalizeName(s.Name),
		Description:  strings.TrimSpace(s.Description),
		Model:        strings.TrimSpace(s.Model),
		Provider:     NormalizeName(s.Provider),
		SystemPrompt: strings.TrimSpace(s.SystemPrompt),
		Tools:        normalizeSet(s.Tools, false),
		Fallbacks:    normalizeFallbacks(s.Fallbacks),
		FallbackOn:   normalizeSet(s.FallbackOn, true),
		Effort:       strings.ToLower(strings.TrimSpace(s.Effort)),
		MaxSteps:     s.MaxSteps,
		Approvals:    normalizeSet(s.Approvals, false),
		Approvers:    normalizeSet(s.Approvers, false),
		SelfApproval: s.SelfApproval,
		Answerers:    normalizeSet(s.Answerers, false),
		TaggedOnly:   s.TaggedOnly,
		Access: Access{
			Spawn:          normalizeSet(s.Access.Spawn, true),
			WorkspaceAreas: normalizeSet(s.Access.WorkspaceAreas, false),
		},
		Output: normalizeOutput(s.Output),
		Review: Review{
			Approve: strings.ToLower(strings.TrimSpace(s.Review.Approve)),
			BlockOn: strings.ToLower(strings.TrimSpace(s.Review.BlockOn)),
		},
		Skills:    normalizeSkills(s.Skills),
		Workflows: orchestration.Clone(s.Workflows),
	}
	if len(s.Sources) > 0 {
		sources := make([]Source, 0, len(s.Sources))
		for _, src := range s.Sources {
			sources = append(sources, Source{
				Name:    NormalizeName(src.Name),
				URI:     strings.TrimSpace(src.URI),
				Options: normalizeOptions(src.Options),
			})
		}
		slices.SortStableFunc(sources, func(a, b Source) int {
			if c := strings.Compare(a.Name, b.Name); c != 0 {
				return c
			}
			return strings.Compare(a.URI, b.URI)
		})
		out.Sources = sources
	}
	return out
}

// Validate reports whether the definition is one this deployment will accept,
// using the built-in provider table.
func (s AgentSpec) Validate() error { return s.ValidateWith(KnownProviders()) }

// ValidateWith is Validate against an explicit provider table.
//
// An empty table rejects every definition, which is the fail-closed reading: a
// deployment that can resolve no providers can execute no agents, and accepting
// definitions it will never be able to run only moves the failure to the first
// tag.
//
// Validation runs on the canonical form, so a caller may validate what it was
// given rather than having to remember to Normalize first. It deliberately does
// not resolve tools or sources: whether a tool is loaded is a property of a
// process, not of a definition, and a control plane that rejected a spec
// because one node had not been restarted yet would be enforcing an accident.
func (s AgentSpec) ValidateWith(providers []string) error { return s.ValidateAccepting(providers, nil) }

// ValidateAccepting is ValidateWith that also admits any provider accept
// reports. Nil accept admits only providers.
func (s AgentSpec) ValidateAccepting(providers []string, accept func(string) bool) error {
	has := func(name string) bool {
		return slices.ContainsFunc(providers, func(p string) bool { return strings.EqualFold(p, name) }) ||
			(accept != nil && accept(name))
	}
	c := s.Normalize()
	switch {
	case c.Name == "":
		return fmt.Errorf("%w: the definition has no agent name", ErrInvalidAgent)
	case len(c.Name) > MaxNameLen:
		return fmt.Errorf("%w: agent name %q is %d characters, the limit is %d", ErrInvalidAgent, c.Name, len(c.Name), MaxNameLen)
	case c.Model == "":
		return fmt.Errorf("%w: agent %q names no model", ErrInvalidAgent, c.Name)
	case c.Provider == "":
		return fmt.Errorf("%w: agent %q names no provider", ErrInvalidAgent, c.Name)
	case c.SystemPrompt == "":
		return fmt.Errorf("%w: agent %q has an empty system prompt; an agent with no instructions is a definition of nothing", ErrInvalidAgent, c.Name)
	case c.Effort != "" && !validEffort(c.Effort):
		return fmt.Errorf("%w: agent %q asks for reasoning effort %q; an effort is one word, such as low, medium or high", ErrInvalidAgent, c.Name, c.Effort)
	case c.MaxSteps < 0 || c.MaxSteps > MaxStepsLimit:
		return fmt.Errorf("%w: agent %q has max_steps %d; it is 1 to %d, or 0 for the platform's default", ErrInvalidAgent, c.Name, c.MaxSteps, MaxStepsLimit)
	case c.Review.Approve != "" && c.Review.Approve != ReviewApproveNever && c.Review.Approve != ReviewApproveWhenClean:
		return fmt.Errorf("%w: agent %q has review.approve %q; it is never or when_clean", ErrInvalidAgent, c.Name, c.Review.Approve)
	case c.Review.BlockOn != "" && !slices.Contains(ReviewSeverities, c.Review.BlockOn):
		return fmt.Errorf("%w: agent %q has review.block_on %q; it is error, warning or info", ErrInvalidAgent, c.Name, c.Review.BlockOn)
	}
	// The charset is pkg/topic's to decide, not this package's. An agent
	// name becomes a topic segment the moment the agent emits anything, so a
	// name that validated here and not there would produce an agent nobody
	// can subscribe to, discovered at the first run rather than at the
	// definition that caused it.
	if err := addressable(c.Name); err != nil {
		return fmt.Errorf("%w: agent name %q is not addressable: %w", ErrInvalidAgent, c.Name, err)
	}
	// One name is the bus's own. Requests addressed to a run travel under it,
	// and an agent by that name would publish its events into them.
	if c.Name == runtime.ReservedName {
		return fmt.Errorf("%w: agent name %q is reserved for control topics", ErrInvalidAgent, c.Name)
	}
	if !has(c.Provider) {
		return fmt.Errorf("%w: agent %q names provider %q; this deployment knows %s", ErrInvalidAgent, c.Name, c.Provider, list(providers))
	}
	if err := validFallbacks(c, providers, has); err != nil {
		return err
	}
	if err := uniqueNonEmpty("tool", c.Name, c.Tools); err != nil {
		return err
	}
	if slices.Contains(c.Tools, SkillFileRead) {
		return fmt.Errorf("%w: agent %q names %s, which no agent is granted: a run is offered it to read the supporting files of the skills it uses", ErrInvalidAgent, c.Name, SkillFileRead)
	}
	groups := false
	for _, name := range c.Tools {
		_, ok, err := ParseMCPGrant(name)
		if !ok {
			continue
		}
		if err != nil {
			return fmt.Errorf("agent %q: %w", c.Name, err)
		}
		groups = true
	}
	if err := uniqueNonEmpty("spawn grant", c.Name, c.Access.Spawn); err != nil {
		return err
	}
	if err := uniqueNonEmpty("approval", c.Name, c.Approvals); err != nil {
		return err
	}
	if err := uniqueNonEmpty("approver", c.Name, c.Approvers); err != nil {
		return err
	}
	if err := uniqueNonEmpty("answerer", c.Name, c.Answerers); err != nil {
		return err
	}
	if len(c.Approvals) == 0 && (len(c.Approvers) > 0 || c.SelfApproval) {
		return fmt.Errorf("%w: agent %q names who may approve but requires no approvals", ErrInvalidAgent, c.Name)
	}
	for _, name := range c.Approvals {
		if strings.HasPrefix(name, MCPGroupPrefix) {
			return fmt.Errorf("%w: agent %q requires approval for %q, which is a tool group; name each tool that needs approval", ErrInvalidAgent, c.Name, name)
		}
		// An approval for a tool the agent cannot call would never be asked,
		// and a definition that reads as guarded and is not is worse than one
		// that is refused.
		granted := slices.Contains(c.Tools, name)
		// An approval of "tag_<agent>" holds the calls to that one agent.
		if target, ok := legacy.TagTarget(name); ok && slices.Contains(c.Access.Spawn, target) {
			granted = true
		}
		// The agent tool is Access.Spawn's grant: every agent the spec may
		// call is called through it, whichever name the approval has for it.
		if legacy.ToolName(name) == AgentTool && len(c.Access.Spawn) > 0 {
			granted = true
		}
		// A group's members are known only to a deployment, so a tool that
		// may come from a granted group passes here. Building the agent
		// checks it against the expanded grant and refuses to run an
		// approval it cannot enforce, so the guard fails closed either way.
		if groups && !strings.HasPrefix(name, MCPGroupPrefix) {
			granted = true
		}
		if !granted {
			return fmt.Errorf("%w: agent %q requires approval for %q, which is not a tool it is granted", ErrInvalidAgent, c.Name, name)
		}
	}
	if err := uniqueNonEmpty("workspace area", c.Name, c.Access.WorkspaceAreas); err != nil {
		return err
	}
	// A spawn grant names an agent, so it is bound by the same addressing
	// rule as the agent doing the spawning.
	for _, target := range c.Access.Spawn {
		if err := addressable(target); err != nil {
			return fmt.Errorf("%w: agent %q may spawn %q, which is not an addressable agent name: %w", ErrInvalidAgent, c.Name, target, err)
		}
	}
	seen := make(map[string]struct{}, len(c.Sources))
	for _, src := range c.Sources {
		switch {
		case src.Name == "":
			return fmt.Errorf("%w: agent %q has a source with no name", ErrInvalidAgent, c.Name)
		case src.URI == "":
			return fmt.Errorf("%w: agent %q source %q has no uri", ErrInvalidAgent, c.Name, src.Name)
		}
		if _, dup := seen[src.Name]; dup {
			return fmt.Errorf("%w: agent %q declares source %q twice; a source name is how the agent refers to it, and two sources cannot answer to one name", ErrInvalidAgent, c.Name, src.Name)
		}
		seen[src.Name] = struct{}{}
	}
	if err := validSkills(c); err != nil {
		return err
	}
	if err := validWorkflows(c); err != nil {
		return err
	}
	return validOutput(c)
}

func validWorkflows(c AgentSpec) error {
	if slices.Contains(c.Tools, orchestration.ToolName) != (len(c.Workflows) > 0) {
		return fmt.Errorf("%w: %s and workflows must be granted together", ErrInvalidAgent, orchestration.ToolName)
	}
	if err := orchestration.Validate(c.Workflows, c.Name, c.Access.Spawn); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidAgent, err)
	}
	return nil
}

// ValidateWorkflows checks only workflow definitions and their grants, so a
// configuration can validate them before loading deployment model providers.
func (s AgentSpec) ValidateWorkflows() error { return validWorkflows(s.Normalize()) }

// ValidateOutput checks the definition's output schema alone, as Validate
// does: a file can be checked for it before the deployment it runs on is
// known.
func (s AgentSpec) ValidateOutput() error { return validOutput(s.Normalize()) }

// validOutput checks an output schema: a JSON Schema for an object, within
// its bound, in the form the runtime hands a model. The approval agent's
// answer is read as a decision, so its schema also holds the core every
// decision has (approve.CheckSchema).
func validOutput(c AgentSpec) error {
	if c.Output == nil {
		return nil
	}
	schema := c.Output.Schema
	switch {
	case len(schema) == 0:
		return fmt.Errorf("%w: agent %q declares an output with no schema", ErrInvalidAgent, c.Name)
	case len(schema) > MaxOutputSchema:
		return fmt.Errorf("%w: agent %q has an output schema of %d bytes, the limit is %d", ErrInvalidAgent, c.Name, len(schema), MaxOutputSchema)
	}
	if _, err := sdkeval.CompileJSONSchema(schema); err != nil {
		return fmt.Errorf("%w: agent %q output schema: %v", ErrInvalidAgent, c.Name, err)
	}
	var top struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(schema, &top) != nil || top.Type != "object" {
		return fmt.Errorf(`%w: agent %q output schema must describe an object ("type": "object")`, ErrInvalidAgent, c.Name)
	}
	// What a model is asked for is the runtime's form of the schema, so a
	// schema that does not fit it is refused here, not at the first run.
	var asked sdktypes.ParameterSchema
	if err := json.Unmarshal(schema, &asked); err != nil {
		return fmt.Errorf("%w: agent %q output schema cannot be asked of a model: %v", ErrInvalidAgent, c.Name, err)
	}
	if c.Name == approve.Agent {
		if err := approve.CheckSchema(schema); err != nil {
			return fmt.Errorf("%w: agent %q output schema: %w", ErrInvalidAgent, c.Name, err)
		}
	}
	return nil
}

// normalizeOutput is an output with its schema in canonical form: read and
// written again, so key order and spacing are not an edit. A schema that is
// not JSON is kept as it was, for Validate to refuse.
func normalizeOutput(o *Output) *Output {
	if o == nil {
		return nil
	}
	schema := bytes.TrimSpace(o.Schema)
	dec := json.NewDecoder(bytes.NewReader(schema))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err == nil && !dec.More() {
		if b, err := json.Marshal(v); err == nil {
			schema = b
		}
	}
	return &Output{Schema: slices.Clone(schema)}
}

// MaxStepsLimit is the highest max_steps an agent may set. Each step is a
// model call that sends the turn's whole context again, so a turn's cost
// grows faster than its steps. 64 is twice the reviewers' own limit; an agent
// that needs more is asked too much at once.
const MaxStepsLimit = 64

// MaxEffortLen bounds a reasoning effort's name.
const MaxEffortLen = 16

// validEffort is the shape of a reasoning effort: one lowercase word. Which
// efforts a model takes is its own; a run sends one only to a model that
// takes it.
func validEffort(e string) bool {
	return len(e) <= MaxEffortLen && strings.TrimFunc(e, func(r rune) bool { return r >= 'a' && r <= 'z' }) == ""
}

// validFallbacks holds every fallback to the rules the primary model is held
// to (a provider this deployment knows, and a model), bounds the list, and
// refuses a repeat: a fallback identical to the primary or to an earlier
// fallback would only send the same failing request again, which is the retry
// decorator's job, not the policy's. c is canonical.
func validFallbacks(c AgentSpec, providers []string, has func(string) bool) error {
	if len(c.Fallbacks) > MaxFallbacks {
		return fmt.Errorf("%w: agent %q names %d fallback models, the limit is %d", ErrInvalidAgent, c.Name, len(c.Fallbacks), MaxFallbacks)
	}
	if err := uniqueNonEmpty("fallback condition", c.Name, c.FallbackOn); err != nil {
		return err
	}
	if len(c.FallbackOn) > 0 && len(c.Fallbacks) == 0 {
		return fmt.Errorf("%w: agent %q says when to fall back (%s) but names no fallback models", ErrInvalidAgent, c.Name, strings.Join(c.FallbackOn, ", "))
	}
	for _, cond := range c.FallbackOn {
		if !slices.Contains(FallbackConditions(), cond) {
			return fmt.Errorf("%w: agent %q falls back on %q; the conditions are %s", ErrInvalidAgent, c.Name, cond, list(FallbackConditions()))
		}
		if cond == FallbackOnAny && len(c.FallbackOn) > 1 {
			return fmt.Errorf("%w: agent %q falls back on %q together with other conditions; %q already covers them", ErrInvalidAgent, c.Name, FallbackOnAny, FallbackOnAny)
		}
	}
	// A model is the same model at any effort, so repeats are found by
	// provider and model alone.
	seen := make(map[ModelRef]int, len(c.Fallbacks)+1)
	seen[ModelRef{Provider: c.Provider, Model: c.Model}] = 0
	for i, fb := range c.Fallbacks {
		n := i + 1
		if fb.Effort != "" && !validEffort(fb.Effort) {
			return fmt.Errorf("%w: agent %q fallback %d asks for reasoning effort %q; an effort is one word, such as low, medium or high", ErrInvalidAgent, c.Name, n, fb.Effort)
		}
		fb := ModelRef{Provider: fb.Provider, Model: fb.Model}
		switch {
		case fb.Provider == "":
			return fmt.Errorf("%w: agent %q fallback %d names no provider", ErrInvalidAgent, c.Name, n)
		case fb.Model == "":
			return fmt.Errorf("%w: agent %q fallback %d (provider %q) names no model", ErrInvalidAgent, c.Name, n, fb.Provider)
		}
		if !has(fb.Provider) {
			return fmt.Errorf("%w: agent %q fallback %d names provider %q; this deployment knows %s", ErrInvalidAgent, c.Name, n, fb.Provider, list(providers))
		}
		if prev, dup := seen[fb]; dup {
			what := "the primary model"
			if prev > 0 {
				what = fmt.Sprintf("fallback %d", prev)
			}
			return fmt.Errorf("%w: agent %q fallback %d (%s %q) repeats %s", ErrInvalidAgent, c.Name, n, fb.Provider, fb.Model, what)
		}
		seen[fb] = n
	}
	return nil
}

// normalizeFallbacks trims each fallback and lower-cases its provider the way
// the primary's is, keeping the order and collapsing an empty list to nil.
func normalizeFallbacks(fallbacks []ModelRef) []ModelRef {
	if len(fallbacks) == 0 {
		return nil
	}
	out := make([]ModelRef, 0, len(fallbacks))
	for _, fb := range fallbacks {
		out = append(out, ModelRef{
			Provider: NormalizeName(fb.Provider),
			Model:    strings.TrimSpace(fb.Model),
			Effort:   strings.ToLower(strings.TrimSpace(fb.Effort)),
		})
	}
	return out
}

// uniqueNonEmpty enforces the two rules every set-valued field shares. The
// values arrive sorted from Normalize, so duplicates are adjacent.
func uniqueNonEmpty(what, agent string, values []string) error {
	for i, v := range values {
		if v == "" {
			return fmt.Errorf("%w: agent %q declares an empty %s name", ErrInvalidAgent, agent, what)
		}
		if i > 0 && v == values[i-1] {
			return fmt.Errorf("%w: agent %q declares %s %q twice", ErrInvalidAgent, agent, what, v)
		}
	}
	return nil
}

// normalizeSet trims, optionally lower-cases, and sorts a set-valued field,
// collapsing an empty one to nil.
func normalizeSet(values []string, lower bool) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if lower {
			out = append(out, NormalizeName(v))
			continue
		}
		out = append(out, strings.TrimSpace(v))
	}
	slices.Sort(out)
	return out
}

// normalizeOptions copies a source's options, collapsing an empty map to nil.
// Keys and values are left exactly as given: they are a connector's vocabulary,
// and trimming or folding them here would change their meaning on someone
// else's behalf.
func normalizeOptions(options map[string]string) map[string]string {
	if len(options) == 0 {
		return nil
	}
	return maps.Clone(options)
}

// list renders a provider table for an error message.
func list(providers []string) string {
	if len(providers) == 0 {
		return "no providers"
	}
	sorted := slices.Clone(providers)
	slices.Sort(sorted)
	return strings.Join(sorted, ", ")
}

// Reserved is the one name no agent may take: the runtime keeps it for
// control requests, and Humagen uses it for a message that names no agent.
const Reserved = runtime.ReservedName

// Addressable reports whether name can name an agent on the bus: a run id
// segment, at most MaxNameLen long.
func Addressable(name string) error { return addressable(name) }

// addressable reports whether name can name an agent on the bus: a run id
// segment, at most MaxNameLen long.
func addressable(name string) error {
	if len(name) > MaxNameLen {
		return fmt.Errorf("longer than %d characters", MaxNameLen)
	}
	return runtime.CheckRun(name, "x")
}

// AgentTool is the tool an agent calls the agents in its Access.Spawn with.
// Access.Spawn grants it, so a spec need not list it in Tools.
const AgentTool = legacy.AgentTool
