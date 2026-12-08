package gui

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ---------- running now ----------

// deckState is the running-sessions deck: one session in front, the rest
// stacked behind it.
type deckState struct {
	front *ui.Signal[string] // the session in front, by sessionKey
	dir   int                // which way the last switch went: 1 forward, -1 back
	hover bool               // the pointer rests on the deck: hold it still
	armed bool               // an advance is scheduled
}

// deckEvery is how long a session stays in front before the next comes.
const deckEvery = 6 * time.Second

// deckPeek is how far each card behind shows under the one before.
const deckPeek = 9

var (
	pagerArrowStyle = s.Of(
		s.Width(22), s.Height(22), s.Radius(11), s.Cursor(s.CursorPointer),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Transparent),
		s.Hover(s.Background(colWell)),
		s.Pressed(s.Scale(0.92)),
		ui.Animate(&ui.Transition{Animation: quick, Colors: true, Pose: true}),
	)
	deckFrontStyle = s.Of(
		s.Width(s.Fill), s.Grow(1), s.Radius(14),
		s.Background(colDeckFront), s.BorderWidth(1), s.BorderColor(colCardBorder),
		s.Padding(14, 16, 14, 16), s.Gap(12), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colDeckFrontHover), s.BorderColor(colCardBorderHover)),
		ui.Animate(&ui.Transition{Animation: gentle, Colors: true, Pose: true, Opacity: true}),
	)
	orbWrapStyle = s.Of(
		s.Width(84), s.Height(84), s.NoShrink(true),
		s.GroupHover(s.Scale(1.06)),
		ui.Animate(&ui.Transition{Animation: bouncy, Pose: true}),
	)
)

// liveCard shows what is running now as a deck of cards, one session per
// card, in the same quiet card as the rest of the page. The front card
// rises into place as cards do when the page opens; the deck turns by
// itself, or by its dots and arrows, and holds still under the pointer.
func (a *App) liveCard() {
	c := ui.Current()
	el, rv := rcard(1, false)
	el.Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(14))

	// Auto-advance the deck while more than one session is active.
	ui.Effect(func() {
		act := a.active.Get()
		reduce := c.Preferences().ReduceMotion
		if len(act) > 1 && !reduce {
			a.armDeck()
		}
	})

	idxMemo := ui.NewMemo(func() int {
		act := a.active.Get()
		front := a.deck.front.Get()
		for i, ac := range act {
			if sessionKey(ac.row.Harness, ac.row.SessionID) == front {
				return i
			}
		}
		return 0
	})

	el.Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(tr("activeNow")).Style(cardTitleStyle)
			ui.Show(func() bool { return len(a.active.Get()) > 0 }, func() {
				liveDot()
				ui.Text(func() string {
					act := a.active.Get()
					var perHour float64
					for _, ac := range act {
						perHour += ac.perHour
					}
					return trf("sessionsLive", len(act)) + " · " + trf("perHour", fmtMoney(curSig.Get(), perHour))
				}).Style(s.FontSize(12.5), s.TextColor(colMuted), tabularStyle, s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).
					ContentTransition(ui.ContentTransition{})
			})
			ui.Spacer()
			ui.Show(func() bool { return len(a.active.Get()) > 1 }, func() {
				a.deckPager(idxMemo)
			})
		})
		ui.Show(func() bool { return len(a.active.Get()) > 0 }, func() {
			a.deckView(rv, idxMemo)
		}, func() {
			idleBody()
		})
	})
}

// deckIndex returns the current front session's index in active.
func (a *App) deckIndex() int {
	act := a.active.Peek()
	front := a.deck.front.Peek()
	for i, ac := range act {
		if sessionKey(ac.row.Harness, ac.row.SessionID) == front {
			return i
		}
	}
	return 0
}

// deckGo brings the i-th running session to the front.
func (a *App) deckGo(i, dir int) {
	act := a.active.Peek()
	if len(act) == 0 {
		return
	}
	i = ((i % len(act)) + len(act)) % len(act)
	a.deck.dir = dir
	a.deck.front.Set(sessionKey(act[i].row.Harness, act[i].row.SessionID))
}

