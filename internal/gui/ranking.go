package gui

import (
	"fmt"
	"math"
	"sort"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/mytoken/internal/model"
	"github.com/nerv-base/mytoken/internal/query"
)

var rankDims = []string{"dimTool", "dimModel", "dimProvider"}

var rankRowStyle = s.Of(
	s.Gap(12), s.Align(s.Center), s.Padding(6, 10), s.Radius(10),
	s.Hover(s.Background(colHover)),
	ui.Animate(&ui.Transition{Animation: quick, Colors: true}),
)

func (a *App) rankingPage() {
	pageHeader(tr("ranking"), func() {
		rangePicker("rk-range", a.rangeSel, false, a.rangeChanged)
	})
	errorBanner(func() string { return a.rk.Get().err })
	ui.Show(func() bool { return a.rk.Get().ready }, func() {
		a.heatmapCard()
		el, _ := rcard(0, false)
		el.Children(func() {
			cardTitleDyn(func() string {
				if a.rkMetric.Get() == 1 {
					return tr("tokenRanking")
				}
				return tr("costRanking")
			}, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					pills("rk-metric", a.rkMetric, false, nil, tr("metricCost"), tr("metricTokens"))
					pills("rk-dim", a.rkDim, false, nil, tr(rankDims[0]), tr(rankDims[1]), tr(rankDims[2]))
				})
			})
			ui.Dynamic(func() {
				rk := a.rk.Get()
				dim := a.rkDim.Get()
				metric := a.rkMetric.Get()
				rows, top, total := rk.dims[dim], 0.0, rk.totalCost
				if metric == 1 {
					rows = rk.dimsByTokens[dim]
					if len(rows) > 0 {
						top = float64(shown(rows[0].Tokens))
					}
					total = float64(rk.totalTokens)
				} else if len(rows) > 0 {
					top = rows[0].CostUSD
				}
				if len(rows) == 0 {
					caption(tr("noUsage"))
					return
				}
				ui.Column().Style(s.Gap(4)).Children(func() {
					for i, b := range rows {
						a.rankRow(dim, i, b, top, total, metric)
					}
				})
			})
		})
	}, func() {
		emptyState(tr("loading"), "")
	})
}

func (a *App) rankRow(dim, i int, b query.Bucket, top, total float64, metric int) {
	label := b.Label
	if label == "" {
		label = b.Key
	}
	if label == "" {
		label = tr("unknown")
	}
	col := seriesAt(i)
	var lead func()
	if dim == 0 {
		h := model.Harness(b.Key)
		label = h.DisplayName()
		col = harnessColor(h)
		lead = func() { toolBadge(h, 22) }
	}
	ui.Row().Style(rankRowStyle).Children(func() {
		rankNo(i + 1)
		ui.Column().Style(s.Gap(6), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				if lead != nil {
					lead()
				}
				ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
				ui.Spacer()
				if metric == 1 {
					caption(func() string {
						return trf("rankSubCost", costTextMoney(curSig.Get(), b.CostUSD, b.Unpriced, b.Requests), fmtInt(b.Requests))
					}).Style(s.NoWrap(true), tabularStyle)
				} else {
					caption(trf("rankSub", fmtTokens(shown(b.Tokens)), fmtInt(b.Requests))).Style(s.NoWrap(true), tabularStyle)
				}
			})
			if metric == 1 {
				bar(frac(float64(shown(b.Tokens)), top), col, 6)
			} else {
				bar(frac(b.CostUSD, top), col, 6)
			}
		})
		ui.Column().Style(s.Gap(2), s.Align(s.End), s.Width(96), s.NoShrink(true)).Children(func() {
			if metric == 1 {
				ui.Text(fmtTokens(shown(b.Tokens))).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
				caption(fmtPct(frac(float64(shown(b.Tokens)), total))).Style(s.FontSize(11), tabularStyle)
			} else {
				ui.Text(func() string {
					return costTextMoney(curSig.Get(), b.CostUSD, b.Unpriced, b.Requests)
				}).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
				caption(fmtPct(frac(b.CostUSD, total))).Style(s.FontSize(11), tabularStyle)
			}
		})
	})
}

// rankNo is a rank number; the first three stand out.
func rankNo(n int) { rankBadge(n, 26, 8) }

