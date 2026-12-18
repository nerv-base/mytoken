package antigravity

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nerv-base/mytoken/internal/quota/plan"
)

const usageJSON = `{
  "conversation_id": "",
  "status": "SUCCESS",
  "response": "Gemini Models\tWeekly Limit Remaining\t50%\t2026-12-01T00:33:08Z\nGemini Models\tFive Hour Limit Remaining\t25%\t2026-11-24T18:23:03Z\nClaude and GPT models\tWeekly Limit Remaining\t100%\t1970-01-01T00:00:00Z\n",
  "command": {
    "name": "usage",
    "data": {
      "description": "Within each group, models share a weekly limit and a 5-hour limit.",
      "groups": [
        {
          "name": "Gemini Models",
          "description": "Models within this group: Gemini 4 Neon",
          "buckets": [
            {"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.5,"reset_time":"2026-12-01T00:33:08Z"},
            {"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.25,"reset_time":"2026-11-24T18:23:03Z"}
          ]
        },
        {
          "name": "Claude and GPT models",
          "buckets": [
            {"id":"3p-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"}
          ]
        }
      ]
    }
  }
}`

const usageText = "Gemini Models\tWeekly Limit Remaining\t50%\t2026-12-01T00:33:08Z\n" +
	"Gemini Models\tFive Hour Limit Remaining\t25%\t2026-11-24T18:23:03Z\n" +
	"Claude and GPT models\tWeekly Limit Remaining\t100%\t1970-01-01T00:00:00Z\n"

func cliProvider(t *testing.T, now time.Time, command CommandFunc) *Provider {
	t.Helper()
	return New(Options{
		Home: t.TempDir(),
		Now:  func() time.Time { return now },
		LookPath: func(string) (string, error) {
			return "/opt/homebrew/bin/agy", nil
		},
		Command: command,
	})
}

func TestFetchFromCLI(t *testing.T) {
	now := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	var gotBinary string
	var gotArgs []string
	p := cliProvider(t, now, func(_ context.Context, binary string, args ...string) ([]byte, []byte, error) {
		gotBinary = binary
		gotArgs = append([]string(nil), args...)
		return []byte(usageJSON), nil, nil
	})

	snap, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if gotBinary != "/opt/homebrew/bin/agy" {
		t.Errorf("binary = %q", gotBinary)
	}
	wantArgs := []string{"-p", "/usage", "--output-format", "json"}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Errorf("args = %v, want %v", gotArgs, wantArgs)
	}
	if snap.Provider != ProviderID || snap.Plan != "Gemini" || snap.Source != plan.SourceAPI {
		t.Errorf("snapshot = %+v", snap)
	}
	if !snap.FetchedAt.Equal(now) {
		t.Errorf("FetchedAt = %v, want %v", snap.FetchedAt, now)
	}
	byName := windowMap(snap.Windows)
	if len(byName) != 2 {
		t.Fatalf("windows = %+v, want 2", snap.Windows)
	}
	if got := byName["week"].UsedPercent; got != 50 {
		t.Errorf("week UsedPercent = %v, want 50", got)
	}
	if got := byName["5h"].UsedPercent; got != 75 {
		t.Errorf("5h UsedPercent = %v, want 75", got)
	}
	wantReset := time.Date(2026, 11, 24, 18, 23, 3, 0, time.UTC)
	if !byName["5h"].ResetsAt.Equal(wantReset) {
		t.Errorf("5h ResetsAt = %v, want %v", byName["5h"].ResetsAt, wantReset)
	}
}

func TestFetchTextFallback(t *testing.T) {
	p := cliProvider(t, time.Now(), func(context.Context, string, ...string) ([]byte, []byte, error) {
		return []byte(usageText), nil, nil
	})
	snap, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	byName := windowMap(snap.Windows)
	if len(byName) != 2 {
		t.Fatalf("windows = %+v, want 2", snap.Windows)
	}
	if got := byName["week"].UsedPercent; got != 50 {
		t.Errorf("week UsedPercent = %v, want 50", got)
	}
	if got := byName["5h"].UsedPercent; got != 75 {
		t.Errorf("5h UsedPercent = %v, want 75", got)
	}
}

func TestFetchAuthenticationFailure(t *testing.T) {
	p := cliProvider(t, time.Now(), func(context.Context, string, ...string) ([]byte, []byte, error) {
		return nil, []byte("Authentication required. Please visit the URL to log in:\nhttps://accounts.google.com/o/oauth2/auth?..."), errors.New("exit status 1")
	})
	_, err := p.Fetch(context.Background())
	if !plan.IsReason(err, plan.ReasonUnauthorized) {
		t.Fatalf("err = %v, want unauthorized", err)
	}
}

