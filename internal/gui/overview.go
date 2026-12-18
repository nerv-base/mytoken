package gui

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/mytoken/internal/model"
	"github.com/nerv-base/mytoken/internal/query"
)

func (a *App) overviewPage() {
	pageHeader(tr("overview"), func() {
		caption(func() string {
			_ = a.ov.Get()
			now := a.now()
			return fmtDate(now) + " " + weekday(now) + " · " + tr("costNoteShort")
		})
	})
	errorBanner(func() string { return a.ov.Get().err })
	ui.Show(func() bool { return a.ov.Get().ready }, func() {
		hasData := func() bool {
			ov := a.ov.Get()
			return ov.days != nil || ov.month.Requests > 0 || ov.lastMonth.Requests > 0
		}
		ui.Show(hasData, func() {
			ui.Row().Style(s.Gap(16), s.Align(s.Stretch)).Children(func() {
				a.todayCard().Style(s.Grow(1), s.Basis(0))
				a.liveCard()
			})
			a.tokenUsageCard()
			a.spendCard()
			// The card stays while a provider can be signed in to, so an
			// installed but signed-out tool has somewhere to sign in.
			ui.Show(func() bool { return len(a.quotas.Get()) > 0 || len(a.quotaAuth.Get()) > 0 }, func() {
				a.quotaCard()
			})
			ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(8, 2, 0, 2)).Children(func() {
				ui.Text(tr("breakdown")).Style(s.Font(display), s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(colInk))
				ui.Spacer()
				pills("ov-break-metric", a.ovBreakMetric, false, nil, tr("metricCost"), tr("metricTokens"))
				pills("ov-range", a.chartRange, false, nil, tr("range7"), tr("range30"), tr("range90"))
			})
			ui.Row().Style(s.Gap(16), s.Align(s.Stretch)).Children(func() {
				a.toolShare().Style(s.Grow(1), s.Basis(0))
				a.modelShare().Style(s.Grow(1), s.Basis(0))
				a.tokensCard().Style(s.Grow(1), s.Basis(0))
			})
		}, func() {
			emptyState(tr("noData"), tr("noDataHint"))
		})
	}, func() {
		emptyState(tr("loading"), "")
	})
}

// ---------- today ----------

func (a *App) todayCard() ui.Element {
	el, rv := rcard(0, true)
	return el.Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(tr("todaySpend")+" · "+tr("apiEquivalent")).Style(s.FontSize(13), s.TextColor(colMuted))
			ui.Spacer()
			deltaPill(func() (float64, float64) {
				ov := a.ov.Get()
				return ov.today.CostUSD, ov.yesterday.CostUSD
			}, tr("vsYesterday"))
		})
		heroNum(rv, func() float64 { return a.ov.Get().today.CostUSD }, func(v float64) string {
			return fmtMoney(curSig.Get(), v)
		}, 44)
		ui.Row().Style(s.Gap(12)).Children(func() {
			statNumStatic(rv, tr("tokens"), func() float64 { return float64(shown(a.ov.Get().today.Tokens)) }, func(v float64) string { return fmtTokens(int64(v)) })
			statNumStatic(rv, tr("requests"), func() float64 { return float64(a.ov.Get().today.Requests) }, func(v float64) string { return fmtInt(int64(math.Round(v))) })
			statNumStatic(rv, tr("sessionsN"), func() float64 { return float64(a.ov.Get().today.Sessions) }, func(v float64) string { return fmtInt(int64(math.Round(v))) })
			statNumStatic(rv, tr("hitRate"), func() float64 { return a.ov.Get().today.Tokens.HitRate() }, fmtPct)
		})

		// Today, hour by hour, added up — with interactive hover inspection.
		prog := ui.NewAnimated(0, delayed(ui.Animation{Duration: 1200 * time.Millisecond, Ease: easeOut}, rv.delay+200*time.Millisecond))
		ui.Watch(rv.isSeen, func(seen, _ bool) {
			if seen {
				prog.Animate(1, delayed(ui.Animation{Duration: 1200 * time.Millisecond, Ease: easeOut}, rv.delay+200*time.Millisecond))
			}
		})
		ptrX := ui.NewSignal(float32(-1))
		box := ui.Box().Style(s.Width(s.Fill), s.Height(74)).
			OnPointerMove(func(x, _ float32) { ptrX.Set(x) }).
			OnHover(func(in bool) {
				if !in {
					ptrX.Set(-1)
				}
			})
		ui.Effect(func() {
			_ = a.ov.Get()
			_ = curSig.Get()
			_ = prog.Get()
			_ = ptrX.Get()
			box.Repaint()
		})
		labels := []string{"0", "6", "12", "18", "24"}
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			ov := a.ov.Peek()
			cur := curSig.Peek()
			pr := prog.Peek()
			px := ptrX.Peek()
			now := a.now()
			cum := make([]float64, 1, now.Hour()+2)
			for h := 0; h <= now.Hour() && h < 24; h++ {
				cum = append(cum, cum[len(cum)-1]+ov.hours[h].cost)
			}
			fracNow := (float64(now.Hour()) + float64(now.Minute())/60) / 24
			ch := r.H - 16
			p.Fill(ui.Rect{X: r.X, Y: r.Y + ch, W: r.W, H: 1}, colLine, 0)
			for i, l := range labels {
				x := r.X + r.W*float32(i)/4
				drawTextCentered(p, x, r.Y+ch+4, r.X, r.X+r.W, l, 10.5, colFaint)
			}
			top := cum[len(cum)-1]
			if top <= 0 {
				return
			}
			n := len(cum)
			xs := make([]float32, n)
			ys := make([]float32, n)
			for i := range n {
				f := float64(i) / 24
				if i == n-1 {
					f = fracNow
				}
				xs[i] = r.X + r.W*float32(f)
				ys[i] = r.Y + 6 + (ch-6)*float32(1-cum[i]/top)
			}
			var path ui.Path
			path.MoveTo(xs[0], ys[0])
			for i := 1; i < n; i++ {
				path.LineTo(xs[i], ys[i])
			}
			clip := ui.Rect{X: r.X, Y: r.Y, W: (xs[n-1] - r.X + 8) * pr, H: r.H}
			p.Clip(clip, 0, func() {
				fill := path
				fill.LineTo(xs[n-1], r.Y+ch)
				fill.LineTo(xs[0], r.Y+ch)
				fill.Close()
				p.FillPathGradient(&fill, ui.LinearGradient{From: colAccent.Alpha(0.22), To: colAccent.Alpha(0), Angle: 180, Oklab: true})
				p.StrokePathGradient(&path, 2, ui.LinearGradient{From: colAccent2, To: colAccent, Angle: 90, Oklab: true})
			})
			if pr > 0.95 {
				x, y := xs[n-1], ys[n-1]
				p.FillPath((&ui.Path{}).Circle(x, y, 4.5), colCard)
				p.FillPath((&ui.Path{}).Circle(x, y, 3), colAccent)
			}
			if px >= 0 && r.W > 0 {
				h := int(math.Round(float64(px / r.W * 24)))
				h = max(0, min(now.Hour(), h))
				hx := xs[min(h+1, n-1)]
				hy := ys[min(h+1, n-1)]
				p.Fill(ui.Rect{X: hx - 0.5, Y: r.Y + 4, W: 1, H: ch - 4}, colInk.Alpha(0.18), 0)
				p.FillPath((&ui.Path{}).Circle(hx, hy, 4.5), colCard)
				p.FillPath((&ui.Path{}).Circle(hx, hy, 3), colAccent)
				lines := []string{
					fmt.Sprintf("%02d:00", h),
					fmtMoney(cur, cum[min(h+1, n-1)]),
				}
				if ov.hours[h].cost > 0 {
					lines = append(lines, "+"+fmtMoney(cur, ov.hours[h].cost))
				}
				tooltip(p, hx, r.Y+2, r, lines, 1)
			}
		})
	})
}

