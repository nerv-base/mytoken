package plan

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeAuthProvider struct {
	fakeProvider
	canSignIn      bool
	signedIn       bool
	alwaysSignedIn bool
	account        string

	mu         sync.Mutex
	logins     int
	logouts    int
	loginErr   error
	logoutErr  error
	onLogin    func()
	afterLogin bool
}

func (p *fakeAuthProvider) CanSignIn(context.Context) bool { return p.canSignIn }
func (p *fakeAuthProvider) SignedIn(context.Context) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.alwaysSignedIn || p.signedIn
}
func (p *fakeAuthProvider) AccountLabel() string { return p.account }

func (p *fakeAuthProvider) Login(context.Context) error {
	p.mu.Lock()
	p.logins++
	err := p.loginErr
	hook := p.onLogin
	p.mu.Unlock()
	if hook != nil {
		hook()
	}
	if err == nil && p.afterLogin {
		p.mu.Lock()
		p.signedIn = true
		p.mu.Unlock()
	}
	return err
}

func (p *fakeAuthProvider) Logout(context.Context) error {
	p.mu.Lock()
	p.logouts++
	err := p.logoutErr
	if err == nil && !p.alwaysSignedIn {
		p.signedIn = false
	}
	p.mu.Unlock()
	return err
}

func (p *fakeAuthProvider) counts() (logins, logouts int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.logins, p.logouts
}

