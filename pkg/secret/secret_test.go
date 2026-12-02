package secret

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// A Secret prints as Redacted every way a value is printed, and gives its
// value only to Reveal.
func TestASecretPrintsRedactedEveryWay(t *testing.T) {
	const value = "s3cr3t-token"
	s := New(value)
	js, err := json.Marshal(struct{ Key Secret }{s})
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	slog.New(slog.NewTextHandler(&log, nil)).Info("resolved", "credential", s)
	// held is unexported, so fmt prints it without calling its methods.
	holder := struct{ held Secret }{s}
	for how, got := range map[string]string{
		"%v":        fmt.Sprintf("%v", s),
		"%+v":       fmt.Sprintf("%+v", s),
		"%#v":       fmt.Sprintf("%#v", s),
		"%s":        fmt.Sprintf("%s", s),
		"%q":        fmt.Sprintf("%q", s),
		"String":    s.String(),
		"json":      string(js),
		"slog":      log.String(),
		"in struct": fmt.Sprintf("%+v", holder),
	} {
		if strings.Contains(got, value) {
			t.Errorf("%s prints the value: %s", how, got)
		}
	}
	if s.Reveal() != value {
		t.Fatalf("Reveal = %q", s.Reveal())
	}
	if !(Secret{}).Empty() || s.Empty() {
		t.Fatal("Empty is wrong for the zero value or for a set one")
	}
}

func TestResolverFuncIsAResolver(t *testing.T) {
	var r Resolver = ResolverFunc(func(_ context.Context, ref string) (Secret, error) {
		return New("value-of-" + ref), nil
	})
	got, err := r.Resolve(context.Background(), "env:TOKEN")
	if err != nil || got.Reveal() != "value-of-env:TOKEN" {
		t.Fatalf("got %q, %v", got.Reveal(), err)
	}
}
