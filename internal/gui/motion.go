package gui

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Motion, in the spirit of motion.dev, now built on MyGo 1.0's retained
// transitions, shared elements (Transition.Match), and paint-only states.
// Nothing moves at rest: the only continuous motion is the running sessions'
// beats, the orb shader, and the heatmap's slow breath.

var (
	easeOut = ui.CubicBezier(0.22, 1, 0.36, 1)
	expoOut = ui.CubicBezier(0.16, 1, 0.3, 1)
	snappy  = ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.16}}
	gentle  = ui.Animation{Spring: ui.SpringOptions{Duration: 720 * time.Millisecond, Bounce: 0.10}}
	bouncy  = ui.Animation{Spring: ui.SpringOptions{Duration: 1050 * time.Millisecond, Bounce: 0.22}}
	quick   = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}
	stagger = 55 * time.Millisecond
)

func delayed(a ui.Animation, d time.Duration) ui.Animation {
	a.Delay = d
	return a
}

// reveal carries a card's scroll-visibility signal and stagger delay to the
// charts and counting figures inside it.
type reveal struct {
	seen  *ui.Signal[bool]
	delay time.Duration
}

func (r reveal) isSeen() bool {
	if r.seen == nil {
		return true
	}
	return r.seen.Get()
}

// rcard creates a card that reveals its content once it enters view,
// staggered by order, and lifts subtly under the pointer when lift is true.
func rcard(order int, lift bool) (ui.Element, reveal) {
	delay := time.Duration(order) * stagger
	el := card()
	if lift {
		el.Style(cardLiftStyle)
	}
	el.Style(s.Enter(s.Opacity(0), s.Y(14), s.Scale(0.985)))
	seen := ui.NewSignal(false)
	inView := el.InView(ui.InViewOptions{})
	ui.Watch(inView.Get, func(v, _ bool) {
		if v && !seen.Peek() {
			seen.Set(true)
		}
	})
	return el, reveal{seen: seen, delay: delay}
}

// countNum displays a number that counts up as its card enters view and
// glides smoothly whenever val changes.
func countNum(rv reveal, val func() float64, format func(float64) string, st s.Attr) ui.Element {
	anim := ui.NewAnimated(0, ui.Animation{Duration: 700 * time.Millisecond, Ease: expoOut})
	first := true
	type target struct {
		seen bool
		v    float64
	}
	ui.Watch(func() target {
		return target{seen: rv.isSeen(), v: val()}
	}, func(cur, _ target) {
		if !cur.seen {
			return
		}
		an := ui.Animation{Duration: 700 * time.Millisecond, Ease: expoOut}
		if first {
			first = false
			an = ui.Animation{Duration: 1100 * time.Millisecond, Ease: expoOut, Delay: rv.delay + 100*time.Millisecond}
		}
		anim.Animate(float32(cur.v), an)
	})
	return ui.Text(func() string {
		shown := anim.Get()
		v := val()
		if math.Abs(float64(shown)-v) < math.Abs(v)*1e-5 || float32(v) == shown {
			return format(v)
		}
		return format(float64(shown))
	}).Style(st)
}

// heroNum is a large display counting figure.
func heroNum(rv reveal, val func() float64, format func(float64) string, size float32) ui.Element {
	return countNum(rv, val, format, s.Of(
		s.Font(display), s.FontSize(size), s.FontWeight(s.Bold), s.TextColor(colInk),
		s.FontFeatures("tnum"), s.LetterSpacing(-size*0.02), s.NoWrap(true),
	))
}

// statNum is a small muted label over a counting figure.
func statNum(rv reveal, label func() string, val func() float64, format func(float64) string) {
	ui.Column().Style(s.Gap(3), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(colMuted), s.SingleLine(true))
		countNum(rv, val, format, s.Of(
			s.Font(display), s.FontSize(16), s.FontWeight(s.Weight(650)), s.TextColor(colInk),
			s.FontFeatures("tnum"), s.NoWrap(true),
		))
	})
}

// statNumStatic is statNum with a fixed label string.
func statNumStatic(rv reveal, label string, val func() float64, format func(float64) string) {
	ui.Column().Style(s.Gap(3), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(colMuted), s.SingleLine(true))
		countNum(rv, val, format, s.Of(
			s.Font(display), s.FontSize(16), s.FontWeight(s.Weight(650)), s.TextColor(colInk),
			s.FontFeatures("tnum"), s.NoWrap(true),
		))
	})
}

// pressStyle squashes an element gently while pressed, as whileTap.
var pressStyle = s.Of(
	s.Pressed(s.Scale(0.96)),
	ui.Animate(&ui.Transition{Animation: snappy, Pose: true, Colors: true}),
)

// pillMatch identifies a sliding pill indicator group for Transition.Match.
type pillMatch string

var (
	pillRailStyle = s.Of(
		s.Padding(3), s.Gap(2), s.Radius(10), s.Background(colWell), s.NoShrink(true),
		s.BorderWidth(1), s.BorderColor(colLine),
	)
	pillItemStyle = s.Of(
		s.Padding(5, 11), s.Radius(7.5), s.Cursor(s.CursorPointer),
		s.Align(s.Center), s.Justify(s.Center),
		s.Pressed(s.Scale(0.96)),
		ui.Animate(&ui.Transition{Animation: snappy, Pose: true}),
	)
	pillKnobStyle = s.Of(
		s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), s.ZIndex(-1),
		s.Radius(7.5), s.Background(colKnob),
		s.BorderWidth(1), s.BorderColor(colCardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: colKnobShadow}),
	)
	pillLabelStyle = s.Of(
		s.FontSize(12.5), s.FontWeight(s.Weight(600)), s.TextColor(colMuted), s.NoWrap(true),
		s.GroupHover(s.TextColor(colInk)),
		ui.Animate(&ui.Transition{Animation: quick, Colors: true}),
	)
	pillLabelActive = s.TextColor(colInk)
)

// pills is a segmented control whose active knob slides smoothly via
// Transition.Match. When fill is true, segments share the full width evenly.
func pills(group string, sel *ui.Signal[int], fill bool, onChange func(int), labels ...string) ui.Element {
	rail := pillRailStyle
	if fill {
		rail = s.Of(pillRailStyle, s.Width(s.Fill))
	}
	matchTr := ui.Animate(&ui.Transition{Animation: snappy, Match: pillMatch(group)})
	return ui.Row().Style(rail).Children(func() {
		for i, l := range labels {
			idx := i
			on := func() bool { return sel.Get() == idx }
			itemSt := pillItemStyle
			if fill {
				itemSt = s.Of(pillItemStyle, s.Grow(1), s.Basis(0))
			}
			ui.Box().Group().Style(itemSt).OnClick(func() {
				if sel.Peek() != idx {
					sel.Set(idx)
					if onChange != nil {
						onChange(idx)
					}
				}
			}).Children(func() {
				ui.Show(on, func() {
					ui.Box().PassThrough(true).Style(pillKnobStyle, matchTr)
				})
				ui.Text(l).Style(pillLabelStyle, s.When(on, pillLabelActive))
			})
		}
	})
}

// ---------- curves for what Draw animates itself (paint-only) ----------

func clamp01(x float64) float64 { return math.Max(0, math.Min(1, x)) }

func lerp(a, b, k float64) float64 { return a + (b-a)*k }

// liveFrame is how often the slow, continuous motions (the running
// sessions' ripples and beats, the breathing dots) repaint: they drift
// too slowly to need every display frame, and the window costs CPU per
// frame.
const liveFrame = time.Second / 15