// deltaPill compares a value with an earlier one: more is warm, less cool.
func deltaPill(vals func() (now, before float64), label string) {
	ui.Show(func() bool {
		_, before := vals()
		return before > 0
	}, func() {
		col := func() s.Color {
			now, before := vals()
			if before <= 0 {
				return colMuted
			}
			d := now/before - 1
			switch {
			case d > 0.005:
				return colWarn
			case d < -0.005:
				return colGood
			}
			return colMuted
		}
		ui.Text(func() string {
			now, before := vals()
			if before <= 0 {
				return ""
			}
			d := now/before - 1
			arrow := "→"
			switch {
			case d > 0.005:
				arrow = "↑"
			case d < -0.005:
				arrow = "↓"
			}
			return fmt.Sprintf("%s %.0f%% %s", arrow, math.Abs(d)*100, label)
		}).Style(
			s.FontSize(12), s.FontWeight(s.Weight(650)), s.TextColor(col),
			s.Padding(3, 9), s.Radius(10),
			s.Background(func() s.Color { return col().Alpha(0.12) }),
			s.NoWrap(true),
		)
	})
}

func stat(label string, value func() string) {
	ui.Column().Style(s.Gap(3)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(colMuted), s.NoWrap(true))
		ui.Text(value).Style(s.Font(display), s.FontSize(16), s.FontWeight(s.Weight(650)), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
	})
}

// ---------- spend ----------

// spendCard answers whether the month runs above or below the last, and
// when today's money went.
func (a *App) spendCard() {
	el, rv := rcard(3, false)
	el.Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(tr("spend")).Style(cardTitleStyle)
			ui.Spacer()
			pills("spend-tab", a.spendTab, false, nil, tr("burnup"), tr("todayClock"))
		})
		ui.DynamicOn(a.spendTab.Get, func(tab int) {
			ui.Column().Style(
				s.Gap(14),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}, Opacity: true, Pose: true}),
				s.Enter(s.Y(6), s.Opacity(0)),
			).Children(func() {
				if tab == 1 {
					a.clock(rv)
				} else {
					a.burnup(rv)
				}
			})
		})
	})
}

