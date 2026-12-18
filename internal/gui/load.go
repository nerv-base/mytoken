package gui

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nerv-base/mytoken/internal/model"
	"github.com/nerv-base/mytoken/internal/query"
	"github.com/nerv-base/mytoken/internal/quota/antigravity"
	"github.com/nerv-base/mytoken/internal/quota/plan"
)

// overview is what the Overview page and the tray show.
type overview struct {
	ready bool
	err   string
	day   time.Time // the local day "today" was computed for

	today, yesterday, month, lastMonth query.Totals
	// forecast is this month's cost so far plus the last seven days'
	// daily average for each day left.
	forecast float64

	// days holds the last 90 days, oldest first; tools the top tools of
	// those days, whose costs days[i].tools follows, the rest in other.
	days  []dayCost
	tools []model.Harness

	// per chart range (7, 30, 90 days)
	totals        [3]query.Totals
	byTool        [3][]query.Bucket
	byModel       [3][]query.Bucket
	byToolTokens  [3][]query.Bucket
	byModelTokens [3][]query.Bucket

	// monthCum is this month's cumulative cost by day up to today;
	// lastCum last month's, every day of it. monthTools splits this month
	// by tool, todayTools today.
	monthCum, lastCum      []float64
	monthTools, todayTools []query.Bucket

	// hours is today by clock hour, split by hourTools (today's top tools).
	hours     [24]dayCost
	hourTools []model.Harness
}

type dayCost struct {
	day    time.Time
	cost   float64
	tokens model.Tokens
	tools  []float64 // aligned with overview.tools
	other  float64
}

// activeSession is a session that made a request in the last minutes.
type activeSession struct {
	row query.SessionRow
	// rate is the output speed in tokens per second: measured from the decode
	// window when the log timed one, estimated from the gaps between requests
	// otherwise; 0 when unknown. measured says which of the two it is, so the
	// card can label it honestly.
	rate     float64
	measured bool
	perHour  float64 // cost of the last hour
	hit      float64
	last     time.Time
	model    string
	requests int // in the last ten minutes
	// pulses are its requests within activeWindow, oldest first.
	pulses []pulse
}

// pulse is one request of a running session: when, and what it cost.
type pulse struct {
	at   time.Time
	cost float64
}

var chartDays = [3]int{7, 30, 90}

const topTools = 5

func (a *App) loadOverview() {
	q := a.d.Query
	if q == nil {
		return
	}
	now := a.now()
	quotas := a.d.Quotas
	a.run(&a.ovJob, func(ctx context.Context) func() {
		ov, active, err := computeOverview(ctx, q, now, &a.recent)
		var qs []Quota
		hasQuotas := quotas != nil
		if hasQuotas {
			qs = quotas()
		}
		return func() {
			if err != nil {
				cur := a.ov.Peek()
				cur.err = err.Error()
				a.ov.Set(cur)
				return
			}
			a.ov.Set(ov)
			a.active.Set(active)
			if hasQuotas {
				a.quotas.Set(qs)
			}
			a.updateTray()
		}
	})
}

