package gui

import (
	"context"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nerv-base/mytoken/internal/model"
	"github.com/nerv-base/mytoken/internal/query"
	"github.com/nerv-base/mytoken/internal/traekey"
)

type settingsData struct {
	ready    bool
	sources  []Source
	unpriced []query.UnpricedModel
	aliases  []query.ModelAlias
	custom   []CustomPrice
	db       DBInfo
}

// settingsState is the Settings page's data and what is being edited.
type settingsState struct {
	group      *ui.Signal[string] // "general", "sources", "prices", "data"
	job        job                // loading
	act        job                // an action the user took
	actRunning *ui.Signal[bool]

	data   *ui.Signal[settingsData]
	err    *ui.Signal[string] // the last load or action error
	notice *ui.Signal[string] // the last action's result

	langPref   *ui.Signal[string]
	tzPref     *ui.Signal[string]
	curPref    *ui.Signal[string]
	trayPref   *ui.Signal[string]
	fxRate     *ui.Signal[float64] // the rate field under a non-USD currency
	login      *ui.Signal[bool]    // the launch-at-login switch
	autoUpdate *ui.Signal[bool]

	// The alias being added and the custom price being added.
	aliasFrom  *ui.Signal[string]
	aliasTo    *ui.Signal[string]
	priceModel *ui.Signal[string]
	price      [4]*ui.Signal[float64]

	// The database key being typed and the encrypted tool it belongs to.
	keyTool  *ui.Signal[model.Harness]
	keyValue *ui.Signal[string]
	keyStep  *ui.Signal[string] // the step of a capture that is running

	// Confirmations.
	confirmRebuild *ui.Signal[bool]
	confirmDelete  *ui.Signal[bool]
	deleteWhat     *ui.Signal[string] // "alias:<from>" or "price:<model>"
}

func newSettingsState(a *App) settingsState {
	st := settingsState{
		group:          ui.NewSignal("general"),
		actRunning:     ui.NewSignal(false),
		data:           ui.NewSignalFunc(settingsData{}, nil),
		err:            ui.NewSignal(""),
		notice:         ui.NewSignal(""),
		langPref:       ui.NewSignal(a.pref(PrefLang)),
		tzPref:         ui.NewSignal(a.pref(PrefTimezone)),
		curPref:        ui.NewSignal(a.pref(PrefCurrency)),
		trayPref:       ui.NewSignal(a.pref(PrefTrayTitle)),
		fxRate:         ui.NewSignal(1.0),
		login:          ui.NewSignal(false),
		autoUpdate:     ui.NewSignal(false),
		aliasFrom:      ui.NewSignal(""),
		aliasTo:        ui.NewSignal(""),
		priceModel:     ui.NewSignal(""),
		keyTool:        ui.NewSignal(model.Harness("")),
		keyValue:       ui.NewSignal(""),
		keyStep:        ui.NewSignal(""),
		confirmRebuild: ui.NewSignal(false),
		confirmDelete:  ui.NewSignal(false),
		deleteWhat:     ui.NewSignal(""),
	}
	for i := range st.price {
		st.price[i] = ui.NewSignal(0.0)
	}
	if a.d.Updates != nil {
		st.autoUpdate.Set(a.d.Updates.Automatic())
	}
	return st
}

var settingGroups = []struct {
	id string
	ic *ui.SVG
}{{"general", icGeneral}, {"sources", icSources}, {"prices", icPrice}, {"data", icDatabase}}

type setNavMatch struct{}

var (
	setNavIndicatorStyle = s.Of(
		s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0), s.ZIndex(-1),
		s.Radius(9), s.Background(colSelected),
		ui.Animate(&ui.Transition{Animation: snappy, Match: setNavMatch{}}),
	)
)

func (a *App) loadSettings() {
	d := a.d
	a.run(&a.set.job, func(ctx context.Context) func() {
		var sd settingsData
		sd.ready = true
		var errs []string
		if d.Sources != nil {
			var err error
			if sd.sources, err = d.Sources.List(ctx); err != nil {
				errs = append(errs, err.Error())
			}
		}
		if d.Prices != nil {
			var err error
			if sd.unpriced, err = d.Prices.Unpriced(ctx); err != nil {
				errs = append(errs, err.Error())
			}
			if sd.aliases, err = d.Prices.Aliases(ctx); err != nil {
				errs = append(errs, err.Error())
			}
			if sd.custom, err = d.Prices.CustomPrices(ctx); err != nil {
				errs = append(errs, err.Error())
			}
		}
		if d.Maint != nil {
			var err error
			if sd.db, err = d.Maint.Info(ctx); err != nil {
				errs = append(errs, err.Error())
			}
		}
		return func() {
			st := &a.set
			st.data.Set(sd)
			if d.Login != nil {
				st.login.Set(d.Login.OpenAtLogin())
			}
			if d.Updates != nil {
				st.autoUpdate.Set(d.Updates.Automatic())
			}
			if len(errs) > 0 {
				st.err.Set(strings.Join(errs, "; "))
			}
		}
	})
}