// burnup is this month's cost added up day by day, last month's as a
// ghost behind it and a dashed forecast to the month's end; under it one
// capsule shows which tools the money went to.
func (a *App) burnup(rv reveal) {
	ui.Show(func() bool { return len(a.ov.Get().monthCum) > 0 }, func() {
		now := a.now()
		mon := monthStart(now)
		lastMon := mon.AddDate(0, -1, 0)
		monthDays := mon.AddDate(0, 1, -1).Day()
		lastName, thisName := fmtMonth(lastMon), fmtMonth(now)

		spentFn := func() float64 {
			cur := a.ov.Get().monthCum
			if len(cur) == 0 {
				return 0
			}
			return cur[len(cur)-1]
		}
		lastTotalFn := func() float64 {
			last := a.ov.Get().lastCum
			if len(last) == 0 {
				return 0
			}
			return last[len(last)-1]
		}
		forecastFn := func() float64 {
			return max(a.ov.Get().forecast, spentFn())
		}

		ui.Row().Style(s.Gap(36), s.Align(s.End), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text(trf("monthSpent", thisName)).Style(s.FontSize(12.5), s.TextColor(colMuted))
				heroNum(rv, spentFn, func(v float64) string { return fmtMoney(curSig.Get(), v) }, 32)
			})
			ui.Show(func() bool { return lastTotalFn() > 0 }, func() {
				deltaFn := func() (d, same float64) {
					ov := a.ov.Get()
					dayNo := len(ov.monthCum)
					if dayNo == 0 || len(ov.lastCum) == 0 {
						return 0, 0
					}
					same = ov.lastCum[min(dayNo, len(ov.lastCum))-1]
					return ov.monthCum[dayNo-1] - same, same
				}
				deltaCol := func() s.Color {
					d, _ := deltaFn()
					if d > 0 {
						return colWarn
					}
					return colGood
				}
				ui.Column().Style(s.Gap(4), s.Padding(0, 0, 4, 0)).Children(func() {
					ui.Text(trf("vsSamePeriod", lastName)).Style(s.FontSize(12.5), s.TextColor(colMuted))
					ui.Row().Style(s.Gap(6), s.Align(s.End)).Children(func() {
						countNum(rv, func() float64 {
							d, _ := deltaFn()
							return math.Abs(d)
						}, func(v float64) string {
							return fmtMoney(curSig.Get(), v)
						}, s.Of(s.Font(display), s.FontSize(17), s.FontWeight(s.Weight(650)), s.TextColor(deltaCol), tabularStyle, s.NoWrap(true)))
						ui.Show(func() bool {
							_, same := deltaFn()
							return same > 0
						}, func() {
							ui.Text(func() string {
								d, same := deltaFn()
								if same <= 0 {
									return ""
								}
								word := tr("deltaLess")
								if d > 0 {
									word = tr("deltaMore")
								}
								return fmt.Sprintf("%s %.0f%%", word, math.Abs(d)/same*100)
							}).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(deltaCol), s.NoWrap(true), s.Padding(0, 0, 2, 0))
						})
					})
				})
			})
			ui.Column().Style(s.Gap(4), s.Padding(0, 0, 4, 0)).Children(func() {
				ui.Text(tr("atThisPace")).Style(s.FontSize(12.5), s.TextColor(colMuted))
				countNum(rv, forecastFn, func(v float64) string {
					return fmtMoney(curSig.Get(), v)
				}, s.Of(s.Font(display), s.FontSize(17), s.FontWeight(s.Weight(650)), s.TextColor(colInk), tabularStyle, s.NoWrap(true)))
			})
			ui.Show(func() bool { return lastTotalFn() > 0 }, func() {
				ui.Column().Style(s.Gap(4), s.Padding(0, 0, 4, 0)).Children(func() {
					ui.Text(trf("monthTotal", lastName)).Style(s.FontSize(12.5), s.TextColor(colMuted))
					ui.Text(func() string {
						return fmtMoney(curSig.Get(), lastTotalFn())
					}).Style(s.Font(display), s.FontSize(17), s.FontWeight(s.Weight(650)), s.TextColor(colMuted), tabularStyle, s.NoWrap(true))
				})
			})
		})

		prog := ui.NewAnimated(0, delayed(ui.Animation{Duration: 1300 * time.Millisecond, Ease: easeOut}, rv.delay+120*time.Millisecond))
		ghost := ui.NewAnimated(0, delayed(ui.Animation{Duration: 850 * time.Millisecond, Ease: easeOut}, rv.delay))
		ui.Watch(rv.isSeen, func(seen, _ bool) {
			if seen {
				prog.Animate(1, delayed(ui.Animation{Duration: 1300 * time.Millisecond, Ease: easeOut}, rv.delay+120*time.Millisecond))
				ghost.Animate(1, delayed(ui.Animation{Duration: 850 * time.Millisecond, Ease: easeOut}, rv.delay))
			}
		})

		const right, bottom = 56, 22
		hovDay := ui.NewSignal(-1)
		hx := ui.AnimateTo(func() float32 {
			h := hovDay.Get()
			if h > 0 {
				return float32(h)
			}
			return float32(max(len(a.ov.Get().monthCum), 1))
		}, snappy)
		ha := ui.AnimateTo(func() float32 {
			if hovDay.Get() > 0 {
				return 1
			}
			return 0
		}, quick)

		var box ui.Element
		box = ui.Box().Style(s.Width(s.Fill), s.Height(240)).
			OnPointerMove(func(px, _ float32) {
				w := box.Bounds().W - right
				if w > 0 {
					h := int(math.Round(float64(px/w*float32(monthDays-1)))) + 1
					hovDay.Set(max(1, min(monthDays, h)))
				}
			}).
			OnHover(func(in bool) {
				if !in {
					hovDay.Set(-1)
				}
			})
		ui.Effect(func() {
			_ = a.ov.Get()
			_ = a.active.Get()
			_ = curSig.Get()
			_ = prog.Get()
			_ = ghost.Get()
			_ = hx.Get()
			_ = ha.Get()
			box.Repaint()
		})
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			ov := a.ov.Peek()
			curM := curSig.Peek()
			cur, last := ov.monthCum, ov.lastCum
			dayNo := len(cur)
			if dayNo == 0 {
				return
			}
			spent := cur[dayNo-1]
			lastDays := len(last)
			lastTotal := 0.0
			if lastDays > 0 {
				lastTotal = last[lastDays-1]
			}
			forecast := max(ov.forecast, spent)
			peak := max(forecast, lastTotal) * 1.05
			top, step := niceTop(peak)
			pr := prog.Peek()
			gh := ghost.Peek()
			haV := ha.Peek()
			hxV := hx.Peek()
			breathe := len(a.active.Peek()) > 0 && !p.ReduceMotion()

			pw, ph := r.W-right, r.H-bottom
			x0, y0 := r.X, r.Y+6
			ph -= 6
			xAt := func(day float64) float32 { return x0 + pw*float32((day-1)/float64(max(monthDays-1, 1))) }
			yAt := func(v float64) float32 { return y0 + ph - ph*float32(v/top) }
			for v := 0.0; v <= top+step/2; v += step {
				y := yAt(v)
				p.Fill(ui.Rect{X: x0, Y: y, W: pw, H: 1}, colLine, 0)
				drawText(p, x0+pw+10, y-7, fmtMoneyShort(curM, v), 10.5, colFaint)
			}
			for _, d := range []int{1, 8, 15, 22, monthDays} {
				l := trf("dayN", d)
				drawTextCentered(p, xAt(float64(d)), y0+ph+7, x0, x0+pw, l, 10.5, colFaint)
			}

			// last month, a ghost
			if gn := int(float32(lastDays) * gh); gn > 1 {
				var gp ui.Path
				gp.MoveTo(xAt(1), yAt(0))
				for i := range gn {
					gp.LineTo(xAt(float64(min(i+1, monthDays))), yAt(last[i]))
				}
				p.StrokePath(&gp, 1.5, colMuted.Alpha(0.45))
				if gh > 0.98 {
					x, y := xAt(float64(min(lastDays, monthDays))), yAt(lastTotal)
					drawTextRight(p, x-4, y+6, lastName, 11, colMuted)
				}
			}

			// this month, drawn in
			xs := make([]float32, dayNo)
			ys := make([]float32, dayNo)
			for i := range dayNo {
				xs[i], ys[i] = xAt(float64(i+1)), yAt(cur[i])
			}
			var line ui.Path
			line.MoveTo(xAt(1), yAt(0))
			for i := range dayNo {
				line.LineTo(xs[i], ys[i])
			}
			trim := min(pr*1.15, 1)
			clip := ui.Rect{X: r.X, Y: r.Y, W: (xs[dayNo-1] - r.X + 10) * trim, H: r.H}
			p.Clip(clip, 0, func() {
				fill := line
				fill.LineTo(xs[dayNo-1], y0+ph)
				fill.LineTo(xAt(1), y0+ph)
				fill.Close()
				p.FillPathGradient(&fill, ui.LinearGradient{From: colAccent.Alpha(0.24), To: colAccent.Alpha(0), Angle: 180, Oklab: true})
				p.StrokePathGradient(&line, 2.5, ui.LinearGradient{From: colAccent2, To: colAccent, Angle: 90, Oklab: true})
			})

			// the forecast, dashed, once the line arrives
			if pr > 0.85 && dayNo < monthDays {
				al := float32(clamp01(float64(pr-0.85) / 0.15))
				xa, ya := xs[dayNo-1], ys[dayNo-1]
				xb, yb := xAt(float64(monthDays)), yAt(forecast)
				dx, dy := xb-xa, yb-ya
				segLen := float32(math.Hypot(float64(dx), float64(dy))) / 28
				var d ui.Path
				d.MoveTo(xa, ya)
				d.LineTo(xb, yb)
				d.Dash(0, segLen, segLen)
				p.StrokePath(&d, 1.75, colAccent.Alpha(0.6*al))
				p.FillPath((&ui.Path{}).Circle(xb, yb, 4), colCard)
				p.StrokePath((&ui.Path{}).Circle(xb, yb, 4), 1.75, colAccent.Alpha(0.75*al))
				lbl := tr("projected") + " " + fmtMoneyShort(curM, forecast)
				drawTextRight(p, xb-8, yb-22, lbl, 11.5, colAccent.Alpha(al))
			}
			if pr > 0.85 {
				// today
				xa, ya := xs[dayNo-1], ys[dayNo-1]
				if breathe {
					t := float64(p.Now().UnixMilli()%2400) / 2400
					k := float32(0.5 + 0.5*math.Sin(t*2*math.Pi))
					p.FillPath((&ui.Path{}).Circle(xa, ya, 7+5*k), colAccent.Alpha(0.22*(1-k)))
					p.RepaintAfter(liveFrame)
				}
				p.FillPath((&ui.Path{}).Circle(xa, ya, 5), colCard)
				p.FillPath((&ui.Path{}).Circle(xa, ya, 3.2), colAccent)
			}

			// hover: a rule and the two months side by side
			if haV > 0.01 {
				d := float64(hxV)
				x := xAt(d)
				p.Fill(ui.Rect{X: x - 0.5, Y: y0, W: 1, H: ph}, colInk.Alpha(0.18*haV), 0)
				di := max(1, min(monthDays, int(math.Round(d))))
				lines := []string{fmt.Sprintf("%s %s", thisName, trf("dayN", di))}
				if di <= dayNo {
					lines = append(lines, tr("thisMonth")+"  "+fmtMoney(curM, cur[di-1]))
				} else {
					perDay := (forecast - spent) / float64(max(monthDays-dayNo, 1))
					lines = append(lines, tr("projected")+"  "+fmtMoney(curM, spent+perDay*float64(di-dayNo)))
				}
				if di <= lastDays {
					lines = append(lines, lastName+"  "+fmtMoney(curM, last[di-1]))
				}
				tooltip(p, x, y0+4, r, lines, haV)
			}
		})

		// where it went: one capsule, segments growing in turn
		type monthSplit struct {
			shown []query.Bucket
			other float64
			total float64
		}
		splitMemo := ui.NewMemoFunc(func() monthSplit {
			var ms monthSplit
			for i, b := range a.ov.Get().monthTools {
				ms.total += b.CostUSD
				if i < 5 {
					ms.shown = append(ms.shown, b)
				} else {
					ms.other += b.CostUSD
				}
			}
			return ms
		}, nil)

		ui.Show(func() bool { return splitMemo.Get().total > 0 }, func() {
			cv := ui.NewAnimated(0, delayed(ui.Animation{Duration: 1000 * time.Millisecond, Ease: easeOut}, rv.delay+400*time.Millisecond))
			ui.Watch(rv.isSeen, func(seen, _ bool) {
				if seen {
					cv.Animate(1, delayed(ui.Animation{Duration: 1000 * time.Millisecond, Ease: easeOut}, rv.delay+400*time.Millisecond))
				}
			})
			cp := ui.Box().Style(s.Width(s.Fill), s.Height(10))
			ui.Effect(func() {
				_ = splitMemo.Get()
				_ = cv.Get()
				cp.Repaint()
			})
			cp.Draw(func(p *ui.Painter, r ui.Rect) {
				ms := splitMemo.Peek()
				if ms.total <= 0 {
					return
				}
				k := cv.Peek()
				p.Clip(r, 5, func() {
					p.Fill(r, colWell, 5)
					x := r.X
					for _, b := range ms.shown {
						w := r.W * float32(b.CostUSD/ms.total) * k
						p.Fill(ui.Rect{X: x, Y: r.Y, W: max(w-2, 0), H: r.H}, harnessColor(model.Harness(b.Key)), 0)
						x += w
					}
					if ms.other > 0 {
						p.Fill(ui.Rect{X: x, Y: r.Y, W: r.W * float32(ms.other/ms.total) * k, H: r.H}, otherColor, 0)
					}
				})
			})
			ui.Dynamic(func() {
				ms := splitMemo.Get()
				ui.Row().Style(s.Gap(20), s.Wrap(true)).Children(func() {
					legend := func(col s.Color, name string, v float64) {
						ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
							ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(col))
							ui.Text(name).Style(s.FontSize(12.5), s.TextColor(colMuted), s.NoWrap(true))
							ui.Text(func() string {
								return fmtMoney(curSig.Get(), v)
							}).Style(s.FontSize(12.5), s.FontWeight(s.Weight(650)), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
						})
					}
					for _, b := range ms.shown {
						h := model.Harness(b.Key)
						legend(harnessColor(h), h.DisplayName(), b.CostUSD)
					}
					if ms.other > 0 {
						legend(otherColor, tr("other"), ms.other)
					}
				})
			})
		})
	})
}

