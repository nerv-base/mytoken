package gui

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Quotas come in two shapes. Plan windows (Claude's 5 hours, Codex's
// week, Cursor's month) have a cap and a reset: a ring shows how much is
// used, with a tick where the time is, so "used faster than time" is
// visible at a glance. Credit balances (WorkBuddy, Qoder) have no fixed
// cap — packs are topped up, gifted and expire — so a percent would lie:
// they show what is left, what the last two weeks used day by day, and how
// long the balance lasts at that rate.

// windowLabel names a window; credits with a cap are an allowance being
// used up, not a balance.
func windowLabel(w QuotaWindow) string {
	if !w.Balance && strings.EqualFold(w.Name, "credits") {
		return tr("creditsUsed")
	}
	return windowName(w.Name)
}

func windowName(n string) string {
	switch n {
	case "5h":
		return tr("win5h")
	case "week":
		return tr("winWeek")
	case "month":
		return tr("winMonth")
	case "day":
		return tr("winDay")
	}
	switch strings.ToLower(n) {
	case "credits":
		return tr("balance")
	case "add-on credits":
		return tr("addOnCredits")
	case "dollar usage":
		return tr("dollarUsage")
	}
	return n
}

// usedFrac is how much of a capped window is used, from 0 to 1.
func usedFrac(w QuotaWindow) float64 {
	if w.UsedPercent == 0 && w.Limit > 0 {
		return w.Used / w.Limit
	}
	return w.UsedPercent / 100
}

// pace is how far through its window the time is, from 0 to 1; -1 when
// the window's length is unknown.
func pace(w QuotaWindow, now time.Time) float64 {
	if w.ResetsAt.IsZero() {
		return -1
	}
	var length time.Duration
	switch w.Name {
	case "5h":
		length = 5 * time.Hour
	case "day":
		length = 24 * time.Hour
	case "week":
		length = 7 * 24 * time.Hour
	case "month":
		length = w.ResetsAt.Sub(w.ResetsAt.AddDate(0, -1, 0))
	default:
		return -1
	}
	return clamp01(1 - float64(w.ResetsAt.Sub(now))/float64(length))
}

func ahead(w QuotaWindow, now time.Time) bool {
	p := pace(w, now)
	return p >= 0 && usedFrac(w) > p+0.08
}

// unitName is a unit as the user reads it.
func unitName(u string) string {
	switch u {
	case "credits":
		return tr("unitCredits")
	case "requests":
		return tr("unitRequests")
	}
	return u
}

// isMoney tells units shown with a currency sign and no unit after.
func isMoney(u string) bool { return u == "usd" || u == "cny" }

// fmtAmount formats an amount of a unit compactly.
func fmtAmount(v float64, unit string) string {
	return fmtAmountMoney(displayCurrency{sym: curSym, rate: curRate}, v, unit)
}

func fmtAmountMoney(c displayCurrency, v float64, unit string) string {
	switch unit {
	case "usd":
		return fmtMoney(c, v)
	case "cny":
		// Yuan as the account holds them, whatever currency is shown.
		return "¥" + strconv.FormatFloat(v, 'f', 2, 64)
	}
	if v >= 10000 {
		return fmtTokens(int64(v))
	}
	if v != math.Trunc(v) && v < 100 {
		return strconv.FormatFloat(v, 'f', 1, 64)
	}
	return fmtInt(int64(math.Round(v)))
}

// windowValueMoney formats "412 / 600 requests", or "" with only a percent.
func windowValueMoney(c displayCurrency, w QuotaWindow) string {
	if w.Limit <= 0 {
		return ""
	}
	if isMoney(w.Unit) {
		return fmtAmountMoney(c, w.Used, w.Unit) + " / " + fmtAmountMoney(c, w.Limit, w.Unit)
	}
	return fmtAmountMoney(c, w.Used, w.Unit) + " / " + fmtAmountMoney(c, w.Limit, w.Unit) + " " + unitName(w.Unit)
}

// balanceOf is a quota's credit balance window, if it has one.
func balanceOf(q Quota) (QuotaWindow, bool) {
	for _, w := range q.Windows {
		if w.Balance {
			return w, true
		}
	}
	return QuotaWindow{}, false
}

// runway is the average daily use over the last week of known days and
// how many days the balance lasts at it; days < 0 when there is no use.
func runway(q Quota, w QuotaWindow) (perDay, days float64) {
	n, sum := 0, 0.0
	for i := len(q.Daily) - 1; i >= 0 && n < 7; i-- {
		if q.Daily[i].Known {
			sum += q.Daily[i].Used
			n++
		}
	}
	if n == 0 || sum <= 0 {
		return 0, -1
	}
	perDay = sum / float64(n)
	return perDay, w.Remaining / perDay
}

// urgency orders quotas: the nearest to running out first.
func urgency(q Quota, now time.Time) float64 {
	u := 0.0
	for _, w := range q.Windows {
		if w.Balance {
			_, days := runway(q, w)
			switch {
			case days < 0:
				u = max(u, 0.2)
			case days < 3:
				u = max(u, 0.95)
			case days < 7:
				u = max(u, 0.8)
			default:
				u = max(u, 0.4)
			}
			continue
		}
		f := usedFrac(w)
		if ahead(w, now) {
			f = max(f, 0.75)
		}
		u = max(u, f)
	}
	return u
}

// primary is the window a tile leads with: the tightest capped one.
func primary(q Quota) int {
	best, at := -1.0, 0
	for i, w := range q.Windows {
		if w.Balance {
			continue
		}
		if f := usedFrac(w); f > best {
			best, at = f, i
		}
	}
	return at
}

func meterColor(w QuotaWindow, now time.Time) s.Color {
	f := usedFrac(w)
	if f >= 0.7 {
		return usageColor(f)
	}
	if ahead(w, now) {
		return colWarn
	}
	return colGood
}

const quotaCols = 3

// quotaColsFor lays n accounts out without a lone tile on a row of three:
// four go two by two.
func quotaColsFor(n int) int {
	if n <= 2 || n == 4 {
		return 2
	}
	return quotaCols
}

var (
	quotaTileStyle = s.Of(
		s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(14, 16, 16, 16), s.Gap(12), s.Radius(14),
		s.Background(colRaised), s.BorderWidth(1), s.BorderColor(colLine),
		s.Hover(s.Background(colRaisedHover), s.BorderColor(colCardBorderHover)),
		ui.Animate(&ui.Transition{Animation: quick, Colors: true}),
	)
	quotaTileUrgentStyle = s.Of(
		s.BorderColor(colBad.Alpha(0.24)),
		s.Hover(s.Background(colRaisedHover), s.BorderColor(colBad.Alpha(0.42))),
	)
	quotaRowStyle = s.Of(
		s.Gap(12), s.Align(s.Stretch),
		ui.Animate(&ui.Transition{Animation: snappy, Opacity: true, Pose: true, Position: true}),
		s.Enter(s.Y(-8), s.Opacity(0), s.Collapse(true)),
		s.Exit(s.Opacity(0), s.Collapse(true)),
	)
)

func (a *App) quotaCard() {
	el, rv := rcard(3, false)
	sorted := ui.NewMemoFunc(func() []Quota {
		now := a.now()
		qs := append([]Quota(nil), a.quotas.Get()...)
		sort.SliceStable(qs, func(i, j int) bool { return urgency(qs[i], now) > urgency(qs[j], now) })
		return qs
	}, nil)

	el.Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(tr("planQuota")).Style(cardTitleStyle)
			ui.Spacer()
			ui.Show(func() bool { return len(sorted.Get()) > 0 }, func() {
				ui.Text(func() string {
					return trn("accountsN", len(sorted.Get()))
				}).Style(s.FontSize(12.5), s.TextColor(colMuted))
			})
			lowCount := ui.NewMemo(func() int {
				now := a.now()
				low := 0
				for _, q := range sorted.Get() {
					if urgency(q, now) >= 0.85 {
						low++
					}
				}
				return low
			})
			ui.Show(func() bool { return lowCount.Get() > 0 }, func() {
				ui.Text(func() string {
					return trf("nearlyOutN", lowCount.Get())
				}).Style(
					s.FontSize(12), s.FontWeight(s.Weight(650)), s.TextColor(colBad),
					s.Padding(3, 9), s.Radius(10), s.Background(colBad.Alpha(0.12)), s.NoWrap(true),
				)
			})
			// Providers whose tool is installed but signed out: sign in
			// here, without leaving the dashboard.
			ui.Dynamic(func() {
				accs := a.quotaAuth.Get()
				busy := a.quotaAuthBusy.Get()
				for _, acc := range accs {
					if acc.SignedIn {
						continue
					}
					id := acc.ID
					if busy == id {
						caption(tr("quotaSigningIn")).Style(s.FontSize(12), s.NoWrap(true))
						ui.Button(tr("quotaCancel")).OnClick(func() { a.cancelQuotaLogin() })
						continue
					}
					// The string has no placeholder for the provider's name,
					// so the name is joined to it here.
					ui.Button(func() string { return tr("quotaSignIn") + " · " + acc.Name }).Disabled(busy != "").OnClick(func() { a.startQuotaLogin(id) })
				}
			})
		})
		errorBanner(func() string { return a.quotaAuthErr.Get() })
		ui.Dynamic(func() {
			qs := sorted.Get()
			if len(qs) == 0 {
				caption(tr("quotaEmptyHint"))
				return
			}
			shown := qs
			if !a.quotaAll.Get() && len(qs) > 2*quotaCols {
				shown = qs[:2*quotaCols]
			}
			now := a.now()
			cols := quotaColsFor(len(shown))
			ui.Column().Style(s.Gap(12)).Children(func() {
				for r := 0; r*cols < len(shown); r++ {
					ui.Row().Style(quotaRowStyle).Children(func() {
						for k := r * cols; k < r*cols+cols; k++ {
							if k < len(shown) {
								a.quotaTile(rv, shown[k], k, now)
							} else {
								ui.Box().Style(s.Grow(1), s.Basis(0))
							}
						}
					})
				}
			})
		})
		ui.Show(func() bool { return len(sorted.Get()) > 2*quotaCols }, func() {
			more := ui.Row().Group().Style(
				s.Gap(6), s.Align(s.Center), s.Padding(2, 2), s.Cursor(s.CursorPointer), s.AlignSelf(s.Start),
				pressStyle,
			).OnClick(func() {
				a.quotaAll.Set(!a.quotaAll.Peek())
			})
			more.Children(func() {
				ui.Text(func() string {
					if a.quotaAll.Get() {
						return tr("collapse")
					}
					return trf("showAllN", len(sorted.Get()))
				}).Style(
					s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(colAccent),
					s.GroupHover(s.TextColor(colAccentHover)),
					ui.Animate(&ui.Transition{Animation: quick, Colors: true}),
				).ContentTransition(ui.ContentTransition{})
				ui.Box().Style(
					s.Align(s.Center), s.Justify(s.Center),
					s.Rotate(func() float32 {
						if a.quotaAll.Get() {
							return -90
						}
						return 90
					}),
					ui.Animate(&ui.Transition{Animation: snappy, Pose: true}),
				).Children(func() {
					ui.Icon(icChevron).Style(s.FontSize(13), s.TextColor(colAccent))
				})
			})
		})
	})
}

