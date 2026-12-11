// Package policy decides whether a run may start, given the limits a workspace
// has set and what has already been used.
//
// A policy belongs to a scope: the whole tenant, one project, one agent, or one
// client (a Slack or GitHub installation that raises runs). A run is checked against every policy whose scope it falls in, and the
// strictest answer wins, so a narrower policy can tighten what applies but can
// never loosen it.
//
// # One pure decision
//
// Decide takes the policies, the usage counted against each, and the request,
// and returns a Decision. It reads no clock and does no I/O, so every rule here
// is tested as a table, and the same inputs always give the same answer. The
// caller supplies usage for each policy's own period, which PeriodStart makes a
// pure function of the time.
//
// # What is metered
//
// Runs started in the period and runs in flight are counted exactly. Spend is
// what the runtime priced in US dollars, in micro-USD, from the Humagen SDK's catalog.
// A model call with no price, or priced in another currency, cannot be held
// against a dollar limit: it is counted in Usage.UnpricedCalls or
// Usage.OtherCosts and never as zero spend silently, and its tokens count
// against MaxTokens, which bounds every call whether it is priced or not.
//
// # Storage
//
// Store reads and writes the database per request (pkg/state, per request):
// it holds nothing in memory, so any number of processes on one database
// agree, and it does not need pkg/state's single-writer lock.
package policy

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"time"
)

// Errors.
var (
	ErrInvalid  = errors.New("policy: invalid")
	ErrNotFound = errors.New("policy: not found")
	// ErrAdmin reports a project owner's change to a limit an admin set,
	// which only billing:write changes.
	ErrAdmin = errors.New("policy: set by an admin")
)

// Kind is what a policy covers.
type Kind string

const (
	Tenant  Kind = "tenant"
	Project Kind = "project"
	Agent   Kind = "agent"
	// Client is one external client of the workspace. Its name is the
	// client's id, and a run falls under it when that client raised it.
	Client Kind = "client"
)

// MaxClientsCeiling is the most clients a tenant policy may allow.
const MaxClientsCeiling = 100

// Scope names what a policy covers. A tenant scope has no name.
type Scope struct {
	Kind Kind   `json:"kind"`
	Name string `json:"name,omitempty"`
}

func (s Scope) String() string {
	if s.Kind == Tenant {
		return "the workspace"
	}
	return string(s.Kind) + " " + s.Name
}

// Period is how often a policy's counts start again.
type Period string

const (
	Day   Period = "day"
	Month Period = "month"
)