// tooltip paints a crisp floating card of lines beside x, the first line muted.
func tooltip(p *ui.Painter, x, y float32, bounds ui.Rect, lines []string, alpha float32) {
	tw := float32(0)
	layouts := make([]*struct {
		w float32
		l string
	}, len(lines))
	for i, l := range lines {
		sh := p.ShapeText(l, s.FontSize(12), 0)
		tw = max(tw, sh.Width)
		layouts[i] = &struct {
			w float32
			l string
		}{w: sh.Width, l: l}
	}
	tw += 24
	th := float32(16 + 18*len(lines))
	tx := x + 12
	if tx+tw > bounds.X+bounds.W {
		tx = x - 12 - tw
	}
	if tx < bounds.X {
		tx = bounds.X + 4
	}
	ty := y
	if ty+th > bounds.Y+bounds.H {
		ty = max(bounds.Y+2, bounds.Y+bounds.H-th-2)
	}
	box := ui.Rect{X: tx, Y: ty, W: tw, H: th}
	p.Shadow(box, 10, 0, 4, 14, 0, s.RGBA(0, 0, 0, 0.16*alpha))
	p.Fill(box, colTip.Alpha(0.98*alpha), 10)
	p.Border(box, colTipBorder.Alpha(alpha), 1, 10)
	for i, item := range layouts {
		col := colInk
		if i == 0 {
			col = colMuted
		}
		drawText(p, tx+12, ty+8+float32(i)*18, item.l, 12, col.Alpha(alpha))
	}
}

