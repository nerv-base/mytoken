package gui

import (
	"context"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/mytoken/internal/model"
	"github.com/nerv-base/mytoken/internal/query"
)

// How long a history may get before the chart folds it: a bar a day reads
// fine up to half a year, a bar a week up to three years, and calendar months
// beyond that.
const (
	dailyBarsMax  = 180
	weeklyBarsMax = 3 * 365
)

// tokenAll is the token card's all-time series. The overview carries only the
// last 90 days, so the whole history is read when All is chosen, and folded
// into bars once with the read rather than on every frame.
type tokenAll struct {
	ready  bool
	err    string
	days   []dayCost
	series tokenSeries
}

// tokenSeries is a range's bars with the two figures the card sums from them.
type tokenSeries struct {
	bars   []tokenBar
	sum    int64
	active int // days that carried tokens
}

// barUnit is how much of the calendar one bar covers.
type barUnit int

const (
	dayBar barUnit = iota
	weekBar
	monthBar
)

// tokenBar is one bar of the token card: a day, a week or a month,
// depending on how long the chosen range is.
type tokenBar struct {
	start, end time.Time
	tokens     model.Tokens
	unit       barUnit
}

// tokAllTime reports whether the token card is showing all time, the one range
// the overview cannot serve. The card and the overview's reload path both ask
// here, so the table's "0 means all time" is read in one place.
func (a *App) tokAllTime() bool { return rangeDays[a.tokRange.Peek()] == 0 }

type tokenKind struct {
	key string
	col s.Color
	of  func(model.Tokens) int64
}

// tokenBarKinds defines the stacked bar segments bottom to top:
// input, output+reasoning, cache write, and cache read on top in a softer tint
// so the foreground layers stay clearly legible.
var tokenBarKinds = []tokenKind{
	{"input", colAccent, func(t model.Tokens) int64 { return t.Input }},
	{"output", colAccent2, func(t model.Tokens) int64 { return t.Output + t.Reasoning }},
	{"cacheWrite", s.Hex("#D9A54C"), func(t model.Tokens) int64 { return t.CacheWrite }},
	{"cacheRead", colCacheReadBar, func(t model.Tokens) int64 { return t.CacheRead }},
}