func computeOverview(ctx context.Context, q Query, now time.Time, recent *recentEvents) (overview, []activeSession, error) {
	ov := overview{ready: true}
	var active []activeSession
	today := dayStart(now)
	ov.day = today
	tomorrow := today.AddDate(0, 0, 1)
	mon := monthStart(now)
	lastMon := mon.AddDate(0, -1, 0)
	from90 := today.AddDate(0, 0, -89)
	from := from90
	if lastMon.Before(from) {
		from = lastMon
	}

	// One grouped read feeds every total, series and ranking on the page;
	// today's session count (which needs session identity) and the running
	// sessions are read alongside it.
	var (
		wg                     sync.WaitGroup
		rows, hrows            []query.UsageRow
		errU, errT, errA, errH error
	)
	wg.Add(4)
	go func() {
		defer wg.Done()
		hrows, errH = q.HourlyUsage(ctx, query.Filter{Range: query.Range{From: today, To: tomorrow}})
	}()
	go func() {
		defer wg.Done()
		rows, errU = q.Usage(ctx, query.Filter{Range: query.Range{From: from, To: tomorrow}})
	}()
	go func() {
		defer wg.Done()
		ov.today, errT = q.Totals(ctx, query.Filter{Range: query.Range{From: today, To: tomorrow}})
	}()
	go func() {
		defer wg.Done()
		active, errA = activeSessions(ctx, q, now, recent)
	}()
	wg.Wait()
	if err := errors.Join(errU, errT, errA, errH); err != nil {
		return ov, nil, err
	}

	sum := func(from, to time.Time) query.Totals {
		var t query.Totals
		for _, r := range rows {
			if !r.Day.Before(from) && r.Day.Before(to) {
				t.Tokens = t.Tokens.Add(r.Tokens)
				t.CostUSD += r.CostUSD
				t.Requests += r.Requests
				t.Unpriced += r.Unpriced
			}
		}
		t.CacheHit = t.Tokens.HitRate()
		return t
	}
	ov.yesterday = sum(today.AddDate(0, 0, -1), today)
	ov.month = sum(mon, mon.AddDate(0, 1, 0))
	ov.lastMonth = sum(lastMon, mon)

	// The top tools of the last 90 days by cost.
	toolCost := map[model.Harness]float64{}
	for _, r := range rows {
		if !r.Day.Before(from90) {
			toolCost[r.Harness] += r.CostUSD
		}
	}
	for h, c := range toolCost {
		if c > 0 {
			ov.tools = append(ov.tools, h)
		}
	}
	sort.Slice(ov.tools, func(i, j int) bool {
		a, b := toolCost[ov.tools[i]], toolCost[ov.tools[j]]
		if a != b {
			return a > b
		}
		return ov.tools[i] < ov.tools[j]
	})
	if len(ov.tools) > topTools {
		ov.tools = ov.tools[:topTools]
	}
	slot := map[model.Harness]int{}
	for i, h := range ov.tools {
		slot[h] = i
	}

	// 90 dense days, oldest first.
	index := map[int64]int{}
	for d := from90; d.Before(tomorrow); d = d.AddDate(0, 0, 1) {
		index[d.UnixNano()] = len(ov.days)
		ov.days = append(ov.days, dayCost{day: d, tools: make([]float64, len(ov.tools))})
	}
	for _, r := range rows {
		i, ok := index[r.Day.UnixNano()]
		if !ok {
			continue
		}
		d := &ov.days[i]
		d.cost += r.CostUSD
		d.tokens = d.tokens.Add(r.Tokens)
		if k, ok := slot[r.Harness]; ok {
			d.tools[k] += r.CostUSD
		} else {
			d.other += r.CostUSD
		}
	}

	// This month and last, day by day, added up.
	monthCost := map[int]float64{}
	lastCost := map[int]float64{}
	for _, r := range rows {
		switch {
		case !r.Day.Before(mon) && r.Day.Before(tomorrow):
			monthCost[r.Day.Day()] += r.CostUSD
		case !r.Day.Before(lastMon) && r.Day.Before(mon):
			lastCost[r.Day.Day()] += r.CostUSD
		}
	}
	run := 0.0
	for d := 1; d <= today.Day(); d++ {
		run += monthCost[d]
		ov.monthCum = append(ov.monthCum, run)
	}
	run = 0
	for d := 1; d <= mon.AddDate(0, 0, -1).Day(); d++ {
		run += lastCost[d]
		ov.lastCum = append(ov.lastCum, run)
	}
	split := func(from, to time.Time) []query.Bucket {
		m := map[string]*query.Bucket{}
		for _, r := range rows {
			if r.Day.Before(from) || !r.Day.Before(to) {
				continue
			}
			b := m[string(r.Harness)]
			if b == nil {
				b = &query.Bucket{Key: string(r.Harness), Label: r.Harness.DisplayName()}
				m[b.Key] = b
			}
			b.Tokens = b.Tokens.Add(r.Tokens)
			b.CostUSD += r.CostUSD
			b.Requests += r.Requests
			b.Unpriced += r.Unpriced
		}
		out := flatten(m)
		byCost(out)
		return out
	}
	ov.monthTools = split(mon, tomorrow)
	ov.todayTools = split(today, tomorrow)

	// Today by hour, split by today's top tools.
	for i, b := range ov.todayTools {
		if i == 4 || b.CostUSD <= 0 {
			break
		}
		ov.hourTools = append(ov.hourTools, model.Harness(b.Key))
	}
	for h := range ov.hours {
		ov.hours[h] = dayCost{day: today.Add(time.Duration(h) * time.Hour), tools: make([]float64, len(ov.hourTools))}
	}
	for _, r := range hrows {
		if r.Day.Before(today) || !r.Day.Before(tomorrow) {
			continue
		}
		d := &ov.hours[r.Day.Hour()]
		d.cost += r.CostUSD
		k := -1
		for i, h := range ov.hourTools {
			if h == r.Harness {
				k = i
			}
		}
		if k >= 0 {
			d.tools[k] += r.CostUSD
		} else {
			d.other += r.CostUSD
		}
	}

	// The forecast: a week's average for each day left after today.
	week := sum(today.AddDate(0, 0, -7), today).CostUSD
	left := mon.AddDate(0, 1, 0).Sub(tomorrow).Hours() / 24
	ov.forecast = ov.month.CostUSD + week/7*max(left, 0)

	for k, n := range chartDays {
		start := today.AddDate(0, 0, 1-n)
		ov.totals[k] = sum(start, tomorrow)
		tools := map[string]*query.Bucket{}
		models := map[string]*query.Bucket{}
		add := func(m map[string]*query.Bucket, key, label string, r query.UsageRow) {
			b := m[key]
			if b == nil {
				b = &query.Bucket{Key: key, Label: label}
				m[key] = b
			}
			b.Tokens = b.Tokens.Add(r.Tokens)
			b.CostUSD += r.CostUSD
			b.Requests += r.Requests
			b.Unpriced += r.Unpriced
		}
		for _, r := range rows {
			if r.Day.Before(start) || !r.Day.Before(tomorrow) {
				continue
			}
			add(tools, string(r.Harness), r.Harness.DisplayName(), r)
			add(models, r.Model, r.Model, r)
		}
		ov.byTool[k] = flatten(tools)
		ov.byModel[k] = flatten(models)
		byCost(ov.byTool[k])
		byCost(ov.byModel[k])
		ov.byToolTokens[k] = append([]query.Bucket(nil), ov.byTool[k]...)
		ov.byModelTokens[k] = append([]query.Bucket(nil), ov.byModel[k]...)
		byTokens(ov.byToolTokens[k])
		byTokens(ov.byModelTokens[k])
	}
	return ov, active, nil
}

