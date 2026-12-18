package gui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/nerv-base/mytoken/internal/model"
	"github.com/nerv-base/mytoken/internal/query"
	"github.com/nerv-base/mytoken/internal/quota/antigravity"
	"github.com/nerv-base/mytoken/internal/quota/plan"
)

type rateSpec struct {
	age       time.Duration // before now
	out       int64
	reasoning int64
	decodeMS  int64 // the request's own generation window, when the log timed it
}

// rateEvents builds events in log order, oldest first.
func rateEvents(now time.Time, specs ...rateSpec) []query.AttributedEvent {
	out := make([]query.AttributedEvent, 0, len(specs))
	for _, s := range specs {
		e := query.AttributedEvent{UsageEvent: model.UsageEvent{Timestamp: now.Add(-s.age), DecodeMS: s.decodeMS}}
		e.Tokens = model.Tokens{Output: s.out, Reasoning: s.reasoning}
		out = append(out, e)
	}
	return out
}

func TestOutputRateSteadySpacing(t *testing.T) {
	now := time.Now()
	// Six requests four seconds apart, two hundred output tokens each.
	ev := rateEvents(now,
		rateSpec{age: 20 * time.Second, out: 200}, rateSpec{age: 16 * time.Second, out: 200},
		rateSpec{age: 12 * time.Second, out: 200}, rateSpec{age: 8 * time.Second, out: 200},
		rateSpec{age: 4 * time.Second, out: 200}, rateSpec{age: 0, out: 200})
	rate, requests, _ := outputRate(ev, now)
	if requests != 5 {
		t.Fatalf("requests = %d, want 5", requests)
	}
	if math.Abs(rate-50) > 1e-9 {
		t.Fatalf("rate = %v, want 50", rate)
	}
}

func TestOutputRateCountsReasoning(t *testing.T) {
	now := time.Now()
	// Reasoning is generated output too: 200 output + 200 reasoning over 8 s.
	ev := rateEvents(now, rateSpec{age: 8 * time.Second}, rateSpec{age: 0, out: 200, reasoning: 200})
	rate, _, _ := outputRate(ev, now)
	if math.Abs(rate-50) > 1e-9 {
		t.Fatalf("rate = %v, want 50", rate)
	}
}

// A codex turn can land several records inside one millisecond; dividing a
// request's tokens by that gap used to read millions of tokens per second.
func TestOutputRateRepairsMillisecondTimestamps(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now, rateSpec{age: 60 * time.Second}, rateSpec{age: 59*time.Second - time.Millisecond, out: 4131})
	rate, _, _ := outputRate(ev, now)
	if rate <= 0 {
		t.Fatalf("rate = %v, want a positive estimate", rate)
	}
	if rate > 300 {
		t.Fatalf("rate = %v, want at most 300 tok/s", rate)
	}
}

// One pathological pair must not poison a session whose other requests are
// spaced plausibly.
func TestOutputRateOneBadPairDoesNotPoison(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now,
		rateSpec{age: 24 * time.Second, out: 200},
		rateSpec{age: 20 * time.Second, out: 200},
		rateSpec{age: 16 * time.Second, out: 200},
		rateSpec{age: 12 * time.Second, out: 4000},
		rateSpec{age: 12*time.Second - time.Millisecond, out: 4000},
		rateSpec{age: 8 * time.Second, out: 200},
		rateSpec{age: 4 * time.Second, out: 200},
		rateSpec{age: 0, out: 200})
	rate, _, _ := outputRate(ev, now)
	if rate > 300 {
		t.Fatalf("rate = %v, want at most 300 tok/s", rate)
	}
	// The ordinary pairs still read near 50 tok/s, and the 4000-token request
	// counts as one fast request rather than as nothing at all.
	if rate < 50 {
		t.Fatalf("rate = %v, want at least the ordinary 50 tok/s", rate)
	}
}

func TestOutputRateSameTimestamp(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now, rateSpec{age: 0, out: 300}, rateSpec{age: 0, out: 300})
	rate, requests, _ := outputRate(ev, now)
	if requests != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}
	if rate <= 0 || rate > 300 {
		t.Fatalf("rate = %v, want a positive estimate of at most 300 tok/s", rate)
	}
}

