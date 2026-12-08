package gui

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared reusable style bundles (decoded once at startup).
var (
	cardStyle = s.Of(
		s.Padding(18, 20, 20, 20), s.Gap(14), s.Radius(16), s.Background(colCard), s.MinWidth(0),
		s.BorderWidth(1), s.BorderColor(colCardBorder),
		s.Shadow(
			s.BoxShadow{Y: 1, Blur: 3, Color: colCardShadow},
			s.BoxShadow{Y: 1, Color: colCardTopSheen, Inset: true},
		),
		ui.Animate(&ui.Transition{Animation: snappy, Colors: true, Pose: true, Opacity: true, Shadow: true}),
	)
	cardLiftStyle = s.Of(
		s.Hover(s.Y(-2), s.BorderColor(colCardBorderHover)),
	)
	captionStyle   = s.Of(s.FontSize(12), s.TextColor(colMuted))
	cardTitleStyle = s.Of(s.FontSize(14), s.FontWeight(s.Weight(650)), s.TextColor(colInk))
	pageTitleStyle = s.Of(s.Font(display), s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(colInk))
	tabularStyle   = s.FontFeatures("tnum")
	barMove        = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond}},
		Size:      true,
	})
	kpiCardStyle = s.Of(
		s.Gap(4), s.Padding(13, 15), s.Radius(12), s.Background(colCard),
		s.BorderWidth(1), s.BorderColor(colCardBorder), s.Grow(1), s.Basis(0), s.MinWidth(0),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: colCardShadow}),
	)
	// kpiInsetStyle is used for KPI tiles inside another card so they keep
	// crisp visual separation instead of white-on-white nesting.
	kpiInsetStyle = s.Of(
		s.Gap(4), s.Padding(12, 14), s.Radius(11), s.Background(colRaised),
		s.BorderWidth(1), s.BorderColor(colLine), s.Grow(1), s.Basis(0), s.MinWidth(0),
	)
	dangerBtnStyle = s.Of(
		s.TextColor(colBad),
		s.BorderColor(colBad.Alpha(0.28)),
		s.Hover(s.Background(colBad.Alpha(0.10)), s.BorderColor(colBad.Alpha(0.45))),
		s.Pressed(s.Background(colBad.Alpha(0.16))),
	)
)

// card is a raised, opaque surface with subtle top sheen and depth.
func card() ui.Element {
	return ui.Column().Style(cardStyle)
}

// cardTitle is a card's heading with optional content on the right.
func cardTitle(title string, right func()) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(cardTitleStyle)
		ui.Spacer()
		if right != nil {
			right()
		}
	})
}

// cardTitleDyn is cardTitle with a reactive heading.
func cardTitleDyn(title func() string, right func()) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(cardTitleStyle)
		ui.Spacer()
		if right != nil {
			right()
		}
	})
}

// caption is small muted text.
func caption[V ui.StringValue](text V) ui.Element {
	return ui.Text(text).Style(captionStyle)
}

// figure is a big number that rolls to a new value.
func figure[V ui.StringValue](text V, size float32) ui.Element {
	return ui.Text(text).Style(
		s.Font(display), s.FontSize(size), s.FontWeight(s.Bold), s.TextColor(colInk),
		tabularStyle, s.LetterSpacing(-size*0.02), s.NoWrap(true),
	).ContentTransition(ui.ContentTransition{Numeric: true})
}

// pageHeader is a page's title row with optional controls on the right.
func pageHeader(title string, right func()) {
	ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Height(36)).Children(func() {
		ui.Text(title).Style(pageTitleStyle)
		ui.Spacer()
		if right != nil {
			right()
		}
	})
}

// rangeLabels are the shared range choices' labels, in rangeDays order.
func rangeLabels() []string {
	return []string{tr("range7"), tr("range30"), tr("range90"), tr("rangeAll")}
}

// rangePicker chooses among the shared ranges with a sliding pill control.
func rangePicker(group string, sel *ui.Signal[int], fill bool, onChange func()) {
	pills(group, sel, fill, func(int) {
		if onChange != nil {
			onChange()
		}
	}, rangeLabels()...)
}

// swatch is a legend's colored square.
func swatch(col s.Color) ui.Element {
	return ui.Box().Style(s.Width(9), s.Height(9), s.Radius(2.5), s.Background(col), s.NoShrink(true))
}

// shareRow is a labeled horizontal bar with a value, for rankings and breakdowns.
func shareRow(lead func(), label, value, sub string, frac float64, col s.Color) ui.Element {
	return ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			if lead != nil {
				lead()
			}
			ui.Text(label).Style(s.FontSize(13), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
			ui.Spacer()
			if sub != "" {
				ui.Text(sub).Style(s.FontSize(12), s.TextColor(colMuted), s.NoWrap(true), tabularStyle)
			}
			ui.Text(value).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colInk), s.NoWrap(true), tabularStyle)
		})
		bar(frac, col, 5)
	})
}

