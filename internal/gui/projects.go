package gui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"github.com/nerv-base/mytoken/internal/model"
	"github.com/nerv-base/mytoken/internal/query"
)

// projectsPage lists projects by cost beside the chosen one.
func (a *App) projectsPage() {
	// Load project detail whenever selection changes (click or keyboard arrows).
	ui.Watch(a.pjSel.Get, func(key, _ string) {
		if key == "" {
			return
		}
		if a.pjd.Peek().key != key || !a.pjd.Peek().ready {
			a.pjd.Set(projectDetail{key: key})
			a.loadProjectDetail()
		}
	})

	ui.Row().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(sessionListWidth), s.Height(s.Fill), s.NoShrink(true), s.Padding(0, 14, 14, 20), s.Gap(10)).Children(func() {
			pageHeader(tr("projects"), nil)
			rangePicker("pj-range", a.rangeSel, true, a.rangeChanged)
			a.projectList()
		})
		ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(colLine), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
			a.projectPane()
		})
	})
}

func projectLabel(b query.Bucket) string {
	if b.Key == "" {
		return tr("noProject")
	}
	if n := projectName(b.Key); n != "" {
		return n
	}
	return b.Key
}

func (a *App) projectList() {
	errorBanner(func() string { return a.pj.Get().err })
	ui.Show(func() bool { return a.pj.Get().ready }, func() {
		rows := ui.NewMemoFunc(func() []query.Bucket { return a.pj.Get().rows }, nil)
		ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
			caption(func() string { return trf("projectsCount", len(rows.Get())) }).Style(s.FontSize(11))
			ui.List(rows, func(b query.Bucket) string { return b.Key }, func(b query.Bucket, _ ui.ListRow) {
				maxCost := a.pj.Peek().maxCost
				ui.Column().Style(s.Gap(6), s.Padding(9, 10)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Icon(icFolder).Style(s.FontSize(14), s.TextColor(colMuted), s.NoShrink(true))
						ui.Text(projectLabel(b)).Style(s.FontSize(13), s.FontWeight(s.Weight(560)), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0), s.MinWidth(0))
						ui.Text(func() string {
							return costTextMoney(curSig.Get(), b.CostUSD, b.Unpriced, b.Requests)
						}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
					})
					bar(frac(b.CostUSD, maxCost), colAccent, 4)
					caption(trf("projectSub", fmtInt(b.Sessions), fmtTokens(shown(b.Tokens)))).Style(s.FontSize(11), tabularStyle)
				})
			}).
				Select(a.pjSel).
				SelectionColor(colSelected).
				SelectionTextColor(colInk).
				RowStyle(listRowStyle).
				RowLabel(projectLabel).
				Label(tr("projects")).
				Style(s.Grow(1), s.Basis(0), s.Width(s.Fill))
		}, func() {
			emptyState(tr("noUsage"), "")
		})
	}, func() {
		emptyState(tr("loading"), "")
	})
}

