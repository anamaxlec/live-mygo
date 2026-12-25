//go:build darwin || windows

package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"live-mygo/internal/platforms"
)

func (a *app) view() { mountView(&a.mainView, a.renderDesktop); a.monitorLayer(); a.quickSearchView() }
func (a *app) renderDesktop() {
	c := ui.Current()
	if a.pendingPage != "" {
		page := a.pendingPage
		a.pendingPage = ""
		a.openPage(page)
	}
	a.acceptLiveLinkDrop()
	a.advanceCardOpen()
	if a.page != a.builtPage {
		switch a.page {
		case "player":
			a.restoreImmersive()
		case "monitor":
			a.monitorControlsUntil = c.Now().Add(watchControlsTimeout)
		}
	}
	a.builtPage = a.page
	if a.skipBrowseEnterPage != a.page {
		a.skipBrowseEnterPage = ""
	}
	viewer := a.featuredViewer()
	if a.win != nil && (!a.iconSet || a.iconDark != c.Theme().Dark) {
		a.iconSet = true
		a.iconDark = c.Theme().Dark
		png := appIconPNG
		if a.iconDark {
			png = appIconDarkPNG
		}
		_ = mygo.App.Dock.SetIcon(png)
		_ = a.win.SetIcon(png)
	}
	a.applyTheme()

	defer a.favoriteEditorView()
	defer func() {
		if a.toast != "" {
			c.Toast(a.toast)
			a.toast = ""
		}
	}()

	if a.page == "welcome" {
		a.welcomeView()
		return
	}
	fullScreen := a.page == "player" && a.win != nil && a.win.IsFullScreen()
	if a.page != "monitor" && (a.page != "player" || fullScreen || a.companion) {
		a.syncWatchWindowButtons(false)
	}
	if fullScreen {
		c.SetTheme(ui.DarkTheme())
	}
	p := colors(c.Theme())
	if c.Vibrancy().Get() || a.page == "player" || a.page == "monitor" {
		c.Root().Style(s.Background(s.Transparent))
	}
	if a.page != "player" && (a.returnShrink || !a.cardOpenAt.IsZero()) {
		// 浏览页在变形层下方，盖住还在交接的原生视频层。
		c.Root().Style(s.Background(p.sidebar))
	}
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if a.page == "player" || a.page == "monitor" {
			a.openQuickSearch()
		} else {
			a.searchHandle.Focus()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyL, func() { a.openQuickSearch() })
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { a.openQuickSearch() })
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { defer redraw(); a.settingsWindow(0) })
	ui.Shortcut(ui.Cmd, ui.KeyW, func() { defer redraw(); a.win.Close() })
	ui.Shortcut(fullscreenModifiers, fullscreenKey, func() {
		defer redraw()
		if a.win != nil && (a.page == "player" || a.page == "monitor") {
			a.win.ToggleFullScreen()
		}
	})
	for i, page := range []string{"home", "favorites", "history", "monitor"} {
		target := page
		ui.Shortcut(ui.Cmd, ui.Key1+ui.Key(i), func() { defer redraw(); a.openPage(target) })
	}
	ui.Shortcut(ui.Cmd, ui.KeyR, func() {
		defer redraw()
		if a.page == "player" {
			viewer.reloadStream()
		} else if a.page == "favorites" {
			a.refreshFavorites(true)
		} else if a.page == "home" || a.page == "huya" || a.page == "bilibili" || a.page == "douyu" || a.page == "douyin" || a.page == "qie" || a.page == string(platforms.FLive) {
			a.loadCatalog(1)
		}
	})
	openingRoom := a.page != "player" && !a.cardOpenAt.IsZero()
	if !a.searchHandle.Focused() && a.page == "player" {
		ui.Shortcut(0, ui.KeySpace, viewer.togglePause)
		ui.Shortcut(0, ui.KeyK, func() {
			defer redraw()
			viewer.revealControls()
			viewer.focusControls = true
			viewer.controlsKeyboard = true
		})
		ui.Shortcut(0, ui.KeyM, viewer.toggleMute)
		ui.Shortcut(0, ui.KeyD, func() { defer redraw(); viewer.toggleBarrage(); viewer.revealControls() })
		if !a.quick.open && !a.companion && !fullScreen {
			ui.Shortcut(0, ui.KeyT, a.toggleImmersive)
		}
	}
	if openingRoom || !a.searchHandle.Focused() && a.page == "player" {
		ui.Shortcut(0, ui.KeyEscape, func() {
			defer redraw()
			if a.companion {
				a.toggleCompanion()
				return
			}
			if viewer.playerMenuOpen() {
				viewer.closePlayerMenus()
				viewer.revealControls()
			} else if a.win != nil && a.win.IsFullScreen() {
				a.win.SetFullScreen(false)
			} else if a.immersive {
				a.toggleImmersive()
			} else {
				a.backToBrowse()
			}
		})
	}
	if a.page == "monitor" {
		if !a.quick.open && !openingRoom && a.monitorVolumeRoom == "" {
			now := c.Now()
			ui.Shortcut(0, ui.KeyT, func() { defer redraw(); a.toggleMonitorImmersive(now) })
			ui.Shortcut(0, ui.KeyEscape, func() {
				defer redraw()
				if a.win != nil && a.win.IsFullScreen() {
					a.win.SetFullScreen(false)
				} else if a.monitorState().Immersive {
					a.toggleMonitorImmersive(now)
				} else {
					a.closeMonitor()
				}
			})
		}
		a.cardOpenView()
		return
	}
	if a.companion {
		a.companionView()
		return
	}
	if fullScreen {
		a.navMeasured = true
		a.navWidth = 0
		a.contentView(0)
		return
	}
	desktop := ui.Row().Key("desktop-layout").Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
	target := sidebarWidth
	if a.focusMode {
		target = 0
	}
	duration := 220 * time.Millisecond
	if a.page == "player" && a.library != nil && a.library.Preferences.FollowVideo {
		duration = time.Nanosecond
	}
	if a.page != "player" {
		// 浏览页同样滑出侧栏，而不是瞬间切换宽度。
		duration = 200 * time.Millisecond
	}
	a.navWidth = animatedValue(fmt.Sprintf("navigation-width-%d", a.navReturn), target, ui.Animation{Duration: duration, Ease: ui.EaseInOut})
	a.navMeasured = true
	header := a.watchHeaderTarget()
	if a.builtPage == "player" && !c.Preferences().ReduceMotion {
		header = animatedValue("watch-header", header, ui.Animation{Duration: 170 * time.Millisecond, Ease: ui.EaseInOut})
	}
	if a.builtPage == "player" {
		// 侧栏展开时左上角留给系统窗口按钮，收起后才给沉浸顶栏让位。
		a.syncWatchWindowButtons((a.immersive || header < watchHeaderHeight-.1) && a.navWidth < sidebarWidth*.5)
	}
	desktop.Children(func() {
		a.desktopSidebar(a.navWidth, p)
		edge := float32(0)
		if a.navWidth > .1 && a.builtPage != "player" {
			edge = 1
		}
		content := ui.Box().Key("content").Style(s.Grow(1), s.MinWidth(0), s.BorderColor(p.line), s.BorderWidth(0, 0, 0, edge))
		if a.builtPage != "player" {
			content.Style(s.Background(p.bg))
		}
		content.Children(func() {
			if a.builtPage == "player" {
				a.contentView(header)
			} else {
				if a.surface != nil && a.cardOpenAt.IsZero() {
					a.surface.Show(a.surfaceShouldShow())
				}
				enter := &motionPose{Opacity: .25}
				if a.skipBrowseEnterPage == a.page {
					// 返回页在同帧多次布局中都直接显示，避免首帧淡入。
					enter = nil
				}
				ui.Box().Key("browse-page:"+a.page).Style(s.Width(s.Fill), s.Height(s.Fill)).Style(motionTransition{Duration: 180 * time.Millisecond, Ease: ui.EaseOut, Colors: true, Enter: enter}.attributes()).Children(func() { a.browseView() })
			}
		})
	})
	if a.builtPage == "player" && header > .1 {
		// 标题栏跨过侧栏边界，导航按钮放在标题左侧，不挤占播放器的对齐线。
		ui.Box().Key("watch-header-overlay").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(header), s.Overflow(s.Clip)).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(watchHeaderHeight)).Children(func() { a.watchHeader() })
		})
	}
	if a.builtPage != "player" {
		iconButton(iconSidebar, "显示 / 隐藏导航侧栏").Style(s.Position(s.Absolute), s.Left(browseSidebarLeft()), s.Top((watchHeaderHeight-30)/2)).OnClick(func() {
			defer redraw()
			a.focusMode = !a.focusMode
		})
	}
	a.returnShrinkView()
	a.cardOpenView()
	a.shatterCardView()
}