// niceTop rounds v up to a tidy axis top and returns its step.
func niceTop(v float64) (float64, float64) {
	if v <= 0 {
		return 1, 0.25
	}
	mag := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		step := m * mag / 4
		if top := step * 4; top >= v {
			return top, step
		}
	}
	return 10 * mag, 2.5 * mag
}

// seg strokes a straight segment in any direction (Painter.Line only
// draws axis-aligned ones).
func seg(p *ui.Painter, x0, y0, x1, y1, w float32, col s.Color) {
	var path ui.Path
	path.MoveTo(x0, y0)
	path.LineTo(x1, y1)
	p.StrokePath(&path, w, col)
}

// clock is today on a 24-hour dial: each hour a bar outward, split by
// tool; pointing at an hour tells what it cost.
func (a *App) clock(rv reveal) {
	type clockStats struct {
		peak, total            float64
		busiest, first, active int
		nowHour                int
	}
	statsMemo := ui.NewMemo(func() clockStats {
		ov := a.ov.Get()
		now := a.now()
		st := clockStats{busiest: -1, first: -1, nowHour: now.Hour()}
		for h, d := range ov.hours {
			st.total += d.cost
			if d.cost > 0 {
				st.active++
				if st.first < 0 {
					st.first = h
				}
				if st.busiest < 0 || d.cost > ov.hours[st.busiest].cost {
					st.busiest = h
				}
			}
			st.peak = max(st.peak, d.cost)
		}
		return st
	})

	ui.Row().Style(s.Gap(36), s.Align(s.Center)).Children(func() {
		const size = 300
		const r0, r1 = 74, 120
		prog := ui.NewAnimated(0, delayed(ui.Animation{Duration: 1050 * time.Millisecond, Ease: easeOut}, rv.delay+80*time.Millisecond))
		ui.Watch(rv.isSeen, func(seen, _ bool) {
			if seen {
				prog.Animate(1, delayed(ui.Animation{Duration: 1050 * time.Millisecond, Ease: easeOut}, rv.delay+80*time.Millisecond))
			}
		})
		hovHour := ui.NewSignal(-1)
		hl := ui.AnimateTo(func() float32 {
			if hovHour.Get() >= 0 {
				return 1
			}
			return 0
		}, quick)

		box := ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true)).
			OnPointerMove(func(px, py float32) {
				dx, dy := float64(px-size/2), float64(py-size/2)
				if d := math.Hypot(dx, dy); d > r0-16 && d < r1+12 {
					ang := math.Atan2(dx, -dy)
					if ang < 0 {
						ang += 2 * math.Pi
					}
					hovHour.Set(int(ang/(2*math.Pi)*24) % 24)
					return
				}
				hovHour.Set(-1)
			}).
			OnHover(func(in bool) {
				if !in {
					hovHour.Set(-1)
				}
			})
		ui.Effect(func() {
			_ = a.ov.Get()
			_ = prog.Get()
			_ = hovHour.Get()
			_ = hl.Get()
			box.Repaint()
		})
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			ov := a.ov.Peek()
			st := statsMemo.Peek()
			pr := prog.Peek()
			hov := hovHour.Peek()
			hlV := hl.Peek()
			now := a.now()
			hours := ov.hours
			tools := ov.hourTools

			cx, cy := r.X+r.W/2, r.Y+r.H/2
			p.StrokePath(ringPath(cx, cy, r0-12), 1, colLine)
			p.StrokePath(ringPath(cx, cy, r1+6), 1, colLine)
			for h, d := range hours {
				ang := float64(h)/24*2*math.Pi + math.Pi/24
				dx, dy := float32(math.Sin(ang)), -float32(math.Cos(ang))
				k := float32(outQuint(float64(pr)*1.5 - float64(h)/24*0.5))
				dim := float32(1)
				if hov >= 0 && h != hov {
					dim = 1 - 0.6*hlV
				}
				if d.cost <= 0 || st.peak <= 0 {
					col := colWell
					if h > st.nowHour {
						col = colWell.Alpha(0.5)
					}
					seg(p, cx+dx*r0, cy+dy*r0, cx+dx*(r0+5), cy+dy*(r0+5), 6, col)
					continue
				}
				at := float32(r0)
				span := (r1 - r0) * k
				put := func(v float64, col s.Color) {
					l := float32(v/st.peak) * span
					if l < 0.5 {
						return
					}
					e := max(l-1.5, 0.5)
					seg(p, cx+dx*at, cy+dy*at, cx+dx*(at+e), cy+dy*(at+e), 9, col.Alpha(dim))
					at += l
				}
				for i, v := range d.tools {
					put(v, harnessColor(tools[i]))
				}
				put(d.other, otherColor)
			}
			// the hour hand: now
			fr := (float64(now.Hour()) + float64(now.Minute())/60) / 24
			hx, hy := pointOn(cx, cy, r1+6, float32(fr))
			p.FillPath((&ui.Path{}).Circle(hx, hy, 4.5), colCard)
			p.FillPath((&ui.Path{}).Circle(hx, hy, 3), colAccent)
			// Hours outside the dial, clear of the total in its middle.
			for _, l := range []int{0, 6, 12, 18} {
				ang := float64(l) / 24 * 2 * math.Pi
				x, y := cx+float32(math.Sin(ang))*(r1+20), cy-float32(math.Cos(ang))*(r1+20)
				lbl := fmt.Sprint(l)
				sh := p.ShapeText(lbl, s.FontSize(10.5), 0)
				p.Text(sh, x-sh.Width/2, y-7, colFaint)
			}
		}).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(1)).Children(func() {
				ui.Show(func() bool { return hovHour.Get() >= 0 }, func() {
					ui.Text(func() string {
						return fmt.Sprintf("%02d:00", max(hovHour.Get(), 0))
					}).Style(s.FontSize(11.5), s.TextColor(colMuted))
					ui.Text(func() string {
						h := hovHour.Get()
						if h < 0 || h >= 24 {
							return ""
						}
						return fmtMoney(curSig.Get(), a.ov.Get().hours[h].cost)
					}).Style(s.Font(display), s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(colInk), tabularStyle)
				}, func() {
					ui.Text(tr("today")).Style(s.FontSize(11.5), s.TextColor(colMuted))
					heroNum(rv, func() float64 { return statsMemo.Get().total }, func(v float64) string {
						return fmtMoney(curSig.Get(), v)
					}, 20)
				})
			})
		})

		ui.Column().Style(s.Gap(18), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(28), s.Wrap(true)).Children(func() {
				ui.Show(func() bool { return statsMemo.Get().busiest >= 0 }, func() {
					stat(tr("busiestHour"), func() string {
						st := statsMemo.Get()
						if st.busiest < 0 {
							return "—"
						}
						return fmt.Sprintf("%02d:00 · %s", st.busiest, fmtMoney(curSig.Get(), a.ov.Get().hours[st.busiest].cost))
					})
					stat(tr("startedAt"), func() string {
						return fmt.Sprintf("%02d:00", max(statsMemo.Get().first, 0))
					})
					stat(tr("activeHours"), func() string {
						return trf("hoursN", statsMemo.Get().active)
					})
				})
				stat(tr("thisHour"), func() string {
					st := statsMemo.Get()
					return fmtMoney(curSig.Get(), a.ov.Get().hours[st.nowHour].cost)
				})
			})
			ui.Dynamic(func() {
				ov := a.ov.Get()
				st := statsMemo.Get()
				ui.Column().Style(s.Gap(10)).Children(func() {
					for _, b := range ov.todayTools {
						if b.CostUSD <= 0 {
							continue
						}
						h := model.Harness(b.Key)
						cost := b.CostUSD
						ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
							toolBadge(h, 20)
							ui.Text(h.DisplayName()).Style(s.FontSize(13), s.TextColor(colInk), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
							ui.Spacer()
							ui.Text(fmtPct(frac(cost, st.total))).Style(s.FontSize(12), s.TextColor(colMuted), tabularStyle, s.NoWrap(true))
							ui.Text(func() string {
								return fmtMoney(curSig.Get(), cost)
							}).Style(s.FontSize(13), s.FontWeight(s.Weight(650)), s.TextColor(colInk), tabularStyle, s.NoWrap(true), s.MinWidth(64), s.TextAlign(s.End))
						})
					}
					if st.total == 0 {
						caption(tr("noUsageToday"))
					}
				})
			})
		})
	})
}