// A pause is not generation: a pair of requests split by one says nothing
// about speed now, so it is dropped rather than reported as a slow request.
func TestOutputRateDropsPause(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now, rateSpec{age: 9 * time.Minute}, rateSpec{age: 0, out: 90})
	rate, _, _ := outputRate(ev, now)
	if rate != 0 {
		t.Fatalf("rate = %v, want 0: a nine-minute pause is not a speed", rate)
	}
}

// The number is about now, not about the last ten minutes: a session whose
// newest request is minutes old shows no speed, though it is still counted
// among the card's requests.
func TestOutputRateGoesQuietWhenNothingArrives(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now,
		rateSpec{age: 6 * time.Minute, out: 200},
		rateSpec{age: 5 * time.Minute, out: 200},
		rateSpec{age: 4 * time.Minute, out: 200})
	rate, requests, _ := outputRate(ev, now)
	if rate != 0 {
		t.Fatalf("rate = %v, want 0 for requests four minutes old", rate)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2: the count still covers ten minutes", requests)
	}
}

// A measured window goes quiet the same way, from the same clock.
func TestOutputRateMeasurementGoesQuiet(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now,
		rateSpec{age: 3 * time.Minute, out: 250, decodeMS: 1000},
		rateSpec{age: 2 * time.Minute, out: 250, decodeMS: 1000})
	if rate, _, _ := outputRate(ev, now); rate != 0 {
		t.Fatalf("rate = %v, want 0 for a window that ended two minutes ago", rate)
	}
}

func TestOutputRateIgnoresOldRequests(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now, rateSpec{age: 30 * time.Minute, out: 500}, rateSpec{age: 20 * time.Minute, out: 500})
	rate, requests, _ := outputRate(ev, now)
	if rate != 0 || requests != 0 {
		t.Fatalf("rate = %v, requests = %d; want 0, 0", rate, requests)
	}
}

func TestOutputRateDegenerate(t *testing.T) {
	now := time.Now()
	if rate, requests, _ := outputRate(nil, now); rate != 0 || requests != 0 {
		t.Fatalf("empty: rate = %v, requests = %d; want 0, 0", rate, requests)
	}
	// A single request has no gap to learn from.
	if rate, _, _ := outputRate(rateEvents(now, rateSpec{age: 0, out: 500}), now); rate != 0 {
		t.Fatalf("one request: rate = %v, want 0", rate)
	}
	// Input-only records generate no output tokens.
	if rate, _, _ := outputRate(rateEvents(now, rateSpec{age: 4 * time.Second}, rateSpec{age: 0}), now); rate != 0 {
		t.Fatalf("no output: rate = %v, want 0", rate)
	}
}

// Timestamps that go backwards are repaired, never divided into negative time.
func TestOutputRateClockRegression(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now, rateSpec{age: 8 * time.Second, out: 200}, rateSpec{age: 0, out: 900}, rateSpec{age: 4 * time.Second, out: 200})
	rate, _, _ := outputRate(ev, now)
	if math.IsNaN(rate) || math.IsInf(rate, 0) {
		t.Fatalf("rate = %v, want a finite estimate", rate)
	}
	if rate <= 0 || rate > 300 {
		t.Fatalf("rate = %v, want a positive estimate of at most 300 tok/s", rate)
	}
}

// A log that timed its own stream (DSH) is read the way that tool reads itself:
// output tokens over the decode window, not over the gap between requests. Here
// the two requests are five seconds apart, but each spent one second decoding.
func TestOutputRateUsesMeasuredDecodeWindow(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now,
		rateSpec{age: 5 * time.Second, out: 250, decodeMS: 1000},
		rateSpec{age: 0, out: 250, decodeMS: 1000})
	rate, requests, _ := outputRate(ev, now)
	if requests != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}
	if math.Abs(rate-250) > 1e-9 {
		t.Fatalf("rate = %v, want 250 (the decode window, not the 100 tok/s the gap implies)", rate)
	}
}

// The measured window counts the tokens the harness counted as output, which
// excludes reasoning — the same number DSH prints beside it.
func TestOutputRateMeasurementExcludesReasoning(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now,
		rateSpec{age: 2 * time.Second, out: 100, reasoning: 900, decodeMS: 1000},
		rateSpec{age: 0, out: 100, reasoning: 900, decodeMS: 1000})
	rate, _, _ := outputRate(ev, now)
	if math.Abs(rate-100) > 1e-9 {
		t.Fatalf("rate = %v, want 100 (counted reasoning would read 1000)", rate)
	}
}