// rankBadge is a rank number in a box of the given size.
func rankBadge(n int, box, radius float32) {
	bg, fg := colWell, colMuted
	switch n {
	case 1:
		bg, fg = s.Hex("#F0B83C").Alpha(0.22), colGoldFg
	case 2:
		bg, fg = s.Hex("#9AA3B2").Alpha(0.22), colSilverFg
	case 3:
		bg, fg = s.Hex("#D08A5B").Alpha(0.22), colBronzeFg
	}
	ui.Column().Style(s.Width(box), s.Height(box), s.Radius(radius), s.Background(bg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(fmt.Sprint(n)).Style(s.FontSize(box*0.46), s.FontWeight(s.Bold), s.TextColor(fg), tabularStyle)
	})
}

const cellGap = 3

// heatmapCard is a year of daily cost, a week per column, with streaks.
func (a *App) heatmapCard() {
	el, rv := rcard(1, false)
	el.Children(func() {
		cardTitle(tr("yearActivity"), nil)
		ui.Row().Style(s.Gap(28), s.Wrap(true)).Children(func() {
			streakStat(tr("streakNow"), func() string { return trn("daysN", a.rk.Get().streak) })
			streakStat(tr("streakBest"), func() string { return trn("daysN", a.rk.Get().best) })
			streakStat(tr("activeDays"), func() string { return trn("daysN", a.rk.Get().activeDays) })
			ui.Show(func() bool { return a.rk.Get().topDay.CostUSD > 0 }, func() {
				streakStat(tr("topDay"), func() string {
					td := a.rk.Get().topDay
					return fmtMoney(curSig.Get(), td.CostUSD) + " · " + fmtDate(td.Day)
				})
			})
		})
		ui.Dynamic(func() {
			rk := a.rk.Get()
			levels := heatLevels(rk.year)
			weeks := (len(rk.year) + 6) / 7
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(14), s.Gap(cellGap)).Children(func() {
					last := time.Month(0)
					lastLabelW := -10
					for w := range weeks {
						label := ""
						if i := w * 7; i < len(rk.year) {
							if m := rk.year[i].Day.Month(); m != last {
								last = m
								// Skip a 1–2 week stub at the left edge so the first
								// full month isn't suppressed by spacing.
								stub := w == 0 && (w+2)*7 < len(rk.year) && rk.year[(w+2)*7].Day.Month() != m
								if !stub && w < weeks-2 && w-lastLabelW >= 3 {
									label = fmtMonthShort(rk.year[i].Day)
									lastLabelW = w
								}
							}
						}
						ui.Box().Style(s.Grow(1), s.Basis(0), s.Height(14)).Children(func() {
							if label != "" {
								caption(label).Style(s.FontSize(10), s.Position(s.Absolute), s.Left(0), s.Top(0), s.NoWrap(true))
							}
						})
					}
				})
				a.heatGrid(rv, rk.year, levels, weeks)
			})
		})
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Spacer()
			caption(tr("less")).Style(s.FontSize(10))
			for _, col := range heatRampColors {
				ui.Box().Style(s.Width(10), s.Height(10), s.Radius(2.5), s.Background(col))
			}
			caption(tr("more")).Style(s.FontSize(10))
		})
	})
}

// heatRampColors are the five intensity steps defined once at package level.
var heatRampColors = [5]s.Color{
	colWell,
	colWell.Mix(colAccent, 0.28),
	colWell.Mix(colAccent, 0.50),
	colWell.Mix(colAccent, 0.75),
	colAccent,
}