func (a *app) desktopSidebar(width float32, p palette) {
	c := ui.Current()
	side := ui.Column().Key("navigation").Style(s.Width(width), s.NoShrink(true), s.Height(s.Fill), s.Overflow(s.Clip)).Hidden(width < .1)
	if !c.Vibrancy().Get() || a.customAppearance() || a.snap {
		side.Style(s.Background(p.sidebar))
	}
	side.Children(func() {
		ui.Box().Style(s.Width(sidebarWidth), s.Height(s.Fill), s.NoShrink(true)).Children(func() { a.sidebar() })
	})
}

func (a *app) sidebar() {
	c := ui.Current()
	p := colors(c.Theme())
	top := max(c.TitleBar().Get().Height, float32(38)) + 12
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(top, 14, 14, 14), s.Gap(19)).DragWindow().Children(func() {
		ui.Row().Style(s.Height(32), s.Radius(8), s.Padding(0, 8), s.Gap(10), s.Align(s.Center), s.Background(p.hover)).Children(func() {
			ui.Box().Style(s.Width(20), s.Height(20), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(iconSearch).Style(s.Width(14), s.Height(14), s.TextColor(p.muted))
			})
			input := model(&a.roomInput)
			search := ui.TextInputBase(input).Placeholder("搜索直播")
			search.Label("搜索主播、房间号或直播间链接").Tooltip(shortcutLabel("输入主播名搜索，或粘贴直播间链接 · ⌘F")).Style(s.FontSize(12.5), s.Height(30), s.Grow(1))
			if !a.snap {
				search.Ref(&a.searchHandle)
			}
			search.OnSubmit(func() {
				defer redraw()
				a.submitSearch()
			})
			ui.Show(func() bool { return input.Get() != "" }, func() {
				iconButton(iconClose, "清除搜索").Style(s.Width(20), s.Height(20)).OnClick(func() {
					defer redraw()
					a.roomInput = ""
					if a.catalogQuery != "" && a.page != "player" {
						a.clearSearch()
					}
				})
			})
		})
		ui.ScrollView().Key("navigation").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Gap(3)).Children(func() {
				a.navItem("home", "首页", iconHome, 0)
				a.navItem("huya", "虎牙", logoHuya, 0)
				a.navItem("bilibili", "哔哩哔哩", logoBilibili, 0)
				a.navItem("douyu", "斗鱼", logoDouyu, 0)
				a.navItem("douyin", "抖音", logoDouyin, 0)
				a.navItem("qie", "企鹅体育", logoQie, 0)
				if a.raceMenuUnlocked() {
					a.navItem(string(platforms.FLive), platforms.FLive.Name(), logoFLive, 0)
				}
				ui.Box().Style(s.Height(15))
				liveFavorites := 0
				for _, r := range a.favoriteRooms() {
					if r.Live {
						liveFavorites++
					}
				}
				a.navItem("favorites", "关注", iconHeart, liveFavorites)
				a.navItem("history", "最近观看", iconHistory, 0)
				a.navItem("monitor", "监控室", iconMonitor, len(a.monitorRooms()))
			})
		})
		if a.stream != nil || a.targetRoom.ID != "" {
			a.nowPlayingCard()
		}
		ui.Box().Style(s.Height(1), s.Margin(0, 6), s.Background(p.line))
		row := ui.ButtonBase().Key("accounts").Style(s.Height(35), s.Padding(0, 8, 0, 8), s.Gap(10), s.Radius(8), s.Align(s.Center)).Label("设置")
		buttonFeedback(row, p)
		row.Children(func() {
			ui.Box().Style(s.Width(20), s.Height(20), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(iconSettings).Style(s.Width(17), s.Height(17), s.TextColor(p.muted))
			})
			ui.Text("设置").Style(s.FontSize(12.5), s.TextColor(p.text), s.Grow(1))
			ui.Icon(iconChevron).Style(s.Width(12), s.Height(12), s.TextColor(p.faint))
		})
		row.OnClick(func() {
			defer redraw()
			a.settingsWindow(0)
		})
	})
}

