package gui

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

// App is the interface's state. Every signal is read and written on the UI
// thread only: data is computed by background jobs whose results are
// applied through Deps.Post, so views never wait on the index.
type App struct {
	d Deps

	page       *ui.Signal[string] // "overview", "sessions", "ranking", "projects", "settings"
	appearance *ui.Signal[string] // "", "light", "dark"

	ov      *ui.Signal[overview]
	active  *ui.Signal[[]activeSession]
	quotas  *ui.Signal[[]Quota]
	ovJob   job
	liveJob job // the running sessions' speed, refreshed between requests
	// quotaAuth lists the providers with a sign-in flow; quotaAuthBusy is the
	// id currently signing in, and quotaAuthErr the last failure in words.
	quotaAuth       *ui.Signal[[]QuotaAuthAccount]
	quotaAuthBusy   *ui.Signal[string]
	quotaAuthErr    *ui.Signal[string]
	quotaAuthJob    job
	quotaAuthCancel context.CancelFunc
	// trayTitle is the menu-bar text last set.
	trayTitle    string
	trayTitleSet bool
	// recent caches running sessions' last hour of requests.
	recent recentEvents
	// chartRange is the overview breakdown range: 0 = 7, 1 = 30, 2 = 90 days.
	chartRange *ui.Signal[int]
	// ovBreakMetric picks the overview breakdown metric: 0 cost, 1 tokens.
	ovBreakMetric *ui.Signal[int]
	// spendTab is the spend card's view: 0 = this month, 1 = today's clock.
	spendTab *ui.Signal[int]
	// tokRange is the token card's range (index of rangeDays).
	tokRange *ui.Signal[int]
	// tokAll is the token card's all-time series, read when its All tab is
	// chosen; the overview itself only carries the last 90 days. tokScratch is
	// the buffer the card folds a range's few days into.
	tokAll     *ui.Signal[tokenAll]
	tokAllJob  job
	tokScratch []tokenBar
	// quotaAll shows every quota account instead of the first rows.
	quotaAll *ui.Signal[bool]
	// deck is the running-sessions card deck: which session is in front,
	// which way the last switch went, and its auto-advance.
	deck deckState

	rk    *ui.Signal[ranking]
	rkJob job
	// rkDim picks tool (0), model (1) or provider (2).
	rkDim *ui.Signal[int]
	// rkMetric picks the ranking metric: 0 cost, 1 tokens.
	rkMetric *ui.Signal[int]

	pj     *ui.Signal[projects]
	pjJob  job
	pjSel  *ui.Signal[string]
	pjd    *ui.Signal[projectDetail]
	pjdJob job

	ss      *ui.Signal[sessions]
	ssJob   job
	ssQuery *ui.Signal[string]
	// ssSort picks the list order (0 newest, 1 tokens, 2 costliest); ssTool
	// keeps one tool's sessions ("" all).
	ssSort *ui.Signal[int]
	ssTool *ui.Signal[string]
	ssSel  *ui.Signal[string]
	sd     *ui.Signal[sessionDetail]
	sdJob  job
	// sdMetric picks the session detail chart metric: 0 cost, 1 tokens.
	sdMetric *ui.Signal[int]

	rangeSel *ui.Signal[int] // shared by Sessions, Ranking and Projects

	set settingsState

	unsub   func()
	stopped bool
	ctx     context.Context
	cancel  context.CancelFunc
}

// rangeDays are the lengths of the shared range choices; 0 is all time.
var rangeDays = []int{7, 30, 90, 0}

// New returns the interface over d. Call Start to begin loading.
func New(d Deps) *App {
	a := &App{
		d:             d,
		page:          ui.NewSignal("overview"),
		appearance:    ui.NewSignal(""),
		ov:            ui.NewSignalFunc(overview{}, nil),
		active:        ui.NewSignalFunc([]activeSession(nil), nil),
		quotas:        ui.NewSignalFunc([]Quota(nil), nil),
		quotaAuth:     ui.NewSignalFunc([]QuotaAuthAccount(nil), nil),
		quotaAuthBusy: ui.NewSignal(""),
		quotaAuthErr:  ui.NewSignal(""),
		chartRange:    ui.NewSignal(1),
		ovBreakMetric: ui.NewSignal(0),
		spendTab:      ui.NewSignal(0),
		tokRange:      ui.NewSignal(1),
		tokAll:        ui.NewSignalFunc(tokenAll{}, nil),
		quotaAll:      ui.NewSignal(false),
		deck:          deckState{front: ui.NewSignal("")},
		rk:            ui.NewSignalFunc(ranking{}, nil),
		rkDim:         ui.NewSignal(0),
		rkMetric:      ui.NewSignal(0),
		pj:            ui.NewSignalFunc(projects{}, nil),
		pjSel:         ui.NewSignal(""),
		pjd:           ui.NewSignalFunc(projectDetail{}, nil),
		ss:            ui.NewSignalFunc(sessions{}, nil),
		ssQuery:       ui.NewSignal(""),
		ssSort:        ui.NewSignal(0),
		ssTool:        ui.NewSignal(""),
		ssSel:         ui.NewSignal(""),
		sd:            ui.NewSignalFunc(sessionDetail{}, nil),
		sdMetric:      ui.NewSignal(0),
		rangeSel:      ui.NewSignal(1),
	}
	a.set = newSettingsState(a)
	a.ctx, a.cancel = context.WithCancel(context.Background())
	if d.Prefs != nil {
		setLang(d.Prefs.Pref(PrefLang))
		a.appearance.Set(d.Prefs.Pref(PrefAppearance))
		a.applyCurrency()
	}
	return a
}