func flatten(m map[string]*query.Bucket) []query.Bucket {
	out := make([]query.Bucket, 0, len(m))
	for _, b := range m {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func byCost(b []query.Bucket) {
	sort.SliceStable(b, func(i, j int) bool {
		if b[i].CostUSD != b[j].CostUSD {
			return b[i].CostUSD > b[j].CostUSD
		}
		return b[i].Tokens.Total() > b[j].Tokens.Total()
	})
}

// byTokens orders buckets by total tokens, then cost, then key.
func byTokens(b []query.Bucket) {
	sort.SliceStable(b, func(i, j int) bool {
		ti, tj := b[i].Tokens.Total(), b[j].Tokens.Total()
		if ti != tj {
			return ti > tj
		}
		if b[i].CostUSD != b[j].CostUSD {
			return b[i].CostUSD > b[j].CostUSD
		}
		return b[i].Key < b[j].Key
	})
}

// activeWindow is how recent a session's last request must be for the
// tray to count it as running.
const activeWindow = 15 * time.Minute

// liveWindow is how far back the output speed looks. A session that has
// written nothing for this long is not generating, and the card says so
// instead of repeating a number from minutes ago; countWindow is the span
// the card's request count covers.
const (
	liveWindow  = 90 * time.Second
	countWindow = 10 * time.Minute
)

// plausibleRate refutes a measured decode window. A provider that hands a
// finished answer over in one flush — Gemini through an Anthropic-messages
// relay sends a tool call's whole arguments as a single delta — leaves the
// window timing the flush instead of the generation: 10,713 tokens "decoded"
// in 4 ms. No request in the index decodes faster than about 500 tok/s when
// its window covers at least half the gap before it, while every window that
// measured a flush instead of a generation sits in the thousands, so a window
// implying more than this never watched the model write and is discarded
// rather than believed. It is deliberately loose: a genuine 400-600 tok/s
// measurement is kept, and the estimate that replaces a refuted one is still
// bounded by `fast`.
const plausibleRate = 1000 // tokens per second

// recentEvents keeps the last hour of each running session's requests, so
// the refresh that runs every couple of seconds while something is running
// (and after every commit) reads a session's whole history again only when
// it actually got a new request.
type recentEvents struct {
	mu sync.Mutex
	m  map[string]recentEntry
}

type recentEntry struct {
	updated time.Time
	events  []query.AttributedEvent
}

func (c *recentEvents) get(ctx context.Context, q Query, r query.SessionRow, now time.Time) ([]query.AttributedEvent, error) {
	key := string(r.Harness) + "\x00" + r.SessionID
	if c != nil {
		c.mu.Lock()
		e, ok := c.m[key]
		c.mu.Unlock()
		if ok && e.updated.Equal(r.UpdatedAt) {
			return e.events, nil
		}
	}
	_, _, events, err := q.Session(ctx, r.Harness, r.SessionID)
	if err != nil {
		return nil, err
	}
	// Only the last hour is ever looked at (rates and $/h).
	cut := len(events)
	for cut > 0 && now.Sub(events[cut-1].Timestamp) <= time.Hour+activeWindow {
		cut--
	}
	if cut > 0 {
		cut-- // keep one earlier request: the first gap needs it
	}
	events = append([]query.AttributedEvent(nil), events[cut:]...)
	if c != nil {
		c.mu.Lock()
		if c.m == nil {
			c.m = map[string]recentEntry{}
		}
		c.m[key] = recentEntry{updated: r.UpdatedAt, events: events}
		c.mu.Unlock()
	}
	return events, nil
}

// keep drops every cached session not in live.
func (c *recentEvents) keep(live map[string]bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	for k := range c.m {
		if !live[k] {
			delete(c.m, k)
		}
	}
	c.mu.Unlock()
}

func activeSessions(ctx context.Context, q Query, now time.Time, recent *recentEvents) ([]activeSession, error) {
	rows, _, err := q.Sessions(ctx, query.Filter{Range: query.Range{From: now.Add(-activeWindow)}}, query.SortRecent, 12, 0)
	if err != nil {
		return nil, err
	}
	var out []activeSession
	live := map[string]bool{}
	defer func() { recent.keep(live) }()
	for _, r := range rows {
		if now.Sub(r.UpdatedAt) > activeWindow {
			continue
		}
		live[string(r.Harness)+"\x00"+r.SessionID] = true
		events, err := recent.get(ctx, q, r, now)
		if err != nil {
			return nil, err
		}
		s := activeSession{row: r, hit: r.Tokens.HitRate(), last: r.UpdatedAt}
		s.rate, s.requests, s.measured = outputRate(events, now)
		for i := len(events) - 1; i >= 0; i-- {
			e := events[i]
			if now.Sub(e.Timestamp) <= activeWindow {
				s.pulses = append(s.pulses, pulse{e.Timestamp, e.Cost})
			}
			if now.Sub(e.Timestamp) > time.Hour {
				break
			}
			s.perHour += e.Cost
			if s.model == "" {
				s.model = e.Model
			}
		}
		slices.Reverse(s.pulses)
		out = append(out, s)
	}
	// The fastest first: that is where the money goes now.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].rate != out[j].rate {
			return out[i].rate > out[j].rate
		}
		return out[i].last.After(out[j].last)
	})
	return out, nil
}