// quotaTile is one account.
func (a *App) quotaTile(rv reveal, q Quota, order int, now time.Time) {
	st := quotaTileStyle
	if urgency(q, now) >= 0.85 {
		st = s.Of(quotaTileStyle, quotaTileUrgentStyle)
	}
	delay := rv.delay + time.Duration(100+55*order)*time.Millisecond
	// Whether the provider's tool can be signed in from here; it follows
	// the list of such providers.
	canSignIn := func() bool {
		if !q.SignIn {
			return false
		}
		for _, acc := range a.quotaAuth.Get() {
			if acc.ID == q.ID {
				return true
			}
		}
		return false
	}
	ui.Column().Style(st).Children(func() {
		// The name never gives way: the plan shortens first, and where the
		// figures come from sits on its own line.
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			quotaBadge(q, 28)
			ui.Column().Style(s.Gap(2), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				ui.Row().Style(s.Gap(7), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					ui.Text(q.Name).Style(s.FontSize(14), s.FontWeight(s.Weight(650)), s.TextColor(colInk), s.NoWrap(true), s.NoShrink(true))
					if q.Plan != "" {
						ui.Text(q.Plan).Style(
							s.FontSize(11), s.FontWeight(s.Weight(650)), s.TextColor(colMuted),
							s.Padding(2, 7), s.Radius(6), s.Background(colWell),
							s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0),
						)
					}
				})
				if !q.FetchedAt.IsZero() || q.Account != "" {
					meta := q.Account
					if !q.FetchedAt.IsZero() {
						if meta != "" {
							meta += " · "
						}
						meta += tr("viaAPI") + " · " + fmtAgo(now, q.FetchedAt)
					}
					ui.Text(meta).Style(s.FontSize(11), s.TextColor(colFaint), s.SingleLine(true), s.Ellipsis("…"))
				}
			})
			if q.CanLogout {
				// Light as a link: it must not crowd the name and plan.
				id := q.ID
				ui.Text(tr("quotaSignOut")).Style(
					s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(colMuted),
					s.Padding(3, 7), s.Radius(6), s.Cursor(s.CursorPointer), s.NoShrink(true),
					s.Hover(s.TextColor(colBad), s.Background(colBad.Alpha(0.10))),
					ui.Animate(&ui.Transition{Animation: quick, Colors: true}),
				).OnClick(func() { a.logoutQuota(id) })
			}
		})
		if bw, ok := balanceOf(q); ok {
			a.balanceBody(rv, q, bw, delay)
		} else if len(q.Windows) > 0 {
			a.windowRing(rv, q.Windows[primary(q)], delay, now)
		}
		pi := primary(q)
		first := true
		for i, w := range q.Windows {
			if w.Balance {
				if !first {
					extraBalance(w)
				}
				first = false
				continue
			}
			if i == pi && !hasBalance(q) {
				continue
			}
			a.quotaBar(rv, w, delay+time.Duration(75*(i+1))*time.Millisecond, now)
		}
		if q.SignIn {
			ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Padding(8, 10), s.Radius(8), s.Background(colWarn.Alpha(0.1))).Children(func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(colWarn), s.NoShrink(true))
				ui.Text(trf("signInAgain", q.Name)).Style(s.FontSize(12), s.TextColor(colWarn), s.MaxLines(2), s.Grow(1), s.Basis(0), s.MinWidth(0))
				ui.Show(canSignIn, func() {
					id := q.ID
					ui.Button(tr("quotaReSignIn")).Disabled(func() bool { return a.quotaAuthBusy.Get() != "" }).OnClick(func() { a.startQuotaLogin(id) })
				})
			})
		} else if q.Err != "" {
			ui.Text(q.Err).Style(s.FontSize(11.5), s.TextColor(colWarn), s.MaxLines(2))
		}
	})
}

