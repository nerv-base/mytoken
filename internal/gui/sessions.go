package gui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"github.com/nerv-base/mytoken/internal/model"
	"github.com/nerv-base/mytoken/internal/query"
)

const sessionListWidth = 404

var (
	// listRowStyle gives list rows rounded corners and a subtle hover wash;
	// combined with List.SelectionColor(colSelected), selected rows keep full
	// text contrast in both light and dark modes.
	listRowStyle = s.Of(
		s.Radius(10),
		s.Hover(s.Background(colHover)),
		ui.Animate(&ui.Transition{Animation: quick, Colors: true}),
	)
)

// sessionsPage is a searchable list of sessions beside the chosen one.
func (a *App) sessionsPage() {
	// Keep filtered rows in sync with search query and tool picker.
	ui.Watch(func() [2]string {
		return [2]string{a.ssQuery.Get(), a.ssTool.Get()}
	}, func(_, prev [2]string) {
		if prev == ([2]string{}) && a.ssQuery.Peek() == "" && a.ssTool.Peek() == "" {
			return
		}
		a.filterSessions()
		a.ssSel.Set("")
	})

	// Open session detail whenever selection changes (click or keyboard arrows).
	ui.Watch(a.ssSel.Get, func(key, _ string) {
		if key == "" {
			return
		}
		sr := a.ss.Peek()
		for _, idx := range sr.shown {
			r := sr.rows[idx]
			if sessionKey(r.Harness, r.SessionID) == key {
				a.openSession(r)
				return
			}
		}
	})

	ui.Row().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(sessionListWidth), s.Height(s.Fill), s.NoShrink(true), s.Padding(0, 14, 14, 20), s.Gap(10)).Children(func() {
			pageHeader(tr("sessions"), nil)
			rangePicker("ss-range", a.rangeSel, true, a.rangeChanged)
			ui.SearchField(a.ssQuery).Placeholder(tr("searchSessions")).Label(tr("searchSessions")).Style(s.Width(s.Fill))
			a.sessionFilters()
			a.sessionList()
		})
		ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(colLine), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
			a.sessionPane()
		})
	})
}

// sessionFilters is the order switch, the count and the tool picker under
// the search, with a line saying what the chosen order means.
func (a *App) sessionFilters() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		pills("ss-sort", a.ssSort, true, func(int) {
			a.ssSel.Set("")
			a.loadSessions()
		}, tr("sortRecent"), tr("sortTokens"), tr("sortCost"))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			caption(func() string { return a.sessionCount() }).Style(s.FontSize(11))
			ui.Spacer()
			toolKeys := ui.NewMemoFunc(func() []string {
				keys := []string{""}
				for _, h := range a.ss.Get().tools {
					keys = append(keys, string(h))
				}
				return keys
			}, nil)
			name := func(k string) string {
				if k == "" {
					return tr("allTools")
				}
				return model.Harness(k).DisplayName()
			}
			choiceSelectDyn("", toolKeys, name, a.ssTool, 156, nil)
		})
		ui.Show(func() bool { return a.ssSort.Get() == 1 }, func() {
			caption(tr("sessionsSortNoteTokens")).Style(s.FontSize(11), s.MaxLines(2))
		})
		ui.Show(func() bool { return a.ssSort.Get() == 2 }, func() {
			caption(tr("sessionsSortNoteCost")).Style(s.FontSize(11), s.MaxLines(2))
		})
	})
}

// sessionListItem is a list row with what its layout depends on: where it
// ranks, which order the list is in and the peaks the bars scale to. The
// order is part of the item, so a row is made anew when it changes.
type sessionListItem struct {
	row       query.SessionRow
	rank      int
	sort      int
	maxCost   float64
	maxTokens int64
}

// rangeChanged reloads what the shared range governs.
func (a *App) rangeChanged() {
	a.ssSel.Set("")
	a.pjSel.Set("")
	a.reloadPage()
}

