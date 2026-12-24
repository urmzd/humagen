package legacy

import "strings"

const Prefix = "HUMAGEN_"

// SignInSecret reports whether a variable belongs to the server's sign-in
// configuration. Clients and users cannot read it as a credential.
func SignInSecret(name string) bool {
	return strings.HasPrefix(name, Prefix+"OIDC") || strings.HasPrefix(name, Prefix+"SIGNIN")
}
