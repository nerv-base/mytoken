// Package antigravity reports the Gemini plan quota of Antigravity.
//
// The reading comes from the CLI's own read-only slash command:
//
//	agy -p /usage --output-format json
//
// That renders the same quota groups the product shows and does not start a
// model turn. MyToken deliberately never calls Cloud Code's internal
// retrieveUserQuotaSummary endpoint, never reads or refreshes the OAuth login,
// and never impersonates the Antigravity hub client: Google has told third
// party tools that those calls can get the user's account flagged. The CLI is
// the official, supported surface.
package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nerv-base/mytoken/internal/quota/plan"
	"github.com/nerv-base/mytoken/internal/sysproxy"
)

// ProviderID is the stable id used in settings keys and by the dashboard.
const ProviderID = "antigravity"

// DefaultPreflightEndpoint is the lightweight HTTPS endpoint checked before
// the CLI runs. It proves that Google is reachable (directly or through the
// system proxy) without touching any account API.
const DefaultPreflightEndpoint = "https://accounts.google.com/.well-known/openid-configuration"

const (
	// usagePrompt is a built-in read-only slash command; it performs no model
	// turn and consumes no quota.
	usagePrompt = "/usage"
	// maxOutputBytes bounds one CLI response.
	maxOutputBytes = 1 << 20
	// defaultPreflightTimeout bounds the reachability check.
	defaultPreflightTimeout = 3 * time.Second
)

var (
	// ErrLoginInProgress is returned when a login is already running.
	ErrLoginInProgress = errors.New("antigravity: login already in progress")
	// ErrNetworkUnreachable wraps a preflight failure: the CLI was not started
	// because Google could not be reached.
	ErrNetworkUnreachable = errors.New("antigravity: network unreachable")
)

// CommandFunc runs the agy CLI and returns stdout and stderr. It is injectable
// so tests never execute a real binary.
type CommandFunc func(ctx context.Context, binary string, args ...string) (stdout, stderr []byte, err error)

// Options configures a Provider. Every field is optional.
type Options struct {
	// Binary overrides the agy executable; defaults to "agy" found on PATH or
	// in the usual per-user install locations.
	Binary string
	// AgyDir overrides the agy CLI data directory used by Detect.
	AgyDir string
	// Now is the clock; defaults to time.Now.
	Now func() time.Time
	// Getenv and Home default to the process environment.
	Getenv func(string) string
	Home   string
	// LookPath locates a binary; defaults to exec.LookPath.
	LookPath func(string) (string, error)
	// Command runs the binary; defaults to exec.CommandContext.
	Command CommandFunc
	// Transport performs the preflight request; defaults to
	// plan.DefaultTransport(), which follows the system proxy.
	Transport plan.Transport
	// PreflightEndpoint overrides DefaultPreflightEndpoint; tests point it at
	// an httptest server.
	PreflightEndpoint string
	// PreflightTimeout bounds the preflight request; defaults to 3 seconds.
	PreflightTimeout time.Duration
	// InteractiveCommand runs the CLI for a user-initiated login, where the
	// browser may open; defaults to runInteractiveCommand.
	InteractiveCommand CommandFunc
}

// Provider reports Antigravity's Gemini quota through the agy CLI.
type Provider struct {
	binary             string
	agyDir             string
	now                func() time.Time
	lookPath           func(string) (string, error)
	command            CommandFunc
	interactiveCommand CommandFunc
	transport          plan.Transport
	preflightEndpoint  string
	preflightTimeout   time.Duration
	preflightEnabled   bool
	home               string
	loginInProgress    atomic.Bool
	signedOut          atomic.Bool
}

// New returns the Antigravity provider.
func New(opts Options) *Provider {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	home := opts.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	binary := strings.TrimSpace(opts.Binary)
	if binary == "" {
		binary = "agy"
	}
	agyDir := opts.AgyDir
	if agyDir == "" {
		agyDir = defaultAgyDir(home, getenv)
	}
	lookPath := opts.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	command := opts.Command
	if command == nil {
		command = runCommand
	}
	interactive := opts.InteractiveCommand
	if interactive == nil {
		interactive = runInteractiveCommand
	}
	endpoint := strings.TrimSpace(opts.PreflightEndpoint)
	if endpoint == "" {
		endpoint = DefaultPreflightEndpoint
	}
	timeout := opts.PreflightTimeout
	if timeout <= 0 {
		timeout = defaultPreflightTimeout
	}
	// Offline unit tests inject only Command; production and tests that inject
	// a transport or an endpoint run the real reachability check.
	preflightEnabled := opts.Command == nil || opts.Transport != nil || strings.TrimSpace(opts.PreflightEndpoint) != ""
	return &Provider{
		binary:             binary,
		agyDir:             agyDir,
		now:                now,
		lookPath:           lookPath,
		command:            command,
		interactiveCommand: interactive,
		transport:          opts.Transport,
		preflightEndpoint:  endpoint,
		preflightTimeout:   timeout,
		preflightEnabled:   preflightEnabled,
		home:               home,
	}
}