func (a *app) navItem(id, label string, icon *ui.SVG, count int) {
	c := ui.Current()
	p := colors(c.Theme())
	b := ui.ButtonBase().Key(id).Style(s.Height(35), s.Padding(0, 8, 0, 8), s.Gap(10), s.Radius(8), s.Align(s.Center)).Label(label)
	bg := s.Transparent
	ink := p.muted
	active := a.page == id && !a.snap
	if active {
		ink = p.accent
	} else {
		buttonFeedback(b, p)
	}
	b.Style(s.Background(bg))
	b.Children(func() {
		navigationSelection("main", active, p)
		ui.Row().Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 8, 0, 8), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(20), s.Height(20), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				size := float32(17)
				if id == "bilibili" || id == "douyu" || id == "huya" || id == "douyin" || id == "qie" || id == string(platforms.FLive) {
					size = 20
				}
				pose := iconPose(b, s.Transform{Y: -1, Scale: 1.07, Rotate: -6}, s.Transform{Scale: .88, Rotate: 3})
				ui.Icon(icon).Style(s.Width(size), s.Height(size), s.TextColor(ink)).Style(s.Pose(pose), ui.Animate(&ui.Transition{Animation: playfulSpring}))
			})
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.text), s.Grow(1))
			if count > 0 {
				ui.Textf("%d", count).Style(s.FontSize(11), s.TextColor(p.muted))
			}
		})
	})
	b.OnClick(func() {
		defer redraw()
		a.openPage(id)
	})
}