// An estimate must never overrule a measurement: as soon as one request in the
// window reports its own decode window, the gaps are not consulted.
func TestOutputRateMeasurementWinsOverGaps(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now,
		rateSpec{age: 6 * time.Second, out: 200},
		rateSpec{age: 3 * time.Second, out: 200, decodeMS: 2000},
		rateSpec{age: 0, out: 200})
	rate, _, _ := outputRate(ev, now)
	if math.Abs(rate-100) > 1e-9 {
		t.Fatalf("rate = %v, want 100 (200 tokens over the 2 s the log timed)", rate)
	}
}

// Measurements age out of the window like everything else.
func TestOutputRateMeasuredIgnoredWhenOld(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now,
		rateSpec{age: 30 * time.Minute, out: 250, decodeMS: 1000},
		rateSpec{age: 29 * time.Minute, out: 250, decodeMS: 1000})
	rate, _, _ := outputRate(ev, now)
	if rate != 0 {
		t.Fatalf("rate = %v, want 0 (both requests are outside the window)", rate)
	}
}

// A provider that flushes a finished answer makes the decode window time the
// flush instead of the generation: DSH logs 10,713 tokens "decoded" in 4 ms for
// a Gemini tool call whose arguments arrived as one delta, which read 2.7M
// tok/s on the card. A refuted window is not a measurement, so that request
// falls back to the bounded estimate rather than being believed.
func TestOutputRateRefutesFlushedWindow(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now,
		rateSpec{age: 60 * time.Second, out: 200},
		rateSpec{age: 0, out: 10713, decodeMS: 4})
	rate, requests, measured := outputRate(ev, now)
	if measured {
		t.Fatal("measured = true; want false: 10,713 tokens in 4 ms is a flush, not a generation")
	}
	if rate <= 0 || rate > 300 {
		t.Fatalf("rate = %v, want a positive bounded estimate of at most 300 tok/s", rate)
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}
}

// A flush measured in milliseconds must not be believed even when a plausible
// measurement shares the window: the honest request keeps its own number and
// the flush is dropped from it rather than averaged in.
func TestOutputRateRefutedWindowDoesNotPoisonMeasurement(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now,
		rateSpec{age: 60 * time.Second, out: 200},
		rateSpec{age: 30 * time.Second, out: 19119, decodeMS: 12}, // a flush
		rateSpec{age: 8 * time.Second, out: 200, decodeMS: 2000},
		rateSpec{age: 4 * time.Second, out: 200, decodeMS: 2000})
	rate, _, measured := outputRate(ev, now)
	if !measured {
		t.Fatal("measured = false, want true: the honest windows are still measurements")
	}
	if math.Abs(rate-100) > 1e-9 {
		t.Fatalf("rate = %v, want 100 (400 tokens over the 4 s two logs timed)", rate)
	}
}

// The refutation is deliberately loose: a genuine measurement above the
// estimate's fast ceiling is kept, so a fast provider is not reported at
// somebody else's speed.
func TestOutputRateKeepsFastPlausibleMeasurement(t *testing.T) {
	now := time.Now()
	ev := rateEvents(now,
		rateSpec{age: 3 * time.Second, out: 500, decodeMS: 1000},
		rateSpec{age: 0, out: 500, decodeMS: 1000})
	rate, _, measured := outputRate(ev, now)
	if !measured {
		t.Fatal("measured = false, want true: 500 tokens in 1 s is possible")
	}
	if math.Abs(rate-500) > 1e-9 {
		t.Fatalf("rate = %v, want 500", rate)
	}
}

// The card labels a measurement differently from an estimate, so the flag has
// to follow the branch that produced the number.
func TestOutputRateReportsProvenance(t *testing.T) {
	now := time.Now()
	if _, _, measured := outputRate(rateEvents(now, rateSpec{age: 4 * time.Second}, rateSpec{age: 0, out: 200}), now); measured {
		t.Fatal("measured = true for a gap estimate, want false")
	}
	ev := rateEvents(now,
		rateSpec{age: 2 * time.Second, out: 100, decodeMS: 1000},
		rateSpec{age: 0, out: 100, decodeMS: 1000})
	rate, _, measured := outputRate(ev, now)
	if !measured {
		t.Fatal("measured = false for a decode window, want true")
	}
	if math.Abs(rate-100) > 1e-9 {
		t.Fatalf("rate = %v, want 100", rate)
	}
}