func TestFetchCommandFailure(t *testing.T) {
	p := cliProvider(t, time.Now(), func(context.Context, string, ...string) ([]byte, []byte, error) {
		return nil, []byte("boom"), errors.New("exit status 1")
	})
	_, err := p.Fetch(context.Background())
	if !plan.IsReason(err, plan.ReasonSourceUnreadable) {
		t.Fatalf("err = %v, want source_unreadable", err)
	}
}

func TestFetchMissingBinary(t *testing.T) {
	p := New(Options{
		Home:     t.TempDir(),
		Binary:   "agy-not-installed-for-this-test",
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
	})
	if p.Detect(context.Background()) {
		t.Fatal("Detect = true, want false")
	}
	_, err := p.Fetch(context.Background())
	if !plan.IsReason(err, plan.ReasonNoCredentials) {
		t.Fatalf("err = %v, want no_credentials", err)
	}
}

func TestFetchMalformed(t *testing.T) {
	p := cliProvider(t, time.Now(), func(context.Context, string, ...string) ([]byte, []byte, error) {
		return []byte("not json"), nil, nil
	})
	_, err := p.Fetch(context.Background())
	if !plan.IsReason(err, plan.ReasonMalformed) {
		t.Fatalf("err = %v, want malformed_response", err)
	}
}

func TestFetchNoGeminiGroup(t *testing.T) {
	p := cliProvider(t, time.Now(), func(context.Context, string, ...string) ([]byte, []byte, error) {
		return []byte(`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Claude and GPT models","buckets":[{"id":"3p-5h","remaining_fraction":1}]}]}}}`), nil, nil
	})
	_, err := p.Fetch(context.Background())
	if !plan.IsReason(err, plan.ReasonNoData) {
		t.Fatalf("err = %v, want no_data", err)
	}
}

func TestFetchStatusError(t *testing.T) {
	p := cliProvider(t, time.Now(), func(context.Context, string, ...string) ([]byte, []byte, error) {
		return []byte(`{"status":"ERROR","error":"authentication failed or timed out"}`), nil, errors.New("exit status 1")
	})
	_, err := p.Fetch(context.Background())
	if !plan.IsReason(err, plan.ReasonUnauthorized) {
		t.Fatalf("err = %v, want unauthorized", err)
	}
}

func TestDetect(t *testing.T) {
	home := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := New(Options{
		Home:     home,
		LookPath: func(string) (string, error) { return "/usr/local/bin/agy", nil },
	})
	if !p.Detect(context.Background()) {
		t.Fatal("Detect = false, want true")
	}
	if err := os.RemoveAll(agyDir); err != nil {
		t.Fatal(err)
	}
	if p.Detect(context.Background()) {
		t.Fatal("Detect = true without the CLI data dir")
	}
}

func TestDetectFindsUserLocalBinary(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := New(Options{
		Home:     home,
		LookPath: func(string) (string, error) { return "", errors.New("not on PATH") },
	})
	path, ok := p.resolveBinary()
	if !ok || path != filepath.Join(dir, "agy") {
		t.Fatalf("resolveBinary = %q, %v", path, ok)
	}
	if !p.Detect(context.Background()) {
		t.Fatal("Detect = false, want true")
	}
}

func TestDefaultAgyDirHonorsGEMINICLIHOME(t *testing.T) {
	p := New(Options{
		Home: "/Users/example",
		Getenv: func(key string) string {
			if key == "GEMINI_CLI_HOME" {
				return "/custom/gemini"
			}
			return ""
		},
	})
	if want := filepath.Join("/custom/gemini", "antigravity-cli"); p.agyDir != want {
		t.Errorf("agyDir = %q, want %q", p.agyDir, want)
	}
}

func TestBucketWindowName(t *testing.T) {
	tests := []struct {
		b    summaryBucket
		want string
	}{
		{summaryBucket{BucketID: "gemini-weekly"}, "week"},
		{summaryBucket{BucketID: "gemini-5h"}, "5h"},
		{summaryBucket{BucketID: "x", Window: "weekly"}, "week"},
		{summaryBucket{BucketID: "custom"}, "custom"},
	}
	for _, tt := range tests {
		if got := bucketWindowName(tt.b); got != tt.want {
			t.Errorf("bucketWindowName(%+v) = %q, want %q", tt.b, got, tt.want)
		}
	}
}