// armDeck schedules the next turn of the deck.
func (a *App) armDeck() {
	if a.deck.armed || a.d.Post == nil {
		return
	}
	a.deck.armed = true
	time.AfterFunc(deckEvery, func() {
		a.d.Post(func() {
			a.deck.armed = false
			if a.stopped || a.page.Peek() != "overview" || a.deck.hover || len(a.active.Peek()) < 2 {
				return
			}
			a.deckGo(a.deckIndex()+1, 1)
		})
	})
}

// deckPager is the deck's arrows and one dot per session, the front's long.
func (a *App) deckPager(idxMemo *ui.Memo[int]) {
	arrow := func(dir int) {
		ui.Box().Style(pagerArrowStyle).OnClick(func() {
			a.deckGo(idxMemo.Peek()+dir, dir)
		}).Children(func() {
			ic := ui.Icon(icChevron).Style(s.FontSize(12), s.TextColor(colMuted))
			if dir < 0 {
				ic.Style(s.Rotate(180))
			}
		})
	}
	ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		arrow(-1)
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Padding(0, 2)).Children(func() {
			ui.DynamicOn(func() int { return len(a.active.Get()) }, func(n int) {
				for i := range n {
					dotIdx := i
					on := func() bool { return idxMemo.Get() == dotIdx }
					ui.Box().Style(
						s.Height(6), s.Radius(3), s.Cursor(s.CursorPointer),
						s.Width(6), s.Background(colFaint.Alpha(0.6)),
						s.When(on, s.Width(18), s.Background(colAccent)),
						ui.Animate(&ui.Transition{Animation: snappy, Size: true, Colors: true}),
					).OnClick(func() {
						cur := idxMemo.Peek()
						if dotIdx != cur {
							dir := 1
							if dotIdx < cur {
								dir = -1
							}
							a.deckGo(dotIdx, dir)
						}
					})
				}
			})
		})
		arrow(1)
	})
}

// deckView stacks the running sessions: the front one whole, up to two more
// peeking under it.
func (a *App) deckView(rv reveal, idxMemo *ui.Memo[int]) {
	behindFn := func() float32 {
		return float32(min(max(len(a.active.Get())-1, 0), 2))
	}
	shown := ui.AnimateTo(behindFn, gentle)
	box := ui.Column().Style(
		s.Width(s.Fill), s.Grow(1),
		s.Padding(func() s.Edges {
			peek := deckPeek * float32(min(max(len(a.active.Get())-1, 0), 2))
			return s.Pad(0, 0, peek, 0)
		}),
	).OnHover(func(in bool) {
		a.deck.hover = in
	})
	ui.Effect(func() {
		_ = shown.Get()
		_ = a.active.Get()
		box.Repaint()
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		sh := shown.Peek()
		t := p.Theme()
		frontCol := t.Resolve(colDeckFront)
		card0 := t.Resolve(colCard)
		lineCol := t.Resolve(colLine)
		peek := deckPeek * float32(min(max(len(a.active.Peek())-1, 0), 2))
		for k := 2; k >= 1; k-- {
			o := clamp01(float64(sh) - float64(k-1))
			if o <= 0 {
				continue
			}
			kf := float32(k)
			back := frontCol.Mix(card0, 0.35*kf)
			edge := lineCol.Alpha(float32(o) * (1 - 0.25*kf))
			rr := ui.Rect{X: r.X + 14*kf, Y: r.Y + deckPeek*kf*float32(o), W: r.W - 28*kf, H: r.H - peek}
			p.Fill(ui.Rect{X: rr.X - 1, Y: rr.Y - 1, W: rr.W + 2, H: rr.H + 2}, edge, 15)
			p.Fill(rr, back.Alpha(float32(o)), 14)
		}
	})
	frontKey := func() string {
		act := a.active.Get()
		if len(act) == 0 {
			return ""
		}
		i := idxMemo.Get()
		if i < 0 || i >= len(act) {
			i = 0
		}
		return sessionKey(act[i].row.Harness, act[i].row.SessionID)
	}
	box.Children(func() {
		ui.DynamicOn(frontKey, func(key string) {
			if key == "" {
				return
			}
			dir := float32(a.deck.dir)
			if dir == 0 {
				dir = 1
			}
			sessionByKey := func() (activeSession, bool) {
				for _, ac := range a.active.Get() {
					if sessionKey(ac.row.Harness, ac.row.SessionID) == key {
						return ac, true
					}
				}
				return activeSession{}, false
			}
			initial, ok := ui.Untrack(func() activeSession {
				for _, ac := range a.active.Peek() {
					if sessionKey(ac.row.Harness, ac.row.SessionID) == key {
						return ac
					}
				}
				return activeSession{}
			}), true
			if initial.row.SessionID == "" {
				ok = false
			}
			if !ok {
				return
			}
			ui.Column().Group().Style(
				deckFrontStyle,
				s.Enter(s.Y(26*dir), s.Scale(0.96), s.Opacity(0.45)),
			).OnClick(func() {
				for _, ac := range a.active.Peek() {
					if sessionKey(ac.row.Harness, ac.row.SessionID) == key {
						a.showSession(ac.row)
						return
					}
				}
			}).Children(func() {
				a.deckFront(rv, key, initial, sessionByKey)
			})
		})
	})
}