// extraBalance is a further balance of an account, such as an add-on pack.
func extraBalance(w QuotaWindow) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(windowName(w.Name)).Style(s.FontSize(12), s.TextColor(colInk), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		ui.Spacer()
		ui.Text(func() string {
			v := fmtAmountMoney(curSig.Get(), w.Remaining, w.Unit)
			if !isMoney(w.Unit) {
				v += " " + unitName(w.Unit)
			}
			return v
		}).Style(s.FontSize(12), s.FontWeight(s.Weight(650)), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
		if !w.ExpiresAt.IsZero() {
			ui.Text(trf("expiresOn", fmtDate(w.ExpiresAt))).Style(s.FontSize(11.5), s.TextColor(colFaint), s.NoWrap(true))
		}
	})
}

// quotaKey is a quota account's provider without its region, "trae-cn" → "trae".
func quotaKey(id string) string {
	for _, suf := range []string{"-cn", "-global", "-ai"} {
		id = strings.TrimSuffix(id, suf)
	}
	return id
}

func hasBalance(q Quota) bool { _, ok := balanceOf(q); return ok }

// windowRing leads a tile with its tightest window: a ring, a tick where
// the time is, and what is left.
func (a *App) windowRing(rv reveal, w QuotaWindow, delay time.Duration, now time.Time) {
	f := usedFrac(w)
	col := meterColor(w, now)
	pc := float32(pace(w, now))

	ui.Row().Style(s.Gap(14), s.Align(s.Center)).Children(func() {
		ringAnim := ui.NewAnimated(0, delayed(bouncy, delay))
		ui.Watch(rv.isSeen, func(seen, _ bool) {
			if seen {
				ringAnim.Animate(float32(f), delayed(bouncy, delay))
			}
		})
		ring := ui.Box().Style(s.Width(64), s.Height(64), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
		ui.Effect(func() {
			_ = ringAnim.Get()
			ring.Repaint()
		})
		ring.Draw(func(p *ui.Painter, r ui.Rect) {
			v := ringAnim.Peek()
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			const sw = 7
			rad := (min(r.W, r.H) - sw) / 2
			p.StrokePath(ringPath(cx, cy, rad), sw, col.Alpha(0.15))
			if v > 0.003 {
				end := min(v, 0.999)
				p.StrokePathConicGradient(ringPath(cx, cy, rad).Trim(0, end), sw, ui.ConicGradient{
					Stops: []ui.GradientStop{{Color: col.Alpha(0.55), At: 0}, {Color: col, At: min(v, 1)}}, Oklab: true,
				})
			}
			if pc > 0 && v > 0.003 {
				x0, y0 := pointOn(cx, cy, rad-sw/2-2, pc)
				x1, y1 := pointOn(cx, cy, rad+sw/2+2, pc)
				seg(p, x0, y0, x1, y1, 2, colInk.Alpha(0.8*min(v/max(pc, 0.01), 1)))
			}
		}).Children(func() {
			countNum(rv, func() float64 { return f * 100 }, func(v float64) string {
				return fmt.Sprintf("%.0f%%", v)
			}, s.Of(s.Font(display), s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(colInk), tabularStyle))
		})
		ui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(windowLabel(w)).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(colInk), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				switch {
				case f >= 0.85:
					chip(tr("nearlyOut"), colBad)
				case ahead(w, now):
					chip(tr("aheadOfPace"), colWarn)
				}
			})
			if w.Limit > 0 {
				ui.Text(func() string {
					return windowValueMoney(curSig.Get(), w)
				}).Style(s.FontSize(12), s.TextColor(colMuted), tabularStyle, s.SingleLine(true))
			}
			if !w.ResetsAt.IsZero() {
				ui.Text(fmtIn(now, w.ResetsAt)).Style(s.FontSize(11.5), s.TextColor(colFaint), s.SingleLine(true))
			}
		})
	})
}