// ID implements plan.Provider.
func (p *Provider) ID() string { return ProviderID }

// DisplayName implements plan.Provider.
func (p *Provider) DisplayName() string { return "Antigravity" }

// Detect reports whether the agy CLI is installed and has been used on this
// machine. It is local and never runs the CLI.
func (p *Provider) Detect(context.Context) bool {
	if p.signedOut.Load() {
		return false
	}
	if _, ok := p.resolveBinary(); !ok {
		return false
	}
	fi, err := os.Stat(p.agyDir)
	return err == nil && fi.IsDir()
}

// Fetch runs the CLI's usage command and converts its output.
func (p *Provider) Fetch(ctx context.Context) (plan.Snapshot, error) {
	binary, ok := p.resolveBinary()
	if !ok {
		return plan.Snapshot{}, plan.NewError(plan.ReasonNoCredentials, nil)
	}
	if err := p.preflight(ctx); err != nil {
		return plan.Snapshot{}, err
	}
	stdout, stderr, err := p.command(ctx, binary, "-p", usagePrompt, "--output-format", "json")
	if err != nil {
		if ctx.Err() != nil {
			return plan.Snapshot{}, plan.NewError(plan.ReasonCanceled, err)
		}
		// A failed run often still prints a structured status on stdout; use it
		// when it names a cause.
		if _, parseErr := parseUsageOutput(stdout); parseErr != nil && !plan.IsReason(parseErr, plan.ReasonMalformed) {
			return plan.Snapshot{}, parseErr
		}
		return plan.Snapshot{}, classifyCommandError(stderr)
	}
	reply, err := parseUsageOutput(stdout)
	if err != nil {
		return plan.Snapshot{}, err
	}
	snap, err := p.snapshot(reply)
	if err != nil {
		return plan.Snapshot{}, err
	}
	p.signedOut.Store(false)
	return snap, nil
}

// preflight proves Google is reachable before the CLI runs. Without a proxy or
// connection, the CLI would otherwise open a browser and hang in the
// background.
func (p *Provider) preflight(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return plan.NewError(plan.ReasonCanceled, err)
	}
	if !p.preflightEnabled {
		return nil
	}
	timeout := p.preflightTimeout
	if timeout <= 0 {
		timeout = defaultPreflightTimeout
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tp := p.transport
	if tp == nil {
		tp = plan.DefaultTransport()
	}
	endpoint := p.preflightEndpoint
	if endpoint == "" {
		endpoint = DefaultPreflightEndpoint
	}
	if _, err := plan.DoJSON(pctx, tp, http.MethodGet, endpoint, nil, nil, 64<<10); err != nil {
		if ctx.Err() != nil {
			return plan.NewError(plan.ReasonCanceled, ctx.Err())
		}
		return fmt.Errorf("%w: %w", ErrNetworkUnreachable, plan.NewError(plan.ReasonNetwork, err))
	}
	return nil
}

// CanSignIn implements plan.AuthProvider.
func (p *Provider) CanSignIn(context.Context) bool {
	_, ok := p.resolveBinary()
	return ok
}

// SignedIn implements plan.AuthProvider.
func (p *Provider) SignedIn(ctx context.Context) bool { return p.Detect(ctx) }

// AccountLabel implements plan.AuthProvider.
func (p *Provider) AccountLabel() string { return "" }

// Login runs the CLI interactively once so its own sign-in flow can open a
// browser and persist the session. Background polling never does this.
func (p *Provider) Login(ctx context.Context) error {
	if !p.loginInProgress.CompareAndSwap(false, true) {
		return ErrLoginInProgress
	}
	defer p.loginInProgress.Store(false)
	binary, ok := p.resolveBinary()
	if !ok {
		return plan.NewError(plan.ReasonNoCredentials, nil)
	}
	if err := p.preflight(ctx); err != nil {
		return err
	}
	stdout, stderr, err := p.interactiveCommand(ctx, binary, "-p", usagePrompt, "--output-format", "json")
	if err != nil {
		if ctx.Err() != nil {
			return plan.NewError(plan.ReasonCanceled, err)
		}
		if _, parseErr := parseUsageOutput(stdout); parseErr != nil && !plan.IsReason(parseErr, plan.ReasonMalformed) {
			return parseErr
		}
		return classifyCommandError(stderr)
	}
	reply, err := parseUsageOutput(stdout)
	if err != nil {
		return err
	}
	if _, err := p.snapshot(reply); err != nil {
		return err
	}
	p.signedOut.Store(false)
	return nil
}