func (a *App) sessionList() {
	errorBanner(func() string { return a.ss.Get().err })
	ui.Show(func() bool { return a.ss.Get().ready }, func() {
		shownRows := ui.NewMemoFunc(func() []sessionListItem {
			sr := a.ss.Get()
			sort := a.ssSort.Get()
			out := make([]sessionListItem, len(sr.shown))
			for i, idx := range sr.shown {
				out[i] = sessionListItem{
					row:       sr.rows[idx],
					rank:      i + 1,
					sort:      sort,
					maxCost:   sr.maxCost,
					maxTokens: sr.maxTokens,
				}
			}
			return out
		}, nil)
		ui.Show(func() bool { return len(shownRows.Get()) > 0 }, func() {
			ui.List(shownRows, func(it sessionListItem) string {
				// The key is what Select holds, so it stays the session's
				// own key; the order travels in the item, which changes
				// under the key and has the row made anew for it.
				return sessionKey(it.row.Harness, it.row.SessionID)
			}, func(it sessionListItem, _ ui.ListRow) {
				r := it.row
				now := a.now()
				ranked := it.sort == 1 || it.sort == 2
				ui.Column().Style(s.Gap(7), s.Padding(9, 10)).Children(func() {
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						if ranked {
							rankBadge(it.rank, 22, 6)
						}
						toolBadge(r.Harness, 26)
						ui.Column().Style(s.Gap(3), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
							ui.Text(sessionTitle(r)).Style(s.FontSize(13), s.FontWeight(s.Weight(560)), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"))
							live := isLive(now, r)
							sub := fmtAgo(now, r.UpdatedAt)
							if live {
								sub = tr("running")
							}
							if p := projectName(r.Project); p != "" {
								sub = p + " · " + sub
							}
							ui.Row().Style(s.Gap(5), s.Align(s.Center), s.MinWidth(0)).Children(func() {
								if live {
									liveDot()
								}
								caption(sub).Style(s.FontSize(11), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
							})
						})
						// The leading figure is what the list is ordered by.
						ui.Column().Style(s.Gap(3), s.Align(s.End), s.NoShrink(true)).Children(func() {
							if it.sort == 1 {
								ui.Text(fmtTokens(shown(r.Tokens))).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
								caption(func() string {
									return costTextMoney(curSig.Get(), r.CostUSD, r.Unpriced, r.Requests)
								}).Style(s.FontSize(11), tabularStyle, s.NoWrap(true))
							} else {
								ui.Text(func() string {
									return costTextMoney(curSig.Get(), r.CostUSD, r.Unpriced, r.Requests)
								}).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
								caption(fmtTokens(shown(r.Tokens))).Style(s.FontSize(11), tabularStyle, s.NoWrap(true))
							}
						})
					})
					if ranked {
						if it.sort == 1 {
							bar(frac(float64(shown(r.Tokens)), float64(it.maxTokens)), harnessColor(r.Harness), 4)
						} else {
							bar(frac(r.CostUSD, it.maxCost), harnessColor(r.Harness), 4)
						}
					}
				})
			}).
				Select(a.ssSel).
				SelectionColor(colSelected).
				SelectionTextColor(colInk).
				RowStyle(listRowStyle).
				RowLabel(func(it sessionListItem) string { return sessionTitle(it.row) }).
				Label(tr("sessions")).
				Style(s.Grow(1), s.Basis(0), s.Width(s.Fill))
		}, func() {
			emptyState(tr("noSessions"), "")
		})
	}, func() {
		emptyState(tr("loading"), "")
	})
}

func (a *App) sessionCount() string {
	sr := a.ss.Get()
	if len(sr.shown) != len(sr.rows) {
		return trf("sessionsMatch", len(sr.shown), len(sr.rows))
	}
	if sr.total > len(sr.rows) {
		if a.ssSort.Get() == 0 {
			return trf("sessionsNewest", len(sr.rows), sr.total)
		}
		// The string names the top N only: the total would be an extra
		// argument it has no placeholder for.
		return trf("sessionsTopN", len(sr.rows))
	}
	return trn("sessionsCount", sr.total)
}