func chip(text string, col s.Color) {
	ui.Text(text).Style(s.FontSize(10.5), s.FontWeight(s.Bold), s.TextColor(col), s.Padding(1.5, 6), s.Radius(6), s.Background(col.Alpha(0.14)), s.NoWrap(true))
}

// quotaBar is a secondary window: its name, how much is used and a slim
// bar with the time's tick.
func (a *App) quotaBar(rv reveal, w QuotaWindow, delay time.Duration, now time.Time) {
	f := usedFrac(w)
	col := meterColor(w, now)
	pc := float32(pace(w, now))

	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Text(windowLabel(w)).Style(s.FontSize(12), s.TextColor(colInk), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			ui.Spacer()
			ui.Text(fmt.Sprintf("%.0f%%", f*100)).Style(s.FontSize(12), s.FontWeight(s.Weight(650)), s.TextColor(col), tabularStyle, s.NoWrap(true))
			if !w.ResetsAt.IsZero() {
				ui.Text(fmtIn(now, w.ResetsAt)).Style(s.FontSize(11.5), s.TextColor(colFaint), s.NoWrap(true))
			}
		})
		vAnim := ui.NewAnimated(0, delayed(gentle, delay))
		ui.Watch(rv.isSeen, func(seen, _ bool) {
			if seen {
				vAnim.Animate(float32(f), delayed(gentle, delay))
			}
		})
		track := ui.Box().Style(s.Width(s.Fill), s.Height(5), s.Radius(3))
		ui.Effect(func() {
			_ = vAnim.Get()
			track.Repaint()
		})
		track.Draw(func(p *ui.Painter, r ui.Rect) {
			v := vAnim.Peek()
			p.Fill(r, col.Alpha(0.15), 2.5)
			if v > 0 {
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * min(v, 1), H: r.H}, col, 2.5)
			}
			if pc > 0 {
				x := r.X + r.W*pc
				p.Fill(ui.Rect{X: x - 1, Y: r.Y - 3, W: 2, H: r.H + 6}, colInk.Alpha(0.7), 1)
			}
		})
	})
}

