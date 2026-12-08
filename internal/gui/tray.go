package gui

import (
	"fmt"
	"math"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The tray panel's size.
const (
	TrayWidth  = 348
	TrayHeight = 528
)

var (
	panelBoxStyle = s.Of(
		s.Padding(12), s.Radius(12), s.Background(colPanelCard),
		s.BorderWidth(1), s.BorderColor(colPanelBorder),
	)
	panelSessionRowStyle = s.Of(
		s.Gap(10), s.Align(s.Center), s.Padding(6, 8), s.Radius(9),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colHover)),
		s.Pressed(s.Scale(0.985)),
		ui.Animate(&ui.Transition{Animation: quick, Colors: true, Pose: true}),
	)
)

// PanelView is the tray panel: today's spend, the sessions running now and
// the quotas, nearest to running out first. Its window is translucent; the
// panel draws on the desktop's frosted material.
func (a *App) PanelView() {
	c := ui.Current()
	ui.Effect(func() {
		applyAppearance(c, a.appearance.Get())
	})
	c.Root().Style(s.Background(s.Transparent))
	ui.DynamicOn(langSig.Get, func(_ string) {
		// A tint over the window's frosted material keeps text readable where
		// the material is missing or too light.
		ui.Column().Style(
			s.Width(s.Fill), s.Height(s.Fill), s.Radius(13),
			s.Background(colPanelBg), s.BorderWidth(1), s.BorderColor(colPanelBorder),
			s.Padding(14, 14, 12, 14), s.Gap(10),
		).Children(func() {
			a.panelHeader()
			ui.Show(func() bool { return a.ov.Get().ready }, func() {
				a.panelLive()
				sortedQuotas := ui.NewMemoFunc(func() []Quota {
					raw := a.quotas.Get()
					if len(raw) == 0 {
						return nil
					}
					now := a.now()
					qs := append([]Quota(nil), raw...)
					sort.SliceStable(qs, func(i, j int) bool { return urgency(qs[i], now) > urgency(qs[j], now) })
					return qs
				}, nil)
				ui.Show(func() bool { return len(sortedQuotas.Get()) > 0 }, func() {
					ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
						ui.Column().Style(panelBoxStyle, s.Gap(11), s.Padding(12, 12, 14, 12)).Children(func() {
							ui.Text(tr("planQuota")).Style(s.FontSize(12), s.FontWeight(s.Weight(650)), s.TextColor(colInk))
							ui.For(sortedQuotas, func(q Quota) string { return q.ID }, func(q Quota) {
								a.panelQuota(q)
							})
						})
					})
				}, func() {
					ui.Spacer()
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					caption(func() string {
						return trf("monthSoFar", fmtMoney(curSig.Get(), a.ov.Get().month.CostUSD))
					}).Style(s.FontSize(11.5), tabularStyle)
					ui.Spacer()
					if a.d.OpenMain != nil {
						ui.Button(tr("openMain")).OnClick(func() {
							if a.d.HidePanel != nil {
								a.d.HidePanel()
							}
							a.d.OpenMain()
						})
					}
					if a.d.Quit != nil {
						ui.Button(tr("quit")).Tooltip(tr("quit")).OnClick(a.d.Quit)
					}
				})
			}, func() {
				emptyState(tr("loading"), "")
			})
		})
	})
}

// panelLive is the sessions running now: the fastest three, then how many
// more; one quiet line when nothing runs.
func (a *App) panelLive() {
	ui.Show(func() bool { return len(a.active.Get()) > 0 }, func() {
		top3 := ui.NewMemoFunc(func() []activeSession {
			act := a.active.Get()
			if len(act) > 3 {
				return act[:3]
			}
			return act
		}, nil)
		ui.Column().Style(panelBoxStyle, s.Gap(6), s.Padding(11, 8, 9, 8)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(0, 4, 2, 4)).Children(func() {
				liveDot()
				ui.Text(func() string {
					return trf("sessionsLive", len(a.active.Get()))
				}).Style(s.FontSize(12), s.FontWeight(s.Weight(650)), s.TextColor(colInk))
			})
			ui.For(top3, func(ac activeSession) string {
				return sessionKey(ac.row.Harness, ac.row.SessionID)
			}, func(ac activeSession) {
				a.panelSession(ac)
			})
			ui.Show(func() bool { return len(a.active.Get()) > 3 }, func() {
				caption(func() string {
					return trf("moreSessions", len(a.active.Get())-3)
				}).Style(s.FontSize(11), s.Padding(2, 4, 0, 4))
			})
		})
	}, func() {
		ui.Column().Style(panelBoxStyle).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(colFaint), s.NoShrink(true))
				caption(tr("noActive")).Style(s.FontSize(11.5))
			})
		})
	})
}

