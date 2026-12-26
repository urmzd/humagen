package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/event"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/corpora"
	"github.com/urmzd/humagen/pkg/evals"
	"github.com/urmzd/humagen/pkg/prompts"
	"github.com/urmzd/humagen/pkg/runs"
)

// OriginEval marks a run raised by an eval, so it can be told apart from work
// a person or a schedule asked for.
const OriginEval = runs.OriginEval
const metaEvalRevision = "_humagen.eval_revision"
const metaEvalPrefix = "_humagen.eval_prefix"

// caseTimeout bounds one agent case. A case that outlives it fails, which is a
// result, rather than holding the suite open.
const caseTimeout = 2 * time.Minute

// StartEval begins a run of a suite and returns at once. The cases execute in
// the background, and the stored run is updated as each one finishes.
func (p *Platform) StartEval(ctx context.Context, tenant, name, by string) (evals.Run, error) {
	suite, err := p.Evals.Get(tenant, name)
	if err != nil {
		return evals.Run{}, err
	}
	if err := p.checkEvalReplayAccess(tenant, suite, by); err != nil {
		return evals.Run{}, err
	}
	rev := 0
	var definition wire.Revision
	var prefix prompts.Snapshot
	switch suite.Target {
	case evals.Agent:
		// Pin the revision now, so the run records what it actually tested
		// even if the agent is revised while the cases are in flight.
		r, err := p.Catalog().Get(ctx, tenant, suite.Subject, 0)
		if err != nil {
			// One of the store's agents says which package to install.
			if why := p.NotInstalled(ctx, tenant, suite.Subject); why != "" {
				return evals.Run{}, fmt.Errorf("the suite's agent: %w (%s)", err, why)
			}
			return evals.Run{}, fmt.Errorf("the suite's agent: %w", err)
		}
		rev = r.Rev
		definition = r
		project, _ := p.ProjectTree(tenant).Home(suite.Subject)
		prefix, err = p.promptLayers(tenant, project)
		if err != nil {
			return evals.Run{}, err
		}
	case evals.Knowledge:
		if _, err := p.Knowledge.Documents(tenant, suite.Subject); err != nil {
			return evals.Run{}, fmt.Errorf("the suite's source: %w", err)
		}
	case evals.Corpus:
		if !p.CorpusReadable(p.invitationReader(tenant, by), suite.Subject) {
			return evals.Run{}, fmt.Errorf("the suite's knowledge base: %w", corpora.ErrNotFound)
		}
	}
	run, err := p.Evals.Begin(tenant, suite, rev, by, p.now())
	if err != nil {
		return evals.Run{}, err
	}

	// The run outlives the request that started it, and works on its own
	// copy: the caller is handed the run as it stood when it began.
	started := run
	go func() {
		run := started
		bg := context.WithoutCancel(ctx)
		var results []evals.Result
		var metrics map[string]float64
		switch suite.Target {
		case evals.Agent:
			results = p.evalAgent(bg, tenant, suite, &run, definition, prefix)
		case evals.Corpus:
			results, metrics = p.evalCorpus(bg, tenant, suite, by)
		default:
			results, metrics = p.evalKnowledge(tenant, suite)
		}
		run.Finish(results, metrics, p.now())
		if err := p.Evals.Save(tenant, run); err != nil {
			p.log.Error("platform: eval result could not be kept", "suite", suite.Name, "run", run.ID, "error", err)
		}
		p.log.Info("platform: eval finished", "suite", suite.Name, "status", run.Status, "pass_rate", run.PassRate)
		raised, err := p.Alerts.EvaluateEval(tenant, run)
		if err != nil {
			p.log.Error("platform: alerts could not be kept", "suite", suite.Name, "error", err)
		}
		for _, a := range raised {
			p.log.Warn("platform: alert", "rule", a.Rule, "severity", a.Severity, "title", a.Title)
			p.inboxAlert(tenant, a)
		}
	}()
	return started, nil
}

// evalAgent sends each case to the agent as a real run and checks its answer.
// Cases run one after another, so a suite cannot flood the agent it measures.
func (p *Platform) evalAgent(ctx context.Context, tenant string, suite evals.Suite, run *evals.Run, definition wire.Revision, prefix prompts.Snapshot) []evals.Result {
	results := make([]evals.Result, 0, len(suite.Cases))
	for _, c := range suite.Cases {
		var res evals.Result
		if c.Trace != nil {
			began := p.now()
			current := suite
			current.Cases = []evals.Case{c}
			var text string
			err := p.checkEvalReplayAccess(tenant, current, run.StartedBy)
			if err == nil {
				text, err = p.evaluateCandidate(ctx, tenant, definition.Spec, prefix)(ctx, c)
			}
			if err == nil {
				err = p.checkEvalReplayAccess(tenant, current, run.StartedBy)
			}
			if err != nil {
				res = evals.Result{CaseID: c.ID, Input: c.Input, RunID: c.Trace.Run, Error: err.Error()}
			} else {
				res, err = evals.ScoreAnswer(ctx, c, text, p.now().Sub(began))
				res.RunID = c.Trace.Run
				if err != nil {
					res.Error = err.Error()
				}
			}
		} else {
			res = p.evalCase(ctx, tenant, suite, run.ID, c, definition.Rev, prefix)
		}
		results = append(results, res)
		// Publish progress, so the console can show cases as they land.
		run.Results = results
		if err := p.Evals.Save(tenant, *run); err != nil {
			p.log.Warn("platform: eval progress could not be kept", "suite", suite.Name, "run", run.ID, "error", err)
		}
	}
	return results
}