// sessionTitle is a session's title, or its tool and id without one.
func sessionTitle(r query.SessionRow) string {
	if r.Title != "" {
		return r.Title
	}
	id := r.SessionID
	if len(id) > 8 {
		id = id[:8]
	}
	return r.Harness.DisplayName() + " · " + id
}

// projectName is the last element of a project path.
func projectName(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			if i == len(p)-1 {
				p = p[:i]
				continue
			}
			return p[i+1:]
		}
	}
	return p
}

// costText is a cost, saying when none of it could be priced.
func costText(cost float64, unpriced, requests int64) string {
	return costTextMoney(displayCurrency{sym: curSym, rate: curRate}, cost, unpriced, requests)
}

func costTextMoney(c displayCurrency, cost float64, unpriced, requests int64) string {
	if requests > 0 && unpriced == requests {
		return tr("unpriced")
	}
	return fmtMoney(c, cost)
}

func (a *App) sessionPane() {
	ui.Dynamic(func() {
		d := a.sd.Get()
		if d.key == "" {
			emptyState(tr("pickSession"), tr("pickSessionHint"))
			return
		}
		r := d.row
		now := a.now()
		ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Padding(0, 28, 28, 24), s.Gap(16), s.MaxWidth(1240), s.Width(s.Fill), s.AlignSelf(s.Center)).Children(func() {
				ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
					toolBadge(r.Harness, 34)
					ui.Column().Style(s.Gap(3), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						ui.Text(sessionTitle(r)).Style(s.Font(display), s.FontSize(19), s.FontWeight(s.Bold), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"))
						meta := r.Harness.DisplayName()
						if r.Project != "" {
							meta += " · " + r.Project
						}
						caption(meta).Style(s.SingleLine(true), s.Ellipsis("…"))
					})
					if isLive(now, r) {
						livePill(trf("runningAgo", fmtAgo(now, r.UpdatedAt)))
					}
				})
				errorLine(d.err)
				ui.Row().Style(s.Gap(12)).Children(func() {
					kpi(tr("apiEquivalent"), func() string { return costTextMoney(curSig.Get(), r.CostUSD, r.Unpriced, r.Requests) })
					kpi(tr("tokens"), fmtTokens(shown(r.Tokens)))
					kpi(tr("requests"), fmtInt(r.Requests))
					kpi(tr("hitRate"), fmtPct(r.Tokens.HitRate()))
					kpi(tr("duration"), fmtDuration(d.span))
				})
				end := fmtDateTime(r.UpdatedAt)
				if isLive(now, r) {
					end = tr("now")
				}
				caption(fmtDateTime(r.StartedAt) + " → " + end).Style(s.FontSize(11))
				if !d.ready {
					emptyState(tr("loading"), "")
					return
				}
				// The chart and the model shares follow the metric switch:
				// API cost or tokens, whichever the reader wants to see.
				ui.Dynamic(func() {
					metric := a.sdMetric.Get()
					cur := curSig.Get()
					hasChart := len(d.events) > 1
					if hasChart {
						a.sessionChart(d, cur, metric)
					}
					if len(r.Breakdown) > 0 {
						el, _ := rcard(0, false)
						el.Children(func() {
							cardTitle(tr("byModel"), func() {
								if !hasChart {
									pills("sd-metric", a.sdMetric, false, nil, tr("metricCost"), tr("metricTokens"))
								}
							})
							models := d.breakdownByCost
							if metric == 1 {
								models = d.breakdownByTokens
							}
							if len(models) == 0 {
								models = r.Breakdown
							}
							for i, b := range models {
								label := b.Model
								if b.Provider != "" {
									label += "  ·  " + b.Provider
								}
								cost := costTextMoney(cur, b.CostUSD, b.Unpriced, b.Requests)
								tokens := fmtTokens(shown(b.Tokens))
								if metric == 1 {
									shareRow(nil, label, tokens, cost, frac(float64(shown(b.Tokens)), float64(shown(r.Tokens))), seriesAt(i))
								} else {
									shareRow(nil, label, cost, tokens, frac(b.CostUSD, r.CostUSD), seriesAt(i))
								}
							}
						})
					}
				})
				if len(d.children) > 0 {
					el, _ := rcard(1, false)
					el.Children(func() {
						cardTitle(trf("subagentsN", len(d.children)), nil)
						for _, k := range d.children {
							kid := k
							ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(4, 6), s.Radius(8), s.Hover(s.Background(colHover))).Children(func() {
								ui.Text(sessionTitle(kid)).Style(s.FontSize(13), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0), s.MinWidth(0))
								caption(fmtTokens(shown(kid.Tokens))).Style(tabularStyle)
								ui.Text(func() string {
									return costTextMoney(curSig.Get(), kid.CostUSD, kid.Unpriced, kid.Requests)
								}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colInk), tabularStyle)
							})
						}
					})
				}
				a.requestTable(d)
			})
		})
	})
}