// measuredWindow is the boundary itself: exactly plausibleRate is still a
// window the log could have watched.
func TestMeasuredWindowBoundary(t *testing.T) {
	e := query.AttributedEvent{UsageEvent: model.UsageEvent{DecodeMS: 1000}}
	e.Tokens = model.Tokens{Output: 1000}
	if !measuredWindow(e) {
		t.Fatal("1000 tokens in 1 s must be believed")
	}
	e.Tokens.Output = 1001
	if measuredWindow(e) {
		t.Fatal("1001 tokens in 1 s is faster than any model writes")
	}
	e.Tokens.Output = 0
	if measuredWindow(e) {
		t.Fatal("a window that decoded nothing is no measurement")
	}
	e.Tokens.Output = 100
	e.DecodeMS = 0
	if measuredWindow(e) {
		t.Fatal("a request that timed no window is no measurement")
	}
}

// ---------- loading and metric-ordering tests ----------

type fakeQuery struct {
	usageRows []query.UsageRow
	sessions  []query.SessionRow
	detail    query.SessionRow
	kids      []query.SessionRow
	events    []query.AttributedEvent

	mu       sync.Mutex
	lastSort string
}

func (q *fakeQuery) Totals(context.Context, query.Filter) (query.Totals, error) {
	return query.Totals{}, nil
}
func (q *fakeQuery) Daily(context.Context, query.Filter) ([]query.Point, error) { return nil, nil }
func (q *fakeQuery) ByHarness(context.Context, query.Filter) ([]query.Bucket, error) {
	return nil, nil
}
func (q *fakeQuery) ByModel(context.Context, query.Filter) ([]query.Bucket, error) { return nil, nil }
func (q *fakeQuery) ByProvider(context.Context, query.Filter) ([]query.Bucket, error) {
	return nil, nil
}
func (q *fakeQuery) ByProject(context.Context, query.Filter) ([]query.Bucket, error) {
	return nil, nil
}
func (q *fakeQuery) Usage(context.Context, query.Filter) ([]query.UsageRow, error) {
	return q.usageRows, nil
}
func (q *fakeQuery) HourlyUsage(context.Context, query.Filter) ([]query.UsageRow, error) {
	return nil, nil
}
func (q *fakeQuery) Sessions(_ context.Context, _ query.Filter, sort string, _, _ int) ([]query.SessionRow, int, error) {
	q.mu.Lock()
	q.lastSort = sort
	q.mu.Unlock()
	return q.sessions, len(q.sessions), nil
}
func (q *fakeQuery) Session(context.Context, model.Harness, string) (query.SessionRow, []query.SessionRow, []query.AttributedEvent, error) {
	return q.detail, q.kids, q.events, nil
}
func (q *fakeQuery) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{})
	return ch, func() {}
}

type testPostQueue struct {
	mu sync.Mutex
	q  []func()
}

func (p *testPostQueue) post(fn func()) {
	p.mu.Lock()
	p.q = append(p.q, fn)
	p.mu.Unlock()
}

func (p *testPostQueue) drain(t *testing.T, app *App) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		p.mu.Lock()
		q := p.q
		p.q = nil
		p.mu.Unlock()
		for _, fn := range q {
			fn()
		}
		if len(q) == 0 && !app.busy() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("background work did not settle")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestByTokensOrder(t *testing.T) {
	b := []query.Bucket{
		{Key: "a", Tokens: model.Tokens{Input: 10}, CostUSD: 5},
		{Key: "b", Tokens: model.Tokens{Input: 10}, CostUSD: 9},
		{Key: "c", Tokens: model.Tokens{Input: 20}, CostUSD: 1},
		{Key: "d", Tokens: model.Tokens{Input: 10}, CostUSD: 5},
	}
	byTokens(b)
	want := []string{"c", "b", "a", "d"}
	for i, key := range want {
		if b[i].Key != key {
			t.Fatalf("byTokens order = %v, want %v", keysOf(b), want)
		}
	}
}

func keysOf(b []query.Bucket) []string {
	out := make([]string, len(b))
	for i := range b {
		out[i] = b[i].Key
	}
	return out
}