// PeriodStart returns when the period containing now began, in UTC. A day
// starts at midnight and a month on its first day.
func PeriodStart(p Period, now time.Time) time.Time {
	now = now.UTC()
	if p == Month {
		return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// PeriodEnd returns when the period containing now ends.
func PeriodEnd(p Period, now time.Time) time.Time {
	start := PeriodStart(p, now)
	if p == Month {
		return start.AddDate(0, 1, 0)
	}
	return start.AddDate(0, 0, 1)
}

// Action is what happens to a run that would pass a limit.
type Action string

const (
	// Block refuses the run.
	Block Action = "block"
	// Approve holds a run in flight that reaches the spend or token limit
	// for a person, who may grant it up to MaxGrant (or MaxGrantTokens) more
	// or stop it. A run asking to start at the limit is refused as with
	// Block: there is no run yet to hold.
	Approve Action = "approve"
)

// DefaultWarnAt is the share of a limit, in percent, at which usage warns.
const DefaultWarnAt = 80

// Authority is who set a policy, and so who may change it.
type Authority string

const (
	// AuthorityAdmin is a policy set with billing:write. "" reads as it, so
	// every policy from before owners could set one is an admin's.
	AuthorityAdmin Authority = "admin"
	// AuthorityOwner is a tighten-only limit a project's owner set on a
	// project below one they own. It never replaces an admin's policy.
	AuthorityOwner Authority = "owner"
)

// Policy is the limits for one scope. A zero limit means this scope sets none,
// and whatever a wider scope set still applies.
type Policy struct {
	Scope  Scope  `json:"scope"`
	Period Period `json:"period"`
	// MaxRuns is the most runs that may start in the period.
	MaxRuns int `json:"max_runs,omitempty"`
	// MaxConcurrent is the most runs that may be in flight at once.
	MaxConcurrent int `json:"max_concurrent,omitempty"`
	// SpendLimit is the most that may be spent in the period, in micro-USD.
	SpendLimit int64 `json:"spend_limit,omitempty"`
	// MaxLease is the largest budget one run may be granted, in micro-USD.
	MaxLease int64 `json:"max_lease,omitempty"`
	// MaxTokens is the most model tokens, prompt and completion together,
	// that may be used in the period. It counts every call, priced or not, so
	// it is the bound that holds when spend cannot be known.
	MaxTokens int64 `json:"max_tokens,omitempty"`
	// MaxStorage is the most bytes of published-file allocation the scope may
	// hold. Every artifact counts at least one byte. It is a standing total,
	// not a rate, so the period does not apply to it.
	MaxStorage int64 `json:"max_storage,omitempty"`
	// MaxClients is the most external clients the workspace may have, and
	// MaxClientsPerSurface the most on any one surface. They are standing
	// totals and belong to the tenant's policy alone.
	MaxClients           int `json:"max_clients,omitempty"`
	MaxClientsPerSurface int `json:"max_clients_per_surface,omitempty"`
	// WarnAt is the share of a limit, in percent, at which usage warns. Zero
	// means DefaultWarnAt.
	WarnAt int    `json:"warn_at,omitempty"`
	Action Action `json:"action"`
	// MaxGrant is what one approval grants a run held at SpendLimit, in
	// micro-USD, and MaxGrantTokens what one grants a run held at MaxTokens.
	// Each is set, and only set, with Action approve and its limit.
	MaxGrant       int64 `json:"max_grant,omitempty"`
	MaxGrantTokens int64 `json:"max_grant_tokens,omitempty"`
	// Authority is who set it: "" and AuthorityAdmin are an admin, and
	// AuthorityOwner a project's owner, on a project scope only.
	Authority Authority `json:"authority,omitempty"`

	// Version counts changes to this scope's policy, from 1.
	Version   int       `json:"version"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ByOwner reports whether a project's owner set the policy, rather than an
// admin.
func (p Policy) ByOwner() bool { return p.Authority == AuthorityOwner }

func (p Policy) warnAt() int {
	if p.WarnAt <= 0 {
		return DefaultWarnAt
	}
	return p.WarnAt
}

// Validate checks a policy on its own.
func (p Policy) Validate() error {
	switch {
	case p.Scope.Kind != Tenant && p.Scope.Kind != Project && p.Scope.Kind != Agent && p.Scope.Kind != Client:
		return fmt.Errorf("%w: a policy covers the tenant, a project, an agent or a client", ErrInvalid)
	case p.Scope.Kind == Tenant && p.Scope.Name != "":
		return fmt.Errorf("%w: the tenant policy has no name", ErrInvalid)
	case p.Scope.Kind != Tenant && p.Scope.Name == "":
		return fmt.Errorf("%w: a %s policy names the %s it covers", ErrInvalid, p.Scope.Kind, p.Scope.Kind)
	case p.Period != Day && p.Period != Month:
		return fmt.Errorf("%w: the period is day or month", ErrInvalid)
	case p.MaxRuns < 0 || p.MaxConcurrent < 0 || p.SpendLimit < 0 || p.MaxLease < 0 || p.MaxStorage < 0 ||
		p.MaxClients < 0 || p.MaxClientsPerSurface < 0 || p.MaxTokens < 0:
		return fmt.Errorf("%w: a limit cannot be negative", ErrInvalid)
	case p.Scope.Kind != Tenant && (p.MaxClients > 0 || p.MaxClientsPerSurface > 0):
		return fmt.Errorf("%w: only the tenant's policy limits how many clients there are", ErrInvalid)
	case p.Scope.Kind == Client && p.MaxStorage > 0:
		return fmt.Errorf("%w: storage is not counted per client", ErrInvalid)
	case p.MaxClients > MaxClientsCeiling || p.MaxClientsPerSurface > MaxClientsCeiling:
		return fmt.Errorf("%w: a workspace may have at most %d clients", ErrInvalid, MaxClientsCeiling)
	case p.MaxRuns == 0 && p.MaxConcurrent == 0 && p.SpendLimit == 0 && p.MaxLease == 0 && p.MaxStorage == 0 &&
		p.MaxClients == 0 && p.MaxClientsPerSurface == 0 && p.MaxTokens == 0:
		return fmt.Errorf("%w: a policy sets at least one limit", ErrInvalid)
	case p.WarnAt < 0 || p.WarnAt > 100:
		return fmt.Errorf("%w: the warning threshold is a percentage from 1 to 100", ErrInvalid)
	case p.Action != Block && p.Action != Approve:
		return fmt.Errorf("%w: the action at the limit is block or approve", ErrInvalid)
	case p.MaxGrant < 0 || p.MaxGrantTokens < 0:
		return fmt.Errorf("%w: a grant cannot be negative", ErrInvalid)
	case p.Action == Approve && p.SpendLimit == 0 && p.MaxTokens == 0:
		return fmt.Errorf("%w: approval holds a run at a spend or token limit, and this policy sets neither", ErrInvalid)
	case p.Action == Approve && (p.SpendLimit > 0) != (p.MaxGrant > 0):
		return fmt.Errorf("%w: with approval, a spend limit and the most one approval grants (max_grant) go together", ErrInvalid)
	case p.Action == Approve && (p.MaxTokens > 0) != (p.MaxGrantTokens > 0):
		return fmt.Errorf("%w: with approval, a token limit and the most one approval grants (max_grant_tokens) go together", ErrInvalid)
	case p.Action != Approve && (p.MaxGrant > 0 || p.MaxGrantTokens > 0):
		return fmt.Errorf("%w: a grant is set only with the approve action", ErrInvalid)
	case p.Authority != "" && p.Authority != AuthorityAdmin && p.Authority != AuthorityOwner:
		return fmt.Errorf("%w: a policy is set by an admin or by a project's owner", ErrInvalid)
	case p.Authority == AuthorityOwner && p.Scope.Kind != Project:
		return fmt.Errorf("%w: an owner sets limits on a project, not on %s", ErrInvalid, p.Scope)
	}
	return nil
}

// Within checks that a narrower policy does not claim more than a wider one
// allows. Every applicable policy is enforced whatever a narrower one says, so
// a looser child could never take effect: it is refused so the stored limits
// say what will actually happen.
func (p Policy) Within(parent Policy) error {
	// Storage is a total, so it compares whatever the periods are.
	if parent.MaxStorage > 0 && p.MaxStorage > parent.MaxStorage {
		return fmt.Errorf("%w: %s allows more storage than %s", ErrInvalid, p.Scope, parent.Scope)
	}
	if p.Period != parent.Period {
		// Different periods cannot be compared number for number.
		return nil
	}
	over := func(child, limit int64) bool { return limit > 0 && child > limit }
	switch {
	case over(int64(p.MaxRuns), int64(parent.MaxRuns)):
		return fmt.Errorf("%w: %s allows %d runs, more than the %d %s allows", ErrInvalid, p.Scope, p.MaxRuns, parent.MaxRuns, parent.Scope)
	case over(int64(p.MaxConcurrent), int64(parent.MaxConcurrent)):
		return fmt.Errorf("%w: %s allows %d at once, more than the %d %s allows", ErrInvalid, p.Scope, p.MaxConcurrent, parent.MaxConcurrent, parent.Scope)
	case over(p.SpendLimit, parent.SpendLimit):
		return fmt.Errorf("%w: %s has a higher spend limit than %s", ErrInvalid, p.Scope, parent.Scope)
	case over(p.MaxLease, parent.MaxLease):
		return fmt.Errorf("%w: %s allows a larger budget per run than %s", ErrInvalid, p.Scope, parent.Scope)
	case over(p.MaxTokens, parent.MaxTokens):
		return fmt.Errorf("%w: %s allows more tokens than %s", ErrInvalid, p.Scope, parent.Scope)
	case over(p.MaxGrant, parent.MaxGrant):
		return fmt.Errorf("%w: %s grants more spend per approval than %s", ErrInvalid, p.Scope, parent.Scope)
	case over(p.MaxGrantTokens, parent.MaxGrantTokens):
		return fmt.Errorf("%w: %s grants more tokens per approval than %s", ErrInvalid, p.Scope, parent.Scope)
	}
	return nil
}

// Tighter checks that a policy claims no more than any policy already in
// force over it: effective is the chain that applies where p would, its own
// scope left out or skipped. A looser one could never take effect, since the
// strictest wins, so it is refused naming the scope that binds. Like Within,
// it compares limits of the same period number for number, and storage
// whatever the periods.
func Tighter(p Policy, effective []Policy) error {
	for _, e := range effective {
		if e.Scope == p.Scope {
			continue
		}
		if err := p.Within(e); err != nil {
			return err
		}
	}
	return nil
}

// Usage is what has been used against one policy, in that policy's period.
type Usage struct {
	// Runs is how many runs started in the period.
	Runs int `json:"runs"`
	// Concurrent is how many runs are in flight now.
	Concurrent int `json:"concurrent"`
	// Spend is what has been spent in the period, in micro-USD: the calls
	// the runtime priced in US dollars. It is a lower bound whenever
	// UnpricedCalls or OtherCosts is not empty.
	Spend int64 `json:"spend"`
	// Tokens is every model token used in the period, prompt and completion,
	// priced or not.
	Tokens int64 `json:"tokens"`
	// ModelCalls is every model call made in the period.
	ModelCalls int `json:"model_calls"`
	// UnpricedCalls is the calls in the period that had no price: a model
	// the Humagen SDK's catalog does not price. Their spend is unknown, not zero.
	UnpricedCalls int `json:"unpriced_calls"`
	// OtherCosts is what was priced in a currency other than US dollars, one
	// entry per currency. It is never converted and never compared with a
	// dollar limit.
	OtherCosts []Cost `json:"other_costs,omitempty"`
}

// Cost is an amount in one currency: millionths of it.
type Cost struct {
	Micros   int64  `json:"micros"`
	Currency string `json:"currency"`
}

// Unmetered reports whether some of the usage could not be held against a
// dollar limit, so Spend is a lower bound.
func (u Usage) Unmetered() bool { return u.UnpricedCalls > 0 || len(u.OtherCosts) > 0 }

// Applied is a policy and the usage counted against it.
type Applied struct {
	Policy Policy
	Usage  Usage
}

// Grant is what approvals let one run use beyond a policy's limits: spend in
// micro-USD and tokens.
type Grant struct {
	Spend  int64 `json:"spend,omitempty"`
	Tokens int64 `json:"tokens,omitempty"`
}

// Request is one run asking to start.
type Request struct {
	// Lease is the budget the run asks for, in micro-USD. Zero asks for none.
	Lease int64
}

// Verdict is the answer to a request, from least to most restrictive.
type Verdict string

const (
	Allow         Verdict = "allow"
	Warn          Verdict = "warn"
	NeedsApproval Verdict = "needs_approval"
	Deny          Verdict = "deny"
)

func (v Verdict) rank() int {
	switch v {
	case Deny:
		return 3
	case NeedsApproval:
		return 2
	case Warn:
		return 1
	}
	return 0
}

// Limit names which limit a decision turned on.
type Limit string

const (
	LimitRuns       Limit = "runs"
	LimitConcurrent Limit = "concurrent"
	LimitSpend      Limit = "spend"
	LimitLease      Limit = "lease"
	LimitTokens     Limit = "tokens"
)

// Decision is whether a run may start, and why.
type Decision struct {
	Verdict Verdict `json:"verdict"`
	// Reason is a sentence a person can read. Empty when allowed outright.
	Reason string `json:"reason,omitempty"`
	// Policy is the one that decided it. Nil when no limit came into play.
	Policy *Policy `json:"policy,omitempty"`
	// Limit is the limit that decided it.
	Limit Limit `json:"limit,omitempty"`
	// Remaining is what is left under that limit before this run: runs, slots
	// or micro-USD.
	Remaining int64 `json:"remaining"`
}

// Decide answers a request against every policy that applies to it. The
// strictest answer wins. Among equals the first policy given wins, so callers
// pass the most specific scope first and a denial names the nearest limit.
func Decide(applied []Applied, req Request) Decision {
	best := Decision{Verdict: Allow}
	for _, a := range applied {
		if d := decideOne(a, req); d.Verdict.rank() > best.Verdict.rank() {
			best = d
		}
	}
	return best
}

func decideOne(a Applied, req Request) Decision {
	p := a.Policy
	best := Decision{Verdict: Allow}
	consider := func(limit Limit, used, ask, max int64, what string) {
		if max <= 0 {
			return
		}
		d := Decision{Policy: &p, Limit: limit, Remaining: max0(max - used)}
		switch {
		case sum(used, ask) > max:
			d.Verdict = Deny
			if p.Action == Approve {
				d.Verdict = NeedsApproval
			}
			d.Reason = fmt.Sprintf("%s has reached its limit of %s", p.Scope, what)
		case Reaches(sum(used, ask), max, p.warnAt()):
			d.Verdict = Warn
			d.Reason = fmt.Sprintf("%s is at %d%% of its limit of %s", p.Scope, Percent(sum(used, ask), max), what)
		default:
			return
		}
		if d.Verdict.rank() > best.Verdict.rank() {
			best = d
		}
	}
	per := "a " + string(p.Period)
	consider(LimitRuns, int64(a.Usage.Runs), 1, int64(p.MaxRuns), counted(p.MaxRuns)+" "+per)
	consider(LimitConcurrent, int64(a.Usage.Concurrent), 1, int64(p.MaxConcurrent), counted(p.MaxConcurrent)+" at once")
	// A run asks for at least one micro-dollar, so a scope that has reached
	// its spend limit, to the micro, starts nothing more. The same holds for
	// tokens: a run will use some.
	consider(LimitSpend, a.Usage.Spend, max(req.Lease, 1), p.SpendLimit, "spend "+per)
	consider(LimitTokens, a.Usage.Tokens, 1, p.MaxTokens, "tokens "+per)
	// A lease is judged on its own size, not against what was used.
	if p.MaxLease > 0 && req.Lease > p.MaxLease {
		d := Decision{
			Verdict: Deny, Policy: &p, Limit: LimitLease, Remaining: p.MaxLease,
			Reason: fmt.Sprintf("%s allows no run a budget this large", p.Scope),
		}
		if d.Verdict.rank() > best.Verdict.rank() {
			best = d
		}
	}
	return best
}

// Exceeded judges what runs already in flight have used, after a model call:
// whether a scope has reached its spend or token limit, and must stop what is
// running in it, or is past its warning threshold. Counts of runs are not
// judged here: they decide whether a run may start, not whether one may go
// on. Like Decide it is pure, and the strictest answer wins.
//
// It judges one run: what people granted it beyond a scope's limits in the
// policy's period (granted, by scope) raises each of that scope's limits for
// it alone, and a policy whose action is Approve answers
// NeedsApproval at the limit rather than Deny, so the run is held for a
// person instead of stopped. Deny outranks it: a run that reaches a limit
// that blocks is stopped whatever another policy would ask.
func Exceeded(applied []Applied, granted map[Scope]Grant) Decision {
	best := Decision{Verdict: Allow}
	for _, a := range applied {
		p := a.Policy
		g := granted[p.Scope]
		for _, m := range []struct {
			limit              Limit
			used, max, granted int64
			what               string
		}{
			{LimitSpend, a.Usage.Spend, p.SpendLimit, g.Spend, "spend a " + string(p.Period)},
			{LimitTokens, a.Usage.Tokens, p.MaxTokens, g.Tokens, "tokens a " + string(p.Period)},
		} {
			if m.max <= 0 {
				continue
			}
			limit := sum(m.max, max0(m.granted))
			d := Decision{Policy: &p, Limit: m.limit, Remaining: max0(limit - m.used)}
			switch {
			case m.used >= limit:
				d.Verdict = Deny
				if p.Action == Approve {
					d.Verdict = NeedsApproval
				}
				d.Reason = fmt.Sprintf("%s has reached its limit of %s", p.Scope, m.what)
				if m.granted > 0 {
					d.Reason += " and what was granted beyond it"
				}
			case Reaches(m.used, m.max, p.warnAt()):
				d.Verdict = Warn
				d.Reason = fmt.Sprintf("%s is at %d%% of its limit of %s", p.Scope, Percent(m.used, m.max), m.what)
			default:
				continue
			}
			if d.Verdict.rank() > best.Verdict.rank() {
				best = d
			}
		}
	}
	return best
}

// sum adds two non-negative counts, stopping at the largest int64 rather than
// wrapping.
func sum(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// Reaches reports whether used is at least pct percent of max, for any
// non-negative int64 values, without overflowing: the threshold is computed
// from max divided down, never from used or max multiplied up.
func Reaches(used, max int64, pct int) bool {
	p := int64(pct)
	threshold := max/100*p + (max%100*p+99)/100
	return used >= threshold
}

// Percent is used as a whole percentage of max, rounded down, without
// overflowing.
func Percent(used, max int64) int64 {
	if max <= 0 {
		return 0
	}
	return new(big.Int).Div(new(big.Int).Mul(big.NewInt(used), big.NewInt(100)), big.NewInt(max)).Int64()
}

// counted writes a number of runs: "1 run", "10 runs".
func counted(n int) string {
	if n == 1 {
		return "1 run"
	}
	return fmt.Sprintf("%d runs", n)
}

func max0(n int64) int64 {
	if n < 0 {
		return 0
	}
	return n
}
