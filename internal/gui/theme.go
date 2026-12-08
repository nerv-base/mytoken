// Package gui is MyToken's native interface: the main window and the tray
// panel, drawn with MyGo 1.0's retained, signal-based ui package.
//
// Look: opaque, quiet surfaces; color is reserved for money, quota and the
// tools themselves. Adaptive colors use style.LightDark so theme switches
// repaint without rebuilding or rebinding views.
package gui

import (
	"embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/mytoken/internal/model"
)

// Faces. display is for big figures and titles; text for everything else.
const (
	display  = "SF Pro Display, system-ui"
	textFace = "SF Pro Text, system-ui"
	monoFace = "SF Mono, Menlo, Consolas, monospace"
)

// Adaptive semantic palette pairs (defined once at package level so style
// interning keeps them constant across frames and theme switches).
var (
	colBg              = s.LightDark(s.Hex("#F4F5F7"), s.Hex("#111114"))
	colSide            = s.LightDark(s.Hex("#ECEDF0"), s.Hex("#16161A"))
	colCard            = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1B1B20"))
	colCardHover       = s.LightDark(s.Hex("#FCFCFE"), s.Hex("#202026"))
	colRaised          = s.LightDark(s.RGBA(20, 22, 40, 0.028), s.RGBA(255, 255, 255, 0.038))
	colRaisedHover     = s.LightDark(s.RGBA(20, 22, 40, 0.052), s.RGBA(255, 255, 255, 0.062))
	colWell            = s.LightDark(s.RGBA(20, 22, 40, 0.068), s.RGBA(255, 255, 255, 0.075))
	colWellHover       = s.LightDark(s.RGBA(20, 22, 40, 0.095), s.RGBA(255, 255, 255, 0.12))
	colInk             = s.LightDark(s.Hex("#18191D"), s.Hex("#EFEFF3"))
	colMuted           = s.LightDark(s.RGBA(36, 38, 48, 0.62), s.RGBA(235, 235, 245, 0.58))
	colFaint           = s.LightDark(s.RGBA(36, 38, 48, 0.40), s.RGBA(235, 235, 245, 0.36))
	colLine            = s.LightDark(s.RGBA(20, 22, 40, 0.075), s.RGBA(255, 255, 255, 0.07))
	colCardBorder      = s.LightDark(s.RGBA(20, 22, 40, 0.065), s.RGBA(255, 255, 255, 0.065))
	colCardBorderHover = s.LightDark(s.RGBA(20, 22, 40, 0.12), s.RGBA(255, 255, 255, 0.115))
	colHover           = s.LightDark(s.RGBA(20, 22, 40, 0.045), s.RGBA(255, 255, 255, 0.055))
	colSelected        = s.LightDark(s.RGBA(59, 111, 224, 0.11), s.RGBA(122, 162, 247, 0.17))
	colAccent          = s.LightDark(s.Hex("#3B6FE0"), s.Hex("#7AA2F7"))
	colAccentHover     = s.LightDark(s.Hex("#2F60CC"), s.Hex("#93B4FA"))
	colAccent2         = s.LightDark(s.Hex("#169C93"), s.Hex("#5FC9C0"))
	colGood            = s.LightDark(s.Hex("#1F9D62"), s.Hex("#4CC38A"))
	colWarn            = s.LightDark(s.Hex("#C98A12"), s.Hex("#E5B454"))
	colBad             = s.LightDark(s.Hex("#D9534F"), s.Hex("#EE6D6D"))
	colTip             = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#26262D"))
	colTipBorder       = s.LightDark(s.RGBA(20, 22, 40, 0.10), s.RGBA(255, 255, 255, 0.11))
	colKnob            = s.LightDark(s.Hex("#FFFFFF"), s.RGBA(255, 255, 255, 0.14))
	colKnobShadow      = s.LightDark(s.RGBA(20, 22, 40, 0.13), s.RGBA(0, 0, 0, 0.25))
	colCardShadow      = s.LightDark(s.RGBA(20, 22, 40, 0.045), s.RGBA(0, 0, 0, 0.22))
	colCardTopSheen    = s.LightDark(s.RGBA(255, 255, 255, 0.75), s.RGBA(255, 255, 255, 0.045))
	colDeckFront       = colCard.Mix(colInk, 0.025)
	colDeckFrontHover  = colDeckFront.Mix(colInk, 0.03)
	colPanelBg         = s.LightDark(s.RGBA(244, 245, 247, 0.88), s.RGBA(20, 20, 24, 0.88))
	colPanelCard       = s.LightDark(s.RGBA(255, 255, 255, 0.68), s.RGBA(255, 255, 255, 0.06))
	colPanelBorder     = s.LightDark(s.RGBA(20, 22, 40, 0.07), s.RGBA(255, 255, 255, 0.085))
	colRowStripe       = s.LightDark(s.RGBA(20, 22, 40, 0.018), s.RGBA(255, 255, 255, 0.022))

	// Medal colors for top-3 rankings.
	colGoldFg   = s.LightDark(s.Hex("#B7801A"), s.Hex("#F0C564"))
	colSilverFg = s.LightDark(s.Hex("#687284"), s.Hex("#B8C1D1"))
	colBronzeFg = s.LightDark(s.Hex("#A0623A"), s.Hex("#DCA079"))

	// Cache-read bar tint, soft enough that input/output stay clearly distinct.
	colCacheReadBar = s.LightDark(s.Hex("#A8C0F4"), s.Hex("#475A84"))
)