// act runs a settings action in the background, then shows its outcome
// and reloads what it changed. ok is shown when it succeeds.
func (a *App) act(ok string, work func(ctx context.Context) error) {
	a.set.err.Set("")
	a.set.notice.Set("")
	a.run(&a.set.act, func(ctx context.Context) func() {
		err := work(ctx)
		return func() {
			if err != nil {
				a.set.err.Set(err.Error())
			} else {
				a.set.notice.Set(ok)
			}
			a.loadSettings()
		}
	})
}

func (a *App) settingsPage() {
	st := &a.set
	ui.Row().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		// Settings sub-navigation matching the main sidebar's sliding-pill aesthetic.
		ui.Column().Style(s.Width(204), s.Height(s.Fill), s.NoShrink(true), s.Padding(0, 12, 14, 20), s.Gap(12)).Children(func() {
			pageHeader(tr("settings"), nil)
			ui.Column().Role(ui.RoleList).Label(tr("settings")).Style(s.Gap(2)).Children(func() {
				for _, g := range settingGroups {
					id, ic := g.id, g.ic
					on := func() bool { return st.group.Get() == id }
					ui.Row().Group().Style(navRowStyle, s.When(on, navRowActiveStyle)).OnClick(func() {
						st.group.Set(id)
					}).Children(func() {
						ui.Show(on, func() {
							ui.Box().PassThrough(true).Style(setNavIndicatorStyle)
						})
						ui.Icon(ic).Style(navIconStyle, s.When(on, navIconActive))
						ui.Text(tr("set_"+id)).Style(navLabelStyle, s.When(on, navLabelActive))
					})
				}
			})
		})
		ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(colLine), s.NoShrink(true))
		ui.DynamicOn(st.group.Get, func(group string) {
			ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(
					s.Padding(44, 28, 28, 24), s.Gap(16), s.MaxWidth(960),
					s.Width(s.Fill), s.AlignSelf(s.Center),
				).Children(func() {
					errorBanner(st.err.Get)
					ui.Show(func() bool { return st.notice.Get() != "" }, func() {
						ui.Row().Style(
							s.Gap(8), s.Align(s.Center), s.Padding(9, 12), s.Radius(9),
							s.Background(colGood.Alpha(0.11)), s.BorderWidth(1), s.BorderColor(colGood.Alpha(0.22)),
						).Children(func() {
							ui.Icon(icCheck).Style(s.FontSize(14), s.TextColor(colGood), s.NoShrink(true))
							ui.Text(st.notice).Style(s.FontSize(12), s.TextColor(colInk))
						})
					})
					switch group {
					case "sources":
						a.sourcesSettings()
					case "prices":
						a.priceSettings()
					case "data":
						a.dataSettings()
					default:
						a.generalSettings()
					}
				})
			})
		})
	})
	a.confirmDialogs()
}

// settingRow is a label with a description on the left and a control on the right.
func settingRow(label, desc string, control func()) {
	ui.Row().Style(s.Gap(16), s.Align(s.Center), s.Padding(4, 0)).Children(func() {
		ui.Column().Style(s.Gap(3), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Weight(560)), s.TextColor(colInk))
			if desc != "" {
				caption(desc)
			}
		})
		control()
	})
}

// choiceSelect binds a ui.Select over fixed keys shown by labelOf.
func choiceSelect(label string, keys []string, labelOf func(string) string, current *ui.Signal[string], width float32, onPick func(string)) {
	labels := make([]string, len(keys))
	labelToKey := make(map[string]string, len(keys))
	for i, k := range keys {
		l := labelOf(k)
		labels[i] = l
		labelToKey[l] = k
	}
	resolve := func(k string) string {
		for i, key := range keys {
			if key == k {
				return labels[i]
			}
		}
		if len(labels) > 0 {
			return labels[0]
		}
		return ""
	}
	selLabel := ui.NewSignal(resolve(current.Peek()))
	ui.Watch(current.Get, func(k, _ string) {
		selLabel.Set(resolve(k))
	})
	ui.Select(selLabel, labels).Label(label).OnChange(func() {
		if k, ok := labelToKey[selLabel.Peek()]; ok && k != current.Peek() {
			current.Set(k)
			if onPick != nil {
				onPick(k)
			}
		}
	}).Style(s.Width(width))
}