// outputRate reports output tokens per second over the last liveWindow, and
// whether that number is a measurement rather than an estimate.
//
// A request whose log timed its own stream (DecodeMS, currently only DSH) is
// read the way that tool reads itself: its output tokens over exactly the
// window it spent generating them. That window starts at the first streamed
// token, so it excludes the wait for the first token and every pause between
// requests, and it is counted with the tokens the harness counted as output —
// reasoning excluded, as the tool displays it. When a session has such
// measurements they are the answer, because an estimate must not overrule a
// measurement.
//
// A window can be refuted, though, and then it is not a measurement. The
// window is the time between the first and the last chunk of the answer as
// they arrived, which only measures generation while the chunks arrive as the
// model writes them; a provider that buffers the answer and delivers it in one
// piece makes the window the flush latency instead, and the request reads
// thousands of tokens per second (see plausibleRate). Such a window is dropped
// and that request falls through to the estimate below, so a buffered session
// reads as fast rather than as impossible.
//
// Everything else is estimated over the gap since the request before it, since
// a log measures the requests, not the generation inside them. Both ends of
// that gap are repaired rather than believed:
//
//   - a gap longer than the window is a pause for the user or a tool, not
//     generation, so it is dropped instead of reporting the pause as a slow
//     speed;
//   - a gap shorter than the tokens could possibly have taken is a timestamp
//     artifact (a reader that rounds to the second, or writes several records
//     of one turn inside the same millisecond), so it counts as at least the
//     time `fast` would need. Without that floor a single such pair read
//     millions of tokens per second, and since the window divides summed
//     tokens by summed gaps, one bad pair made a whole session absurd.
//     Requests that share a timestamp count too, instead of being dropped.
func outputRate(events []query.AttributedEvent, now time.Time) (rate float64, requests int, measured bool) {
	const window = liveWindow
	// fast is faster than any model generates; it only has to be an honest
	// upper bound for the estimate.
	const fast = 300 // tokens per second
	// requests counts the last ten minutes, which is what the card labels;
	// only the speed itself is kept to the last liveWindow, because a rate
	// that still reports a session which stopped four minutes ago does not
	// describe now.
	var out, timed int64
	var secs float64
	var decode time.Duration
	n := 0
	for i := len(events) - 1; i > 0; i-- {
		e, prev := events[i], events[i-1]
		age := now.Sub(e.Timestamp)
		if age > countWindow {
			break
		}
		n++
		if age > window {
			continue
		}
		if measuredWindow(e) {
			timed += e.Tokens.Output
			decode += time.Duration(e.DecodeMS) * time.Millisecond
			continue
		}
		tokens := e.Tokens.Output + e.Tokens.Reasoning
		gap := e.Timestamp.Sub(prev.Timestamp)
		if gap > window {
			continue
		}
		if floor := time.Duration(float64(tokens) / fast * float64(time.Second)); gap < floor {
			gap = floor
		}
		out += tokens
		secs += gap.Seconds()
	}
	if decode > 0 && timed > 0 {
		return float64(timed) / decode.Seconds(), n, true
	}
	if secs < 1 || out == 0 {
		return 0, n, false
	}
	return float64(out) / secs, n, false
}