func (a *app) playbackState() string {
	if a.busy || a.shown && !a.playStarted.IsZero() && a.decodedMS == 0 {
		if a.stream == nil {
			return "正在解析房间"
		}
		return "正在连接视频"
	}
	if !a.shown || a.stats.Idle {
		if !a.shown && roomOfflineStatus(a.status) {
			return "未开播"
		}
		return "连接已中断"
	}
	if a.stats.Paused {
		return "已暂停"
	}
	if a.audioOnly() {
		return "只听声音"
	}
	return "直播中"
}
func (a *app) nowPlayingCard() {
	c := ui.Current()
	p := colors(c.Theme())
	r := a.targetRoom
	if a.stream != nil {
		r = a.stream.Room
	}
	card := nowPlayingCardPanel(p)
	if a.returnShrink && !a.snap && a.builtPage != "player" {
		// 浏览页先绘制。变形层读取这一帧卡片完成布局后的边界。
		card.Draw(func(_ *ui.Painter, bounds ui.Rect) { a.nowCardBounds = bounds })
		if !c.Preferences().ReduceMotion && !a.classicReturn() && !a.returnShrinkAt.IsZero() {
			elapsed := c.Now().Sub(a.returnShrinkAt)
			if elapsed < returnCardCatchStart {
				schedule(c, returnCardCatchStart-elapsed)
			} else if elapsed < returnCardCatchEnd {
				scale := returnCardScale(elapsed)
				card.Style(s.Scale(scale))
				schedule(c, min(16*time.Millisecond, returnCardCatchEnd-elapsed))
			}
		}
	}
	card.Children(func() {
		dot := p.faint
		if a.shown && !a.stats.Paused && !a.busy && (a.decodedMS > 0 || a.playStarted.IsZero()) {
			dot = s.Hex("#5ba789")
		}
		status := a.playbackState()
		ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Start)).Children(func() {
			b := ui.ButtonBase().Key("now-playing").Style(s.Grow(1), s.MinWidth(0), s.Gap(9), s.Align(s.Center), s.Radius(7)).Label("返回正在播放的直播间").Tooltip(r.Title)
			b.Children(func() {
				a.channelCardIdentity(r)
			})
			b.OnClick(func() {
				defer redraw()
				a.openFromCard(card.Bounds())
			})
			iconButton(iconClose, "关闭当前直播").Style(s.Width(24), s.Height(24)).OnClick(func() {
				defer redraw()
				if !c.Preferences().ReduceMotion {
					a.cardShatter = cardShatterState{start: c.Now(), bounds: card.Bounds(), room: r, status: status, dot: dot, paused: a.stats.Paused, muted: a.stats.Muted || a.volume == 0}
					schedule(c, time.Millisecond)
				}
				a.closePlayback()
			})
		})
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(4), s.Height(4), s.Radius(2), s.Background(dot))
			ui.Text(status).Style(s.FontSize(10), s.TextColor(p.muted), s.Grow(1))
			icon, label := iconPause, "暂停当前直播"
			if a.stats.Paused {
				icon, label = iconPlay, "继续当前直播"
			}
			iconButton(icon, label).Style(s.Width(26), s.Height(26)).Disabled(!a.shown).OnClick(func() {
				defer redraw()
				a.togglePause()
			})
			icon, label = iconVolume, "静音当前直播"
			if a.stats.Muted || a.volume == 0 {
				icon, label = iconMuted, "取消当前直播静音"
			}
			iconButton(icon, label).Style(s.Width(26), s.Height(26)).Disabled(!a.shown).OnClick(func() {
				defer redraw()
				a.toggleMute()
			})
			iconButton(iconRefresh, "重连当前直播").Style(s.Width(26), s.Height(26)).Disabled(a.busy).OnClick(func() {
				defer redraw()
				if a.stream != nil {
					a.reloadStreamInPlace()
				} else {
					a.resolveRoom(r.Platform, r.ID, -1, roomOpenOptions{keepBrowsing: true})
				}
			})
		})
	})
}

