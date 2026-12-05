package app

import (
	"context"
	"errors"
	"log/slog"

	"github.com/urmzd/saige/agent/provider/wrapper"
	saigetypes "github.com/urmzd/saige/agent/types"

	"github.com/urmzd/humagen/pkg/metrics"
)

// modelWatch reports each failed call of a model Humagen built: a Warn log
// line and a count in humagen_model_call_failures_total, with the
// provider's name, the model and saige's error kind, never the error's
// text, which may quote a provider's answer.
//
// A turn with fallback models moves on to the next after such a failure,
// and saige's fallback provider says nothing when it does. A model with no
// key, such as one with a workload identity, has no Health check either, so
// without this a broken credential would move every turn to the next model
// unseen. saige's fallback chain is built inside orchestration/turn/native, which
// takes no hook, so the members are watchedModel here instead: each failure is
// reported once its retries are spent, which is when the chain moves on.
type modelWatch struct {
	log     *slog.Logger
	metrics *metrics.Set
}

// wrap returns p reporting its failures as the provider named name. A nil
// watch returns p as it is.
func (w *modelWatch) wrap(name string, p saigetypes.Provider) saigetypes.Provider {
	if w == nil || p == nil {
		return p
	}
	return newWatchedModel(w, name, p)
}

func (w *modelWatch) failed(name, model string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	kind := saigetypes.KindOf(err).String()
	if w.log != nil {
		w.log.Warn("model call failed; a turn with a fallback model moves on to it",
			"provider", name, "model", model, "kind", kind)
	}
	w.metrics.ModelFailure(name, kind)
}

// watchedModel is a provider whose failed calls a modelWatch reports.
type watchedModel struct {
	wrapper.Base
	watch *modelWatch
	name  string
}

func newWatchedModel(w *modelWatch, name string, inner saigetypes.Provider) *watchedModel {
	p := &watchedModel{watch: w, name: name}
	p.Base = wrapper.NewBase(inner, func(next saigetypes.Provider) saigetypes.Provider { return newWatchedModel(w, name, next) })
	return p
}

// Stream implements saigetypes.Provider. A call that fails to start, or a
// stream that ends in an error, is reported once.
func (p *watchedModel) Stream(ctx context.Context, req saigetypes.Request) (<-chan saigetypes.Delta, error) {
	model := saigetypes.ProviderModel(p.Inner)
	in, err := p.Base.Stream(ctx, req)
	if err != nil {
		p.watch.failed(p.name, model, err)
		return nil, err
	}
	out := make(chan saigetypes.Delta)
	go func() {
		defer close(out)
		for d := range in {
			if e, ok := d.(saigetypes.ErrorDelta); ok {
				p.watch.failed(p.name, model, e.Error)
			}
			select {
			case out <- d:
			case <-ctx.Done():
				for range in {
				}
				return
			}
		}
	}()
	return out, nil
}