// measuredWindow reports whether a request's own decode window can be believed:
// the request must have timed its stream, produced output, and stayed slow
// enough that the window could have held those tokens while the model wrote
// them. A window implying more than plausibleRate timed the provider's flush,
// not the generation.
func measuredWindow(e query.AttributedEvent) bool {
	if e.DecodeMS <= 0 || e.Tokens.Output <= 0 {
		return false
	}
	return float64(e.Tokens.Output)*1000 <= float64(e.DecodeMS)*plausibleRate
}

// rangeFilter is the filter of the shared range choice i, ending today.
func (a *App) rangeFilter(i int) query.Filter {
	n := rangeDays[i]
	if n == 0 {
		return query.Filter{}
	}
	today := dayStart(a.now())
	return query.Filter{Range: query.Range{From: today.AddDate(0, 0, 1-n), To: today.AddDate(0, 0, 1)}}
}

// ranking is the Ranking page's data.
type ranking struct {
	ready        bool
	err          string
	forRange     int
	dims         [3][]query.Bucket // tool, model, provider, by cost
	dimsByTokens [3][]query.Bucket // tool, model, provider, by tokens
	totalCost    float64
	totalTokens  int64
	// year holds a year of days, oldest first, for the heat map.
	year         []query.Point
	streak, best int
	topDay       query.Point
	activeDays   int
}

func (a *App) loadRanking() {
	q := a.d.Query
	if q == nil {
		return
	}
	r := a.rangeSel.Peek()
	f, now := a.rangeFilter(r), a.now()
	a.run(&a.rkJob, func(ctx context.Context) func() {
		rk, err := computeRanking(ctx, q, f, now)
		rk.forRange = r
		return func() {
			if err != nil {
				cur := a.rk.Peek()
				cur.err = err.Error()
				a.rk.Set(cur)
				return
			}
			a.rk.Set(rk)
		}
	})
}

// computeRanking reads the chosen range and a year of whole weeks in one
// grouped read when the range fits inside that year (all ranges but "all").
func computeRanking(ctx context.Context, q Query, f query.Filter, now time.Time) (ranking, error) {
	rk := ranking{ready: true}
	today := dayStart(now)
	tomorrow := today.AddDate(0, 0, 1)
	// A year of whole weeks, so that the heat map starts on a Monday.
	from := today.AddDate(0, 0, -364)
	for from.Weekday() != time.Monday {
		from = from.AddDate(0, 0, -1)
	}
	read := query.Filter{Range: query.Range{From: from, To: tomorrow}}
	if f.Range.From.IsZero() || f.Range.From.Before(from) {
		read.Range.From = f.Range.From
	}
	rows, err := q.Usage(ctx, read)
	if err != nil {
		return rk, err
	}
	var dims [3]map[string]*query.Bucket
	for k := range dims {
		dims[k] = map[string]*query.Bucket{}
	}
	add := func(m map[string]*query.Bucket, key, label string, r query.UsageRow) {
		b := m[key]
		if b == nil {
			b = &query.Bucket{Key: key, Label: label}
			m[key] = b
		}
		b.Tokens = b.Tokens.Add(r.Tokens)
		b.CostUSD += r.CostUSD
		b.Requests += r.Requests
		b.Unpriced += r.Unpriced
	}
	var pts []query.Point
	byDay := map[int64]int{}
	for _, r := range rows {
		inRange := (f.Range.From.IsZero() || !r.Day.Before(f.Range.From)) && (f.Range.To.IsZero() || r.Day.Before(f.Range.To))
		if inRange {
			add(dims[0], string(r.Harness), r.Harness.DisplayName(), r)
			add(dims[1], r.Model, r.Model, r)
			add(dims[2], r.Provider, r.Provider, r)
			rk.totalCost += r.CostUSD
			rk.totalTokens += r.Tokens.Total()
		}
		if r.Day.Before(from) {
			continue
		}
		i, ok := byDay[r.Day.UnixNano()]
		if !ok {
			i = len(pts)
			byDay[r.Day.UnixNano()] = i
			pts = append(pts, query.Point{Day: r.Day})
		}
		pts[i].Tokens = pts[i].Tokens.Add(r.Tokens)
		pts[i].CostUSD += r.CostUSD
	}
	for k := range dims {
		rk.dims[k] = flatten(dims[k])
		byCost(rk.dims[k])
		rk.dimsByTokens[k] = flatten(dims[k])
		byTokens(rk.dimsByTokens[k])
	}
	rk.year = dense(from, today, pts)
	rk.streak, rk.best, rk.activeDays, rk.topDay = streaks(rk.year)
	return rk, nil
}