func nowPlayingCardPanel(p palette) ui.Element {
	return ui.Column().Style(s.Padding(10), s.Gap(9), s.Radius(11), s.Background(p.hover), s.BorderWidth(1), s.BorderColor(p.line))
}

func (a *app) openPage(page string) {
	if page == string(platforms.FLive) && !a.raceMenuUnlocked() {
		return
	}
	if a.companion {
		a.toggleCompanion()
	}
	if a.win != nil {
		a.normalMinimum()
	}
	if page == a.page && a.catalogQuery == "" {
		return
	}
	if page == "monitor" && a.page != "monitor" {
		a.monitorReturnPage = a.page
	}
	a.cancelReturnCapture()
	a.returnShrink = false
	a.returnImmersive = false
	a.returnShrinkAt = time.Time{}
	a.rememberHomeCatalog()
	if a.catalogCancel != nil {
		a.catalogCancel()
		a.catalogCancel = nil
	}
	a.catalogGeneration++
	a.catalogLoading = false
	a.leavePlayer()
	a.cardOpenAt = time.Time{}
	fromMonitor := a.page == "monitor"
	a.page = page
	if !fromMonitor && page == "monitor" {
		a.pauseForMonitor()
	}
	if fromMonitor || page == "monitor" {
		a.syncMonitorPlayback()
	}
	if fromMonitor && page == "player" {
		for _, viewer := range []*app{a, a.sideViewer} {
			if viewer != nil && viewer.pausedOnLeave {
				viewer.setPlaybackPaused(false, nil)
			}
		}
		a.focusMode = true
		a.fitWindowToVideo(true)
		return
	}
	// 首页和收藏页都优先展示关注的开播状态；冷却时间避免每次切页都请求。
	a.refreshFavorites(false)
	a.grid = roomListState{}
	if page == "home" || page == "huya" || page == "bilibili" || page == "douyu" || page == "douyin" || page == "qie" || page == string(platforms.FLive) {
		if page == "douyin" {
			a.platformLabel = "抖音"
		} else if page == "qie" {
			a.platformLabel = "企鹅体育"
		} else if page == "huya" {
			a.platformLabel = "虎牙"
		} else if page == "douyu" {
			a.platformLabel = "斗鱼"
		} else {
			a.platformLabel = "哔哩哔哩"
		}
		if page == string(platforms.FLive) {
			a.platformLabel = platforms.FLive.Name()
		}
		a.catalogQuery = ""
		a.category = platforms.Category{}
		a.roomInput = ""
		if page == "home" {
			if !a.restoreHomeCatalog() {
				a.loadCatalog(1)
			}
			return
		}
		a.catalog = nil
		a.loadCatalog(1)
		a.loadCategories(a.platform())
	}
}

func (a *app) cancelReturnCapture() {
	if a.returnCapture != nil {
		a.returnCapture.Stop()
		a.returnCapture = nil
	}
}