func TestComputeOverviewTokenAndCostOrders(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)
	today := dayStart(now)
	q := &fakeQuery{usageRows: []query.UsageRow{
		{Day: today, Harness: model.Codex, Model: "m-cost", Tokens: model.Tokens{Input: 10}, CostUSD: 10, Requests: 1},
		{Day: today, Harness: model.ClaudeCode, Model: "m-tokens", Tokens: model.Tokens{Input: 1000}, CostUSD: 1, Requests: 1},
	}}
	ov, _, err := computeOverview(context.Background(), q, now, nil)
	if err != nil {
		t.Fatalf("computeOverview: %v", err)
	}
	for k := range chartDays {
		if got := ov.byModel[k][0].Key; got != "m-cost" {
			t.Errorf("range %d byModel cost order starts %q, want m-cost", k, got)
		}
		if got := ov.byModelTokens[k][0].Key; got != "m-tokens" {
			t.Errorf("range %d byModelTokens order starts %q, want m-tokens", k, got)
		}
		if got := ov.byTool[k][0].Key; got != string(model.Codex) {
			t.Errorf("range %d byTool cost order starts %q, want codex", k, got)
		}
		if got := ov.byToolTokens[k][0].Key; got != string(model.ClaudeCode) {
			t.Errorf("range %d byToolTokens order starts %q, want claude-code", k, got)
		}
	}
}

func TestComputeRankingTokenAndCostOrders(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)
	today := dayStart(now)
	q := &fakeQuery{usageRows: []query.UsageRow{
		{Day: today, Harness: model.Codex, Model: "m-cost", Provider: "p1", Tokens: model.Tokens{Input: 10}, CostUSD: 10, Requests: 1},
		{Day: today, Harness: model.ClaudeCode, Model: "m-tokens", Provider: "p2", Tokens: model.Tokens{Input: 1000}, CostUSD: 1, Requests: 1},
	}}
	rk, err := computeRanking(context.Background(), q, query.Filter{}, now)
	if err != nil {
		t.Fatalf("computeRanking: %v", err)
	}
	if rk.totalTokens != 1010 || rk.totalCost != 11 {
		t.Fatalf("totals = %d tokens, %v cost; want 1010, 11", rk.totalTokens, rk.totalCost)
	}
	for dim := range rk.dims {
		if got := rk.dims[dim][0].Key; got != "m-cost" && got != "p1" && got != string(model.Codex) {
			// For every dimension the costliest bucket is the cost fixture.
			t.Errorf("dim %d cost order starts %q", dim, got)
		}
		if got := rk.dimsByTokens[dim][0].Key; got != "m-tokens" && got != "p2" && got != string(model.ClaudeCode) {
			t.Errorf("dim %d token order starts %q", dim, got)
		}
	}
}

func TestLoadSessionsSortAndFilterMetrics(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)
	rows := []query.SessionRow{
		{SessionMeta: model.SessionMeta{Harness: model.Codex, SessionID: "s1", Title: "alpha", UpdatedAt: now},
			Tokens: model.Tokens{Input: 100}, CostUSD: 1, Requests: 1},
		{SessionMeta: model.SessionMeta{Harness: model.ClaudeCode, SessionID: "s2", Title: "beta", UpdatedAt: now},
			Tokens: model.Tokens{Input: 900}, CostUSD: 9, Requests: 1},
	}
	q := &fakeQuery{sessions: rows}
	pq := &testPostQueue{}
	app := New(Deps{
		Query: q,
		Now:   func() time.Time { return now },
		Post:  pq.post,
	})
	for sortIdx, want := range map[int]string{0: query.SortRecent, 1: query.SortTokens, 2: query.SortCost} {
		app.ssSort.Set(sortIdx)
		app.loadSessions()
		pq.drain(t, app)
		q.mu.Lock()
		got := q.lastSort
		q.mu.Unlock()
		if got != want {
			t.Errorf("ssSort %d requested %q, want %q", sortIdx, got, want)
		}
	}
	s := app.ss.Peek()
	if s.maxCost != 9 || s.maxTokens != 900 {
		t.Fatalf("maxima = %v cost, %d tokens; want 9, 900", s.maxCost, s.maxTokens)
	}
	app.ssQuery.Set("beta")
	app.filterSessions()
	s = app.ss.Peek()
	if len(s.shown) != 1 || s.maxCost != 9 || s.maxTokens != 900 {
		t.Fatalf("filtered shown=%v maxima=%v/%d", s.shown, s.maxCost, s.maxTokens)
	}
	app.ssTool.Set(string(model.Codex))
	app.ssQuery.Set("")
	app.filterSessions()
	s = app.ss.Peek()
	if len(s.shown) != 1 || s.rows[s.shown[0]].SessionID != "s1" || s.maxCost != 1 || s.maxTokens != 100 {
		t.Fatalf("tool-filtered shown=%v maxima=%v/%d", s.shown, s.maxCost, s.maxTokens)
	}
}

