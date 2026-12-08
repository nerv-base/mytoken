package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/mytoken/internal/model"
	"github.com/nerv-base/mytoken/internal/query"
)

// TestReactiveGraphClean walks every page, sub-tab, and the tray panel,
// asserting that MyGo 1.0 records zero untracked signal reads, zero static
// effects, and zero owned writes.
func TestReactiveGraphClean(t *testing.T) {
	h := newHarness(t)
	tt := ui.NewTester(h.app.MainView, 1280, 900)
	settle(t, h, tt)

	for _, page := range []string{"overview", "sessions", "ranking", "projects", "settings"} {
		h.app.goTo(page)
		settle(t, h, tt)
		switch page {
		case "overview":
			h.app.spendTab.Set(1)
			settle(t, h, tt)
			h.app.spendTab.Set(0)
			settle(t, h, tt)
			h.app.chartRange.Set(0)
			settle(t, h, tt)
			h.app.quotaAll.Set(true)
			settle(t, h, tt)
		case "sessions":
			sr := h.app.ss.Peek()
			if len(sr.shown) == 0 {
				t.Fatal("demo sessions empty")
			}
			r := sr.rows[sr.shown[0]]
			h.app.ssSel.Set(sessionKey(r.Harness, r.SessionID))
			settle(t, h, tt)
			if !tt.HasText(sessionTitle(r)) {
				t.Fatalf("selected session %q not shown", sessionTitle(r))
			}
			// Verify localized search placeholder is shown.
			if !tt.HasText(tr("searchSessions")) {
				t.Fatalf("localized search placeholder %q missing; texts=%v", tr("searchSessions"), tt.Texts())
			}
		case "ranking":
			for _, dim := range []int{1, 2, 0} {
				h.app.rkDim.Set(dim)
				settle(t, h, tt)
			}
		case "projects":
			pj := h.app.pj.Peek()
			if len(pj.rows) == 0 {
				t.Fatal("demo projects empty")
			}
			h.app.pjSel.Set(pj.rows[0].Key)
			settle(t, h, tt)
			if !tt.HasText(projectLabel(pj.rows[0])) {
				t.Fatalf("selected project %q not shown", projectLabel(pj.rows[0]))
			}
		case "settings":
			for _, g := range []string{"sources", "prices", "data", "general"} {
				h.app.set.group.Set(g)
				settle(t, h, tt)
			}
		}
		assertCleanGraph(t, tt)
	}

	pt := ui.NewTester(h.app.PanelView, TrayWidth, TrayHeight)
	settle(t, h, pt)
	assertCleanGraph(t, pt)
}

// TestLiveLanguageAndCurrency verifies that changing language and currency
// updates mounted retained views immediately.
func TestLiveLanguageAndCurrency(t *testing.T) {
	h := newHarness(t)
	tt := ui.NewTester(h.app.MainView, 1280, 900)
	settle(t, h, tt)

	// Switch to English and check heading updates.
	setLang("en")
	tt.Frame()
	if !tt.HasText("Overview") {
		t.Fatalf("expected English Overview after switching lang, texts=%v", tt.Texts())
	}
	// Switch to Chinese and check heading updates.
	setLang("zh")
	tt.Frame()
	if !tt.HasText("概览") {
		t.Fatalf("expected Chinese 概览 after switching lang, texts=%v", tt.Texts())
	}

	// Switch currency to CNY and verify formatted cost updates live.
	_ = h.app.d.Prefs.SetPref(PrefCurrency, "CNY")
	h.app.applyCurrency()
	tt.Frame()
	if !tt.HasText(fmtUSD(h.app.ov.Peek().today.CostUSD)) {
		t.Fatalf("expected CNY cost %q after currency switch", fmtUSD(h.app.ov.Peek().today.CostUSD))
	}
	// Restore USD for other tests.
	_ = h.app.d.Prefs.SetPref(PrefCurrency, "USD")
	h.app.applyCurrency()
	assertCleanGraph(t, tt)
}

// TestSidebarActiveCountDecimal guards against the old base-26 key encoder
// being used as a visible counter when 10+ sessions run at once.
func TestSidebarActiveCountDecimal(t *testing.T) {
	h := newHarness(t)
	tt := ui.NewTester(h.app.MainView, 1280, 900)
	settle(t, h, tt)

	twelve := make([]activeSession, 12)
	for i := range twelve {
		twelve[i] = activeSession{
			row:   query.SessionRow{Harness: model.ClaudeCode, SessionID: "s-" + string(rune('a'+i)), Title: "Session"},
			last:  h.now,
			model: "claude-opus",
		}
	}
	h.app.active.Set(twelve)
	tt.Frame()
	if !tt.HasText("12") {
		t.Fatalf("expected decimal count '12' in sidebar, texts=%v", tt.Texts())
	}
	assertCleanGraph(t, tt)
}