var (
	lightTheme = buildTheme(false)
	darkTheme  = buildTheme(true)
)

func buildTheme(dark bool) *ui.Theme {
	var base ui.Theme
	if dark {
		base = *ui.DarkTheme()
		base.Dark = true
		base.Background = s.Hex("#111114")
		base.Surface = s.RGBA(255, 255, 255, 0.07)
		base.SurfaceHover = s.RGBA(255, 255, 255, 0.11)
		base.SurfacePressed = s.RGBA(255, 255, 255, 0.15)
		base.Border = s.RGBA(255, 255, 255, 0.10)
		base.Text = s.Hex("#EFEFF3")
		base.TextMuted = s.RGBA(235, 235, 245, 0.58)
		base.Accent = s.Hex("#7AA2F7")
		base.AccentHover = base.Accent.Mix(s.RGB(255, 255, 255), 0.12)
		base.AccentPressed = base.Accent.Mix(s.RGB(0, 0, 0), 0.12)
		base.Danger = s.Hex("#EE6D6D")
		base.Warning = s.Hex("#E5B454")
		base.Success = s.Hex("#4CC38A")
		base.Selection = s.RGBA(122, 162, 247, 0.25)
		base.Focus = s.RGBA(122, 162, 247, 0.55)
	} else {
		base = *ui.LightTheme()
		base.Dark = false
		base.Background = s.Hex("#F4F5F7")
		base.Surface = s.Hex("#FFFFFF")
		base.SurfaceHover = s.Hex("#F4F5F8")
		base.SurfacePressed = s.Hex("#E8E9EE")
		base.Border = s.RGBA(20, 22, 40, 0.12)
		base.Text = s.Hex("#18191D")
		base.TextMuted = s.RGBA(36, 38, 48, 0.62)
		base.Accent = s.Hex("#3B6FE0")
		base.AccentHover = base.Accent.Mix(s.RGB(255, 255, 255), 0.12)
		base.AccentPressed = base.Accent.Mix(s.RGB(0, 0, 0), 0.12)
		base.Danger = s.Hex("#D9534F")
		base.Warning = s.Hex("#C98A12")
		base.Success = s.Hex("#1F9D62")
		base.Selection = s.RGBA(59, 111, 224, 0.18)
		base.Focus = s.RGBA(59, 111, 224, 0.45)
	}
	base.AccentText = s.RGB(255, 255, 255)
	base.Radius = 8
	base.Font = textFace
	return &base
}