func (a *app) finishReturnCapture(timer *time.Timer, generation int, frame *ui.Bitmap) {
	if a.returnCapture != timer {
		return
	}
	a.cancelReturnCapture()
	if a.closing || a.page != "player" || a.companion || a.win != nil && a.win.IsFullScreen() {
		return
	}
	// 同房间重连可能在抓帧时切换会话。仍然返回，旧会话的帧丢弃。
	if a.generation != generation {
		frame = nil
	}
	a.finishBackToBrowse(frame)
}

func (a *app) backToBrowse() {
	if a.page != "player" {
		if !a.cardOpenAt.IsZero() {
			a.reverseCardOpen()
		}
		return
	}
	if a.returnPage != "monitor" && !a.classicReturn() && a.captureReturnFrame() {
		return
	}
	a.finishBackToBrowse(nil)
}

func (a *app) finishBackToBrowse(frame *ui.Bitmap) {
	a.cancelReturnCapture()
	alreadyBrowsing := a.page != "player"
	hasRoom := a.stream != nil || a.targetRoom.ID != ""
	a.returnShrink = a.returnPage != "monitor" && !a.classicReturn() && hasRoom
	a.returnImmersive = a.returnShrink && a.immersive
	a.returnWasBusy = a.returnShrink && a.busy
	a.returnFromOpen = false
	if !a.returnShrink {
		a.normalMinimum()
	}
	a.leavePlayer()
	a.cardOpenAt = time.Time{}
	if !a.returnShrink || a.audioOnly() {
		a.returnFrame = nil
	} else if frame != nil {
		a.returnFrame = frame
	}
	a.returnShrinkAt = time.Time{}
	a.nowCardBounds = ui.Rect{}
	page := a.returnPage
	if page == "" || page == "player" {
		page = string(a.platform())
	}
	a.page = page
	a.skipBrowseEnterPage = page
	if page == "monitor" {
		if !alreadyBrowsing {
			a.pauseForMonitor()
		}
		a.syncMonitorPlayback()
	}
	// 从播放页返回浏览时恢复侧栏，搜索框和导航不必再靠左上角开关找回。
	a.focusMode = false
	// 只有收拢层接管过渡时才跳过侧栏宽度动画。
	if a.returnShrink && !alreadyBrowsing {
		a.navReturn++
	}
	if alreadyBrowsing {
		return
	}
	if page == "home" && !a.homeCatalog.updated.IsZero() {
		if !a.restoreHomeCatalog() && !a.catalogLoading {
			a.loadCatalog(1)
		}
	}
	if (page == "home" || page == "bilibili" || page == "douyu" || page == "huya" || page == "douyin" || page == "qie" || page == string(platforms.FLive)) && len(a.catalog) == 0 && !a.catalogLoading {
		a.loadCatalog(1)
	}
	a.refreshFavorites(false)
}

func (a *app) submitSearch() {
	query := strings.TrimSpace(a.roomInput)
	if query == "" {
		return
	}
	_, numericErr := strconv.ParseUint(query, 10, 64)
	if numericErr == nil || strings.Contains(query, "://") {
		if a.player != nil {
			a.resolve(a.platform(), query, -1)
		} else {
			a.toast = "播放器正在初始化"
		}
		return
	}
	a.rememberHomeCatalog()
	a.page = string(a.platform())
	a.catalogQuery = query
	a.catalog = nil
	a.grid = roomListState{}
	a.loadCatalog(1)
}

func (a *app) selectTargetRoom(r platforms.Room) {
	if roomKey(a.targetRoom) != roomKey(r) {
		a.cancelReturnCapture()
		a.cardOpenAt = time.Time{}
		a.returnFrame = nil
		a.roomDanmaku, a.roomChatPanel = nil, nil
	}
	a.targetRoom = r
}

func (a *app) playRoom(r platforms.Room) {
	if a.page == "player" {
		a.featuredViewer().playRoomHere(r)
		return
	}
	a.playRoomHere(r)
}

func (a *app) playRoomHere(r platforms.Room) {
	if r.Title == "" && r.ID != "" {
		r.Title = "直播间 " + r.ID
	}
	a.selectTargetRoom(r)
	a.resolve(r.Platform, r.ID, -1)
}
func (a *app) toggleFavorite(r platforms.Room) {
	if a.library == nil {
		return
	}
	had := a.library.Has(r)
	if err := a.library.Toggle(r); err != nil {
		a.toast = "关注未能保存，请稍后重试"
		return
	}
	if had {
		a.toast = "已取消关注"
	} else {
		a.libraryRefresh = time.Time{}
		a.toast = "已关注 " + r.Anchor
		if r.Anchor == "" {
			a.toast = "已关注该直播间"
		}
	}
}