// choiceSelectDyn binds a ui.Select over a reactive list of keys.
func choiceSelectDyn(label string, keys *ui.Memo[[]string], labelOf func(string) string, current *ui.Signal[string], width float32, onPick func(string)) {
	labelsMemo := ui.NewMemoFunc(func() []string {
		ks := keys.Get()
		out := make([]string, len(ks))
		for i, k := range ks {
			out[i] = labelOf(k)
		}
		return out
	}, slices.Equal)
	resolve := func(k string, ks []string) string {
		for _, key := range ks {
			if key == k {
				return labelOf(key)
			}
		}
		if len(ks) > 0 {
			return labelOf(ks[0])
		}
		return ""
	}
	selLabel := ui.NewSignal(resolve(current.Peek(), keys.Peek()))
	ui.Watch(func() string {
		return resolve(current.Get(), keys.Get())
	}, func(l, _ string) {
		selLabel.Set(l)
	})
	ui.Select(selLabel, labelsMemo).Label(label).OnChange(func() {
		picked := selLabel.Peek()
		for _, k := range keys.Peek() {
			if labelOf(k) == picked {
				if k != current.Peek() {
					current.Set(k)
					if onPick != nil {
						onPick(k)
					}
				}
				return
			}
		}
	}).Style(s.Width(width))
}

func (a *App) setPref(key, value string) {
	if a.d.Prefs == nil {
		return
	}
	if err := a.d.Prefs.SetPref(key, value); err != nil {
		a.set.err.Set(err.Error())
	}
}

func (a *App) generalSettings() {
	st := &a.set
	card().Children(func() {
		cardTitle(tr("set_general"), nil)
		settingRow(tr("language"), "", func() {
			choiceSelect(tr("language"), []string{"", "zh", "en"}, func(k string) string { return tr("lang_" + k) }, st.langPref, 180, func(k string) {
				a.setPref(PrefLang, k)
				setLang(k)
				if a.d.SetLocale != nil {
					a.d.SetLocale(k)
				}
			})
		})
		ui.Divider()
		settingRow(tr("appearance"), "", func() {
			choiceSelect(tr("appearance"), []string{"", "light", "dark"}, func(k string) string { return tr("look_" + k) }, a.appearance, 180, func(k string) {
				a.setPref(PrefAppearance, k)
			})
		})
		ui.Divider()
		settingRow(tr("timezone"), trf("timezoneHint", systemZone()), func() {
			choiceSelect(tr("timezone"), timezones, zoneLabel, st.tzPref, 180, func(k string) {
				a.setPref(PrefTimezone, k)
				a.reloadAll()
			})
		})
		ui.Divider()
		settingRow(tr("currency"), tr("currencyHint"), func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				choiceSelect(tr("currency"), currencyCodes, currencyLabel, st.curPref, 120, func(k string) {
					a.setPref(PrefCurrency, k)
					a.applyCurrency()
				})
				ui.Show(func() bool {
					cur := st.curPref.Get()
					return cur != "" && cur != "USD"
				}, func() {
					caption("1 USD =")
					ui.NumberInput(st.fxRate, 0.0001, 1e6, 0.01).OnChange(func() {
						v := st.fxRate.Peek()
						if v > 0 {
							a.setPref(PrefFXRate, strconv.FormatFloat(v, 'f', -1, 64))
							a.applyCurrency()
						}
					}).Style(s.Width(116))
					caption(st.curPref)
				})
			})
		})
		ui.Divider()
		if a.d.Login != nil {
			settingRow(tr("openAtLogin"), tr("openAtLoginHint"), func() {
				ui.Switch(st.login, "").Label(tr("openAtLogin")).OnChange(func() {
					on := st.login.Peek()
					a.act(tr("saved"), func(context.Context) error { return a.d.Login.SetOpenAtLogin(on) })
				})
			})
			ui.Divider()
		}
		settingRow(tr("trayTitle"), tr("trayTitleHint"), func() {
			ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
				for _, item := range trayTitleItems {
					it := item
					checked := ui.NewSignal(slices.Contains(trayItems(st.trayPref.Peek()), it))
					ui.Watch(st.trayPref.Get, func(v, _ string) {
						checked.Set(slices.Contains(trayItems(v), it))
					})
					ui.Checkbox(checked, tr("tray_"+it)).OnChange(func() {
						on := checked.Peek()
						sel := trayItems(st.trayPref.Peek())
						var next []string
						for _, x := range trayTitleItems {
							if (x == it && on) || (x != it && slices.Contains(sel, x)) {
								next = append(next, x)
							}
						}
						v := strings.Join(next, ",")
						if v == "" {
							v = "none"
						}
						st.trayPref.Set(v)
						a.setPref(PrefTrayTitle, v)
						a.updateTray()
					})
				}
			})
		})
	})
	card().Children(func() {
		cardTitle(tr("about"), nil)
		settingRow("MyToken", tr("aboutHint"), func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				caption(a.d.Version).Style(tabularStyle)
				if u := a.d.Updates; u != nil && u.Enabled() {
					ui.Button(tr("checkUpdates")).OnClick(u.Check)
				}
			})
		})
		if u := a.d.Updates; u != nil {
			ui.Divider()
			if u.Enabled() {
				settingRow(tr("autoUpdate"), tr("autoUpdateHint"), func() {
					ui.Switch(st.autoUpdate, "").Label(tr("autoUpdate")).OnChange(func() {
						u.SetAutomatic(st.autoUpdate.Peek())
					})
				})
			} else {
				settingRow(tr("autoUpdate"), tr("noSelfUpdate"), func() {})
			}
		}
		ui.Divider()
		settingRow(tr("pricesFrom"), tr("pricesFromHint"), func() {
			if a.d.Prices != nil {
				info := a.d.Prices.Catalog()
				caption(trf("catalogInfo", catalogVersion(info.Version), info.Models)).Style(tabularStyle)
			}
		})
	})
}