func (a *App) projectPane() {
	ui.Dynamic(func() {
		sel := a.pjSel.Get()
		if sel == "" {
			emptyState(tr("pickProject"), "")
			return
		}
		d := a.pjd.Get()
		c := curSig.Get()
		ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Padding(0, 28, 28, 24), s.Gap(16), s.MaxWidth(1240), s.Width(s.Fill), s.AlignSelf(s.Center)).Children(func() {
				ui.Column().Style(s.Gap(3)).Children(func() {
					name := projectName(sel)
					if name == "" {
						name = tr("noProject")
					}
					ui.Text(name).Style(s.Font(display), s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"))
					caption(sel).Style(s.SingleLine(true), s.Ellipsis("…"))
				})
				errorLine(d.err)
				if !d.ready {
					emptyState(tr("loading"), "")
					return
				}
				t := d.total
				ui.Row().Style(s.Gap(12)).Children(func() {
					kpi(tr("apiEquivalent"), fmtMoney(c, t.CostUSD))
					kpi(tr("tokens"), fmtTokens(shown(t.Tokens)))
					kpi(tr("sessionsN"), fmtInt(t.Sessions))
					kpi(tr("hitRate"), fmtPct(t.Tokens.HitRate()))
				})
				if len(d.days) > 1 {
					a.projectChart(d, c)
				}
				ui.Row().Style(s.Gap(16), s.Align(s.Stretch)).Children(func() {
					el1, _ := rcard(0, false)
					el1.Style(s.Grow(1), s.Basis(0)).Children(func() {
						cardTitle(tr("byModel"), nil)
						for i, b := range d.byModel {
							if i == shareRows {
								break
							}
							shareRow(nil, b.Key, costTextMoney(c, b.CostUSD, b.Unpriced, b.Requests), fmtPct(frac(b.CostUSD, t.CostUSD)), frac(b.CostUSD, t.CostUSD), seriesAt(i))
						}
					})
					el2, _ := rcard(1, false)
					el2.Style(s.Grow(1), s.Basis(0)).Children(func() {
						cardTitle(tr("byTool"), nil)
						for i, b := range d.byTool {
							if i == shareRows {
								break
							}
							h := model.Harness(b.Key)
							shareRow(func() { toolBadge(h, 18) }, h.DisplayName(), fmtMoney(c, b.CostUSD), fmtPct(frac(b.CostUSD, t.CostUSD)), frac(b.CostUSD, t.CostUSD), harnessColor(h))
						}
					})
				})
				if len(d.sessions) > 0 {
					el3, _ := rcard(2, false)
					el3.Style(s.Gap(4)).Children(func() {
						cardTitle(tr("topSessions"), nil)
						now := a.now()
						for i, r := range d.sessions {
							if i == 12 {
								break
							}
							row := r
							ui.Row().Style(
								s.Gap(10), s.Padding(7, 9), s.Radius(8), s.Align(s.Center), s.Cursor(s.CursorPointer),
								s.Hover(s.Background(colHover)),
								s.Pressed(s.Scale(0.99)),
								ui.Animate(&ui.Transition{Animation: quick, Colors: true, Pose: true}),
							).OnClick(func() {
								a.showSession(row)
							}).Children(func() {
								toolBadge(row.Harness, 20)
								ui.Text(sessionTitle(row)).Style(s.FontSize(13), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0), s.MinWidth(0))
								caption(fmtAgo(now, row.UpdatedAt)).Style(s.NoWrap(true))
								ui.Text(costTextMoney(c, row.CostUSD, row.Unpriced, row.Requests)).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colInk), tabularStyle, s.Width(80), s.TextAlign(s.End))
							})
						}
					})
				}
			})
		})
	})
}

// showSession opens a session on the Sessions page.
func (a *App) showSession(r query.SessionRow) {
	a.ssQuery.Set("")
	a.ssTool.Set("")
	a.ssSel.Set(sessionKey(r.Harness, r.SessionID))
	a.page.Set("sessions")
	a.openSession(r)
	a.loadSessions()
}

func (a *App) projectChart(d projectDetail, c displayCurrency) {
	days := d.days
	labels := make([]string, len(days))
	hi := 0.0
	for i, p := range days {
		labels[i] = p.Day.Format("2006-01-02")
		hi = max(hi, p.CostUSD)
	}
	if hi == 0 {
		hi = 1
	}
	x := chart.NewBand(labels...).Padding(0.25, 0.04)
	y := chart.NewLinear(0, hi).Nice(3)
	y.Format = func(v float64) string { return fmtMoneyShort(c, v) }
	yt := y.Ticks(3)
	step := max(len(days)/6, 1)
	var xt []chart.Tick
	for i, t := range x.Ticks() {
		if (len(days)-1-i)%step == 0 {
			t.Label = fmtDate(days[i].Day)
			xt = append(xt, t)
		}
	}
	el, _ := rcard(3, false)
	el.Children(func() {
		cardTitle(tr("dailySpend"), nil)
		chart.Plot(chart.Axes{Left: yt, Bottom: xt, Gap: 8, Label: func(_ chart.Side, t chart.Tick) {
			ui.Text(t.Label).Style(s.NoWrap(true), s.FontSize(11), s.TextColor(colMuted), tabularStyle)
		}}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				for _, t := range yt {
					p.Line(r.X, chart.Y(r, t.At), r.X+r.W, chart.Y(r, t.At), 1, colLine)
				}
			})
			for i, pt := range days {
				if pt.CostUSD <= 0 {
					continue
				}
				chart.Rect(x.Band(i), y.Span(0, pt.CostUSD)).Style(
					s.Radius(3, 3, 0, 0), s.Background(colAccent),
					s.Hover(s.Background(colAccentHover)),
					barMove,
				).Tooltip(fmtDateYear(pt.Day) + "  " + fmtMoney(c, pt.CostUSD))
			}
		}).Label(tr("dailySpend")).Style(s.Height(154))
	})
}