func TestWindowFromLabel(t *testing.T) {
	tests := map[string]string{
		"Weekly Limit Remaining":       "weekly",
		"Five Hour Limit Remaining":    "5h",
		"Something Else":               "",
		"5-hour Limit Remaining":       "5h",
		"Not weekly but contains week": "weekly",
	}
	for label, want := range tests {
		if got := windowFromLabel(label); got != want {
			t.Errorf("windowFromLabel(%q) = %q, want %q", label, got, want)
		}
	}
}

func TestClassifyCommandError(t *testing.T) {
	tests := []struct {
		stderr string
		want   plan.Reason
	}{
		{"Authentication required", plan.ReasonUnauthorized},
		{"please log in", plan.ReasonUnauthorized},
		{"rate limit exceeded", plan.ReasonRateLimited},
		{"unsupported platform", plan.ReasonUnsupported},
		{"something else", plan.ReasonSourceUnreadable},
	}
	for _, tt := range tests {
		err := classifyCommandError([]byte(tt.stderr))
		if !plan.IsReason(err, tt.want) {
			t.Errorf("classifyCommandError(%q) = %v, want %s", tt.stderr, err, tt.want)
		}
	}
}

func windowMap(windows []plan.Window) map[string]plan.Window {
	out := make(map[string]plan.Window, len(windows))
	for _, w := range windows {
		out[w.Name] = w
	}
	return out
}

func TestParseUsageTextIgnoresBadLines(t *testing.T) {
	reply := parseUsageText("no tabs here\nGemini Models\tWeekly Limit Remaining\tnot-a-percent\tx\n")
	if reply != nil {
		t.Fatalf("reply = %+v, want nil", reply)
	}
}

func TestParseUsageTextTrimsCR(t *testing.T) {
	reply := parseUsageText("Gemini Models\tWeekly Limit Remaining\t50%\t2026-12-01T00:33:08Z\r\n")
	if reply == nil || len(reply.Groups) != 1 || len(reply.Groups[0].Buckets) != 1 {
		t.Fatalf("reply = %+v", reply)
	}
	if got := *reply.Groups[0].Buckets[0].RemainingFraction; got != 0.5 {
		t.Errorf("remaining = %v, want 0.5", got)
	}
	if !strings.HasPrefix(reply.Groups[0].DisplayName, "Gemini") {
		t.Errorf("group = %q", reply.Groups[0].DisplayName)
	}
}

type preflightTransport func(*http.Request) (*http.Response, error)

func (f preflightTransport) Do(r *http.Request) (*http.Response, error) { return f(r) }

func failingPreflight() plan.Transport {
	return preflightTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("dial tcp: connection refused")
	})
}

func TestFetchPreflightFailureSkipsCommand(t *testing.T) {
	called := false
	p := New(Options{
		Home:     t.TempDir(),
		LookPath: func(string) (string, error) { return "/opt/homebrew/bin/agy", nil },
		Command: func(context.Context, string, ...string) ([]byte, []byte, error) {
			called = true
			return []byte(usageJSON), nil, nil
		},
		Transport: failingPreflight(),
	})
	_, err := p.Fetch(context.Background())
	if !errors.Is(err, ErrNetworkUnreachable) {
		t.Fatalf("err = %v, want ErrNetworkUnreachable", err)
	}
	if !plan.IsReason(err, plan.ReasonNetwork) {
		t.Fatalf("err = %v, want network reason", err)
	}
	if called {
		t.Fatal("command ran despite failed preflight")
	}
}