// applyAppearance binds MyToken's light/dark themes on c according to mode
// ("", "light", "dark"). Called inside a ui.Effect on the window's thread.
func applyAppearance(c *ui.Context, mode string) {
	switch mode {
	case "light":
		c.SetTheme(lightTheme)
	case "dark":
		c.SetTheme(darkTheme)
	default:
		c.SetThemes(lightTheme, darkTheme)
	}
}

// usageColor is the color of a quota or share that is frac used.
func usageColor(frac float64) s.Color {
	switch {
	case frac >= 0.85:
		return colBad
	case frac >= 0.7:
		return colWarn
	}
	return colGood
}

// series is the palette of chart series that are not tools (models,
// providers, projects), in the order they are given: muted, evenly spaced
// hues that sit together.
var series = []s.Color{
	s.Hex("#6F96EA"), s.Hex("#4FB3A9"), s.Hex("#D9A54C"), s.Hex("#D97A8C"),
	s.Hex("#9A86DB"), s.Hex("#5BAAD1"), s.Hex("#C9845A"), s.Hex("#8BAF6A"),
}

func seriesAt(i int) s.Color { return series[((i%len(series))+len(series))%len(series)] }

// otherColor colors the "everything else" bucket.
var otherColor = s.Hex("#8E8E99")

// harnessColor gives each tool a stable color: a hue near its brand's, at
// one shared lightness and softness, so that tools side by side in a bar or
// a legend read as one family instead of a row of loud logos.
func harnessColor(h model.Harness) s.Color {
	switch h {
	case model.ClaudeCode:
		return s.Hex("#D98B6F")
	case model.ClaudeDesktop:
		return s.Hex("#C9A27C")
	case model.Codex:
		return s.Hex("#5AB497")
	case model.DSH:
		return s.Hex("#7F98EC")
	case model.Pi:
		return s.Hex("#56B2B8")
	case model.Gemini:
		return s.Hex("#6AA5DD")
	case model.OpenCode:
		return s.Hex("#9B8BD8")
	case model.Crush:
		return s.Hex("#D985A0")
	case model.Cline:
		return s.Hex("#8E96A8")
	case model.Roo:
		return s.Hex("#CF8FB5")
	case model.Kilo:
		return s.Hex("#D3AE62")
	case model.OpenClaude:
		return s.Hex("#8FBA74")
	case model.Qwen:
		return s.Hex("#8A8FE0")
	case model.Kimi:
		return s.Hex("#6E9FE6")
	case model.Grok:
		return s.Hex("#9097A3")
	case model.OpenClaw:
		return s.Hex("#DE8A84")
	case model.Goose:
		return s.Hex("#7FA88A")
	case model.Droid:
		return s.Hex("#E09A6A")
	case model.Forge:
		return s.Hex("#BF9676")
	case model.WorkBuddy:
		return s.Hex("#5FBB9D")
	case model.CodeBuddy:
		return s.Hex("#9A8FDF")
	case model.CodeBuddyCN:
		// The mainland build keeps the same mark, shifted to its own blue.
		return s.Hex("#6C8EF5")
	case model.Cindy:
		return s.Hex("#E2685F")
	case model.Hermes:
		return s.Hex("#C9B16A")
	case model.Amp:
		return s.Hex("#E0907F")
	case model.Kiro:
		return s.Hex("#A98BE0")
	case model.Zed:
		return s.Hex("#7095E0")
	case model.Antigravity:
		return s.Hex("#73A0E8")
	case model.Codebuff:
		return s.Hex("#67BFA0")
	case model.Mux:
		return s.Hex("#8A95A6")
	case model.ZCode:
		return s.Hex("#8D88E6")
	case model.MiniMaxCode:
		return s.Hex("#E29B6E")
	case model.MiMoCode:
		return s.Hex("#E5A877")
	case model.StepCode:
		return s.Hex("#6F92E3")
	case model.Trae:
		// Trae's own mark is a black tile; the color is the red it accents with.
		return s.Hex("#E2564A")
	case model.Qoder:
		// Qoder's mark is green.
		return s.Hex("#2ADB5C")
	}
	return s.Hex("#9297A3")
}