func outQuint(x float64) float64 { x = clamp01(x); return 1 - math.Pow(1-x, 5) }

// ---------- breakdown ----------

const shareRows = 6

func (a *App) toolShare() ui.Element {
	el, _ := rcard(4, true)
	return el.Children(func() {
		cardTitle(tr("byTool"), nil)
		ui.Dynamic(func() {
			ov := a.ov.Get()
			k := a.chartRange.Get()
			metric := a.ovBreakMetric.Get()
			rows := ov.byTool[k]
			total := ov.totals[k].CostUSD
			if metric == 1 {
				rows, total = ov.byToolTokens[k], float64(shown(ov.totals[k].Tokens))
			}
			c := curSig.Get()
			if len(rows) == 0 {
				caption(tr("noUsage"))
				return
			}
			for i, b := range rows {
				if i == shareRows {
					break
				}
				h := model.Harness(b.Key)
				if metric == 1 {
					f := frac(float64(shown(b.Tokens)), total)
					shareRow(func() { toolBadge(h, 18) }, h.DisplayName(), fmtTokens(shown(b.Tokens)), fmtPct(f), f, harnessColor(h))
				} else {
					f := frac(b.CostUSD, total)
					shareRow(func() { toolBadge(h, 18) }, h.DisplayName(), fmtMoney(c, b.CostUSD), fmtPct(f), f, harnessColor(h))
				}
			}
		})
	})
}