// panelQuota is one account on a line: its tightest window as a bar, or
// its balance and how long it lasts.
func (a *App) panelQuota(q Quota) {
	now := a.now()
	ui.Column().Style(s.Gap(5)).Children(func() {
		bw, isBal := balanceOf(q)
		w := QuotaWindow{}
		if !isBal && len(q.Windows) > 0 {
			w = q.Windows[primary(q)]
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			quotaBadge(q, 16)
			name := q.Name
			if !isBal && len(q.Windows) > 1 {
				name += " · " + windowName(w.Name)
			}
			ui.Text(name).Style(s.FontSize(12), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
			ui.Spacer()
			if len(q.Windows) == 0 {
				if q.SignIn {
					ui.Text(tr("signInShort")).Style(s.FontSize(11), s.TextColor(colWarn), s.NoWrap(true))
				}
				return
			}
			if isBal {
				ui.Text(func() string {
					v := fmtAmountMoney(curSig.Get(), bw.Remaining, bw.Unit)
					if !isMoney(bw.Unit) {
						v += " " + unitName(bw.Unit)
					}
					return v
				}).Style(s.FontSize(12), s.FontWeight(s.Weight(650)), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
				if _, days := runway(q, bw); days >= 0 {
					col := colMuted
					if days < 3 {
						col = colBad
					} else if days < 7 {
						col = colWarn
					}
					ui.Text(trn("runwayDays", int(math.Floor(days)))).Style(s.FontSize(11), s.TextColor(col), s.NoWrap(true))
				}
				return
			}
			f := usedFrac(w)
			ui.Text(fmt.Sprintf("%.0f%%", f*100)).Style(s.FontSize(12), s.FontWeight(s.Weight(650)), s.TextColor(meterColor(w, now)), tabularStyle, s.NoWrap(true))
			if !w.ResetsAt.IsZero() {
				caption(fmtIn(now, w.ResetsAt)).Style(s.FontSize(11), s.NoWrap(true))
			}
		})
		if !isBal && len(q.Windows) > 0 {
			bar(usedFrac(w), meterColor(w, now), 4)
		}
	})
}

// panelHeader is today's spend over a band of light that flows faster the
// faster tokens are being spent, and rests when nothing is running.
func (a *App) panelHeader() {
	box := ui.Column().Style(panelBoxStyle, s.Gap(4), s.Overflow(s.Clip))
	ui.Effect(func() {
		_ = a.active.Get()
		box.Repaint()
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		var rate float64
		for _, ac := range a.active.Peek() {
			rate += ac.rate
		}
		// The band: a soft accent glow along the top edge.
		phase := float32(0.5)
		if rate > 0 && !p.ReduceMotion() {
			period := 6 - 4.8*math.Min(rate/320, 1)
			t := float64(p.Now().UnixMilli()%int64(period*1000)) / (period * 1000)
			phase = float32(t)
			p.AnimationFrame()
		}
		w := r.W * 0.6
		x := r.X - w + (r.W+w)*phase
		p.Clip(r, 12, func() {
			band := ui.Rect{X: x, Y: r.Y, W: w, H: 3}
			p.FillGradient(band, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{Color: colAccent.Alpha(0), At: 0}, {Color: colAccent.Alpha(0.9), At: 0.5}, {Color: colAccent.Alpha(0), At: 1},
			}}, 1.5)
			glow := ui.Rect{X: x, Y: r.Y, W: w, H: r.H}
			p.FillGradient(glow, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{Color: colAccent.Alpha(0), At: 0}, {Color: colAccent.Alpha(0.09), At: 0.5}, {Color: colAccent.Alpha(0), At: 1},
			}}, 0)
		})
	})
	box.Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			logo(16)
			caption(tr("todaySpend") + " · " + tr("apiEquivalent")).Style(s.FontSize(11.5))
		})
		ui.Row().Style(s.Gap(10), s.Align(s.End)).Children(func() {
			figure(func() string {
				return fmtMoney(curSig.Get(), a.ov.Get().today.CostUSD)
			}, 32)
			ui.Show(func() bool { return a.ov.Get().yesterday.CostUSD > 0 }, func() {
				ui.Text(func() string {
					ov := a.ov.Get()
					d := ov.today.CostUSD/ov.yesterday.CostUSD - 1
					sign := ""
					if d > 0.005 {
						sign = "+"
					}
					return fmt.Sprintf("%s%.0f%% %s", sign, d*100, tr("vsYesterday"))
				}).Style(
					s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true), s.Margin(5, 0),
					s.TextColor(func() s.Color {
						ov := a.ov.Get()
						if ov.yesterday.CostUSD <= 0 {
							return colMuted
						}
						d := ov.today.CostUSD/ov.yesterday.CostUSD - 1
						switch {
						case d > 0.005:
							return colWarn
						case d < -0.005:
							return colGood
						}
						return colMuted
					}),
				)
			})
		})
		ui.Row().Style(s.Gap(14)).Children(func() {
			caption(func() string {
				return trf("tokensN", fmtTokens(shown(a.ov.Get().today.Tokens)))
			}).Style(s.FontSize(11.5), tabularStyle)
			caption(func() string {
				return tr("hitRate") + " " + fmtPct(a.ov.Get().today.Tokens.HitRate())
			}).Style(s.FontSize(11.5), tabularStyle)
			ui.Show(func() bool { return len(a.active.Get()) > 0 }, func() {
				caption(func() string {
					var perHour float64
					for _, ac := range a.active.Get() {
						perHour += ac.perHour
					}
					return trf("perHour", fmtMoney(curSig.Get(), perHour))
				}).Style(s.FontSize(11.5), s.TextColor(colAccent), tabularStyle)
			})
		})
	})
}