func TestLoadSessionDetailMetrics(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)
	row := query.SessionRow{
		SessionMeta: model.SessionMeta{Harness: model.Codex, SessionID: "s1", UpdatedAt: now},
		Breakdown: []query.ProviderModel{
			{Model: "a", Tokens: model.Tokens{Input: 10}, CostUSD: 5},
			{Model: "b", Tokens: model.Tokens{Input: 100}, CostUSD: 1},
			{Model: "c", Tokens: model.Tokens{Input: 50}, CostUSD: 5},
		},
	}
	ev1 := query.AttributedEvent{UsageEvent: model.UsageEvent{Timestamp: now.Add(-time.Minute)}}
	ev1.Tokens = model.Tokens{Input: 10}
	ev1.Cost = 1
	ev2 := query.AttributedEvent{UsageEvent: model.UsageEvent{Timestamp: now}}
	ev2.Tokens = model.Tokens{Input: 20}
	ev2.Cost = 2
	q := &fakeQuery{detail: row, events: []query.AttributedEvent{ev1, ev2}}
	pq := &testPostQueue{}
	app := New(Deps{
		Query: q,
		Now:   func() time.Time { return now },
		Post:  pq.post,
	})

	app.ssSort.Set(1)
	app.openSession(row)
	if got := app.sdMetric.Peek(); got != 1 {
		t.Fatalf("sdMetric after opening a token-sorted session = %d, want 1", got)
	}
	pq.drain(t, app)
	d := app.sd.Peek()
	if !d.ready || len(d.cum) != 2 || d.cum[1] != 3 {
		t.Fatalf("detail cum = %+v", d.cum)
	}
	if len(d.cumTokens) != 2 || d.cumTokens[0] != 10 || d.cumTokens[1] != 30 {
		t.Fatalf("detail cumTokens = %v", d.cumTokens)
	}
	if d.span != time.Minute {
		t.Fatalf("span = %v, want 1m", d.span)
	}
	if got := modelNames(d.breakdownByCost); len(got) != 3 || got[0] != "c" || got[1] != "a" || got[2] != "b" {
		t.Fatalf("breakdownByCost = %v", got)
	}
	if got := modelNames(d.breakdownByTokens); len(got) != 3 || got[0] != "b" || got[1] != "c" || got[2] != "a" {
		t.Fatalf("breakdownByTokens = %v", got)
	}

	app.ssSort.Set(2)
	row2 := row
	row2.SessionID = "s2"
	app.openSession(row2)
	if got := app.sdMetric.Peek(); got != 0 {
		t.Fatalf("sdMetric after opening a cost-sorted session = %d, want 0", got)
	}
}

func modelNames(b []query.ProviderModel) []string {
	out := make([]string, len(b))
	for i := range b {
		out[i] = b[i].Model
	}
	return out
}

type fakeQuotaAuth struct {
	mu       sync.Mutex
	accounts []QuotaAuthAccount
	login    func(ctx context.Context, id string) error
	logout   func(ctx context.Context, id string) error
	logins   []string
	logouts  []string
	acctN    int
}

func (q *fakeQuotaAuth) Accounts(context.Context) []QuotaAuthAccount {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.acctN++
	return append([]QuotaAuthAccount(nil), q.accounts...)
}

func (q *fakeQuotaAuth) Login(ctx context.Context, id string) error {
	q.mu.Lock()
	q.logins = append(q.logins, id)
	fn := q.login
	q.mu.Unlock()
	if fn != nil {
		return fn(ctx, id)
	}
	return nil
}

func (q *fakeQuotaAuth) Logout(ctx context.Context, id string) error {
	q.mu.Lock()
	q.logouts = append(q.logouts, id)
	fn := q.logout
	q.mu.Unlock()
	if fn != nil {
		return fn(ctx, id)
	}
	return nil
}

func (q *fakeQuotaAuth) counts() (logins, logouts, acct int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.logins), len(q.logouts), q.acctN
}