// streaks returns the current run of days with usage (today may still be
// empty without breaking it), the longest run, the days with usage and the
// most expensive day.
// dense returns one point per day from first to last inclusive, taking
// each day's figures from pts, which may skip idle days.
func dense(first, last time.Time, pts []query.Point) []query.Point {
	type ymd struct {
		y int
		m time.Month
		d int
	}
	by := make(map[ymd]query.Point, len(pts))
	for _, p := range pts {
		y, m, d := p.Day.Date()
		by[ymd{y, m, d}] = p
	}
	var out []query.Point
	for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
		y, m, d := day.Date()
		p := by[ymd{y, m, d}]
		p.Day = day
		out = append(out, p)
	}
	return out
}

func streaks(days []query.Point) (current, best, active int, top query.Point) {
	run := 0
	for _, p := range days {
		if p.Tokens.Total() > 0 {
			run++
			active++
			best = max(best, run)
		} else {
			run = 0
		}
		if p.CostUSD > top.CostUSD {
			top = p
		}
	}
	current = run
	if n := len(days); n > 1 && days[n-1].Tokens.Total() == 0 {
		run = 0
		for i := n - 2; i >= 0 && days[i].Tokens.Total() > 0; i-- {
			run++
		}
		current = run
	}
	return
}

// projects is the Projects page's list.
type projects struct {
	ready    bool
	err      string
	forRange int
	rows     []query.Bucket
	maxCost  float64
}

type projectDetail struct {
	key      string
	ready    bool
	err      string
	days     []query.Point
	byModel  []query.Bucket
	byTool   []query.Bucket
	sessions []query.SessionRow
	total    query.Totals
}

func (a *App) loadProjects() {
	q := a.d.Query
	if q == nil {
		return
	}
	r := a.rangeSel.Peek()
	f := a.rangeFilter(r)
	a.run(&a.pjJob, func(ctx context.Context) func() {
		rows, err := q.ByProject(ctx, f)
		byCost(rows)
		pj := projects{ready: true, forRange: r, rows: rows}
		for _, b := range rows {
			pj.maxCost = max(pj.maxCost, b.CostUSD)
		}
		return func() {
			if err != nil {
				cur := a.pj.Peek()
				cur.err = err.Error()
				a.pj.Set(cur)
				return
			}
			a.pj.Set(pj)
		}
	})
}

func (a *App) loadProjectDetail() {
	q := a.d.Query
	key := a.pjSel.Peek()
	if q == nil || key == "" {
		return
	}
	r := a.rangeSel.Peek()
	f := a.rangeFilter(r)
	if f.Range.From.IsZero() {
		// All time: the chart still needs bounds, a year back.
		today := dayStart(a.now())
		f.Range = query.Range{From: today.AddDate(0, 0, -364), To: today.AddDate(0, 0, 1)}
	}
	f.Project = key
	all := a.rangeFilter(r)
	all.Project = key
	a.run(&a.pjdJob, func(ctx context.Context) func() {
		d := projectDetail{key: key, ready: true}
		// Independent reads; the read pool runs them side by side.
		errs := make([]error, 5)
		var wg sync.WaitGroup
		wg.Add(5)
		go func() { defer wg.Done(); d.days, errs[0] = q.Daily(ctx, f) }()
		go func() { defer wg.Done(); d.total, errs[1] = q.Totals(ctx, all) }()
		go func() { defer wg.Done(); d.byModel, errs[2] = q.ByModel(ctx, all) }()
		go func() { defer wg.Done(); d.byTool, errs[3] = q.ByHarness(ctx, all) }()
		go func() { defer wg.Done(); d.sessions, _, errs[4] = q.Sessions(ctx, all, query.SortCost, 50, 0) }()
		wg.Wait()
		byCost(d.byModel)
		byCost(d.byTool)
		if err := errors.Join(errs...); err != nil {
			d.err = err.Error()
		}
		return func() {
			if a.pjSel.Peek() == key {
				a.pjd.Set(d)
			}
		}
	})
}

// sessions is the Sessions page's list.
type sessions struct {
	ready    bool
	err      string
	forRange int
	// sort is the sort mode rows were read with (0 newest, 1 tokens, 2 cost).
	sort  int
	rows  []query.SessionRow
	total int
	// shown indexes rows by the search, as typed when it was computed.
	shown []int
	query string
	// tools lists the tools present in rows, first seen first.
	tools []model.Harness
	// maxCost and maxTokens are the peaks among shown rows, for bar scaling.
	maxCost   float64
	maxTokens int64
}

// sessionLimit bounds the rows the list holds; the newest come first.
const sessionLimit = 5000