// bar is a track filled to frac.
func bar(frac float64, col s.Color, height float32) ui.Element {
	frac = clamp01(frac)
	return ui.Box().Style(s.Width(s.Fill), s.Height(height), s.Radius(height/2), s.Background(colWell), s.Overflow(s.Clip)).Children(func() {
		if frac > 0 {
			ui.Box().Style(s.Height(s.Percent(100)), s.Width(s.Percent(float32(frac*100))), s.Radius(height/2), s.Background(col), barMove)
		}
	})
}

// barDyn is a track whose filled fraction follows a reactive getter.
func barDyn(frac func() float64, col func() s.Color, height float32) ui.Element {
	return ui.Box().Style(s.Width(s.Fill), s.Height(height), s.Radius(height/2), s.Background(colWell), s.Overflow(s.Clip)).Children(func() {
		ui.Box().Style(
			s.Height(s.Percent(100)),
			s.Width(func() s.Length { return s.Percent(float32(clamp01(frac()) * 100)) }),
			s.Radius(height/2),
			s.Background(col),
			barMove,
		)
	})
}

// ringPath is a full circle starting at the top and running clockwise, so
// that Trim(0, f) is the arc of a fraction f.
func ringPath(cx, cy, r float32) *ui.Path {
	const k = 0.5522847498
	p := &ui.Path{}
	p.MoveTo(cx, cy-r)
	p.CubeTo(cx+r*k, cy-r, cx+r, cy-r*k, cx+r, cy)
	p.CubeTo(cx+r, cy+r*k, cx+r*k, cy+r, cx, cy+r)
	p.CubeTo(cx-r*k, cy+r, cx-r, cy+r*k, cx-r, cy)
	p.CubeTo(cx-r, cy-r*k, cx-r*k, cy-r, cx, cy-r)
	return p
}

// pointOn is the point at fraction f clockwise from the top of a circle.
func pointOn(cx, cy, r, f float32) (float32, float32) {
	a := float64(f) * 2 * math.Pi
	return cx + r*float32(math.Sin(a)), cy - r*float32(math.Cos(a))
}

// emptyState is a centered hint for a page or card without data.
func emptyState(title, hint string) {
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.Padding(40)).Children(func() {
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colInk))
		if hint != "" {
			ui.Text(hint).Style(s.FontSize(12.5), s.TextColor(colMuted), s.TextAlign(s.Center), s.MaxWidth(360))
		}
	})
}

// errorLine shows an error banner when msg is non-empty.
func errorLine(msg string) {
	if msg == "" {
		return
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(9, 12), s.Radius(9), s.Background(colBad.Alpha(0.11)), s.BorderWidth(1), s.BorderColor(colBad.Alpha(0.22))).Children(func() {
		ui.Icon(icAlert).Style(s.FontSize(14), s.TextColor(colBad), s.NoShrink(true))
		ui.Text(msg).Style(s.FontSize(12), s.TextColor(colBad), s.Shrink(1), s.MinWidth(0))
	})
}

// errorBanner binds errorLine to a reactive error string.
func errorBanner(msg func() string) {
	ui.Show(func() bool { return msg() != "" }, func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(9, 12), s.Radius(9), s.Background(colBad.Alpha(0.11)), s.BorderWidth(1), s.BorderColor(colBad.Alpha(0.22))).Children(func() {
			ui.Icon(icAlert).Style(s.FontSize(14), s.TextColor(colBad), s.NoShrink(true))
			ui.Text(msg).Style(s.FontSize(12), s.TextColor(colBad), s.Shrink(1), s.MinWidth(0))
		})
	})
}

// pill is a small rounded tag.
func pill(text string, fg, bg s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(fg), s.Padding(2, 7), s.Radius(6), s.Background(bg), s.NoWrap(true))
}

// kpi is a standalone KPI tile (used on Sessions and Projects detail panes).
func kpi[V ui.StringValue](label string, value V) {
	ui.Column().Style(kpiCardStyle).Children(func() {
		caption(label).Style(s.FontSize(11), s.NoWrap(true))
		ui.Text(value).Style(s.Font(display), s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(colInk), tabularStyle, s.SingleLine(true), s.Ellipsis("…"))
	})
}

// kpiInset is a recessed KPI tile for inside another card (e.g. Settings → Data).
func kpiInset[V ui.StringValue](label string, value V) {
	ui.Column().Style(kpiInsetStyle).Children(func() {
		caption(label).Style(s.FontSize(11), s.NoWrap(true))
		ui.Text(value).Style(s.Font(display), s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(colInk), tabularStyle, s.SingleLine(true), s.Ellipsis("…"))
	})
}

// ---------- Painter text helpers (shape once, paint once) ----------

func drawText(p *ui.Painter, x, y float32, str string, size float32, col s.Color) {
	l := p.ShapeText(str, s.FontSize(size), 0)
	p.Text(l, x, y, col)
}

func drawTextCentered(p *ui.Painter, cx, y, minX, maxX float32, str string, size float32, col s.Color) {
	l := p.ShapeText(str, s.FontSize(size), 0)
	x := min(max(cx-l.Width/2, minX), maxX-l.Width)
	p.Text(l, x, y, col)
}

func drawTextRight(p *ui.Painter, rx, y float32, str string, size float32, col s.Color) {
	l := p.ShapeText(str, s.FontSize(size), 0)
	p.Text(l, rx-l.Width, y, col)
}