// Logout clears the CLI's stored session. A missing binary is a no-op.
func (p *Provider) Logout(ctx context.Context) error {
	binary, ok := p.resolveBinary()
	if !ok {
		return nil
	}
	_, stderr, err := p.command(ctx, binary, "logout")
	if err != nil {
		if ctx.Err() != nil {
			return plan.NewError(plan.ReasonCanceled, err)
		}
		return classifyCommandError(stderr)
	}
	p.signedOut.Store(true)
	return nil
}

// headlessEnv builds the environment for background CLI runs: the system
// proxy is forwarded, and every signal that could open a browser is disabled
// so a missing login is reported instead of popping a window.
func headlessEnv() []string {
	overrides := append(sysproxy.EnvFor(DefaultPreflightEndpoint),
		"NO_BROWSER=1", "BROWSER=false", "SSH_CONNECTION=1", "CI=1", "TERM=dumb")
	return sysproxy.MergeEnv(os.Environ(), overrides)
}

// interactiveEnv builds the environment for a user-initiated login: the system
// proxy is forwarded, while browser launch remains allowed.
func interactiveEnv() []string {
	return sysproxy.MergeEnv(os.Environ(), sysproxy.EnvFor(DefaultPreflightEndpoint))
}

// runCommand executes one bounded headless CLI command.
func runCommand(ctx context.Context, binary string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = headlessEnv()
	cmd.Stdin = strings.NewReader("")
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := []byte(stdout.String())
	if len(out) > maxOutputBytes {
		return nil, nil, fmt.Errorf("antigravity: output exceeds %d bytes", maxOutputBytes)
	}
	return out, []byte(stderr.String()), err
}

// runInteractiveCommand executes the CLI for a user-initiated login, where the
// browser may open.
func runInteractiveCommand(ctx context.Context, binary string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = interactiveEnv()
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := []byte(stdout.String())
	if len(out) > maxOutputBytes {
		return nil, nil, fmt.Errorf("antigravity: output exceeds %d bytes", maxOutputBytes)
	}
	return out, []byte(stderr.String()), err
}

// resolveBinary finds agy on PATH, then in the directories its installer uses.
// A GUI app launched from Finder does not inherit the shell PATH, so the
// per-user locations matter.
func (p *Provider) resolveBinary() (string, bool) {
	if strings.ContainsRune(p.binary, os.PathSeparator) || strings.Contains(p.binary, "/") {
		if info, err := os.Stat(p.binary); err == nil && !info.IsDir() {
			return p.binary, true
		}
		return "", false
	}
	if path, err := p.lookPath(p.binary); err == nil && path != "" {
		return path, true
	}
	names := []string{p.binary}
	if filepath.Ext(p.binary) == "" {
		names = append(names, p.binary+".exe")
	}
	for _, dir := range p.binaryDirs() {
		for _, name := range names {
			candidate := filepath.Join(dir, name)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, true
			}
		}
	}
	return "", false
}

func (p *Provider) binaryDirs() []string {
	dirs := []string{
		filepath.Join(p.home, ".local", "bin"),
		filepath.Join(p.home, "bin"),
		"/usr/local/bin",
		"/opt/homebrew/bin",
	}
	return dirs
}

// classifyCommandError maps a failed CLI run to a sanitized quota reason. The
// CLI's stderr can contain a login URL, so it is inspected but never returned.
func classifyCommandError(stderr []byte) error {
	msg := strings.ToLower(string(stderr))
	if reason, ok := classifyAuthOrNetwork(msg); ok {
		return plan.NewError(reason, nil)
	}
	switch {
	case strings.Contains(msg, "rate limit"), strings.Contains(msg, "too many requests"):
		return plan.NewError(plan.ReasonRateLimited, nil)
	case strings.Contains(msg, "not supported"), strings.Contains(msg, "unsupported"):
		return plan.NewError(plan.ReasonUnsupported, nil)
	default:
		return plan.NewError(plan.ReasonSourceUnreadable, nil)
	}
}