// waitAuth drains posted work until an auth action has finished: the busy id
// clears and every follow-up load has settled.
func waitAuth(t *testing.T, app *App, pq *testPostQueue) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		pq.drain(t, app)
		if app.quotaAuthBusy.Peek() == "" && !app.busy() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("auth action did not settle")
		}
		time.Sleep(time.Millisecond)
	}
}

func newAuthTestApp(t *testing.T, qa QuotaAuth, quotasCalls *int) (*App, *testPostQueue) {
	t.Helper()
	pq := &testPostQueue{}
	app := New(Deps{
		QuotaAuth: qa,
		Quotas: func() []Quota {
			if quotasCalls != nil {
				*quotasCalls = *quotasCalls + 1
			}
			return nil
		},
		Post: pq.post,
	})
	return app, pq
}

func TestStartQuotaLoginSuccessAndSingleFlight(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	qa := &fakeQuotaAuth{
		accounts: []QuotaAuthAccount{{ID: "antigravity", Name: "Antigravity", SignedIn: true}},
	}
	qa.login = func(ctx context.Context, id string) error {
		close(started)
		<-release
		return nil
	}
	quotasCalls := 0
	app, pq := newAuthTestApp(t, qa, &quotasCalls)
	app.startQuotaLogin("antigravity")
	if got := app.quotaAuthBusy.Peek(); got != "antigravity" {
		t.Fatalf("busy = %q, want antigravity", got)
	}
	<-started
	app.startQuotaLogin("antigravity") // single-flight: ignored while running
	if logins, _, _ := qa.counts(); logins != 1 {
		t.Fatalf("logins = %d, want 1", logins)
	}
	close(release)
	waitAuth(t, app, pq)
	if got := app.quotaAuthBusy.Peek(); got != "" {
		t.Fatalf("busy after login = %q, want empty", got)
	}
	if got := app.quotaAuthErr.Peek(); got != "" {
		t.Fatalf("err after login = %q, want empty", got)
	}
	logins, _, acct := qa.counts()
	if logins != 1 {
		t.Fatalf("logins = %d, want 1", logins)
	}
	if acct == 0 {
		t.Fatal("accounts were not refreshed after login")
	}
	if len(app.quotaAuth.Peek()) != 1 || !app.quotaAuth.Peek()[0].SignedIn {
		t.Fatalf("quotaAuth = %+v", app.quotaAuth.Peek())
	}
	if quotasCalls == 0 {
		t.Fatal("quotas were not refreshed after login")
	}
}

func TestCancelQuotaLoginIsSilent(t *testing.T) {
	started := make(chan struct{})
	qa := &fakeQuotaAuth{}
	qa.login = func(ctx context.Context, id string) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	app, pq := newAuthTestApp(t, qa, nil)
	app.startQuotaLogin("antigravity")
	<-started
	app.cancelQuotaLogin()
	waitAuth(t, app, pq)
	if got := app.quotaAuthBusy.Peek(); got != "" {
		t.Fatalf("busy after cancel = %q, want empty", got)
	}
	if got := app.quotaAuthErr.Peek(); got != "" {
		t.Fatalf("err after cancel = %q, want empty (silent)", got)
	}
}

func TestStartQuotaLoginErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		key  string
	}{
		{"network", fmt.Errorf("%w: %w", antigravity.ErrNetworkUnreachable, plan.NewError(plan.ReasonNetwork, errors.New("down"))), "quotaAuthNetworkErr"},
		{"busy", antigravity.ErrLoginInProgress, "quotaAuthBusy"},
		{"failed", errors.New("boom"), "quotaAuthFailed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			qa := &fakeQuotaAuth{}
			qa.login = func(context.Context, string) error { return tc.err }
			app, pq := newAuthTestApp(t, qa, nil)
			app.startQuotaLogin("antigravity")
			waitAuth(t, app, pq)
			if got := app.quotaAuthErr.Peek(); got != tr(tc.key) {
				t.Fatalf("err = %q, want %q", got, tr(tc.key))
			}
			if got := app.quotaAuthBusy.Peek(); got != "" {
				t.Fatalf("busy = %q, want empty", got)
			}
		})
	}
}

// gatedQuery blocks Sessions until the test releases it, so the state of the
// page while a sort query is in flight can be inspected.
type gatedQuery struct {
	*fakeQuery
	started chan struct{}
	release chan struct{}
}