func (a *App) panelSession(ac activeSession) {
	sub := ac.model
	if p := projectName(ac.row.Project); p != "" {
		sub = p + " · " + sub
	}
	ui.Row().Style(panelSessionRowStyle).OnClick(func() {
		a.showSession(ac.row)
		if a.d.HidePanel != nil {
			a.d.HidePanel()
		}
		if a.d.OpenMain != nil {
			a.d.OpenMain()
		}
	}).Children(func() {
		toolBadge(ac.row.Harness, 24)
		ui.Column().Style(s.Gap(2), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			// Title gets the full top line beside the cost so long titles stay readable.
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Text(sessionTitle(ac.row)).Style(
					s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(colInk),
					s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0), s.MinWidth(0),
				)
				ui.Text(func() string {
					return fmtMoney(curSig.Get(), ac.row.CostUSD)
				}).Style(s.FontSize(12), s.FontWeight(s.Weight(650)), s.TextColor(colInk), tabularStyle, s.NoWrap(true))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				caption(sub).Style(s.FontSize(10.5), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0), s.MinWidth(0))
				caption(func() string {
					c := curSig.Get()
					line := trf("perHour", fmtMoney(c, ac.perHour)) + " · " + fmtPct(ac.hit)
					if ac.rate > 0 {
						line = trf("tpsShort", fmtTokens(int64(math.Round(ac.rate)))) + " · " + line
					}
					return line
				}).Style(s.FontSize(10.5), tabularStyle, s.NoWrap(true))
			})
		})
	})
}

// TrayTitle is the menu bar text the user chose.
func (a *App) TrayTitle() string {
	ov := a.ov.Peek()
	if !ov.ready {
		return ""
	}
	act := a.active.Peek()
	qs := a.quotas.Peek()
	var parts []string
	for _, item := range trayItems(a.pref(PrefTrayTitle)) {
		switch item {
		case "cost":
			parts = append(parts, fmtUSD(ov.today.CostUSD))
		case "rate":
			// Spend per hour of what runs now. (It once was output speed,
			// which the logs cannot measure; the key stays for old settings.)
			var perHour float64
			for _, ac := range act {
				perHour += ac.perHour
			}
			if len(act) > 0 {
				parts = append(parts, trf("perHour", fmtUSDShort(perHour)))
			}
		case "hit":
			if ov.today.Tokens.Total() > 0 {
				parts = append(parts, fmtPct(ov.today.Tokens.HitRate()))
			}
		case "quota":
			best := -1.0
			for _, q := range qs {
				for _, w := range q.Windows {
					if !w.Balance {
						best = max(best, usedFrac(w)*100)
					}
				}
			}
			if best >= 0 {
				parts = append(parts, fmt.Sprintf("%.0f%%", best))
			}
		}
	}
	return strings.Join(parts, " · ")
}

// trayTitleItems are what the menu bar text can show, in display order.
var trayTitleItems = []string{"cost", "rate", "hit", "quota"}

// trayItems parses the stored menu bar selection: a comma list, "" for the
// default (today's cost), "none" for an icon only.
func trayItems(v string) []string {
	switch v {
	case "":
		return []string{"cost"}
	case "none":
		return nil
	}
	var out []string
	for _, it := range trayTitleItems {
		for _, p := range strings.Split(v, ",") {
			if p == it {
				out = append(out, it)
			}
		}
	}
	return out
}

// updateTray sets the menu-bar text only when it changed: the status item
// re-lays itself out on every set, and refreshes mostly change nothing.
func (a *App) updateTray() {
	if a.d.SetTrayTitle == nil {
		return
	}
	t := a.TrayTitle()
	if a.trayTitleSet && t == a.trayTitle {
		return
	}
	a.trayTitle, a.trayTitleSet = t, true
	a.d.SetTrayTitle(t)
}