// sessionChart is the session's running cost (metric 0) or running tokens
// (metric 1) over its requests.
func (a *App) sessionChart(d sessionDetail, cur displayCurrency, metric int) {
	n := len(d.events)
	xs := make([]float64, n)
	t0 := d.events[0].Timestamp
	for i, e := range d.events {
		xs[i] = e.Timestamp.Sub(t0).Seconds()
	}
	// vals is what the step line plots; tokens only when they line up with
	// the events, or a stale detail would draw against the wrong requests.
	vals, col, title := d.cum, colAccent, tr("costOverTime")
	format := func(v float64) string { return fmtMoneyShort(cur, v) }
	if metric == 1 && len(d.cumTokens) == n {
		vals = make([]float64, n)
		for i, t := range d.cumTokens {
			vals[i] = float64(t)
		}
		col, title = colAccent2, tr("tokensOverTime")
		format = func(v float64) string { return fmtTokens(int64(v)) }
	}
	hi := vals[n-1]
	if hi <= 0 {
		hi = 1
	}
	span := max(xs[n-1], 1)
	x := chart.NewLinear(0, span)
	y := chart.NewLinear(0, hi).Nice(4)
	y.Format = format
	yt := y.Ticks(4)
	var xt []chart.Tick
	for _, f := range []float64{0, 0.5, 1} {
		xt = append(xt, chart.Tick{At: x.At(span * f), Label: d.events[0].Timestamp.Add(time.Duration(span*f) * time.Second).Format("15:04")})
	}
	el, _ := rcard(2, false)
	el.Children(func() {
		cardTitle(title, func() {
			pills("sd-metric", a.sdMetric, false, nil, tr("metricCost"), tr("metricTokens"))
		})
		chart.Plot(chart.Axes{Left: yt, Bottom: xt, Gap: 8, Label: func(_ chart.Side, t chart.Tick) {
			ui.Text(t.Label).Style(s.NoWrap(true), s.FontSize(11), s.TextColor(colMuted), tabularStyle)
		}}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				for _, t := range yt {
					p.Line(r.X, chart.Y(r, t.At), r.X+r.W, chart.Y(r, t.At), 1, colLine)
				}
				// A step line: the total rises at each request.
				path := &ui.Path{}
				fill := &ui.Path{}
				px := func(i int) float32 { return chart.X(r, x.At(xs[i])) }
				py := func(v float64) float32 { return chart.Y(r, y.At(v)) }
				path.MoveTo(px(0), py(0))
				fill.MoveTo(px(0), py(0))
				prev := 0.0
				for i := range xs {
					path.LineTo(px(i), py(prev))
					path.LineTo(px(i), py(vals[i]))
					fill.LineTo(px(i), py(prev))
					fill.LineTo(px(i), py(vals[i]))
					prev = vals[i]
				}
				fill.LineTo(px(n-1), py(0))
				fill.Close()
				p.FillPathGradient(fill, ui.LinearGradient{From: col.Alpha(0.22), To: col.Alpha(0.02), Angle: 180})
				p.StrokePath(path, 2, col)
			})
		}).Label(title).Style(s.Height(164))
	})
}