func (a *App) sourcesSettings() {
	st := &a.set
	if a.d.Sources == nil {
		emptyState(tr("unavailable"), "")
		return
	}
	foundMemo := ui.NewMemoFunc(func() []Source {
		var out []Source
		for _, src := range st.data.Get().sources {
			if src.Detected || src.Override != "" {
				out = append(out, src)
			}
		}
		return out
	}, nil)
	missingMemo := ui.NewMemoFunc(func() []Source {
		var out []Source
		for _, src := range st.data.Get().sources {
			if !src.Detected && src.Override == "" {
				out = append(out, src)
			}
		}
		return out
	}, nil)

	card().Style(s.Gap(6)).Children(func() {
		cardTitleDyn(func() string { return trn("sourcesFound", len(foundMemo.Get())) }, func() {
			ui.Button(tr("rescan")).Disabled(st.actRunning).OnClick(func() {
				a.act(tr("rescanDone"), a.d.Sources.Rescan)
			})
		})
		caption(tr("sourcesHint"))
		ui.Show(func() bool { return !st.data.Get().ready }, func() {
			caption(tr("loading"))
		})
		ui.Dynamic(func() {
			found := foundMemo.Get()
			for i, src := range found {
				if i > 0 {
					ui.Divider()
				}
				a.sourceRow(src)
			}
		})
	})
	// The tools not found here: how to get them, or where they are.
	ui.Show(func() bool { return len(missingMemo.Get()) > 0 }, func() {
		a.installCard(missingMemo)
	})
}