func TestFetchCallerCanceledInPreflight(t *testing.T) {
	called := false
	started := make(chan struct{})
	transport := preflightTransport(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	p := New(Options{
		Home:     t.TempDir(),
		LookPath: func(string) (string, error) { return "/opt/homebrew/bin/agy", nil },
		Command: func(context.Context, string, ...string) ([]byte, []byte, error) {
			called = true
			return []byte(usageJSON), nil, nil
		},
		PreflightEndpoint: "https://example.invalid/.well-known/openid-configuration",
		Transport:         transport,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := p.Fetch(ctx)
		done <- err
	}()
	<-started
	cancel()
	err := <-done
	if !plan.IsReason(err, plan.ReasonCanceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	if errors.Is(err, ErrNetworkUnreachable) {
		t.Fatalf("err = %v, must not be reported as ErrNetworkUnreachable", err)
	}
	if called {
		t.Fatal("command ran despite caller cancellation in preflight")
	}
}

func TestFetchPreflightTimeoutIsNetworkUnreachable(t *testing.T) {
	called := false
	transport := preflightTransport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	p := New(Options{
		Home:     t.TempDir(),
		LookPath: func(string) (string, error) { return "/opt/homebrew/bin/agy", nil },
		Command: func(context.Context, string, ...string) ([]byte, []byte, error) {
			called = true
			return []byte(usageJSON), nil, nil
		},
		PreflightEndpoint: "https://example.invalid/.well-known/openid-configuration",
		PreflightTimeout:  30 * time.Millisecond,
		Transport:         transport,
	})
	_, err := p.Fetch(context.Background())
	if !errors.Is(err, ErrNetworkUnreachable) || !plan.IsReason(err, plan.ReasonNetwork) {
		t.Fatalf("err = %v, want ErrNetworkUnreachable/network", err)
	}
	if called {
		t.Fatal("command ran despite preflight timeout")
	}
}

func TestLoginPreflightFailureSkipsInteractive(t *testing.T) {
	called := false
	p := New(Options{
		Home:     t.TempDir(),
		LookPath: func(string) (string, error) { return "/opt/homebrew/bin/agy", nil },
		Command:  func(context.Context, string, ...string) ([]byte, []byte, error) { return nil, nil, nil },
		InteractiveCommand: func(context.Context, string, ...string) ([]byte, []byte, error) {
			called = true
			return []byte(usageJSON), nil, nil
		},
		Transport: failingPreflight(),
	})
	err := p.Login(context.Background())
	if !errors.Is(err, ErrNetworkUnreachable) || !plan.IsReason(err, plan.ReasonNetwork) {
		t.Fatalf("err = %v, want ErrNetworkUnreachable/network", err)
	}
	if called {
		t.Fatal("interactive command ran despite failed preflight")
	}
}

func TestLoginSingleFlight(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	p := New(Options{
		Home:     t.TempDir(),
		LookPath: func(string) (string, error) { return "/opt/homebrew/bin/agy", nil },
		Command:  func(context.Context, string, ...string) ([]byte, []byte, error) { return nil, nil, nil },
		InteractiveCommand: func(ctx context.Context, _ string, _ ...string) ([]byte, []byte, error) {
			close(entered)
			select {
			case <-release:
				return []byte(usageJSON), nil, nil
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		},
	})
	done := make(chan error, 1)
	go func() { done <- p.Login(context.Background()) }()
	<-entered
	if err := p.Login(context.Background()); !errors.Is(err, ErrLoginInProgress) {
		t.Fatalf("second Login err = %v, want ErrLoginInProgress", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("first Login: %v", err)
	}
}

func TestLoginInteractiveSuccess(t *testing.T) {
	var gotBinary string
	var gotArgs []string
	p := New(Options{
		Home:     t.TempDir(),
		LookPath: func(string) (string, error) { return "/opt/homebrew/bin/agy", nil },
		Command:  func(context.Context, string, ...string) ([]byte, []byte, error) { return nil, nil, nil },
		InteractiveCommand: func(_ context.Context, binary string, args ...string) ([]byte, []byte, error) {
			gotBinary = binary
			gotArgs = append([]string(nil), args...)
			return []byte(usageJSON), nil, nil
		},
	})
	if !p.CanSignIn(context.Background()) {
		t.Fatal("CanSignIn = false with a binary present")
	}
	if p.AccountLabel() != "" {
		t.Fatalf("AccountLabel = %q, want empty", p.AccountLabel())
	}
	if err := p.Login(context.Background()); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if gotBinary != "/opt/homebrew/bin/agy" {
		t.Errorf("binary = %q", gotBinary)
	}
	wantArgs := []string{"-p", "/usage", "--output-format", "json"}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Errorf("args = %v, want %v", gotArgs, wantArgs)
	}
}

func TestLoginCanceled(t *testing.T) {
	p := New(Options{
		Home:     t.TempDir(),
		LookPath: func(string) (string, error) { return "/opt/homebrew/bin/agy", nil },
		Command:  func(context.Context, string, ...string) ([]byte, []byte, error) { return nil, nil, nil },
		InteractiveCommand: func(ctx context.Context, _ string, _ ...string) ([]byte, []byte, error) {
			<-ctx.Done()
			return nil, nil, ctx.Err()
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := p.Login(ctx); !plan.IsReason(err, plan.ReasonCanceled) {
		t.Fatalf("Login err = %v, want canceled", err)
	}
}

func TestLogoutCallsCLI(t *testing.T) {
	var gotBinary string
	var gotArgs []string
	p := New(Options{
		Home:     t.TempDir(),
		LookPath: func(string) (string, error) { return "/opt/homebrew/bin/agy", nil },
		Command: func(_ context.Context, binary string, args ...string) ([]byte, []byte, error) {
			gotBinary = binary
			gotArgs = append([]string(nil), args...)
			return nil, nil, nil
		},
	})
	if err := p.Logout(context.Background()); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if gotBinary != "/opt/homebrew/bin/agy" || !reflect.DeepEqual(gotArgs, []string{"logout"}) {
		t.Fatalf("logout command = %q %v", gotBinary, gotArgs)
	}

	missing := New(Options{
		Home:     t.TempDir(),
		Binary:   "agy-not-installed",
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
	})
	if err := missing.Logout(context.Background()); err != nil {
		t.Fatalf("Logout without binary: %v", err)
	}
}

func TestLogoutHidesSignedInUntilLogin(t *testing.T) {
	home := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := New(Options{
		Home:     home,
		LookPath: func(string) (string, error) { return "/opt/homebrew/bin/agy", nil },
		Command: func(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
			if len(args) == 1 && args[0] == "logout" {
				return nil, nil, nil
			}
			return []byte(usageJSON), nil, nil
		},
		InteractiveCommand: func(context.Context, string, ...string) ([]byte, []byte, error) {
			return []byte(usageJSON), nil, nil
		},
	})
	if !p.SignedIn(context.Background()) || !p.Detect(context.Background()) {
		t.Fatal("Detect/SignedIn = false before logout, want true")
	}
	if err := p.Logout(context.Background()); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if p.Detect(context.Background()) || p.SignedIn(context.Background()) {
		t.Fatal("Detect/SignedIn = true after logout with the data dir still present, want false")
	}
	if err := p.Login(context.Background()); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if !p.Detect(context.Background()) || !p.SignedIn(context.Background()) {
		t.Fatal("Detect/SignedIn = false after login, want true")
	}
}

func TestClassifyAuthAndNetworkErrors(t *testing.T) {
	auth := []string{"unauthorized", "sign in required", "not authenticated", "browser login", "please log in"}
	for _, msg := range auth {
		if err := classifyCommandError([]byte(msg)); !plan.IsReason(err, plan.ReasonUnauthorized) {
			t.Errorf("classifyCommandError(%q) = %v, want unauthorized", msg, err)
		}
		if err := classifyStatusError(msg); !plan.IsReason(err, plan.ReasonUnauthorized) {
			t.Errorf("classifyStatusError(%q) = %v, want unauthorized", msg, err)
		}
	}
	network := []string{
		"request timeout", "timed out", "connection refused", "no such host", "unexpected eof",
		"network is down", "proxy error", "tls handshake", "dial tcp 1.2.3.4:443", "host unreachable",
	}
	for _, msg := range network {
		if err := classifyCommandError([]byte(msg)); !plan.IsReason(err, plan.ReasonNetwork) {
			t.Errorf("classifyCommandError(%q) = %v, want network", msg, err)
		}
		if err := classifyStatusError(msg); !plan.IsReason(err, plan.ReasonNetwork) {
			t.Errorf("classifyStatusError(%q) = %v, want network", msg, err)
		}
	}
}

func TestHeadlessEnv(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	t.Setenv("NO_BROWSER", "")
	t.Setenv("BROWSER", "")
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("CI", "")
	t.Setenv("TERM", "")

	envValues := func(env []string) map[string]string {
		out := map[string]string{}
		for _, entry := range env {
			if k, v, ok := strings.Cut(entry, "="); ok {
				out[k] = v
			}
		}
		return out
	}
	head := envValues(headlessEnv())
	for key, want := range map[string]string{
		"NO_BROWSER": "1", "BROWSER": "false", "SSH_CONNECTION": "1", "CI": "1", "TERM": "dumb",
	} {
		if head[key] != want {
			t.Errorf("headless env %s = %q, want %q", key, head[key], want)
		}
	}
	inter := envValues(interactiveEnv())
	for _, key := range []string{"NO_BROWSER", "SSH_CONNECTION"} {
		if inter[key] != "" {
			t.Errorf("interactive env %s = %q, want unset", key, inter[key])
		}
	}
}