// classifyAuthOrNetwork recognises login and connectivity wording shared by
// command stderr and structured status errors.
func classifyAuthOrNetwork(lower string) (plan.Reason, bool) {
	for _, keyword := range []string{
		"authentication", "log in", "login", "unauthorized", "sign in", "not authenticated", "browser",
	} {
		if strings.Contains(lower, keyword) {
			return plan.ReasonUnauthorized, true
		}
	}
	for _, keyword := range []string{
		"timeout", "timed out", "connection refused", "no such host", "eof", "network",
		"proxy", "tls", "dial tcp", "unreachable",
	} {
		if strings.Contains(lower, keyword) {
			return plan.ReasonNetwork, true
		}
	}
	return "", false
}

// cliEnvelope is the JSON shape of `agy -p /usage --output-format json`.
type cliEnvelope struct {
	Status   string `json:"status"`
	Response string `json:"response"`
	Error    string `json:"error"`
	Command  struct {
		Name string `json:"name"`
		Data *struct {
			Groups []cliGroup `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

type cliGroup struct {
	Name        string      `json:"name"`
	DisplayName string      `json:"display_name"`
	Buckets     []cliBucket `json:"buckets"`
}

type cliBucket struct {
	ID                string   `json:"id"`
	BucketID          string   `json:"bucket_id"`
	Name              string   `json:"name"`
	DisplayName       string   `json:"display_name"`
	Window            string   `json:"window"`
	ResetTime         string   `json:"reset_time"`
	RemainingFraction *float64 `json:"remaining_fraction"`
}

// parseUsageOutput accepts the structured command payload first and falls back
// to the text table, which is what older CLI builds print.
func parseUsageOutput(raw []byte) (*summaryReply, error) {
	var env cliEnvelope
	if err := json.Unmarshal(raw, &env); err == nil {
		if env.Status != "" && !strings.EqualFold(env.Status, "SUCCESS") {
			return nil, classifyStatusError(env.Error)
		}
		if env.Command.Data != nil && len(env.Command.Data.Groups) > 0 {
			return env.reply(), nil
		}
		if strings.TrimSpace(env.Response) != "" {
			if reply := parseUsageText(env.Response); reply != nil {
				return reply, nil
			}
		}
	}
	if reply := parseUsageText(string(raw)); reply != nil {
		return reply, nil
	}
	return nil, plan.NewError(plan.ReasonMalformed, nil)
}

func classifyStatusError(msg string) error {
	lower := strings.ToLower(msg)
	if reason, ok := classifyAuthOrNetwork(lower); ok {
		return plan.NewError(reason, nil)
	}
	switch {
	case strings.Contains(lower, "rate limit"), strings.Contains(lower, "too many requests"):
		return plan.NewError(plan.ReasonRateLimited, nil)
	case strings.Contains(lower, "unsupported"):
		return plan.NewError(plan.ReasonUnsupported, nil)
	default:
		return plan.NewError(plan.ReasonNoData, nil)
	}
}

// reply converts the CLI's group vocabulary into the shared reply shape.
func (env cliEnvelope) reply() *summaryReply {
	groups := make([]summaryGroup, 0, len(env.Command.Data.Groups))
	for _, g := range env.Command.Data.Groups {
		group := summaryGroup{DisplayName: firstNonEmpty(g.Name, g.DisplayName)}
		for _, b := range g.Buckets {
			group.Buckets = append(group.Buckets, summaryBucket{
				BucketID:          firstNonEmpty(b.ID, b.BucketID, b.Name),
				DisplayName:       firstNonEmpty(b.Name, b.DisplayName),
				Window:            b.Window,
				ResetTime:         b.ResetTime,
				RemainingFraction: b.RemainingFraction,
			})
		}
		groups = append(groups, group)
	}
	return &summaryReply{Groups: groups}
}

// parseUsageText reads the tab-separated table:
//
//	Gemini Models\tWeekly Limit Remaining\t75%\t2026-12-08T07:11:34Z
func parseUsageText(text string) *summaryReply {
	var groups []summaryGroup
	byName := make(map[string]*summaryGroup)
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(fields) < 4 {
			continue
		}
		groupName := strings.TrimSpace(fields[0])
		label := strings.TrimSpace(fields[1])
		percent := strings.TrimSpace(fields[2])
		reset := strings.TrimSpace(fields[3])
		if groupName == "" || label == "" || !strings.HasSuffix(percent, "%") {
			continue
		}
		remaining, err := strconv.ParseFloat(strings.TrimSuffix(percent, "%"), 64)
		if err != nil {
			continue
		}
		remaining /= 100
		group := byName[groupName]
		if group == nil {
			groups = append(groups, summaryGroup{DisplayName: groupName})
			group = &groups[len(groups)-1]
			byName[groupName] = group
		}
		group.Buckets = append(group.Buckets, summaryBucket{
			BucketID:          label,
			DisplayName:       label,
			Window:            windowFromLabel(label),
			ResetTime:         reset,
			RemainingFraction: &remaining,
		})
	}
	if len(groups) == 0 {
		return nil
	}
	return &summaryReply{Groups: groups}
}

func windowFromLabel(label string) string {
	lower := strings.ToLower(label)
	switch {
	case strings.Contains(lower, "weekly"), strings.Contains(lower, "week"):
		return "weekly"
	case strings.Contains(lower, "five hour"), strings.Contains(lower, "5-hour"), strings.Contains(lower, "5h"):
		return "5h"
	default:
		return ""
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// snapshot keeps only the Gemini group; the same response also carries the
// Claude and GPT group, which MyToken does not report under this provider.
func (p *Provider) snapshot(reply *summaryReply) (plan.Snapshot, error) {
	if reply == nil || len(reply.Groups) == 0 {
		return plan.Snapshot{}, plan.NewError(plan.ReasonNoData, nil)
	}
	var windows []plan.Window
	for _, group := range reply.Groups {
		if !strings.Contains(strings.ToLower(group.DisplayName), "gemini") {
			continue
		}
		for _, bucket := range group.Buckets {
			if w, ok := bucket.window(); ok {
				windows = append(windows, w)
			}
		}
	}
	if len(windows) == 0 {
		return plan.Snapshot{}, plan.NewError(plan.ReasonNoData, nil)
	}
	sort.SliceStable(windows, func(i, j int) bool {
		return windowRank(windows[i].Name) < windowRank(windows[j].Name)
	})
	return plan.Snapshot{
		Provider:  ProviderID,
		Plan:      "Gemini",
		Windows:   windows,
		FetchedAt: p.now().UTC(),
		Source:    plan.SourceAPI,
	}, nil
}

func windowRank(name string) int {
	switch name {
	case "5h":
		return 0
	case "week":
		return 1
	default:
		return 2
	}
}

type summaryReply struct {
	Groups []summaryGroup `json:"groups"`
}

type summaryGroup struct {
	DisplayName string          `json:"displayName"`
	Description string          `json:"description"`
	Buckets     []summaryBucket `json:"buckets"`
}

type summaryBucket struct {
	BucketID          string   `json:"bucketId"`
	DisplayName       string   `json:"displayName"`
	Window            string   `json:"window"`
	ResetTime         string   `json:"resetTime"`
	RemainingFraction *float64 `json:"remainingFraction"`
}

// window converts one percentage bucket. Buckets without a remaining fraction
// are skipped rather than shown as zero.
func (b summaryBucket) window() (plan.Window, bool) {
	if b.RemainingFraction == nil {
		return plan.Window{}, false
	}
	remaining := *b.RemainingFraction
	if remaining < 0 {
		remaining = 0
	}
	if remaining > 1 {
		remaining = 1
	}
	name := bucketWindowName(b)
	if name == "" {
		return plan.Window{}, false
	}
	w := plan.Window{
		Name:        name,
		UsedPercent: (1 - remaining) * 100,
	}
	if at, ok := parseInstant(b.ResetTime); ok {
		w.ResetsAt = at
	}
	return w, true
}

func bucketWindowName(b summaryBucket) string {
	id := strings.ToLower(strings.TrimSpace(b.BucketID))
	switch {
	case strings.HasSuffix(id, "-5h"):
		return "5h"
	case strings.HasSuffix(id, "-weekly"), strings.HasSuffix(id, "-week"):
		return "week"
	}
	switch strings.ToLower(strings.TrimSpace(b.Window)) {
	case "5h", "five hour", "five-hour":
		return "5h"
	case "week", "weekly":
		return "week"
	}
	return strings.TrimSpace(b.BucketID)
}

func parseInstant(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func defaultAgyDir(home string, getenv func(string) string) string {
	return filepath.Join(geminiBase(home, getenv), "antigravity-cli")
}

func geminiBase(home string, getenv func(string) string) string {
	if base := strings.TrimSpace(getenv("GEMINI_CLI_HOME")); base != "" {
		return base
	}
	return filepath.Join(home, ".gemini")
}