// heatGrid paints the year's cells. They come in as a wave from the oldest
// week to today, then breathe: a slow swell of light runs across the
// active days and today's cell pulses. Hovering a day names it.
func (a *App) heatGrid(rv reveal, year []query.Point, levels []int, weeks int) {
	if weeks == 0 {
		return
	}
	in := ui.NewAnimated(0, delayed(ui.Animation{Duration: 1500 * time.Millisecond, Ease: easeOut}, rv.delay+100*time.Millisecond))
	ui.Watch(rv.isSeen, func(seen, _ bool) {
		if seen {
			in.Animate(1, delayed(ui.Animation{Duration: 1500 * time.Millisecond, Ease: easeOut}, rv.delay+100*time.Millisecond))
		}
	})
	ptr := ui.NewSignal(ui.Point{X: -1, Y: -1})
	box := ui.Box().Style(s.Width(s.Fill), s.AspectRatio(float32(weeks)/7)).
		OnPointerMove(func(x, y float32) { ptr.Set(ui.Point{X: x, Y: y}) }).
		OnHover(func(over bool) {
			if !over {
				ptr.Set(ui.Point{X: -1, Y: -1})
			}
		})
	ui.Effect(func() {
		_ = in.Get()
		_ = ptr.Get()
		_ = curSig.Get()
		box.Repaint()
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		if weeks == 0 {
			return
		}
		th := p.Theme()
		dark := th.Dark
		accent := th.Resolve(colAccent)
		ink := th.Resolve(colInk)
		var ramp [5]s.Color
		for i, c := range heatRampColors {
			ramp[i] = th.Resolve(c)
		}

		size := min((r.W-cellGap*float32(weeks-1))/float32(weeks), (r.H-cellGap*6)/7)
		slot := size + cellGap
		t := float64(p.Now().UnixMilli()%600000) / 1000
		still := p.ReduceMotion()
		inV := in.Peek()
		if still {
			inV = 1
		}
		breathing := !still && inV >= 1
		pt := ptr.Peek()
		hover := -1
		if pt.X >= 0 && pt.Y >= 0 && slot > 0 {
			w, d := int(pt.X/slot), int(pt.Y/slot)
			if w >= 0 && w < weeks && d >= 0 && d < 7 && w*7+d < len(year) {
				hover = w*7 + d
			}
		}
		last := len(year) - 1
		for i, day := range year {
			w, d := i/7, i%7
			// Entrance: the oldest week first, a column at a time.
			k := clamp01((float64(inV)*1.5 - float64(w)/float64(weeks)) * 2)
			if k <= 0 {
				continue
			}
			k = outQuint(k)
			sz := size * float32(0.55+0.45*k)
			x := r.X + float32(w)*slot + (size-sz)/2
			y := r.Y + float32(d)*slot + (size-sz)/2
			col := ramp[levels[i]]
			if breathing && levels[i] > 0 {
				// A swell of light travels from left to right every seven seconds.
				ph := t/7 - (float64(w)+float64(d)*0.35)/float64(weeks)*1.3
				swell := math.Pow(0.5+0.5*math.Sin(2*math.Pi*ph), 3)
				col = col.Mix(accent, float32(swell*0.10*float64(levels[i])))
				if dark {
					col = col.Mix(ink, float32(swell*0.05*float64(levels[i])))
				}
			}
			p.Fill(ui.Rect{X: x, Y: y, W: sz, H: sz}, col.Alpha(float32(k)), min(3, sz/3))
			if i == last && day.CostUSD > 0 && breathing {
				// Today breathes.
				b := float32(0.5 + 0.5*math.Sin(2*math.Pi*t/2.6))
				g := 1.5 + 2.5*b
				// Note MyGo 1.0 Painter.Border takes (rect, color, width, radius).
				p.Border(ui.Rect{X: x - g, Y: y - g, W: sz + 2*g, H: sz + 2*g}, accent.Alpha(0.15+0.35*(1-b)), 1.5, 3+g)
			}
			if i == hover {
				p.Border(ui.Rect{X: x - 1.5, Y: y - 1.5, W: sz + 3, H: sz + 3}, ink.Alpha(0.75), 1.5, 4)
			}
		}
		if hover >= 0 {
			day := year[hover]
			hx := r.X + float32(hover/7)*slot + size/2
			lines := []string{fmtDateYear(day.Day), fmtMoney(curSig.Peek(), day.CostUSD) + "  ·  " + fmtTokens(shown(day.Tokens)) + " Token"}
			ty := r.Y + float32(hover%7)*slot - 4
			if ty > r.Y+r.H/2 {
				ty -= 48
			} else {
				ty += size + 8
			}
			tooltip(p, hx, ty, r, lines, 1)
		}
		if inV < 1 || breathing {
			p.RepaintAfter(33 * time.Millisecond)
		}
	})
}

func streakStat[V ui.StringValue](label string, value V) {
	ui.Column().Style(s.Gap(2)).Children(func() {
		ui.Text(value).Style(s.Font(display), s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
		caption(label).Style(s.FontSize(11))
	})
}

// heatLevels buckets each day's cost into 0 (none) .. 4 by the quartiles
// of the days with any cost.
func heatLevels(days []query.Point) []int {
	var costs []float64
	for _, p := range days {
		if p.CostUSD > 0 {
			costs = append(costs, p.CostUSD)
		}
	}
	sort.Float64s(costs)
	q := func(f float64) float64 {
		if len(costs) == 0 {
			return 0
		}
		return costs[min(int(f*float64(len(costs))), len(costs)-1)]
	}
	q1, q2, q3 := q(0.25), q(0.5), q(0.75)
	out := make([]int, len(days))
	for i, p := range days {
		switch v := p.CostUSD; {
		case v <= 0 && p.Tokens.Total() == 0:
			out[i] = 0
		case v <= q1:
			out[i] = 1
		case v <= q2:
			out[i] = 2
		case v <= q3:
			out[i] = 3
		default:
			out[i] = 4
		}
	}
	return out
}
