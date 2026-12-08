package gui

import (
	_ "embed"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/nerv-base/mytoken/internal/model"
	"github.com/nerv-base/mytoken/internal/query"
)

// Window geometry the app's main.go uses.
const (
	// TrafficLightX and TrafficLightY place macOS's window buttons inside
	// the sidebar, above the logo.
	TrafficLightX = 18
	TrafficLightY = 18
	sidebarWidth  = 212
	dragHeight    = 30
)

var navItems = []struct {
	id string
	ic *ui.SVG
}{{"overview", icOverview}, {"sessions", icSessions}, {"ranking", icRanking}, {"projects", icProjects}, {"settings", icSettings}}

type navMatch struct{}

var (
	navRowStyle = s.Of(
		s.Gap(10), s.Align(s.Center), s.Padding(7.5, 10), s.Radius(9),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colHover)),
		s.Pressed(s.Scale(0.985)),
		ui.Animate(&ui.Transition{Animation: quick, Colors: true, Pose: true}),
	)
	navRowActiveStyle = s.Of(
		s.Hover(s.Background(s.Transparent)),
	)
	navIndicatorStyle = s.Of(
		s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), s.ZIndex(-1),
		s.Radius(9), s.Background(colSelected),
		ui.Animate(&ui.Transition{Animation: snappy, Match: navMatch{}}),
	)
	navIconStyle = s.Of(
		s.FontSize(16), s.TextColor(colMuted), s.NoShrink(true),
		s.GroupHover(s.TextColor(colInk)),
		ui.Animate(&ui.Transition{Animation: quick, Colors: true}),
	)
	navIconActive = s.TextColor(colAccent)
	navLabelStyle = s.Of(
		s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(colMuted),
		s.SingleLine(true), s.Shrink(1), s.MinWidth(0),
		s.GroupHover(s.TextColor(colInk)),
		ui.Animate(&ui.Transition{Animation: quick, Colors: true}),
	)
	navLabelActive = s.Of(s.FontWeight(s.Weight(650)), s.TextColor(colInk))

	sideToolRowStyle = s.Of(
		s.Gap(9), s.Align(s.Center), s.Padding(5, 10), s.Radius(8),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colHover)),
		s.Pressed(s.Scale(0.985)),
		ui.Animate(&ui.Transition{Animation: snappy, Position: true, Colors: true, Pose: true, Opacity: true}),
		s.Enter(s.Opacity(0), s.Collapse(true)),
		s.Exit(s.Opacity(0), s.Collapse(true)),
	)
)

// MainView is the main window's content.
func (a *App) MainView() {
	c := ui.Current()
	ui.Effect(func() {
		applyAppearance(c, a.appearance.Get())
	})
	c.Root().Style(s.Background(colBg))
	titleBar := c.TitleBar()
	ui.DynamicOn(langSig.Get, func(_ string) {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.sidebar(titleBar)
			ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(colLine), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
				// The window drags by the strip above the page, as by a title bar.
				ui.Box().DragWindow().Style(
					s.Width(s.Fill),
					s.Height(func() s.Length { return s.Px(max(dragHeight, titleBar.Get().Height)) }),
					s.NoShrink(true),
				)
				ui.DynamicOn(a.page.Get, func(page string) {
					switch page {
					case "sessions":
						a.sessionsPage()
					case "ranking":
						scrollPage(func() { a.rankingPage() })
					case "projects":
						a.projectsPage()
					case "settings":
						a.settingsPage()
					default:
						scrollPage(func() { a.overviewPage() })
					}
				})
			})
		})
	})
}

// scrollPage is the scrolling body of a page.
const pageMaxWidth = 1560

func scrollPage(body func()) {
	ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
		// Wide screens get a wider page, centred, not a strip on the left.
		ui.Column().Style(
			s.Padding(0, 28, 28, 28), s.Gap(16), s.MaxWidth(pageMaxWidth),
			s.Width(s.Fill), s.AlignSelf(s.Center),
		).Children(body)
	})
}

func (a *App) sidebar(titleBar ui.Reader[ui.TitleBar]) {
	ui.Column().Style(
		s.Width(sidebarWidth), s.Height(s.Fill), s.NoShrink(true), s.Background(colSide),
		s.Padding(func() s.Edges {
			top := float32(22)
			if titleBar.Get().Left > 0 {
				// The window buttons sit at the top left: the logo goes below them.
				top = TrafficLightY + 30
			}
			return s.Pad(top, 10, 14, 10)
		}),
		s.Gap(18),
	).Children(func() {
		ui.Row().DragWindow().Style(s.Gap(9), s.Align(s.Center), s.Padding(0, 10)).Children(func() {
			logo(22)
			ui.Text("MyToken").Style(s.Font(display), s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(colInk))
		})
		a.nav()
		ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
			a.sideToday()
		})
		a.sidebarFooter()
	})
}

// nav is the page list: an icon, a name and, for some pages, a live value;
// the selection pill slides from page to page via Transition.Match.
func (a *App) nav() {
	ui.Column().Role(ui.RoleList).Label(tr("navigation")).Style(s.Gap(2)).Children(func() {
		for _, it := range navItems {
			id := it.id
			ic := it.ic
			on := func() bool { return a.page.Get() == id }
			ui.Row().Group().Style(navRowStyle, s.When(on, navRowActiveStyle)).OnClick(func() {
				a.goTo(id)
			}).Children(func() {
				ui.Show(on, func() {
					ui.Box().PassThrough(true).Style(navIndicatorStyle)
				})
				ui.Icon(ic).Style(navIconStyle, s.When(on, navIconActive))
				ui.Text(tr(id)).Style(navLabelStyle, s.When(on, navLabelActive))
				ui.Spacer()
				a.navValue(id)
			})
		}
	})
}