func TestAuthAccountsOrderAndRejection(t *testing.T) {
	now := time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC)
	plain := &fakeProvider{id: "plain", detected: true}
	hidden := &fakeAuthProvider{fakeProvider: fakeProvider{id: "hidden", detected: true}}
	visible := &fakeAuthProvider{
		fakeProvider: fakeProvider{id: "visible", detected: true},
		canSignIn:    true,
		signedIn:     true,
		account:      "me@example.com",
	}
	svc, err := NewService(Options{
		Providers: []Provider{plain, hidden, visible},
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	got := svc.AuthAccounts(context.Background())
	if len(got) != 1 {
		t.Fatalf("AuthAccounts = %+v, want only the sign-in provider", got)
	}
	if got[0].Provider != "visible" || got[0].DisplayName != "visible" || !got[0].SignedIn || got[0].Account != "me@example.com" {
		t.Fatalf("account = %+v", got[0])
	}

	// A rejected login is reported as signed out so the UI offers signing in.
	visible.fetch = func(context.Context) (Snapshot, error) {
		return Snapshot{}, NewError(ReasonUnauthorized, nil)
	}
	svc.Refresh(context.Background())
	got = svc.AuthAccounts(context.Background())
	if len(got) != 1 || got[0].SignedIn {
		t.Fatalf("AuthAccounts after rejection = %+v, want SignedIn false", got)
	}
}

func TestServiceLoginClearsBackoffAndFetches(t *testing.T) {
	now := time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC)
	store := newFakeStore()
	var changes int
	p := &fakeAuthProvider{
		fakeProvider: fakeProvider{id: "alpha", detected: true},
		canSignIn:    true,
		afterLogin:   true,
	}
	p.fetch = func(context.Context) (Snapshot, error) {
		return Snapshot{}, NewError(ReasonUnauthorized, nil)
	}
	svc, err := NewService(Options{
		Providers: []Provider{p},
		Store:     store,
		Now:       func() time.Time { return now },
		OnChange:  func([]Snapshot) { changes++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	svc.Refresh(context.Background())
	if len(svc.backoff) == 0 {
		t.Fatal("expected a backoff after the failed fetch")
	}
	before := changes

	p.fetch = nil // default success snapshot
	if err := svc.Login(context.Background(), "alpha"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if logins, _ := p.counts(); logins != 1 {
		t.Fatalf("logins = %d, want 1", logins)
	}
	if len(svc.backoff) != 0 {
		t.Fatalf("backoff = %v, want cleared", svc.backoff)
	}
	if _, ok := svc.next["alpha"]; ok {
		t.Fatal("next still set after login")
	}
	st := svc.Statuses()[0]
	if st.Reason != ReasonNone || !st.Detected || st.Attempts != 0 {
		t.Fatalf("status after login = %+v", st)
	}
	if changes <= before {
		t.Fatalf("changes = %d, want a notification after login", changes)
	}
	if got := svc.Latest(); len(got) != 1 {
		t.Fatalf("latest = %+v", got)
	}

	if err := svc.Login(context.Background(), "missing"); err == nil {
		t.Fatal("Login unknown provider succeeded")
	}
	if err := svc.Login(context.Background(), "alpha"); err != nil {
		t.Fatalf("Login: %v", err)
	}
}

func TestServiceLogoutClearsSnapshotAndStatus(t *testing.T) {
	now := time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC)
	store := newFakeStore()
	var changes int
	p := &fakeAuthProvider{
		fakeProvider: fakeProvider{id: "alpha", detected: true},
		canSignIn:    true,
		signedIn:     true,
	}
	svc, err := NewService(Options{
		Providers: []Provider{p},
		Store:     store,
		Now:       func() time.Time { return now },
		OnChange:  func([]Snapshot) { changes++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	svc.Refresh(context.Background())
	if _, ok := store.get(SnapshotKey("alpha")); !ok {
		t.Fatal("snapshot not persisted")
	}
	before := changes

	if err := svc.Logout(context.Background(), "alpha"); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, logouts := p.counts(); logouts != 1 {
		t.Fatalf("logouts = %d, want 1", logouts)
	}
	if got := svc.Latest(); len(got) != 0 {
		t.Fatalf("latest after logout = %+v", got)
	}
	st := svc.Statuses()[0]
	if st.Detected || st.Reason != ReasonNoCredentials || st.Attempts != 0 || !st.FetchedAt.IsZero() || st.NextAttempt.IsZero() {
		t.Fatalf("status after logout = %+v", st)
	}
	raw, ok := store.get(SnapshotKey("alpha"))
	if !ok || raw != "" {
		t.Fatalf("persisted snapshot = %q, %v; want cleared", raw, ok)
	}
	if changes <= before {
		t.Fatalf("changes = %d, want a notification after logout", changes)
	}

	p.logoutErr = errors.New("boom")
	if err := svc.Logout(context.Background(), "alpha"); err == nil {
		t.Fatal("Logout error swallowed")
	}
}

func TestServiceLogoutHidesSignedInUntilLogin(t *testing.T) {
	now := time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC)
	store := newFakeStore()
	p := &fakeAuthProvider{
		fakeProvider:   fakeProvider{id: "alpha", detected: true},
		canSignIn:      true,
		signedIn:       true,
		alwaysSignedIn: true,
		afterLogin:     true,
	}
	svc, err := NewService(Options{
		Providers: []Provider{p},
		Store:     store,
		Interval:  MinInterval,
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	ctx := context.Background()
	svc.Refresh(ctx)
	if got := svc.AuthAccounts(ctx); len(got) != 1 || !got[0].SignedIn {
		t.Fatalf("AuthAccounts before logout = %+v, want SignedIn true", got)
	}
	if err := svc.Logout(ctx, "alpha"); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if got := svc.AuthAccounts(ctx); len(got) != 1 || got[0].SignedIn {
		t.Fatalf("AuthAccounts after logout = %+v, want SignedIn false", got)
	}
	callsBefore, detBefore := p.stats()

	// Even after the interval passes and while offline, a non-forced poll must
	// not probe the provider or flip it back to signed in.
	now = now.Add(2 * MinInterval)
	svc.mu.Lock()
	svc.offline = true
	svc.mu.Unlock()
	svc.pass(ctx, false)
	if calls, det := p.stats(); calls != callsBefore || det != detBefore {
		t.Fatalf("poll after logout probed provider: calls %d->%d det %d->%d", callsBefore, calls, detBefore, det)
	}
	if got := svc.AuthAccounts(ctx); len(got) != 1 || got[0].SignedIn {
		t.Fatalf("AuthAccounts after poll = %+v, want SignedIn false", got)
	}
	st := svc.Statuses()[0]
	if st.Reason != ReasonNoCredentials || st.Detected {
		t.Fatalf("status after poll = %+v, want hidden no_credentials", st)
	}

	svc.mu.Lock()
	svc.offline = false
	svc.mu.Unlock()
	if err := svc.Login(ctx, "alpha"); err != nil {
		t.Fatalf("Login after logout: %v", err)
	}
	if got := svc.AuthAccounts(ctx); len(got) != 1 || !got[0].SignedIn {
		t.Fatalf("AuthAccounts after login = %+v, want SignedIn true", got)
	}
	if got := svc.Latest(); len(got) != 1 {
		t.Fatalf("latest after login = %+v, want one snapshot", got)
	}
}

func TestServiceFailNotifiesOnlyOnChange(t *testing.T) {
	now := time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC)
	var changes int
	p := &fakeAuthProvider{fakeProvider: fakeProvider{id: "alpha", detected: true}}
	p.fetch = func(context.Context) (Snapshot, error) {
		return Snapshot{}, NewError(ReasonNetwork, nil)
	}
	svc, err := NewService(Options{
		Providers: []Provider{p},
		Now:       func() time.Time { return now },
		OnChange:  func([]Snapshot) { changes++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	svc.fetchOne(context.Background(), p, true)
	if changes != 1 {
		t.Fatalf("changes after first failure = %d, want 1", changes)
	}
	// The same failure changes neither reason nor detected: no notification.
	svc.fetchOne(context.Background(), p, true)
	if changes != 1 {
		t.Fatalf("changes after repeated failure = %d, want 1", changes)
	}
	// A different reason is a change.
	p.fetch = func(context.Context) (Snapshot, error) {
		return Snapshot{}, NewError(ReasonHTTPStatus, nil)
	}
	svc.fetchOne(context.Background(), p, true)
	if changes != 2 {
		t.Fatalf("changes after reason change = %d, want 2", changes)
	}
}