// Tool marks are the tools' own logos (the MIT-licensed @lobehub/icons set
// plus Droid's and OpenClaude's brand assets; brand/README.md lists every
// source). Colored logos keep their colors; one-color ones take the tool's
// color. Tools without a bundled mark show their initial.
//
//go:embed brand/*.svg
var brandFS embed.FS

type brandMark struct {
	svg     *ui.SVG
	colored bool
	tile    bool // the logo is its own rounded tile
}

func loadBrand(name string) *ui.SVG {
	b, err := brandFS.ReadFile("brand/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(b)
}

// quotaHarness maps quota accounts that belong to a tracked tool to it, so
// they wear the tool's badge.
var quotaHarness = map[string]model.Harness{
	"codex":       model.Codex,
	"workbuddy":   model.WorkBuddy,
	"codebuddy":   model.CodeBuddy,
	"kimi":        model.Kimi,
	"deepseek":    model.DSH,
	"qoder":       model.Qoder,
	"antigravity": model.Antigravity,
}

// quotaIcons are the marks of quota accounts without a tracked tool.
var quotaIcons = map[string]brandMark{
	"claude":  {loadBrand("claude-color"), true, false},
	"cursor":  {loadBrand("cursor"), false, false},
	"trae":    {loadBrand("trae-color"), true, false},
	"qoder":   {loadBrand("qoder-color"), true, false},
	"copilot": {loadBrand("githubcopilot"), false, false},
	"zcode":   {loadBrand("zai"), false, false},
}

var harnessIcons = func() map[model.Harness]brandMark {
	load := loadBrand
	return map[model.Harness]brandMark{
		model.ClaudeCode:    {load("claudecode-color"), true, false},
		model.Codex:         {load("openai"), false, false},
		model.Gemini:        {load("gemini-color"), true, false},
		model.DSH:           {load("deepseek-color"), true, false},
		model.OpenCode:      {load("opencode"), false, false},
		model.Cline:         {load("cline"), false, false},
		model.Roo:           {load("roocode"), false, false},
		model.Kilo:          {load("kilocode"), false, false},
		model.Pi:            {load("pi"), false, false},
		model.Crush:         {icon(`<path d="M12 19.5s-7.5-4.4-7.5-10A4.2 4.2 0 0 1 12 7a4.2 4.2 0 0 1 7.5 2.5c0 5.6-7.5 10-7.5 10z"/>`), false, false},
		model.ClaudeDesktop: {load("claude-color"), true, false},
		model.CodeBuddy:     {load("codebuddy-color"), true, true},
		model.CodeBuddyCN:   {load("codebuddy-color"), true, true},
		model.Cindy:         {load("cindy"), false, false},
		model.Hermes:        {load("hermesagent"), false, false},
		model.Qwen:          {load("qwen-color"), true, false},
		model.Kimi:          {load("kimi-color"), true, false},
		model.Grok:          {load("grok"), false, false},
		model.OpenClaw:      {load("openclaw-color"), true, false},
		model.Goose:         {load("goose"), false, false},
		model.WorkBuddy:     {load("workbuddy-color"), true, true},
		model.Droid:         {load("droid-color"), true, true},
		model.OpenClaude:    {load("openclaude-color"), true, false},
		model.Forge:         {load("forge"), false, false},
		model.Amp:           {load("amp-color"), true, false},
		model.Kiro:          {load("kiro-color"), true, true},
		model.Antigravity:   {load("antigravity-color"), true, false},
		model.Zed:           {load("zed"), false, false},
		model.Mux:           {load("mux"), false, false},
		model.ZCode:         {load("zai"), false, false},
		model.MiniMaxCode:   {load("minimax-color"), true, false},
		model.MiMoCode:      {load("xiaomimimo"), false, false},
		model.StepCode:      {load("stepfun-color"), true, false},
		model.Trae:          {load("trae-color"), true, false},
		model.Qoder:         {load("qoder-color"), true, false},
	}
}()

// toolBadge is a tool's logo on a tinted rounded square.
func toolBadge(h model.Harness, box float32) ui.Element {
	m, ok := harnessIcons[h]
	if ok && m.tile {
		return ui.Image(m.svg).Style(s.Width(box), s.Height(box), s.NoShrink(true))
	}
	col := harnessColor(h)
	return ui.Box().Style(
		s.Width(box), s.Height(box), s.Radius(box*0.28),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(col.Alpha(0.14)),
	).Children(func() {
		switch {
		case !ok:
			name := []rune(h.DisplayName())
			if len(name) == 0 {
				name = []rune("?")
			}
			ui.Text(string(name[0])).Style(s.FontSize(box*0.5), s.FontWeight(s.Bold), s.TextColor(col))
		case m.colored:
			ui.Image(m.svg).Style(s.Width(box*0.58), s.Height(box*0.58), s.NoShrink(true))
		default:
			ui.Icon(m.svg).Style(s.FontSize(box*0.58), s.TextColor(col), s.NoShrink(true))
		}
	})
}

// icon parses a 24×24 stroked icon drawn in currentColor.
func icon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	icOverview = icon(`<rect x="3" y="3" width="7" height="9" rx="2"/><rect x="14" y="3" width="7" height="5" rx="2"/><rect x="14" y="12" width="7" height="9" rx="2"/><rect x="3" y="16" width="7" height="5" rx="2"/>`)
	icSessions = icon(`<path d="M4 6h16M4 12h16M4 18h10"/>`)
	icRanking  = icon(`<path d="M8 21V11M16 21V7M12 21V3M4 21h16"/>`)
	icProjects = icon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	icSettings = icon(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>`)
	icGeneral  = icon(`<path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/>`)
	icSources  = icon(`<ellipse cx="12" cy="5" rx="8" ry="3"/><path d="M4 5v6c0 1.7 3.6 3 8 3s8-1.3 8-3V5M4 11v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"/>`)
	icPrice    = icon(`<path d="M12 2v20M17 5H9.5a3.5 3.5 0 0 0 0 7h5a3.5 3.5 0 0 1 0 7H6"/>`)
	icDatabase = icon(`<path d="M21 12a9 9 0 0 1-15.5 6.2L3 16"/><path d="M3 12A9 9 0 0 1 18.5 5.8L21 8"/><path d="M3 21v-5h5M21 3v5h-5"/>`)
	icSearch   = icon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`)
	icFolder   = icon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	icClock    = icon(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`)
	icWindow   = icon(`<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M3 9h18"/>`)
	icPower    = icon(`<path d="M12 3v9"/><path d="M6.4 6.4a8 8 0 1 0 11.2 0"/>`)
	icRefresh  = icon(`<path d="M21 12a9 9 0 0 1-15.5 6.2L3 16"/><path d="M3 12A9 9 0 0 1 18.5 5.8L21 8"/><path d="M3 21v-5h5M21 3v5h-5"/>`)
	icChevron  = icon(`<path d="m9 6 6 6-6 6"/>`)
	icBack     = icon(`<path d="m15 6-6 6 6 6"/>`)
	icBolt     = icon(`<path d="M13 2 4 14h7l-1 8 9-12h-7z"/>`)
	icCheck    = icon(`<path d="m5 12 5 5 9-10"/>`)
	icAlert    = icon(`<path d="M12 9v4M12 17h.01"/><path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z"/>`)
	icTrash    = icon(`<path d="M3 6h18M8 6V4h8v2M6 6l1 14h10l1-14"/>`)
)
