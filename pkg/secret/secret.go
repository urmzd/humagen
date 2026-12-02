// Package secret holds a resolved credential and the interface that reads
// one from where it is kept. It is public so a program built on the humagen
// package can pass its own Resolver (humagen.WithCredentialResolver) without
// naming a package it cannot import.
package secret

import (
	"context"
	"fmt"
	"log/slog"
)

// Redacted is what a Secret prints as, everywhere.
const Redacted = "[REDACTED]"

// Secret is a resolved credential. Every way of printing it prints Redacted:
// String, GoString, every fmt verb, slog, JSON and text marshaling. The only
// way to the value is Reveal, which the platform calls in exactly two places,
// the HTTP header and the stdio environment of the server the credential is
// for.
//
// The value sits behind a pointer so that a Secret held in an unexported
// field of some other struct, which fmt prints without consulting its
// methods, shows as an address rather than as the value.
type Secret struct{ v *string }

// New wraps a credential value.
func New(value string) Secret { return Secret{v: &value} }

// Reveal returns the credential. Call it only where the value leaves the
// process to the server it is for.
func (s Secret) Reveal() string {
	if s.v == nil {
		return ""
	}
	return *s.v
}

// Empty reports whether there is no credential.
func (s Secret) Empty() bool { return s.Reveal() == "" }

func (Secret) String() string               { return Redacted }
func (Secret) GoString() string             { return Redacted }
func (Secret) Format(f fmt.State, _ rune)   { _, _ = f.Write([]byte(Redacted)) }
func (Secret) LogValue() slog.Value         { return slog.StringValue(Redacted) }
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"` + Redacted + `"`), nil }
func (Secret) MarshalText() ([]byte, error) { return []byte(Redacted), nil }

// Resolver turns a tool provider's credential reference into the credential
// it names. It is called once per connection, never stored, and its errors
// are reported with the reference, which is not secret.
type Resolver interface {
	Resolve(ctx context.Context, ref string) (Secret, error)
}

// ResolverFunc adapts a function into a Resolver.
type ResolverFunc func(ctx context.Context, ref string) (Secret, error)

// Resolve implements Resolver.
func (f ResolverFunc) Resolve(ctx context.Context, ref string) (Secret, error) { return f(ctx, ref) }