// deckFront is one running session: its orb of light, breathing faster the
// busier the session; what and where; what it costs; and its requests of
// the last minutes as beats drifting left.
func (a *App) deckFront(rv reveal, key string, initial activeSession, live func() (activeSession, bool)) {
	energy := ui.AnimateTo(func() float32 {
		ac, ok := live()
		if !ok {
			return 0
		}
		return float32(min(float64(ac.requests)/30, 1))
	}, gentle)

	ui.Row().Style(s.Gap(18), s.Align(s.Center)).Children(func() {
		orb := ui.Box().Style(orbWrapStyle)
		ui.Effect(func() {
			_ = energy.Get()
			orb.Repaint()
		})
		orb.Draw(func(p *ui.Painter, r ui.Rect) {
			drawOrb(p, r, energy.Peek(), !p.ReduceMotion())
		})
		ui.Column().Style(s.Gap(12), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Column().Style(s.Gap(3)).Children(func() {
				ui.Row().Style(s.Gap(7), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					toolBadge(initial.row.Harness, 18)
					ui.Text(func() string {
						if ac, ok := live(); ok {
							return sessionTitle(ac.row)
						}
						return sessionTitle(initial.row)
					}).Style(s.FontSize(14.5), s.FontWeight(s.Weight(650)), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
				})
				ui.Text(func() string {
					ac, ok := live()
					if !ok {
						ac = initial
					}
					sub := ac.model
					if p := projectName(ac.row.Project); p != "" {
						sub = p + " · " + sub
					}
					return sub + " · " + fmtAgo(a.now(), ac.last)
				}).Style(s.FontSize(12), s.TextColor(colMuted), s.SingleLine(true), s.Ellipsis("…"))
			})
			// What it cost and how fast it writes, then the pace in one quiet line.
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Row().Style(s.Gap(22), s.Align(s.End)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.End)).Children(func() {
						countNum(rv, func() float64 {
							if ac, ok := live(); ok {
								return ac.row.CostUSD
							}
							return initial.row.CostUSD
						}, func(v float64) string {
							return fmtMoney(curSig.Get(), v)
						}, s.Of(
							s.Font(display), s.FontSize(24), s.FontWeight(s.Bold), s.TextColor(colInk),
							tabularStyle, s.LetterSpacing(-0.4), s.NoWrap(true),
						))
						ui.Text(tr("thisSession")).Style(s.FontSize(12), s.TextColor(colMuted), s.NoWrap(true), s.Padding(0, 0, 4, 0))
					})
					ui.Row().Style(s.Gap(6), s.Align(s.End)).Children(func() {
						ui.Text(func() string {
							ac, ok := live()
							if !ok {
								ac = initial
							}
							if ac.rate > 0 {
								return fmtTokens(int64(math.Round(ac.rate)))
							}
							return "—"
						}).Style(
							s.Font(display), s.FontSize(24), s.FontWeight(s.Bold), s.TextColor(colInk),
							tabularStyle, s.LetterSpacing(-0.4), s.NoWrap(true),
						).ContentTransition(ui.ContentTransition{Numeric: true})
						ui.Text(func() string {
							ac, ok := live()
							if !ok {
								ac = initial
							}
							if ac.measured {
								return tr("tpsMeasured")
							}
							return tr("tpsUnit")
						}).Style(s.FontSize(12), s.TextColor(colMuted), s.NoWrap(true), s.Padding(0, 0, 4, 0))
					})
				})
				ui.Text(func() string {
					ac, ok := live()
					if !ok {
						ac = initial
					}
					return trf("perHour", fmtMoney(curSig.Get(), ac.perHour)) + "  ·  " + tr("hitRate") + " " + fmtPct(ac.hit) + "  ·  " + trn("reqIn10m", ac.requests)
				}).Style(s.FontSize(12), s.TextColor(colMuted), tabularStyle, s.SingleLine(true), s.Ellipsis("…")).
					ContentTransition(ui.ContentTransition{Numeric: true})
			})
		})
	})
	a.beats(key, initial)
}