// tokenUsageCard counts every token, cache reads included: today, this
// month and the chosen range's sum and daily average, over bars split by kind.
func (a *App) tokenUsageCard() {
	el, rv := rcard(2, false)
	count := func(t model.Tokens) int64 { return t.Total() }

	seriesMemo := ui.NewMemoFunc(func() tokenSeries {
		r := a.tokRange.Get()
		all := rangeDays[r] == 0
		if all {
			ta := a.tokAll.Get()
			if !ta.ready {
				return tokenSeries{}
			}
			return ta.series
		}
		days := a.ov.Get().days
		n := rangeDays[r]
		if len(days) > n {
			days = days[len(days)-n:]
		}
		res := foldSeries(a.tokScratch, days)
		a.tokScratch = res.bars
		// Copy the slice header's backing only when needed; returning res
		// with nil equality notifies bindings cleanly on signal changes.
		return res
	}, nil)

	topMemo := ui.NewMemo(func() float64 {
		bars := seriesMemo.Get().bars
		peak := int64(0)
		for _, b := range bars {
			peak = max(peak, count(b.tokens))
		}
		top, _ := niceTop(float64(peak))
		return top
	})

	el.Children(func() {
		cardTitle(tr("tokenUsage"), func() {
			pills("tok-range", a.tokRange, false, func(idx int) {
				if rangeDays[idx] == 0 {
					a.loadTokenAll()
				}
			}, rangeLabels()...)
		})
		errorBanner(func() string {
			if rangeDays[a.tokRange.Get()] == 0 {
				return a.tokAll.Get().err
			}
			return ""
		})

		tokFmt := func(v float64) string { return fmtTokens(int64(v)) }
		sumFmt := func(v float64) string {
			if rangeDays[a.tokRange.Get()] == 0 && !a.tokAll.Get().ready {
				return tr("loading")
			}
			return fmtTokens(int64(v))
		}
		ui.Row().Style(s.Gap(28)).Children(func() {
			statNumStatic(rv, tr("today"), func() float64 {
				return float64(count(a.ov.Get().today.Tokens))
			}, tokFmt)
			statNumStatic(rv, tr("thisMonth"), func() float64 {
				return float64(count(a.ov.Get().month.Tokens))
			}, tokFmt)
			statNum(rv, func() string {
				n := rangeDays[a.tokRange.Get()]
				if n == 0 {
					return tr("tokAllSum")
				}
				return trf("tokRangeSum", n)
			}, func() float64 {
				return float64(seriesMemo.Get().sum)
			}, sumFmt)
			statNumStatic(rv, tr("tokAvg"), func() float64 {
				sr := seriesMemo.Get()
				if sr.active > 0 {
					return float64(sr.sum / int64(sr.active))
				}
				return 0
			}, sumFmt)
		})

		grow := ui.NewAnimated(0, delayed(ui.Animation{Duration: 900 * time.Millisecond, Ease: easeOut}, rv.delay+150*time.Millisecond))
		ui.Watch(rv.isSeen, func(seen, _ bool) {
			if seen {
				grow.Animate(1, delayed(ui.Animation{Duration: 900 * time.Millisecond, Ease: easeOut}, rv.delay+150*time.Millisecond))
			}
		})
		// Re-sweep bars briskly when the range tab switches.
		ui.Watch(a.tokRange.Get, func(cur, prev int) {
			if cur != prev && rv.seen.Peek() {
				grow.Jump(0)
				grow.Animate(1, ui.Animation{Duration: 650 * time.Millisecond, Ease: easeOut})
			}
		})
		scale := ui.AnimateTo(func() float32 { return float32(topMemo.Get()) }, gentle)
		ptrX := ui.NewSignal(float32(-1))

		box := ui.Box().Style(s.Width(s.Fill), s.Height(176)).
			OnPointerMove(func(x, _ float32) { ptrX.Set(x) }).
			OnHover(func(in bool) {
				if !in {
					ptrX.Set(-1)
				}
			})
		ui.Effect(func() {
			_ = seriesMemo.Get()
			_ = grow.Get()
			_ = scale.Get()
			_ = ptrX.Get()
			box.Repaint()
		})
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			sr := seriesMemo.Peek()
			bars := sr.bars
			everyYear := spansYears(bars)
			peak := int64(0)
			for _, b := range bars {
				peak = max(peak, count(b.tokens))
			}
			top, step := niceTop(float64(peak))
			sc := scale.Peek()
			if sc <= 0 {
				sc = float32(top)
			}
			gr := grow.Peek()
			px := ptrX.Peek()

			ch := r.H - 20
			const left = float32(46)
			plot := ui.Rect{X: r.X + left, Y: r.Y + 4, W: r.W - left, H: ch - 4}

			// Grid lines and Y ticks.
			for v := 0.0; v <= top+step/2; v += step {
				y := plot.Y + plot.H*float32(1-v/float64(sc))
				if y < plot.Y-1 {
					break
				}
				p.Fill(ui.Rect{X: plot.X, Y: y, W: plot.W, H: 1}, colLine.Alpha(0.65), 0)
				drawTextRight(p, plot.X-8, y-6, fmtTokens(int64(v)), 10, colFaint)
			}
			if len(bars) == 0 {
				return
			}
			slot := plot.W / float32(len(bars))
			bw := max(min(slot*0.62, 22), 2)
			hover := -1
			if px >= left {
				idx := int((px - left) / slot)
				if idx >= 0 && idx < len(bars) {
					hover = idx
				}
			}
			// Subtle vertical highlight column behind hovered bar.
			if hover >= 0 {
				hx := plot.X + slot*float32(hover)
				p.Fill(ui.Rect{X: hx, Y: plot.Y, W: slot, H: plot.H}, colHover, 4)
			}
			every := max(len(bars)/6, 1)
			rad := min(bw/2, 4)
			for i, b := range bars {
				x := plot.X + slot*float32(i) + (slot-bw)/2
				totalH := float32(count(b.tokens)) / sc * plot.H * gr
				alpha := float32(1)
				if hover >= 0 && hover != i {
					alpha = 0.42
				}
				if totalH > 0 {
					// Clip the whole stacked column to one crisp rounded silhouette.
					colRect := ui.Rect{X: x, Y: plot.Y + plot.H - totalH, W: bw, H: totalH}
					p.Clip(colRect, rad, func() {
						y := plot.Y + plot.H
						for _, k := range tokenBarKinds {
							v := float32(k.of(b.tokens)) / sc * plot.H * gr
							if v <= 0 {
								continue
							}
							y -= v
							p.Fill(ui.Rect{X: x, Y: y, W: bw, H: v + 0.5}, k.col.Alpha(alpha), 0)
						}
					})
				}
				if (len(bars)-1-i)%every == 0 {
					l := tokenBarTick(b, everyYear)
					drawTextCentered(p, x+bw/2, plot.Y+plot.H+6, plot.X, plot.X+plot.W, l, 10, colFaint)
				}
			}
			if hover >= 0 {
				b := bars[hover]
				lines := []string{tokenBarLabel(b, everyYear) + " · " + fmtTokens(count(b.tokens))}
				for i := len(tokenBarKinds) - 1; i >= 0; i-- {
					lines = append(lines, tr(tokenBarKinds[i].key)+"  "+fmtTokens(tokenBarKinds[i].of(b.tokens)))
				}
				x := plot.X + slot*float32(hover) + slot/2
				tooltip(p, x, r.Y+8, r, lines, 1)
			}
		})
		ui.Row().Style(s.Gap(16), s.Wrap(true)).Children(func() {
			for _, k := range tokenBarKinds {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2.5), s.Background(k.col))
					caption(tr(k.key)).Style(s.FontSize(11.5))
				})
			}
		})
	})
}

