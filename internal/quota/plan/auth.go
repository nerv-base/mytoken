package plan

import "context"

// AuthProvider is an optional extension of Provider for a quota source whose
// tool has its own sign-in flow. The Service uses it to expose the account to
// the interface, start an interactive login when the user asks for one, and
// sign the tool out again.
//
// Implementations must keep the Provider contract: quotas are still read from
// the vendor through the tool, and a login only drives the tool's own flow.
type AuthProvider interface {
	Provider
	// CanSignIn reports whether this machine can run the tool's sign-in flow
	// (for example, the CLI is installed).
	CanSignIn(ctx context.Context) bool
	// SignedIn reports whether the tool currently has a stored login.
	SignedIn(ctx context.Context) bool
	// AccountLabel is the account shown beside the provider, or "" when unknown.
	AccountLabel() string
	// Login runs the tool's interactive sign-in flow and returns when it is
	// complete. It is called only from a user action.
	Login(ctx context.Context) error
	// Logout clears the tool's stored login.
	Logout(ctx context.Context) error
}

// AuthAccount describes one provider that supports a sign-in flow.
type AuthAccount struct {
	Provider    string
	DisplayName string
	SignedIn    bool
	Account     string
}