// balanceBody is a credit balance: what is left, the last two weeks' use
// day by day (with interactive day tooltip), and how long it lasts.
func (a *App) balanceBody(rv reveal, q Quota, w QuotaWindow, delay time.Duration) {
	perDay, days := runway(q, w)
	ui.Row().Style(s.Gap(14), s.Align(s.End)).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(tr("balance")).Style(s.FontSize(12), s.TextColor(colMuted))
			ui.Row().Style(s.Gap(5), s.Align(s.End)).Children(func() {
				countNum(rv, func() float64 { return w.Remaining }, func(v float64) string {
					return fmtAmountMoney(curSig.Get(), v, w.Unit)
				}, s.Of(
					s.Font(display), s.FontSize(26), s.FontWeight(s.Bold), s.TextColor(colInk),
					tabularStyle, s.LetterSpacing(-0.4), s.NoWrap(true),
				))
				if !isMoney(w.Unit) {
					ui.Text(unitName(w.Unit)).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(colMuted), s.Padding(0, 0, 4, 0), s.NoWrap(true))
				}
			})
		})
		// The last 14 days of use, once there is any to show.
		known := false
		for _, d := range q.Daily {
			known = known || (d.Known && d.Used > 0)
		}
		if !known {
			return
		}
		daily := q.Daily
		peak := 0.0
		for _, d := range daily {
			peak = max(peak, d.Used)
		}
		prog := ui.NewAnimated(0, delayed(ui.Animation{Duration: 900 * time.Millisecond, Ease: easeOut}, delay))
		ui.Watch(rv.isSeen, func(seen, _ bool) {
			if seen {
				prog.Animate(1, delayed(ui.Animation{Duration: 900 * time.Millisecond, Ease: easeOut}, delay))
			}
		})
		hovIdx := ui.NewSignal(-1)
		const n = 14
		const gap = float32(3)
		const barsW = float32(126)
		bars := ui.Box().Style(s.Width(barsW), s.Height(40), s.NoShrink(true)).
			OnPointerMove(func(x, _ float32) {
				bw := (barsW - gap*float32(n-1)) / float32(n)
				idx := int(x / (bw + gap))
				if idx < 0 || idx >= n {
					hovIdx.Set(-1)
					return
				}
				hovIdx.Set(idx)
			}).
			OnHover(func(in bool) {
				if !in {
					hovIdx.Set(-1)
				}
			}).
			Tooltip(func() string {
				i := hovIdx.Get()
				off := n - len(daily)
				j := i - off
				if i >= 0 && j >= 0 && j < len(daily) && daily[j].Known {
					val := fmtAmountMoney(curSig.Get(), daily[j].Used, w.Unit)
					if !isMoney(w.Unit) {
						val += " " + unitName(w.Unit)
					}
					return fmtDate(daily[j].Day) + " · " + val
				}
				return tr("dailyUse14")
			})
		ui.Effect(func() {
			_ = prog.Get()
			_ = hovIdx.Get()
			bars.Repaint()
		})
		bars.Draw(func(p *ui.Painter, r ui.Rect) {
			pr := prog.Peek()
			hov := hovIdx.Peek()
			bw := (r.W - gap*float32(n-1)) / float32(n)
			off := n - len(daily)
			for i := range n {
				x := r.X + float32(i)*(bw+gap)
				j := i - off
				if j < 0 || !daily[j].Known || peak <= 0 {
					p.Fill(ui.Rect{X: x, Y: r.Y + r.H - 2, W: bw, H: 2}, colWell, 1)
					continue
				}
				k := float32(outQuint(float64(pr)*1.6 - float64(i)/float64(n)*0.6))
				h := max(float32(daily[j].Used/peak)*(r.H-2)*k, 2)
				col := colAccent.Alpha(0.55)
				if j == len(daily)-1 || i == hov {
					col = colAccent
				} else if hov >= 0 {
					col = colAccent.Alpha(0.32)
				}
				p.Fill(ui.Rect{X: x, Y: r.Y + r.H - h, W: bw, H: h}, col, min(bw/2, 2))
			}
		})
	})
	ui.Column().Style(s.Gap(3)).Children(func() {
		switch {
		case days < 0 && len(q.Daily) == 0:
			ui.Text(tr("historyBuilding")).Style(s.FontSize(12), s.TextColor(colMuted), s.SingleLine(true))
		case days < 0:
			ui.Text(tr("noRecentUse")).Style(s.FontSize(12), s.TextColor(colMuted), s.SingleLine(true))
		default:
			col := colGood
			switch {
			case days < 3:
				col = colBad
			case days < 7:
				col = colWarn
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					return trf("avgPerDay", fmtAmountMoney(curSig.Get(), perDay, w.Unit))
				}).Style(s.FontSize(12), s.TextColor(colMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				ui.Text(trn("runwayDays", int(math.Floor(days)))).Style(s.FontSize(12), s.FontWeight(s.Weight(650)), s.TextColor(col), s.NoWrap(true))
			})
		}
		if !w.ExpiresAt.IsZero() {
			ui.Text(trf("expiresOn", fmtDate(w.ExpiresAt))).Style(s.FontSize(11.5), s.TextColor(colFaint), s.SingleLine(true))
		}
	})
}

// quotaBadge is a quota's provider mark.
func quotaBadge(q Quota, box float32) ui.Element {
	if h, ok := quotaHarness[quotaKey(q.ID)]; ok {
		return toolBadge(h, box)
	}
	m, ok := quotaIcons[quotaKey(q.ID)]
	if ok && m.tile {
		return ui.Image(m.svg).Style(s.Width(box), s.Height(box), s.NoShrink(true))
	}
	return ui.Box().Style(
		s.Width(box), s.Height(box), s.Radius(box*0.28),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(colWell),
	).Children(func() {
		switch {
		case !ok:
			name := []rune(q.Name)
			if len(name) == 0 {
				name = []rune("?")
			}
			ui.Text(string(name[0])).Style(s.FontSize(box*0.5), s.FontWeight(s.Bold), s.TextColor(colAccent))
		case m.colored:
			ui.Image(m.svg).Style(s.Width(box*0.6), s.Height(box*0.6), s.NoShrink(true))
		default:
			ui.Icon(m.svg).Style(s.FontSize(box*0.6), s.TextColor(colInk), s.NoShrink(true))
		}
	})
}