func (a *App) sourceRow(src Source) {
	st := &a.set
	now := a.now()
	h := src.Harness
	ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Padding(6, 0)).Children(func() {
		toolBadge(h, 28)
		ui.Column().Style(s.Gap(3), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(h.DisplayName()).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(colInk))
				switch {
				case src.Problem != "":
					pill(tr("srcProblem"), colWarn, colWarn.Alpha(0.14))
				case src.Override != "":
					pill(tr("srcCustom"), colAccent, colAccent.Alpha(0.12))
				case src.Detected:
					pill(tr("srcDetected"), colGood, colGood.Alpha(0.14))
				}
			})
			dir := strings.Join(src.Roots, ", ")
			if src.Override != "" {
				dir = src.Override
			}
			if dir != "" {
				caption(dir).Style(s.FontSize(11), s.SingleLine(true), s.Ellipsis("…"))
			}
			if src.Problem != "" {
				caption(src.Problem).Style(s.FontSize(11), s.TextColor(colWarn))
			} else if src.Requests > 0 {
				caption(trf("srcStats", fmtInt(src.Requests), fmtAgo(now, src.LastSeen))).Style(s.FontSize(11), tabularStyle)
			}
			if src.NeedsKey {
				ui.Show(func() bool { return st.keyTool.Get() == h }, func() {
					a.dbKeyEditor(src)
				}, func() {
					a.dbKeyStatus(src)
				})
			}
		})
		// A folder is only asked for when detection missed the tool, or to
		// change one the user chose before.
		if a.d.PickFolder != nil && (!src.Detected || src.Override != "" || src.Problem != "") {
			ui.Button(tr("chooseDir")).Disabled(st.actRunning).OnClick(func() {
				start := src.Override
				if start == "" && len(src.Roots) > 0 {
					start = src.Roots[0]
				}
				if dir, ok := a.d.PickFolder(start); ok {
					a.act(trf("dirSet", h.DisplayName()), func(ctx context.Context) error {
						return a.d.Sources.SetRoot(ctx, h, dir)
					})
				}
			})
		}
		if src.Override != "" {
			ui.Button(tr("autoDir")).Disabled(st.actRunning).OnClick(func() {
				a.act(trf("dirAuto", h.DisplayName()), func(ctx context.Context) error {
					return a.d.Sources.SetRoot(ctx, h, "")
				})
			})
		}
		// The button opens the field below; while it is open the field's own
		// Save and Cancel are the actions.
		if src.NeedsKey {
			ui.Show(func() bool { return st.keyTool.Get() != h }, func() {
				if !src.HasKey && traekey.Supported() {
					ui.Button(tr("authRead")).Disabled(st.actRunning).OnClick(func() {
						a.captureKey(h)
					})
				} else {
					label := tr("setDbKey")
					if src.HasKey {
						label = tr("changeDbKey")
					}
					ui.Button(label).Disabled(st.actRunning).OnClick(func() {
						if st.keyTool.Peek() == h {
							st.keyTool.Set("")
							st.keyValue.Set("")
						} else {
							st.keyTool.Set(h)
							st.keyValue.Set("")
						}
					})
				}
			})
		}
		enabled := ui.NewSignal(src.Enabled)
		ui.Switch(enabled, "").Label(h.DisplayName()).Disabled(st.actRunning).OnChange(func() {
			on := enabled.Peek()
			// Reflect immediately; reload confirms it.
			cur := st.data.Peek()
			srcs := slices.Clone(cur.sources)
			for i := range srcs {
				if srcs[i].Harness == h {
					srcs[i].Enabled = on
				}
			}
			cur.sources = srcs
			st.data.Set(cur)
			a.act("", func(ctx context.Context) error {
				return a.d.Sources.SetEnabled(ctx, h, on)
			})
		})
	})
}

// dbKeyStatus says where the key stands: stored, being fetched, or missing with
// a note that fetching it is one click away.
func (a *App) dbKeyStatus(src Source) {
	st := &a.set
	if src.HasKey {
		caption(tr("dbKeyStored")).Style(s.FontSize(11), s.TextColor(colGood))
		return
	}
	ui.Show(func() bool { return st.actRunning.Get() && st.keyStep.Get() != "" }, func() {
		caption(func() string { return stepText(st.keyStep.Get()) }).Style(s.FontSize(11), s.TextColor(colAccent), s.SingleLine(true), s.Ellipsis("…"))
	}, func() {
		caption(tr("authHint")).Style(s.FontSize(11))
	})
}

// captureKey asks the tool for its own key. It opens the tool, reads the key out
// of its memory and closes it again, so the user only clicks once; when that
// cannot work here the field opens instead, so a key from a tool that already
// recovers one can still be pasted.
func (a *App) captureKey(h model.Harness) {
	st := &a.set
	st.keyStep.Set("")
	st.err.Set("")
	st.notice.Set("")
	a.run(&st.act, func(ctx context.Context) func() {
		err := a.d.Sources.CaptureKey(ctx, h, func(step string) {
			a.post(func() { st.keyStep.Set(step) })
		})
		return func() {
			st.keyStep.Set("")
			if err != nil {
				st.err.Set(err.Error())
				st.keyTool.Set(h)
				st.keyValue.Set("")
			} else {
				st.notice.Set(trf("authDone", h.DisplayName()))
			}
			a.loadSettings()
		}
	})
}

// stepText names one step of a capture, which takes long enough to be worth
// reporting.
func stepText(step string) string {
	switch step {
	case traekey.StepCopy:
		return tr("authStepCopy")
	case traekey.StepSign:
		return tr("authStepSign")
	case traekey.StepLaunch:
		return tr("authStepLaunch")
	case traekey.StepScan:
		return tr("authStepScan")
	case traekey.StepStop:
		return tr("authStepStop")
	}
	return tr("authWorking")
}