func (a *app) loadCatalog(page int) {
	if a.page == "home" {
		a.loadHome()
		return
	}
	if a.catalogCancel != nil {
		a.catalogCancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.catalogCancel = cancel
	a.catalogGeneration++
	gen := a.catalogGeneration
	p, query, category := a.platform(), a.catalogQuery, a.category
	a.catalogLoading = true
	a.catalogError = ""
	go func() {
		var result platforms.Catalog
		var err error
		if query == "" {
			result, err = a.client.CategoryRooms(ctx, p, category, page)
		} else {
			result, err = a.client.Search(ctx, p, query, page)
		}
		a.win.Update(func() {
			defer a.refreshUI()
			if a.closing || gen != a.catalogGeneration {
				return
			}
			a.catalogLoading = false
			if err != nil {
				a.catalogError = err.Error()
				return
			}
			if page == 1 {
				a.catalog = result.Rooms
			} else {
				seen := map[string]bool{}
				for _, r := range a.catalog {
					seen[string(r.Platform)+":"+r.ID] = true
				}
				for _, r := range result.Rooms {
					key := string(r.Platform) + ":" + r.ID
					if !seen[key] {
						a.catalog = append(a.catalog, r)
						seen[key] = true
					}
				}
			}
			a.catalogPage = page
			a.catalogMore = result.HasMore
		})
	}()
}

type coverThumbnail struct {
	bitmap *ui.Bitmap
	data   []byte
}

type imageKind int

const (
	roomCoverKind imageKind = iota
	chatEmoteKind
)

const (
	roomCoverCacheLimit = 96
	chatEmoteCacheLimit = 256
)

type imageCacheState struct {
	cache   map[string]coverThumbnail
	order   keyLRU
	loading map[string]bool
	retry   map[string]time.Time
	ready   map[string]*ui.Signal[*ui.Bitmap]
	slots   chan struct{}
}

func newImageCacheState(capacity int) *imageCacheState {
	return &imageCacheState{
		cache:   make(map[string]coverThumbnail, capacity),
		loading: map[string]bool{},
		retry:   map[string]time.Time{},
		ready:   map[string]*ui.Signal[*ui.Bitmap]{},
		slots:   make(chan struct{}, 4),
	}
}

func (a *app) imageCache(kind imageKind) *imageCacheState {
	if kind == chatEmoteKind {
		if a.emotes.cache == nil {
			a.emotes = *newImageCacheState(chatEmoteCacheLimit)
		}
		return &a.emotes
	}
	if a.covers.cache == nil {
		a.covers = *newImageCacheState(roomCoverCacheLimit)
	}
	return &a.covers
}

func (a *app) cover(raw string) *ui.Bitmap {
	return a.imageBitmap(raw, roomCoverKind)
}

// emoteImage 使用独立的表情缓存与下载配额，避免 B 站表情洪峰挤掉房间封面。
func (a *app) emoteImage(raw string) *ui.Bitmap {
	return a.imageBitmap(raw, chatEmoteKind)
}

func (a *app) imageBitmap(raw string, kind imageKind) *ui.Bitmap {
	if raw == "" {
		return nil
	}
	state := a.imageCache(kind)
	if thumb, ok := state.cache[raw]; ok && thumb.bitmap != nil {
		state.order.touch(raw)
		return thumb.bitmap
	}
	if a.ctx == nil || a.win == nil {
		return nil
	}
	if state.loading[raw] || time.Now().Before(state.retry[raw]) {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return nil
	}
	state.loading[raw] = true
	slots := state.slots
	go func() {
		var thumb coverThumbnail
		defer func() {
			a.win.Update(func() {
				a.finishImage(raw, thumb, kind)
				if sig := state.ready[raw]; sig != nil {
					delete(state.ready, raw)
					sig.Set(thumb.bitmap)
				}
			})
		}()
		select {
		case slots <- struct{}{}:
		case <-a.ctx.Done():
			return
		}
		defer func() { <-slots }()
		thumb, _ = downloadImage(a.ctx, a.client.HTTP, raw)
	}()
	return nil
}

func (a *app) finishCover(raw string, thumb coverThumbnail) {
	a.finishImage(raw, thumb, roomCoverKind)
}

func (a *app) finishImage(raw string, thumb coverThumbnail, kind imageKind) {
	state := a.imageCache(kind)
	delete(state.loading, raw)
	if a.closing {
		return
	}
	limit := roomCoverCacheLimit
	if kind == chatEmoteKind {
		limit = chatEmoteCacheLimit
	}
	if thumb.bitmap == nil {
		if len(state.retry) >= limit {
			for key := range state.retry {
				delete(state.retry, key)
				break
			}
		}
		state.retry[raw] = time.Now().Add(30 * time.Second)
		return
	}
	delete(state.retry, raw)
	if _, exists := state.cache[raw]; !exists && len(state.cache) >= limit {
		// 当前房间封面若仍在展示，不因 LRU 淘汰丢失系统媒体信息封面。
		protected := ""
		if kind == roomCoverKind {
			protected = a.targetRoom.Cover
		}
		for state.order.Len() > 0 && len(state.cache) >= limit {
			oldest, _ := state.order.evictOldest()
			if oldest == protected {
				state.order.touch(oldest)
				continue
			}
			delete(state.cache, oldest)
			break
		}
	}
	state.cache[raw] = thumb
	state.order.touch(raw)
	// 登记后即可丢弃 RGBA 像素；GPU 首次上传或重绘时按需从压缩缩略图重新解码。
	thumb.bitmap.ReleasePixels()
	if kind == chatEmoteKind && a.emoteRev != nil {
		a.emoteRev.Set(a.emoteRev.Peek() + 1)
	}
	if kind == roomCoverKind && a.shown && raw == a.targetRoom.Cover {
		a.publishMediaInfo()
	}
}

// 网络或解码失败不会永久占用 loading 标记；短暂失败在冷却后可重新请求。
func downloadImage(ctx context.Context, client *http.Client, raw string) (coverThumbnail, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return coverThumbnail{}, err
	}
	req.Header.Set("User-Agent", platforms.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return coverThumbnail{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return coverThumbnail{}, fmt.Errorf("图片请求失败：%d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil {
		return coverThumbnail{}, err
	}
	if len(data) > 8<<20 {
		return coverThumbnail{}, fmt.Errorf("图片过大")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return coverThumbnail{}, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 {
		return coverThumbnail{}, fmt.Errorf("图片尺寸无效")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return coverThumbnail{}, err
	}
	bounds := img.Bounds()
	scale := min(640/float64(bounds.Dx()), 360/float64(bounds.Dy()), 1)
	w, h := max(1, int(float64(bounds.Dx())*scale)), max(1, int(float64(bounds.Dy())*scale))
	thumb := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), img, bounds, draw.Src, nil)
	data = encodeCover(thumb)
	if data == nil {
		return coverThumbnail{}, fmt.Errorf("封面编码失败")
	}
	bitmap, err := ui.DecodeBitmap(data)
	if err != nil {
		return coverThumbnail{}, err
	}
	// DecodeBitmap 也引用这份字节，系统封面和界面缩略图共享同一次下载。
	return coverThumbnail{bitmap: bitmap, data: data}, nil
}

// encodeCover keeps the thumbnail compressed so that DecodeBitmap can drop
// the RGBA pixels after the GPU uploads them and decode them again on demand.
// Transparency, as emotes have, needs PNG; covers take the much smaller JPEG.
func encodeCover(thumb *image.RGBA) []byte {
	var buf bytes.Buffer
	opaque := true
	for i := 3; i < len(thumb.Pix); i += 4 {
		if thumb.Pix[i] != 255 {
			opaque = false
			break
		}
	}
	var err error
	if opaque {
		err = jpeg.Encode(&buf, thumb, &jpeg.Options{Quality: 90})
	} else {
		err = png.Encode(&buf, thumb)
	}
	if err != nil {
		return nil
	}
	return buf.Bytes()
}

func roomLabel(r platforms.Room) string {
	if r.Anchor != "" {
		return r.Anchor
	}
	return fmt.Sprintf("%s · %s", r.Platform.Name(), r.ID)
}