// navValue is a page's live value beside its name.
func (a *App) navValue(page string) {
	switch page {
	case "overview":
		ui.Show(func() bool { return a.ov.Get().ready }, func() {
			ui.Text(func() string {
				return fmtMoneyShort(curSig.Get(), a.ov.Get().today.CostUSD)
			}).Style(s.FontSize(12), s.TextColor(colMuted), tabularStyle, s.NoWrap(true)).
				ContentTransition(ui.ContentTransition{Numeric: true})
		})
	case "sessions":
		ui.Show(func() bool { return a.ov.Get().ready && len(a.active.Get()) > 0 }, func() {
			ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
				liveDot()
				ui.Text(func() string {
					return strconv.Itoa(len(a.active.Get()))
				}).Style(s.FontSize(12), s.TextColor(colMuted), tabularStyle, s.NoWrap(true))
			})
		})
	}
}

// liveDot is the green dot of something running, breathing unless motion
// is reduced.
func liveDot() {
	ui.Box().Style(s.Width(10), s.Height(10), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		if !p.ReduceMotion() {
			k := float32(p.Now().UnixMilli()%2000) / 2000
			rad := 3 + 2.5*k
			p.Fill(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, colGood.Alpha(0.35*(1-k)), rad)
			p.RepaintAfter(liveFrame)
		}
		p.Fill(ui.Rect{X: cx - 3, Y: cy - 3, W: 6, H: 6}, colGood, 3)
	})
}

// sideToday lists today's spend by tool under the pages; clicking a tool
// jumps to Sessions filtered to that tool.
func (a *App) sideToday() {
	tools := ui.NewMemoFunc(func() []query.Bucket {
		ov := a.ov.Get()
		if !ov.ready {
			return nil
		}
		var out []query.Bucket
		for _, b := range ov.todayTools {
			if b.CostUSD > 0 {
				out = append(out, b)
			}
		}
		return out
	}, nil)
	ui.Show(func() bool { return len(tools.Get()) > 0 }, func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text(tr("today")).Style(s.FontSize(11), s.FontWeight(s.Weight(650)), s.TextColor(colFaint), s.Padding(0, 10, 4, 10))
			ui.For(tools, func(b query.Bucket) string { return b.Key }, func(b query.Bucket) {
				h := model.Harness(b.Key)
				cost := b.CostUSD
				ui.Row().Style(sideToolRowStyle).OnClick(func() {
					a.openToolSessions(h)
				}).Children(func() {
					toolBadge(h, 18)
					ui.Text(h.DisplayName()).Style(s.FontSize(12.5), s.TextColor(colInk.Alpha(0.88)), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
					ui.Spacer()
					ui.Text(func() string {
						return fmtMoneyShort(curSig.Get(), cost)
					}).Style(s.FontSize(12), s.TextColor(colMuted), tabularStyle, s.NoWrap(true)).
						ContentTransition(ui.ContentTransition{Numeric: true})
				})
			})
		})
	})
}

// openToolSessions switches to Sessions filtered by tool h.
func (a *App) openToolSessions(h model.Harness) {
	a.ssQuery.Set("")
	a.ssTool.Set(string(h))
	a.ssSel.Set("")
	if a.page.Peek() != "sessions" {
		a.page.Set("sessions")
	}
	a.loadSessions()
}

// sidebarFooter says what is running, or that nothing is.
func (a *App) sidebarFooter() {
	ui.Show(func() bool { return a.ov.Get().ready }, func() {
		hasLive := func() bool { return len(a.active.Get()) > 0 }
		ui.Row().Style(
			s.Gap(8), s.Align(s.Center), s.Padding(9, 12), s.Radius(10),
			s.Background(colCard.Alpha(0.75)), s.BorderWidth(1), s.BorderColor(colLine),
			s.When(hasLive, s.Cursor(s.CursorPointer), s.Hover(s.Background(colCard), s.BorderColor(colCardBorderHover))),
			ui.Animate(&ui.Transition{Animation: quick, Colors: true}),
		).OnClick(func() {
			if len(a.active.Peek()) > 0 {
				a.goTo("sessions")
			}
		}).Children(func() {
			ui.Show(hasLive, func() {
				liveDot()
				caption(func() string {
					return trf("sessionsLive", len(a.active.Get()))
				}).Style(s.FontSize(11.5), s.TextColor(colInk), s.SingleLine(true))
			}, func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(colFaint), s.NoShrink(true))
				caption(tr("idle")).Style(s.FontSize(11.5))
			})
		})
	})
}

// logo is the app's mark, the app icon without its tile's margin: the
// live orb in a quota ring (resources/icon-src/render.py draws both).
func logo(size float32) ui.Element {
	return ui.Image(logoBitmap).Style(s.Width(size), s.Height(size), s.NoShrink(true))
}

//go:embed logo.png
var logoPNG []byte

var logoBitmap = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(logoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()