// dbKeyEditor renders the one-line field where a user pastes the key an
// encrypted tool needs.
func (a *App) dbKeyEditor(src Source) {
	st := &a.set
	h := src.Harness
	ui.Column().Style(s.Gap(6), s.Padding(4, 0, 0, 0)).Children(func() {
		ui.TextInput(st.keyValue).Placeholder(tr("dbKeyPlaceholder")).Label(tr("setDbKey")).Style(s.Width(s.Fill))
		caption(tr("dbKeyHint")).Style(s.FontSize(11))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.PrimaryButton(tr("save")).Disabled(st.actRunning).OnClick(func() {
				key := strings.TrimSpace(st.keyValue.Peek())
				st.keyTool.Set("")
				st.keyValue.Set("")
				a.act(trf("dbKeySet", h.DisplayName()), func(ctx context.Context) error {
					return a.d.Sources.SetKey(ctx, h, key)
				})
			})
			ui.Button(tr("cancel")).OnClick(func() {
				st.keyTool.Set("")
				st.keyValue.Set("")
			})
			if src.HasKey {
				ui.Button(tr("clearDbKey")).Disabled(st.actRunning).Style(dangerBtnStyle).OnClick(func() {
					st.keyTool.Set("")
					st.keyValue.Set("")
					a.act(trf("dbKeyCleared", h.DisplayName()), func(ctx context.Context) error {
						return a.d.Sources.SetKey(ctx, h, "")
					})
				})
			}
		})
	})
}