// tokSeries is the series the card draws for days. All time comes folded from
// its read; the three ranges fold their handful of days into a reused buffer.
func (a *App) tokSeries(days []dayCost) tokenSeries {
	if a.tokAllTime() {
		ta := a.tokAll.Peek()
		if !ta.ready {
			return tokenSeries{}
		}
		return ta.series
	}
	sr := foldSeries(a.tokScratch, days)
	a.tokScratch = sr.bars
	return sr
}

// loadTokenAll reads the token card's whole history. The overview itself
// keeps 90 days, so the All range is read when it is chosen; both the read and
// the folding run off the UI thread.
func (a *App) loadTokenAll() {
	q := a.d.Query
	if q == nil {
		return
	}
	a.run(&a.tokAllJob, func(ctx context.Context) func() {
		pts, err := q.Daily(ctx, query.Filter{})
		days := make([]dayCost, len(pts))
		for i, p := range pts {
			days[i] = dayCost{day: p.Day, cost: p.CostUSD, tokens: p.Tokens}
		}
		sr := foldSeries(nil, days)
		return func() {
			if err != nil {
				cur := a.tokAll.Peek()
				cur.err = err.Error()
				a.tokAll.Set(cur)
				return
			}
			a.tokAll.Set(tokenAll{ready: true, days: days, series: sr})
		}
	})
}

// tokenBars folds a daily series into bars, into a fresh slice.
func tokenBars(days []dayCost) []tokenBar { return foldSeries(nil, days).bars }

// foldSeries folds a daily series into bars the chart can draw: one per day
// while the range is short, then whole weeks, then calendar months, so an
// all-time history stays readable instead of collapsing into a smear. It sums
// the range in the same pass and writes the bars into buf, which lets the card
// reuse one buffer. No tokens are lost to the folding.
func foldSeries(buf []tokenBar, days []dayCost) tokenSeries {
	sr := tokenSeries{}
	for _, d := range days {
		v := d.tokens.Total()
		sr.sum += v
		if v > 0 {
			sr.active++
		}
	}
	buf = buf[:0]
	switch {
	case len(days) <= dailyBarsMax:
		for _, d := range days {
			buf = append(buf, tokenBar{start: d.day, end: d.day, tokens: d.tokens, unit: dayBar})
		}
	case len(days) <= weeklyBarsMax:
		// Weeks counted back from the newest day, so the newest bar is the
		// last seven days whatever the series skips.
		i, end := len(days)-1, days[len(days)-1].day
		for i >= 0 {
			start := end.AddDate(0, 0, -6)
			b := tokenBar{start: start, end: end, unit: weekBar}
			for ; i >= 0 && !days[i].day.Before(start); i-- {
				b.tokens = b.tokens.Add(days[i].tokens)
			}
			if i < 0 {
				b.start = days[0].day
			}
			buf = append(buf, b)
			end = start.AddDate(0, 0, -1)
		}
		slices.Reverse(buf)
	default:
		// Calendar months, so a bar reads as "March" however sparse the month was.
		for _, d := range days {
			if n := len(buf); n > 0 && monthStart(buf[n-1].start).Equal(monthStart(d.day)) {
				buf[n-1].end = d.day
				buf[n-1].tokens = buf[n-1].tokens.Add(d.tokens)
				continue
			}
			buf = append(buf, tokenBar{start: d.day, end: d.day, tokens: d.tokens, unit: monthBar})
		}
	}
	sr.bars = buf
	return sr
}

// spansYears reports whether the bars cross a calendar year, where a bare
// "Mar 5" would be ambiguous.
func spansYears(bars []tokenBar) bool {
	if len(bars) == 0 {
		return false
	}
	return bars[0].start.Year() != bars[len(bars)-1].end.Year()
}

// tokenBarLabel is the bar's date, or the span it covers. A series that
// crosses a year spells the year out.
func tokenBarLabel(b tokenBar, year bool) string {
	switch {
	case b.unit == monthBar:
		return fmtMonthYear(b.start)
	case b.start.Equal(b.end):
		if year {
			return fmtDateYear(b.start)
		}
		return fmtDate(b.start)
	case year:
		return fmtDateYear(b.start) + " – " + fmtDateYear(b.end)
	}
	return fmtDate(b.start) + " – " + fmtDate(b.end)
}

// tokenBarTick is the axis label under a bar: its day, its week's first day or
// its month.
func tokenBarTick(b tokenBar, year bool) string {
	switch {
	case b.unit == monthBar:
		return fmtMonthYear(b.start)
	case year:
		return fmtDateYear(b.start)
	}
	return fmtDate(b.start)
}