func (a *App) modelShare() ui.Element {
	el, _ := rcard(5, true)
	return el.Children(func() {
		cardTitle(tr("byModel"), nil)
		ui.Dynamic(func() {
			ov := a.ov.Get()
			k := a.chartRange.Get()
			metric := a.ovBreakMetric.Get()
			rows := ov.byModel[k]
			total := ov.totals[k].CostUSD
			if metric == 1 {
				rows, total = ov.byModelTokens[k], float64(shown(ov.totals[k].Tokens))
			}
			c := curSig.Get()
			if len(rows) == 0 {
				caption(tr("noUsage"))
				return
			}
			for i, b := range rows {
				if i == shareRows {
					break
				}
				label := b.Label
				if label == "" {
					label = b.Key
				}
				if metric == 1 {
					f := frac(float64(shown(b.Tokens)), total)
					shareRow(nil, label, fmtTokens(shown(b.Tokens)), fmtPct(f), f, seriesAt(i))
					continue
				}
				value := fmtMoney(c, b.CostUSD)
				if b.Unpriced == b.Requests && b.Requests > 0 {
					value = tr("unpriced")
				}
				shareRow(nil, label, value, fmtPct(frac(b.CostUSD, total)), frac(b.CostUSD, total), seriesAt(i))
			}
		})
	})
}