// beats is the session's requests over the running window, one tick each,
// as tall as what it cost; they drift left as time passes and the newest glows.
func (a *App) beats(key string, initial activeSession) {
	// The orb's own light: periwinkle into violet, the newest in rose.
	from, to, newest := s.Hex("#8C9EFF"), s.Hex("#B97CF0"), s.Hex("#E58AD6")
	in := ui.NewAnimated(0, ui.Animation{Duration: 700 * time.Millisecond, Ease: easeOut})
	in.Set(1)
	built := a.now()
	builtWall := time.Now()

	box := ui.Box().Style(s.Width(s.Fill), s.Height(48))
	ui.Effect(func() {
		_ = in.Get()
		_ = a.active.Get()
		box.Repaint()
	})
	leftLabel := trf("minutesAgo", int(activeWindow/time.Minute))
	rightLabel := tr("now")

	box.Draw(func(p *ui.Painter, r ui.Rect) {
		ac := initial
		for _, cur := range a.active.Peek() {
			if sessionKey(cur.row.Harness, cur.row.SessionID) == key {
				ac = cur
				break
			}
		}
		moving := !p.ReduceMotion()
		t := a.now()
		if d := p.Now().Sub(builtWall); moving && d > 0 && d < 10*time.Minute && built.Equal(t) {
			t = t.Add(d)
		}
		const labelH = 15
		h := r.H - labelH
		base := r.Y + h
		p.Fill(ui.Rect{X: r.X, Y: base, W: r.W, H: 1}, colLine, 0)
		peak := 0.0
		for _, b := range ac.pulses {
			peak = max(peak, b.cost)
		}
		win := float32(activeWindow)
		inV := in.Peek()
		for i, b := range ac.pulses {
			age := float32(t.Sub(b.at))
			if age < 0 {
				age = 0
			}
			if age > win {
				continue
			}
			x := r.X + r.W*(1-age/win)
			v := float32(0.25)
			if peak > 0 {
				v = 0.18 + 0.82*float32(math.Sqrt(b.cost/peak))
			}
			bh := max((h-4)*v*inV, 2)
			al := 0.35 + 0.55*(1-age/win)
			col := from.Mix(to, (x-r.X)/max(r.W, 1))
			p.Fill(ui.Rect{X: x - 1.5, Y: base - bh, W: 3, H: bh}, col.Alpha(al), 1.5)
			if i == len(ac.pulses)-1 && moving {
				k := float32(p.Now().UnixMilli()%1800) / 1800
				rad := 3 + 5*k
				p.FillPath((&ui.Path{}).Circle(x, base-bh, rad), newest.Alpha(0.3*(1-k)))
				p.FillPath((&ui.Path{}).Circle(x, base-bh, 2.5), newest)
			}
		}
		drawText(p, r.X, base+3, leftLabel, 10, colFaint)
		drawTextRight(p, r.X+r.W, base+3, rightLabel, 10, colFaint)
		if moving {
			p.RepaintAfter(liveFrame)
		}
	})
}

// idleBody is the deck's place when nothing runs: the orb's place, dark.
func idleBody() {
	ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Grow(1)).Children(func() {
		ui.Box().Style(s.Width(84), s.Height(84), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			p.FillPath((&ui.Path{}).Circle(cx, cy, 30), colWell)
			p.StrokePath(ringPath(cx, cy, 24), 1.5, colFaint.Alpha(0.4))
			p.FillPath((&ui.Path{}).Circle(cx, cy, 4), colFaint)
		})
		ui.Column().Style(s.Gap(3), s.MinWidth(0), s.Grow(1)).Children(func() {
			ui.Text(tr("noActiveTitle")).Style(s.FontSize(15), s.FontWeight(s.Weight(650)), s.TextColor(colInk))
			ui.Text(tr("noActiveHint")).Style(s.FontSize(12.5), s.TextColor(colMuted), s.MaxLines(2))
		})
	})
}