func (a *App) priceSettings() {
	st := &a.set
	p := a.d.Prices
	if p == nil {
		emptyState(tr("unavailable"), "")
		return
	}
	card().Children(func() {
		cardTitle(tr("pricesFrom"), nil)
		info := p.Catalog()
		caption(tr("pricesFromHint"))
		caption(trf("catalogInfo", catalogVersion(info.Version), info.Models)).Style(tabularStyle)
	})
	card().Style(s.Gap(8)).Children(func() {
		cardTitleDyn(func() string { return trf("unpricedModels", len(st.data.Get().unpriced)) }, nil)
		ui.Dynamic(func() {
			unpriced := st.data.Get().unpriced
			if len(unpriced) == 0 {
				caption(tr("allPriced"))
				return
			}
			caption(tr("unpricedHint"))
			for i, item := range unpriced {
				u := item
				if i > 0 {
					ui.Divider()
				}
				ui.Column().Style(s.Gap(6), s.Padding(4, 0)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(u.Model).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
						if u.Provider != "" {
							caption(u.Provider)
						}
						ui.Spacer()
						caption(trf("rankSub", fmtTokens(u.Tokens), fmtInt(u.Requests))).Style(s.NoWrap(true), tabularStyle)
					})
					ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
						for _, sg := range u.Suggestions {
							sug := sg
							ui.Button(trf("priceAs", sug)).Disabled(st.actRunning).OnClick(func() {
								a.addAlias(query.ModelAlias{From: u.Model, To: sug, Provider: u.Provider})
							})
						}
						ui.Button(tr("customPrice")).OnClick(func() {
							st.priceModel.Set(u.Model)
						})
					})
				})
			}
		})
	})
	card().Style(s.Gap(10)).Children(func() {
		cardTitle(tr("aliases"), nil)
		caption(tr("aliasesHint"))
		ui.Dynamic(func() {
			aliases := st.data.Get().aliases
			if len(aliases) == 0 {
				return
			}
			ui.Column().Style(s.Gap(6)).Children(func() {
				for _, item := range aliases {
					al := item
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(3, 0)).Children(func() {
						ui.Text(al.From).Style(s.FontSize(13), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
						caption("→")
						ui.Text(al.To).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
						ui.Spacer()
						ui.Button(tr("delete")).Disabled(st.actRunning).Style(dangerBtnStyle).OnClick(func() {
							st.deleteWhat.Set("alias:" + al.From)
							st.confirmDelete.Set(true)
						})
					})
				}
			})
			ui.Divider()
		})
		suggestions := ui.NewMemoFunc(func() []string {
			return a.catalogMatches(st.aliasTo.Get())
		}, slices.Equal)
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.TextInput(st.aliasFrom).Placeholder(tr("aliasFrom")).Label(tr("aliasFrom")).Style(s.Grow(1), s.Basis(0))
			caption("→")
			ui.Autocomplete(st.aliasTo, suggestions).Placeholder(tr("aliasTo")).Label(tr("aliasTo")).Style(s.Grow(1), s.Basis(0))
			ui.PrimaryButton(tr("add")).Disabled(func() bool {
				return st.actRunning.Get() || strings.TrimSpace(st.aliasFrom.Get()) == "" || strings.TrimSpace(st.aliasTo.Get()) == ""
			}).OnClick(func() {
				a.addAlias(query.ModelAlias{From: strings.TrimSpace(st.aliasFrom.Peek()), To: strings.TrimSpace(st.aliasTo.Peek())})
			})
		})
	})
	card().Style(s.Gap(10)).Children(func() {
		cardTitle(tr("customPrices"), nil)
		caption(tr("customPricesHint"))
		ui.Dynamic(func() {
			custom := st.data.Get().custom
			if len(custom) == 0 {
				return
			}
			ui.Column().Style(s.Gap(6)).Children(func() {
				for _, item := range custom {
					cp := item
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(3, 0)).Children(func() {
						ui.Text(cp.Model).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colInk), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
						ui.Spacer()
						caption(trf("priceLine", trimZero(fmtF(cp.Input)), trimZero(fmtF(cp.Output)), trimZero(fmtF(cp.CacheRead)), trimZero(fmtF(cp.CacheWrite)))).Style(tabularStyle, s.NoWrap(true))
						ui.Button(tr("delete")).Disabled(st.actRunning).Style(dangerBtnStyle).OnClick(func() {
							st.deleteWhat.Set("price:" + cp.Model)
							st.confirmDelete.Set(true)
						})
					})
				}
			})
			ui.Divider()
		})
		ui.Column().Style(s.Gap(10), s.Padding(2, 0, 0, 0)).Children(func() {
			ui.TextInput(st.priceModel).Placeholder(tr("model")).Label(tr("model")).Style(s.Width(s.Fill))
			ui.Row().Style(s.Gap(8)).Children(func() {
				for i, k := range []string{"input", "output", "cacheRead", "cacheWrite"} {
					idx := i
					ui.Column().Style(s.Gap(4), s.Grow(1), s.Basis(0)).Children(func() {
						caption(tr(k) + " $/M").Style(s.FontSize(11))
						ui.NumberInput(st.price[idx], 0, 1000, 0.05).Label(tr(k)).Style(s.Width(s.Fill))
					})
				}
			})
			ui.Row().Children(func() {
				ui.Spacer()
				ui.PrimaryButton(tr("savePrice")).Disabled(func() bool {
					return st.actRunning.Get() || strings.TrimSpace(st.priceModel.Get()) == ""
				}).OnClick(func() {
					a.addCustomPrice(CustomPrice{
						Model:      strings.TrimSpace(st.priceModel.Peek()),
						Input:      st.price[0].Peek(),
						Output:     st.price[1].Peek(),
						CacheRead:  st.price[2].Peek(),
						CacheWrite: st.price[3].Peek(),
					})
				})
			})
		})
	})
}

// catalogMatches looks up official model names for the alias box. It runs
// synchronously only on a short, cached query: the catalog is in memory.
func (a *App) catalogMatches(q string) []string {
	q = strings.TrimSpace(q)
	if len(q) < 2 || a.d.Prices == nil {
		return nil
	}
	names, _ := a.d.Prices.SearchCatalog(a.ctx, q, 12)
	return names
}

func (a *App) addAlias(al query.ModelAlias) {
	st := &a.set
	list := slices.DeleteFunc(slices.Clone(st.data.Peek().aliases), func(x query.ModelAlias) bool { return x.From == al.From })
	list = append(list, al)
	st.aliasFrom.Set("")
	st.aliasTo.Set("")
	a.act(trf("aliasAdded", al.From, al.To), func(ctx context.Context) error {
		return a.d.Prices.SetAliases(ctx, list)
	})
}

func (a *App) addCustomPrice(cp CustomPrice) {
	st := &a.set
	list := slices.DeleteFunc(slices.Clone(st.data.Peek().custom), func(x CustomPrice) bool { return x.Model == cp.Model })
	list = append(list, cp)
	st.priceModel.Set("")
	for i := range st.price {
		st.price[i].Set(0)
	}
	a.act(trf("priceSaved", cp.Model), func(ctx context.Context) error {
		return a.d.Prices.SetCustomPrices(ctx, list)
	})
}