func (a *App) loadSessions() {
	q := a.d.Query
	if q == nil {
		return
	}
	r := a.rangeSel.Peek()
	f := a.rangeFilter(r)
	sortMode := a.ssSort.Peek()
	order := query.SortRecent
	switch sortMode {
	case 1:
		order = query.SortTokens
	case 2:
		order = query.SortCost
	}
	a.run(&a.ssJob, func(ctx context.Context) func() {
		rows, total, err := q.Sessions(ctx, f, order, sessionLimit, 0)
		return func() {
			if err != nil {
				cur := a.ss.Peek()
				cur.err = err.Error()
				a.ss.Set(cur)
				return
			}
			s := sessions{ready: true, forRange: r, sort: sortMode, rows: rows, total: total}
			applySessionFilter(&s, a.ssQuery.Peek(), a.ssTool.Peek())
			a.ss.Set(s)
		}
	})
}

// filterSessions recomputes the rows that match the search box and tool picker.
func (a *App) filterSessions() {
	s := a.ss.Peek()
	applySessionFilter(&s, a.ssQuery.Peek(), a.ssTool.Peek())
	a.ss.Set(s)
}

func applySessionFilter(s *sessions, queryStr, tool string) {
	s.query = queryStr
	shown := make([]int, 0, len(s.rows))
	terms := strings.Fields(strings.ToLower(queryStr))
	tools := make([]model.Harness, 0, 8)
	seen := map[model.Harness]bool{}
	var maxCost float64
	var maxTokens int64
	for i, r := range s.rows {
		if !seen[r.Harness] {
			seen[r.Harness] = true
			tools = append(tools, r.Harness)
		}
		if tool != "" && string(r.Harness) != tool {
			continue
		}
		if len(terms) == 0 || matches(r, terms) {
			shown = append(shown, i)
			maxCost = max(maxCost, r.CostUSD)
			maxTokens = max(maxTokens, r.Tokens.Total())
		}
	}
	s.shown = shown
	s.tools = tools
	s.maxCost = maxCost
	s.maxTokens = maxTokens
}

func matches(r query.SessionRow, terms []string) bool {
	hay := strings.ToLower(r.Title + " " + r.Project + " " + r.Harness.DisplayName() + " " + r.SessionID)
	for _, b := range r.Breakdown {
		hay += " " + strings.ToLower(b.Model)
	}
	for _, t := range terms {
		if !strings.Contains(hay, t) {
			return false
		}
	}
	return true
}

// sessionDetail is one session's requests.
type sessionDetail struct {
	key      string
	ready    bool
	err      string
	row      query.SessionRow
	children []query.SessionRow
	events   []query.AttributedEvent
	// cum is the running cost after each event and cumTokens the running
	// tokens; span is the time from the first request to the last.
	cum       []float64
	cumTokens []int64
	span      time.Duration
	// breakdownByCost and breakdownByTokens are the row's model breakdown
	// pre-sorted for the two metric choices.
	breakdownByCost   []query.ProviderModel
	breakdownByTokens []query.ProviderModel
}

func sessionKey(h model.Harness, id string) string { return string(h) + "\x00" + id }

func (a *App) openSession(r query.SessionRow) {
	key := sessionKey(r.Harness, r.SessionID)
	if a.sd.Peek().key == key {
		return
	}
	a.sd.Set(sessionDetail{key: key, row: r})
	switch a.ssSort.Peek() {
	case 1:
		a.sdMetric.Set(1)
	case 2:
		a.sdMetric.Set(0)
	}
	a.loadSessionDetail()
}

func (a *App) loadSessionDetail() {
	q := a.d.Query
	cur := a.sd.Peek()
	if q == nil || cur.key == "" {
		return
	}
	key, h, id := cur.key, cur.row.Harness, cur.row.SessionID
	a.run(&a.sdJob, func(ctx context.Context) func() {
		row, kids, events, err := q.Session(ctx, h, id)
		d := sessionDetail{key: key, ready: true, row: row, children: kids, events: events}
		if err != nil {
			d.err = err.Error()
		}
		var c float64
		var tok int64
		d.cum = make([]float64, len(events))
		d.cumTokens = make([]int64, len(events))
		for i, e := range events {
			c += e.Cost
			d.cum[i] = c
			tok += e.Tokens.Total()
			d.cumTokens[i] = tok
		}
		if n := len(events); n > 1 {
			d.span = events[n-1].Timestamp.Sub(events[0].Timestamp)
		}
		d.breakdownByCost = append([]query.ProviderModel(nil), row.Breakdown...)
		d.breakdownByTokens = append([]query.ProviderModel(nil), row.Breakdown...)
		sortModelsByCost(d.breakdownByCost)
		sortModelsByTokens(d.breakdownByTokens)
		return func() {
			if a.sd.Peek().key == key {
				a.sd.Set(d)
			}
		}
	})
}