type requestItem struct {
	idx int
	ev  query.AttributedEvent
}

// requestTable lists the session's requests, newest first.
func (a *App) requestTable(d sessionDetail) {
	n := len(d.events)
	if n == 0 {
		return
	}
	items := make([]requestItem, n)
	for i := range n {
		items[i] = requestItem{idx: i, ev: d.events[n-1-i]}
	}
	el, _ := rcard(3, false)
	el.Style(s.Gap(8)).Children(func() {
		cardTitle(trn("requestsN", n), nil)
		ui.Row().Style(s.Gap(10), s.Padding(0, 8, 6, 8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colLine)).Children(func() {
			col := func(label string, w float32) {
				caption(label).Style(s.FontSize(11), s.Width(w), s.TextAlign(s.End), s.NoWrap(true))
			}
			caption(tr("time")).Style(s.FontSize(11), s.Width(64), s.NoWrap(true))
			caption(tr("model")).Style(s.FontSize(11), s.Grow(1), s.Basis(0), s.NoWrap(true))
			col(tr("input"), 70)
			col(tr("output"), 70)
			col(tr("cacheRead"), 80)
			col(tr("cost"), 70)
		})
		// The table holds at most a screenful; long sessions scroll inside it.
		ui.List(items, func(it requestItem) int { return it.idx }, func(it requestItem, _ ui.ListRow) {
			e := it.ev
			rowSt := s.Of(s.Gap(10), s.Padding(6, 8), s.Radius(7), s.Align(s.Center), s.Hover(s.Background(colHover)))
			if it.idx%2 == 1 {
				rowSt = s.Of(rowSt, s.Background(colRowStripe))
			}
			ui.Row().Style(rowSt).Children(func() {
				num := func(text string, w float32) {
					ui.Text(text).Style(s.FontSize(12), s.TextColor(colInk), tabularStyle, s.Width(w), s.TextAlign(s.End), s.NoWrap(true))
				}
				caption(e.Timestamp.Format("15:04:05")).Style(tabularStyle, s.Width(64), s.NoWrap(true))
				ui.Text(e.Model).Style(s.FontSize(12), s.TextColor(colInk), s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
				num(fmtTokens(e.Tokens.Input), 70)
				num(fmtTokens(e.Tokens.Output+e.Tokens.Reasoning), 70)
				num(fmtTokens(e.Tokens.CacheRead), 80)
				ui.Text(func() string {
					if !e.Priced {
						return "—"
					}
					return fmtMoney(curSig.Get(), e.Cost)
				}).Style(s.FontSize(12), s.TextColor(colInk), tabularStyle, s.Width(70), s.TextAlign(s.End), s.NoWrap(true))
			})
		}).RowHeight(30).Label(tr("requests")).Style(s.Height(float32(min(n, 12))*30+4), s.Width(s.Fill))
	})
}

// isLive tells whether a session made a request in the last minutes, as
// the overview's running sessions are picked.
func isLive(now time.Time, r query.SessionRow) bool {
	return now.Sub(r.UpdatedAt) <= activeWindow
}

// livePill is a green pill with a breathing dot: running.
func livePill(text string) {
	ui.Row().Style(
		s.Gap(6), s.Align(s.Center), s.Padding(4, 10, 4, 8), s.Radius(12),
		s.Background(colGood.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(colGood.Alpha(0.20)), s.NoShrink(true),
	).Children(func() {
		liveDot()
		ui.Text(text).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(colGood), s.NoWrap(true))
	})
}