func (a *App) dataSettings() {
	st := &a.set
	m := a.d.Maint
	if m == nil {
		emptyState(tr("unavailable"), "")
		return
	}
	card().Children(func() {
		cardTitle(tr("database"), func() {
			ui.Show(func() bool { return a.d.Reveal != nil && st.data.Get().db.Path != "" }, func() {
				ui.Button(tr("reveal")).OnClick(func() {
					a.d.Reveal(st.data.Peek().db.Path)
				})
			})
		})
		caption(func() string { return st.data.Get().db.Path }).Style(s.SingleLine(true), s.Ellipsis("…"))
		ui.Row().Style(s.Gap(12)).Children(func() {
			kpiInset(tr("dbSize"), func() string { return fmtBytes(st.data.Get().db.Bytes) })
			kpiInset(tr("requests"), func() string { return fmtInt(st.data.Get().db.Events) })
			kpiInset(tr("sessionsN"), func() string { return fmtInt(st.data.Get().db.Sessions) })
		})
		ui.Show(func() bool { return !st.data.Get().db.Oldest.IsZero() }, func() {
			caption(func() string {
				db := st.data.Get().db
				return trf("dbRange", fmtDateYear(db.Oldest), fmtDateYear(db.Newest))
			})
		})
	})
	card().Children(func() {
		cardTitle(tr("maintenance"), nil)
		if a.d.Sources != nil {
			settingRow(tr("rescan"), tr("rescanHint"), func() {
				ui.Button(tr("rescan")).Disabled(st.actRunning).OnClick(func() {
					a.act(tr("rescanDone"), a.d.Sources.Rescan)
				})
			})
			ui.Divider()
		}
		if a.d.Export != nil && a.d.SaveFile != nil {
			settingRow(tr("export"), tr("exportHint"), func() {
				ui.Button(tr("exportCSV")).Disabled(st.actRunning).OnClick(func() {
					if path, ok := a.d.SaveFile("mytoken-requests-" + a.now().Format("20060102") + ".csv"); ok {
						a.act(trf("exported", path), func(ctx context.Context) error { return a.d.Export.Export(ctx, path) })
					}
				})
			})
			ui.Divider()
		}
		settingRow(tr("compact"), tr("compactHint"), func() {
			ui.Button(tr("compact")).Disabled(st.actRunning).OnClick(func() {
				a.act(tr("compactDone"), m.Compact)
			})
		})
		ui.Divider()
		settingRow(tr("rebuild"), tr("rebuildHint"), func() {
			ui.Button(tr("rebuild")).Disabled(st.actRunning).Style(dangerBtnStyle).OnClick(func() {
				st.confirmRebuild.Set(true)
			})
		})
		ui.Show(st.actRunning, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Spinner()
				caption(tr("working"))
			})
		})
	})
}

func (a *App) confirmDialogs() {
	st := &a.set
	ui.AlertDialog(st.confirmRebuild, tr("rebuildAsk"), tr("rebuildAskHint"),
		ui.AlertButton{Label: tr("cancel")},
		ui.AlertButton{Label: tr("rebuild"), Destructive: true, OnClick: func() {
			if a.d.Maint != nil {
				a.act(tr("rebuildDone"), a.d.Maint.Rebuild)
			}
		}},
	)
	ui.AlertDialog(st.confirmDelete, func() string {
		_, name, _ := strings.Cut(st.deleteWhat.Get(), ":")
		return trf("deleteAsk", name)
	}, tr("deleteAskHint"),
		ui.AlertButton{Label: tr("cancel")},
		ui.AlertButton{Label: tr("delete"), Destructive: true, OnClick: func() {
			what, name, _ := strings.Cut(st.deleteWhat.Peek(), ":")
			switch what {
			case "alias":
				list := slices.DeleteFunc(slices.Clone(st.data.Peek().aliases), func(x query.ModelAlias) bool { return x.From == name })
				a.act(trf("deleted", name), func(ctx context.Context) error { return a.d.Prices.SetAliases(ctx, list) })
			case "price":
				list := slices.DeleteFunc(slices.Clone(st.data.Peek().custom), func(x CustomPrice) bool { return x.Model == name })
				a.act(trf("deleted", name), func(ctx context.Context) error { return a.d.Prices.SetCustomPrices(ctx, list) })
			}
		}},
	)
}

// catalogVersion names the price list: the bundled one or its date.
func catalogVersion(v string) string {
	if v == "" || v == "builtin" {
		return tr("builtinCatalog")
	}
	return v
}