func sortModelsByCost(b []query.ProviderModel) {
	sort.SliceStable(b, func(i, j int) bool {
		if b[i].CostUSD != b[j].CostUSD {
			return b[i].CostUSD > b[j].CostUSD
		}
		if ti, tj := b[i].Tokens.Total(), b[j].Tokens.Total(); ti != tj {
			return ti > tj
		}
		return b[i].Model < b[j].Model
	})
}

func sortModelsByTokens(b []query.ProviderModel) {
	sort.SliceStable(b, func(i, j int) bool {
		if ti, tj := b[i].Tokens.Total(), b[j].Tokens.Total(); ti != tj {
			return ti > tj
		}
		if b[i].CostUSD != b[j].CostUSD {
			return b[i].CostUSD > b[j].CostUSD
		}
		return b[i].Model < b[j].Model
	})
}

// refreshQuotaAuth reloads the providers that offer a sign-in flow. It runs
// off the UI thread like every other load.
func (a *App) refreshQuotaAuth() {
	qa := a.d.QuotaAuth
	if qa == nil {
		a.quotaAuth.Set(nil)
		return
	}
	a.run(&a.quotaAuthJob, func(ctx context.Context) func() {
		accounts := qa.Accounts(ctx)
		return func() {
			a.quotaAuth.Set(accounts)
		}
	})
}

// quotaAuthLoginTimeout bounds one interactive sign-in.
const quotaAuthLoginTimeout = 3 * time.Minute

// startQuotaLogin runs a provider's interactive sign-in flow, single-flight.
// The process may open the browser; the user started it.
func (a *App) startQuotaLogin(id string) {
	qa := a.d.QuotaAuth
	if qa == nil || id == "" {
		return
	}
	if a.quotaAuthBusy.Peek() != "" || a.quotaAuthCancel != nil {
		return
	}
	ctx, cancel := context.WithTimeout(a.ctx, quotaAuthLoginTimeout)
	a.quotaAuthCancel = cancel
	a.quotaAuthBusy.Set(id)
	a.quotaAuthErr.Set("")
	go func() {
		err := qa.Login(ctx, id)
		ctxErr := ctx.Err()
		cancel()
		a.post(func() {
			if a.stopped {
				return
			}
			a.quotaAuthCancel = nil
			a.quotaAuthBusy.Set("")
			if key := quotaAuthErrorKey(err, ctxErr, "quotaAuthFailed"); key != "" {
				a.quotaAuthErr.Set(tr(key))
			}
			if a.d.Quotas != nil {
				a.quotas.Set(a.d.Quotas())
			}
			a.refreshQuotaAuth()
			a.updateTray()
		})
	}()
}

// cancelQuotaLogin cancels a sign-in in progress; the cancelled attempt is
// silent rather than reported as a failure.
func (a *App) cancelQuotaLogin() {
	if a.quotaAuthCancel != nil {
		a.quotaAuthCancel()
	}
}

// logoutQuota signs a provider's tool out and refreshes the quota cards.
func (a *App) logoutQuota(id string) {
	qa := a.d.QuotaAuth
	if qa == nil || id == "" {
		return
	}
	if a.quotaAuthBusy.Peek() != "" || a.quotaAuthCancel != nil {
		return
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	a.quotaAuthCancel = cancel
	a.quotaAuthBusy.Set(id)
	a.quotaAuthErr.Set("")
	go func() {
		err := qa.Logout(ctx, id)
		ctxErr := ctx.Err()
		cancel()
		a.post(func() {
			if a.stopped {
				return
			}
			a.quotaAuthCancel = nil
			a.quotaAuthBusy.Set("")
			if key := quotaAuthErrorKey(err, ctxErr, "quotaSignOutFailed"); key != "" {
				a.quotaAuthErr.Set(tr(key))
			}
			if a.d.Quotas != nil {
				a.quotas.Set(a.d.Quotas())
			}
			a.refreshQuotaAuth()
			a.updateTray()
		})
	}()
}

// quotaAuthErrorKey maps an auth error to its interface message key, using
// fallback for other failures; "" means the attempt was cancelled and stays
// silent.
func quotaAuthErrorKey(err, ctxErr error, fallback string) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctxErr, context.Canceled) {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctxErr, context.DeadlineExceeded) {
		return "quotaAuthNetworkErr"
	}
	if errors.Is(err, antigravity.ErrLoginInProgress) {
		return "quotaAuthBusy"
	}
	if errors.Is(err, antigravity.ErrNetworkUnreachable) || plan.IsReason(err, plan.ReasonNetwork) {
		return "quotaAuthNetworkErr"
	}
	return fallback
}