func (q *gatedQuery) Sessions(_ context.Context, _ query.Filter, sort string, _, _ int) ([]query.SessionRow, int, error) {
	q.mu.Lock()
	q.lastSort = sort
	q.mu.Unlock()
	q.started <- struct{}{}
	<-q.release
	return q.sessions, len(q.sessions), nil
}

func TestLoadSessionsSortStaysAtomicWhileLoading(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)
	rows := []query.SessionRow{
		{SessionMeta: model.SessionMeta{Harness: model.Codex, SessionID: "s1", Title: "alpha", UpdatedAt: now},
			Tokens: model.Tokens{Input: 100}, CostUSD: 1, Requests: 1},
		{SessionMeta: model.SessionMeta{Harness: model.ClaudeCode, SessionID: "s2", Title: "beta", UpdatedAt: now},
			Tokens: model.Tokens{Input: 900}, CostUSD: 9, Requests: 1},
	}
	q := &gatedQuery{
		fakeQuery: &fakeQuery{sessions: rows},
		started:   make(chan struct{}),
		release:   make(chan struct{}),
	}
	pq := &testPostQueue{}
	app := New(Deps{
		Query: q,
		Now:   func() time.Time { return now },
		Post:  pq.post,
	})

	app.ssSort.Set(0)
	app.loadSessions()
	<-q.started
	close(q.release)
	pq.drain(t, app)
	if got := app.ss.Peek().sort; got != 0 {
		t.Fatalf("ss.sort after recent load = %d, want 0", got)
	}

	q.started = make(chan struct{})
	q.release = make(chan struct{})
	app.ssSort.Set(1)
	if got := app.ss.Peek().sort; got != 0 {
		t.Fatalf("ss.sort changed before the new query ran: %d, want 0", got)
	}
	app.loadSessions()
	<-q.started
	// The new query is in flight: the list must still describe the old order.
	if got := app.ss.Peek().sort; got != 0 {
		t.Fatalf("ss.sort while query in flight = %d, want 0", got)
	}
	q.mu.Lock()
	requested := q.lastSort
	q.mu.Unlock()
	if requested != query.SortTokens {
		t.Fatalf("requested sort = %q, want %q", requested, query.SortTokens)
	}
	close(q.release)
	pq.drain(t, app)
	if got := app.ss.Peek().sort; got != 1 {
		t.Fatalf("ss.sort after token load = %d, want 1", got)
	}
}

func TestLogoutQuotaFailureMessage(t *testing.T) {
	qa := &fakeQuotaAuth{}
	qa.logout = func(context.Context, string) error { return errors.New("boom") }
	app, pq := newAuthTestApp(t, qa, nil)
	app.logoutQuota("antigravity")
	waitAuth(t, app, pq)
	if got := app.quotaAuthErr.Peek(); got != tr("quotaSignOutFailed") {
		t.Fatalf("logout error = %q, want %q", got, tr("quotaSignOutFailed"))
	}
	if tr("quotaSignOutFailed") == tr("quotaAuthFailed") {
		t.Fatal("quotaSignOutFailed and quotaAuthFailed must be distinct messages")
	}

	started := make(chan struct{})
	canceled := &fakeQuotaAuth{}
	canceled.logout = func(ctx context.Context, _ string) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	app2, pq2 := newAuthTestApp(t, canceled, nil)
	app2.logoutQuota("antigravity")
	<-started
	app2.cancelQuotaLogin()
	waitAuth(t, app2, pq2)
	if got := app2.quotaAuthErr.Peek(); got != "" {
		t.Fatalf("canceled logout error = %q, want empty", got)
	}
}

func TestLogoutQuota(t *testing.T) {
	qa := &fakeQuotaAuth{}
	quotasCalls := 0
	app, pq := newAuthTestApp(t, qa, &quotasCalls)
	app.logoutQuota("antigravity")
	waitAuth(t, app, pq)
	_, logouts, acct := qa.counts()
	if logouts != 1 {
		t.Fatalf("logouts = %d, want 1", logouts)
	}
	if got := app.quotaAuthBusy.Peek(); got != "" {
		t.Fatalf("busy after logout = %q, want empty", got)
	}
	if acct == 0 {
		t.Fatal("accounts were not refreshed after logout")
	}
	if quotasCalls == 0 {
		t.Fatal("quotas were not refreshed after logout")
	}
}