// Start loads the first data and follows the index. It must be called on
// the UI thread.
func (a *App) Start() {
	if a.d.SetLocale != nil {
		a.d.SetLocale(a.pref(PrefLang))
	}
	a.reloadAll()
	a.refreshQuotaAuth()
	if a.d.Query == nil {
		return
	}
	ch, unsub := a.d.Query.Subscribe()
	a.unsub = unsub
	go func() {
		for range ch {
			a.post(a.dataChanged)
		}
	}()
	// The clock moves the "today" boundary and relative times; once a
	// minute is enough, and costs one cheap reload.
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-t.C:
				a.post(a.minuteTick)
			}
		}
	}()
	// A running session's speed ages out on its own: the last ninety seconds
	// of requests is the window, so the number has to fall when nothing more
	// arrives, without waiting for the next request to trigger a reload.
	go func() {
		t := time.NewTicker(liveEvery)
		defer t.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-t.C:
				a.post(a.liveTick)
			}
		}
	}()
}

// Stop ends the background work.
func (a *App) Stop() {
	a.stopped = true
	a.cancelQuotaLogin()
	a.cancel()
	if a.unsub != nil {
		a.unsub()
	}
}

// QuotasChanged reloads the quota cards; call it from any goroutine.
func (a *App) QuotasChanged() {
	a.post(func() {
		if a.d.Quotas != nil {
			a.quotas.Set(a.d.Quotas())
			a.updateTray()
		}
		a.refreshQuotaAuth()
	})
}

func (a *App) now() time.Time {
	if a.d.Now != nil {
		return a.d.Now()
	}
	return time.Now()
}

func (a *App) post(fn func()) {
	if a.d.Post != nil {
		a.d.Post(fn)
		return
	}
	fn()
}

// dataChanged reloads the overview, which the tray shows too, and the
// page in view; the other pages reload when they are entered.
func (a *App) dataChanged() {
	a.loadOverview()
	a.reloadPage()
	if a.page.Peek() == "settings" {
		a.loadSettings()
	}
	// The token card's all-time series is read apart from the overview; once
	// it has been read it follows new data like the rest, but only while the
	// card is on screen, since no other page draws it.
	ta := a.tokAll.Peek()
	if a.page.Peek() == "overview" && a.tokAllTime() && (ta.ready || ta.err != "") {
		a.loadTokenAll()
	}
}

// liveEvery is how often the running sessions are re-read while they run:
// often enough to look live, seldom enough to cost nothing.
const liveEvery = 2 * time.Second

// liveTick re-reads the running sessions and their speeds. It reads nothing
// but those, so it is cheap, and it does nothing at all when no session is
// running.
func (a *App) liveTick() {
	q := a.d.Query
	if q == nil || len(a.active.Peek()) == 0 {
		return
	}
	now := a.now()
	a.run(&a.liveJob, func(ctx context.Context) func() {
		active, err := activeSessions(ctx, q, now, &a.recent)
		return func() {
			if err != nil {
				return
			}
			a.active.Set(active)
			a.updateTray()
		}
	})
}

func (a *App) minuteTick() {
	day := dayStart(a.now())
	if !day.Equal(a.ov.Peek().day) {
		a.dataChanged()
		return
	}
	// Active sessions age out with the clock alone.
	if len(a.active.Peek()) > 0 {
		a.loadOverview()
	}
}

func (a *App) reloadAll() {
	a.loadOverview()
	a.reloadPage()
}

func (a *App) reloadPage() {
	switch a.page.Peek() {
	case "ranking":
		a.loadRanking()
	case "projects":
		a.loadProjects()
		if a.pjSel.Peek() != "" {
			a.loadProjectDetail()
		}
	case "sessions":
		a.loadSessions()
		if a.sd.Peek().key != "" {
			a.loadSessionDetail()
		}
	case "settings":
		a.loadSettings()
	}
}

// goTo switches pages and loads what the new page shows.
func (a *App) goTo(page string) {
	if a.page.Peek() == page {
		return
	}
	a.page.Set(page)
	a.reloadPage()
}

// job is a background computation whose newest request wins: a request
// while one is running waits for it and replaces any earlier waiting one.
type job struct {
	running bool
	pending func(context.Context) func()
}

// run starts work in the background; the function it returns is applied
// on the UI thread.
func (a *App) run(j *job, work func(ctx context.Context) func()) {
	if a.stopped {
		return
	}
	if j.running {
		j.pending = work
		return
	}
	j.running = true
	if j == &a.set.act {
		a.set.actRunning.Set(true)
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		apply := work(ctx)
		cancel()
		a.post(func() {
			j.running = false
			if apply != nil && !a.stopped {
				apply()
			}
			if next := j.pending; next != nil {
				j.pending = nil
				a.run(j, next)
				return
			}
			if j == &a.set.act {
				a.set.actRunning.Set(false)
			}
		})
	}()
}

// busy reports whether any job is running or waiting, for tests.
func (a *App) busy() bool {
	for _, j := range []*job{&a.ovJob, &a.liveJob, &a.tokAllJob, &a.rkJob, &a.pjJob, &a.pjdJob, &a.ssJob, &a.sdJob, &a.set.job, &a.set.act, &a.quotaAuthJob} {
		if j.running || j.pending != nil {
			return true
		}
	}
	return false
}

func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func monthStart(t time.Time) time.Time {
	y, m, _ := t.Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, t.Location())
}

// GoTo shows a page: "overview", "sessions", "ranking", "projects" or
// "settings".
func (a *App) GoTo(page string) { a.goTo(page) }