type tokenClass struct {
	key string
	v   int64
	col s.Color
}

// tokenClasses are the kinds of tokens and their colors: cache reads, by
// far the most, stay quiet.
func tokenClasses(tk model.Tokens) []tokenClass {
	return []tokenClass{
		{"input", tk.Input, colAccent},
		{"output", tk.Output, colAccent2},
		{"cacheRead", tk.CacheRead, colMuted.Alpha(0.35)},
		{"cacheWrite", tk.CacheWrite, s.Hex("#D9A54C")},
		{"reasoning", tk.Reasoning, s.Hex("#9A86DB")},
	}
}

// tokensCard is the range's tokens by kind around the cache hit rate.
func (a *App) tokensCard() ui.Element {
	el, rv := rcard(6, true)
	totalsFn := func() query.Totals {
		return a.ov.Get().totals[a.chartRange.Get()]
	}
	return el.Children(func() {
		cardTitle(tr("tokens"), func() {
			ui.Text(func() string {
				return fmtTokens(shown(totalsFn().Tokens))
			}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colInk), tabularStyle)
		})
		prog := ui.NewAnimated(0, delayed(ui.Animation{Duration: 950 * time.Millisecond, Ease: easeOut}, rv.delay+140*time.Millisecond))
		ui.Watch(rv.isSeen, func(seen, _ bool) {
			if seen {
				prog.Animate(1, delayed(ui.Animation{Duration: 950 * time.Millisecond, Ease: easeOut}, rv.delay+140*time.Millisecond))
			}
		})
		// Five animated class fractions so switching 7d/30d/90d morphs the donut.
		fr := make([]*ui.Animated, 5)
		for i := range fr {
			idx := i
			fr[i] = ui.AnimateTo(func() float32 {
				tk := totalsFn().Tokens
				tot := float64(tk.Total())
				if tot <= 0 {
					return 0
				}
				cl := tokenClasses(tk)
				return float32(float64(cl[idx].v) / tot)
			}, gentle)
		}

		ui.Row().Style(s.Gap(18), s.Align(s.Center)).Children(func() {
			donut := ui.Box().Style(s.Width(108), s.Height(108), s.NoShrink(true))
			ui.Effect(func() {
				_ = prog.Get()
				for _, f := range fr {
					_ = f.Get()
				}
				donut.Repaint()
			})
			donut.Draw(func(p *ui.Painter, r ui.Rect) {
				cx, cy := r.X+r.W/2, r.Y+r.H/2
				const w = 11
				rad := (min(r.W, r.H) - w) / 2
				p.StrokePath(ringPath(cx, cy, rad), w, colWell)
				pr := prog.Peek()
				cl := tokenClasses(a.ov.Peek().totals[a.chartRange.Peek()].Tokens)
				at := float32(0)
				for i, k := range cl {
					f := fr[i].Peek() * pr
					if f > 0.004 {
						p.StrokePath(ringPath(cx, cy, rad).Trim(at+0.002, at+f-0.002), w, k.col)
					}
					at += f
				}
			}).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					countNum(rv, func() float64 { return totalsFn().Tokens.HitRate() }, fmtPct,
						s.Of(s.Font(display), s.FontSize(19), s.FontWeight(s.Bold), s.TextColor(colInk), tabularStyle))
					ui.Text(tr("hitRate")).Style(s.FontSize(10.5), s.TextColor(colMuted))
				})
			})
			ui.Column().Style(s.Gap(7), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Dynamic(func() {
					classes := tokenClasses(totalsFn().Tokens)
					for _, k := range classes {
						if k.v == 0 && k.key == "reasoning" {
							continue
						}
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(k.col), s.NoShrink(true))
							ui.Text(tr(k.key)).Style(s.FontSize(12), s.TextColor(colMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
							ui.Spacer()
							ui.Text(fmtTokens(k.v)).Style(s.FontSize(12), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
						})
					}
				})
			})
		})
	})
}

func frac(v, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return v / total
}