func (p *Platform) evalCase(ctx context.Context, tenant string, suite evals.Suite, evalID string, c evals.Case, rev int, prefix prompts.Snapshot) evals.Result {
	failed := func(msg string, r runs.Run) evals.Result {
		return evals.Result{
			CaseID: c.ID, Input: c.Input, RunID: r.ID, Error: msg,
			DurationMs: r.UpdatedAt.Sub(r.CreatedAt).Milliseconds(),
		}
	}
	rawPrefix, _ := json.Marshal(prefix)
	meta := map[string]string{"eval_suite": suite.Name, "eval_case": c.ID, metaEvalRevision: wire.VersionOf(rev), metaEvalPrefix: string(rawPrefix)}
	// An eval tries an agent where it lives, as any run of it would be: a
	// project agent's case is filed in its home, under the home's limits
	// and allow lists, and so are the runs it calls. A platform agent's is
	// filed at the workspace.
	if home, ok := p.Projects.Tree(tenant).Home(suite.Subject); ok {
		meta[runs.MetaProject] = home
	}
	started, err := p.Invoke(ctx, wire.NewEvent(wire.Raise{
		ID:      fmt.Sprintf("eval-%s-%s-%s", tenant, evalID, c.ID),
		Tenant:  tenant,
		Agent:   suite.Subject,
		Origin:  OriginEval,
		Actor:   event.Actor{ID: "eval:" + suite.Name, Display: "eval " + suite.Name, Bot: true},
		Context: meta,
		Text:    c.Input,
	}))
	if err != nil {
		return failed("the run could not be started: "+err.Error(), runs.Run{})
	}

	deadline := time.Now().Add(caseTimeout)
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		r, err := p.Runs.Get(tenant, started.ID)
		switch {
		case err != nil:
			return failed("the run was lost", started)
		case r.Status == runs.Failed:
			return failed("the run failed: "+r.Error, r)
		case r.Status == runs.Stopped:
			// A partial answer is not the agent's answer, so it is not scored.
			return failed("the run was stopped: "+r.Cause, r)
		case r.Status == runs.Completed:
			res, err := evals.ScoreAnswer(ctx, c, r.Answer, r.UpdatedAt.Sub(r.CreatedAt))
			if err != nil {
				return failed("the answer could not be scored: "+err.Error(), r)
			}
			res.RunID = r.ID
			return res
		case time.Now().After(deadline):
			return failed(fmt.Sprintf("the run did not end within %s", caseTimeout), r)
		}
		select {
		case <-ctx.Done():
			return failed("the eval was interrupted", r)
		case <-tick.C:
		}
	}
}

// evalKnowledge asks the source each query and scores what comes back.
func (p *Platform) evalKnowledge(tenant string, suite evals.Suite) ([]evals.Result, map[string]float64) {
	return evalRetrieval(suite, func(q string) ([]evals.Retrieved, error) {
		// Ask for more passages than k: several can come from one document,
		// and a case is judged on k distinct documents.
		hits, err := p.Knowledge.Search(tenant, []string{suite.Subject}, q, 50, "")
		if err != nil {
			return nil, err
		}
		got := make([]evals.Retrieved, len(hits))
		for i, h := range hits {
			got[i] = evals.Retrieved{Title: h.Title, Score: h.Score}
		}
		return got, nil
	})
}

// evalCorpus scores a corpus's search, as an agent runs it, with the access
// of who started the run: the same fan-out, fusion and deduplication, and
// no live member, so a suite never spends anyone's credential.
func (p *Platform) evalCorpus(ctx context.Context, tenant string, suite evals.Suite, by string) ([]evals.Result, map[string]float64) {
	reader := p.invitationReader(tenant, by)
	return evalRetrieval(suite, func(q string) ([]evals.Retrieved, error) {
		c, err := p.Corpora.Get(tenant, suite.Subject)
		if err != nil || !p.corpusVisible(reader, c) {
			return nil, fmt.Errorf("the suite's knowledge base: %w", corpora.ErrNotFound)
		}
		hits, _ := p.searchCorpus(ctx, reader, c, q, MaxCorpusHits, false)
		got := make([]evals.Retrieved, len(hits))
		for i, h := range hits {
			got[i] = evals.Retrieved{Title: h.Title, Score: h.Score}
		}
		return got, nil
	})
}

// evalRetrieval scores each case against what search returned for it.
func evalRetrieval(suite evals.Suite, search func(q string) ([]evals.Retrieved, error)) ([]evals.Result, map[string]float64) {
	k := suite.K
	if k <= 0 {
		k = evals.DefaultK
	}
	results := make([]evals.Result, 0, len(suite.Cases))
	sums := map[string]float64{}
	for _, c := range suite.Cases {
		began := time.Now()
		got, err := search(c.Input)
		if err != nil {
			results = append(results, evals.Result{CaseID: c.ID, Input: c.Input, Error: err.Error()})
			continue
		}
		res, scores := evals.ScoreRetrieval(c, got, k, time.Since(began))
		results = append(results, res)
		sums["hit_rate"] += scores.HitRate
		sums["mrr"] += scores.MRR
		sums["recall"] += scores.ContextRecall
		sums["precision"] += scores.ContextPrecision
		sums["ndcg"] += scores.NDCG
	}
	// Means are over every case, so a case that errored counts as a miss.
	for name := range sums {
		sums[name] /= float64(len(suite.Cases))
	}
	return results, sums
}
