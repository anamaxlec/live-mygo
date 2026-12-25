//go:build darwin || windows

package app

import (
	"fmt"
	"live-mygo/internal/platforms"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/player"
)

const watchControlsTimeout = 2800 * time.Millisecond

func (a *app) revealControls() { a.controlsUntil = a.mainView.now().Add(watchControlsTimeout) }
func (a *app) playerMenuOpen() bool {
	return a.qualityOpen || a.sourceOpen || a.danmakuOpen || a.volumeOpen
}
func (a *app) closePlayerMenus() {
	a.qualityOpen, a.sourceOpen, a.danmakuOpen, a.volumeOpen = false, false, false, false
}

const watchHeaderHeight float32 = 58
const chatPanelWidth float32 = 286
const watchFrameInset float32 = 4
const watchFrameBorder float32 = .5
const watchFrameRadius float32 = 14
const transportBottom float32 = 22
const compactTransportWidth float32 = 600

func transportHeight(width float32) float32 {
	if width < compactTransportWidth {
		return 90
	}
	return 52
}

type watchLayout struct {
	Frame     ui.Rect
	Video     ui.Rect
	ChatWidth float32
}

func watchGeometry(width, height, header, sidebar, chat float32, framed bool) watchLayout {
	inset, edge := float32(0), float32(0)
	if framed {
		inset, edge = watchFrameInset, watchFrameBorder
	}
	frame := ui.Rect{X: sidebar + inset, Y: header + inset, W: max(1, width-sidebar-2*inset), H: max(1, height-header-2*inset)}
	return watchLayout{Frame: frame, Video: ui.Rect{X: frame.X + edge, Y: frame.Y + edge, W: max(1, frame.W-2*edge-chat), H: max(1, frame.H-2*edge)}, ChatWidth: chat}
}

func (a *app) contentView(header float32) {
	c := ui.Current()
	viewer := a.featuredViewer()
	if a.snap {
		viewer = a
	}
	full := !a.snap && a.win != nil && a.win.IsFullScreen()
	sidebar := float32(0)
	if !full {
		if a.navMeasured {
			sidebar = a.navWidth
		} else if !a.focusMode {
			sidebar = sidebarWidth
		}
	}
	if a.snap {
		sidebar = a.snapNav
	}
	root := ui.Column().Key("watch-layout").Style(style.Width(style.Fill), style.Height(style.Fill))
	target := float32(0)
	if viewer.chatVisible() {
		target = a.chatWidth(sidebar)
	}
	duration := 220 * time.Millisecond
	if a.library != nil && a.library.Preferences.FollowVideo {
		// Duration == 0 会启用弹簧；跟随窗口比例时使用一步完成的过渡。
		duration = time.Nanosecond
	}
	if a.chatResizing {
		duration = time.Nanosecond
	}
	chatWidth := target
	if a.snap {
		chatWidth = a.snapChat
	} else {
		chatWidth = animatedValue("chat-width", target, ui.Animation{Duration: duration, Ease: ui.EaseInOut})
	}
	if !a.snap && a.page == "player" {
		// 返回动画的播放页快照沿用离开时的布局，避免侧栏和聊天栏重新滑入。
		a.playerNavWidth, a.playerChatWidth = sidebar, chatWidth
	}
	width, height := viewSize(c)
	layout := watchGeometry(width, height, header, sidebar, chatWidth, !full)
	floatingHeader := !full && header < .1 && (a.immersive || a.snap && a.returnImmersive)
	inset, edge, radius := float32(0), float32(0), float32(0)
	if !full {
		inset, edge, radius = watchFrameInset, watchFrameBorder, watchFrameRadius
	}
	if a.surface != nil && (!a.snap || a.cardOpening()) {
		a.surface.SetCorners(float64(max(0, radius-edge)), chatWidth < .1)
	}
	p := colors(c.Theme())
	chrome := a.watchChrome()
	root.Children(func() {
		if header > 0 {
			ui.Box().Style(style.Height(header), style.NoShrink(true))
		}
		body := ui.Box().Key("watch-body").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(inset))
		body.Draw(func(painter *ui.Painter, r ui.Rect) {
			if inset == 0 {
				return
			}
			// 只绘制容器外的底板；视频所在的内部区域保持透明，原生画面无需转绘。
			painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: inset}, chrome, 0)
			painter.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - inset, W: r.W, H: inset}, chrome, 0)
			painter.Fill(ui.Rect{X: r.X, Y: r.Y + inset, W: inset, H: r.H - 2*inset}, chrome, 0)
			painter.Fill(ui.Rect{X: r.X + r.W - inset, Y: r.Y + inset, W: inset, H: r.H - 2*inset}, chrome, 0)
		})
		body.Children(func() {
			frame := ui.Box().Key("watch-frame").Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(radius)).Label("直播间内容容器")
			frame.Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(edge), style.Radius(radius), style.Overflow(style.Clip)).Children(func() {
					ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
						a.splitVideoView(layout.Video, floatingHeader)
						ui.Box().Key("chat-reveal").Style(style.Width(chatWidth), style.NoShrink(true), style.Height(style.Fill), style.Overflow(style.Clip), style.Radius(0, max(0, radius-edge), max(0, radius-edge), 0)).Hidden(chatWidth < .1).Children(func() { viewer.chatView(chatWidth) })
					})
				})
				if chatWidth > 0 {
					a.chatResizeHandle(chatWidth, edge)
				}
				if chatWidth < .1 && viewer.connectionPending(false) {
					ui.Box().Key("video-connection-layer").Style(style.Position(style.Absolute), style.Top(12), style.Right(12), style.Bottom(transportBottom+transportHeight(layout.Video.W)+12), style.Width(min(280, max(1, layout.Video.W-24))), style.Justify(style.End)).PassThrough(true).
						Children(func() { viewer.connectionCard() })
				}
				if !full {
					ui.Box().Key("watch-frame-edge").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(radius)).PassThrough(true).Role(ui.RoleNone).Draw(func(painter *ui.Painter, r ui.Rect) {
						paintWatchCornerBackdrop(painter, r, radius, chrome)
						paintWatchFrame(painter, r, p, radius)
					})
				}
			})
		})
	})
}

// 手动外观使用实色底板，圆角外侧也覆盖同色；系统磨砂模式仍透出原生材质。
func paintWatchCornerBackdrop(p *ui.Painter, r ui.Rect, radius float32, chrome style.Color) {
	if radius <= 0 || chrome.A == 0 {
		return
	}
	const circleControl = .44771525
	d := radius * circleControl
	for _, corner := range [][4]float32{{r.X, r.Y, 1, 1}, {r.X + r.W, r.Y, -1, 1}, {r.X, r.Y + r.H, 1, -1}, {r.X + r.W, r.Y + r.H, -1, -1}} {
		x, y, sx, sy := corner[0], corner[1], corner[2], corner[3]
		var path ui.Path
		path.MoveTo(x, y+sy*radius).LineTo(x, y).LineTo(x+sx*radius, y).
			CubeTo(x+sx*d, y, x, y+sy*d, x, y+sy*radius).Close()
		p.FillPath(&path, chrome)
	}
}

// 描边在内容之上，容器外侧保持系统底板。
func paintWatchFrame(p *ui.Painter, r ui.Rect, palette palette, radius float32) {
	half := watchFrameBorder / 2
	p.Border(ui.Rect{X: r.X + half, Y: r.Y + half, W: r.W - watchFrameBorder, H: r.H - watchFrameBorder}, palette.line, watchFrameBorder, radius-half)
}

func (a *app) watchChrome() style.Color {
	c := ui.Current()
	if a.snap {
		// 快照层下面压着浏览页，不能再透出窗口材质当底色。
		return colors(c.Theme()).sidebar
	}
	if c.Vibrancy().Get() && !a.customAppearance() {
		// 透出窗口已经启用的 NSVisualEffectView，而不是用半透明灰色模拟磨砂。
		return style.Transparent
	}
	return colors(c.Theme()).sidebar
}

const watchNavigationWidth, watchTitleGap, watchBackOffset float32 = 65, 12, 35

func watchHeaderInset() float32 {
	return browseSidebarLeft()
}

func (a *app) watchHeader() {
	viewer := a.featuredViewer()
	if a.snap {
		viewer = a
	}
	sidebar := sidebarWidth
	if a.focusMode && !a.navMeasured {
		sidebar = 0
	}
	if a.navMeasured {
		sidebar = a.navWidth
	}
	if a.snap {
		sidebar = a.snapNav
	}
	inset := watchHeaderInset()
	// 侧栏与返回按钮锚定在固定位置，不随侧栏展开/收起左右漂移；标题仍对齐播放器左边线。
	gap := max(watchTitleGap, sidebar+watchFrameInset+watchFrameBorder-inset-watchNavigationWidth)
	ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(a.watchChrome())).Children(func() {
		a.watchHeaderControls(viewer, inset, titlebarRight(16), gap, false)
	})
}

func (a *app) watchHeaderControls(viewer *app, left, right, gap float32, floating bool) {
	c := ui.Current()
	p := colors(c.Theme())
	navWidth, navGap, actionGap := watchNavigationWidth, float32(5), float32(0)
	titleSize, titleGap := float32(13.5), float32(5)
	button := func(icon *ui.SVG, label string, active ...bool) ui.Element {
		if floating {
			return viewer.mediaButton(icon, label, active...)
		}
		return iconButton(icon, label, active...)
	}
	if floating {
		p = colors(ui.DarkTheme())
		navWidth, navGap, actionGap = 74, 10, 10
		titleSize, titleGap = 13, 3
	}
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, right, 0, left), style.Gap(actionGap), style.Align(style.Center)).DragWindow().Children(func() {
		ui.Row().Style(style.Width(navWidth), style.NoShrink(true), style.Gap(navGap), style.Align(style.Center)).Children(func() {
			button(iconSidebar, "显示 / 隐藏导航侧栏").OnClick(func() {
				defer redraw()
				a.focusMode = !a.focusMode
				a.fitWindowToVideo(false)
			})
			back := button(iconBack, "返回列表 · Esc")
			if a.snap {
				back.Label("").Tooltip("").Role(ui.RoleNone).PassThrough(true)
			} else {
				back.OnClick(func() {
					defer redraw()
					a.backToBrowse()
				})
			}
		})
		if gap > 0 {
			ui.Box().Style(style.Width(gap), style.NoShrink(true))
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(titleGap)).Children(func() {
			ui.Text(viewer.title).Style(style.FontSize(titleSize), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true))
			var meta []string
			for _, text := range []string{viewer.targetRoom.Platform.Name(), viewer.targetRoom.Anchor, viewer.targetRoom.Category} {
				if text != "" {
					meta = append(meta, text)
				}
			}
			if len(meta) > 0 {
				ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(10.5), style.TextColor(p.muted), style.SingleLine(true))
			}
		})
		if viewer.connectionBusy() {
			ui.Spinner().Style(style.Width(12), style.Height(12), style.Margin(0, 6, 0, 6))
		}
		if viewer.recordingPath != "" {
			ui.Text(viewer.recordingLabel()).Style(style.FontSize(11), style.TextColor(p.danger), style.Margin(0, 6, 0, 6))
		}
		button(iconSearch, shortcutLabel("快捷搜索直播 · ⌘L")).OnClick(func() {
			defer redraw()
			a.openQuickSearch()
		})
		if viewer.stream != nil && a.library != nil {
			icon, label := iconHeart, "关注直播间"
			if a.library.Has(viewer.stream.Room) {
				icon, label = iconHeartFilled, "取消关注"
			}
			button(icon, label).OnClick(func() {
				defer redraw()
				a.toggleFavorite(viewer.stream.Room)
			})
		}
		more := button(iconMore, "直播间选项")
		more.Menu(func(m *ui.Menu) {
			viewer.captureMenu(m)
			m.Separator()
			viewer.mediaFoundationMenu(m)
			m.Item("系统画中画").Checked(viewer.systemPicture != nil).Disabled(viewer.systemPicture == nil && !viewer.canOpenSystemPicture()).OnClick(func() {
				defer redraw()
				viewer.toggleSystemPicture()
			})
			m.Item("只听声音").Checked(viewer.audioOnly()).Disabled(viewer.audioModeChanging).OnClick(func() {
				defer redraw()
				viewer.setAudioOnly(!viewer.audioOnly())
			})
			m.Item("回到实时").Disabled(viewer.stream == nil || viewer.busy).OnClick(func() {
				defer redraw()
				viewer.reloadStream()
			})
			m.Separator()
			if a.library != nil {
				m.Item("窗口跟随画面比例").Checked(a.library.Preferences.FollowVideo).OnClick(func() {
					defer redraw()
					a.toggleFollowVideo()
				})
			}
			viewer.roomPreferencesMenu(m)
			if viewer.targetRoom.ID != "" {
				m.Separator()
				viewer.roomMenu(m, viewer.targetRoom, false)
			}
			m.Separator()
			m.Item("结束观看").OnClick(func() {
				defer redraw()
				a.stop()
				a.backToBrowse()
			})
		})
		button(iconSettings, shortcutLabel("设置 · ⌘,")).OnClick(func() {
			defer redraw()
			a.settingsWindow(0)
		})
	})
}

func (a *app) videoView(frame ui.Rect, floatingHeader bool) {
	c := ui.Current()
	if !a.snap {
		a.takeVideoFrame()
	}
	video := ui.Box().Key("video").Style(style.Width(frame.W), style.Height(style.Fill), style.NoShrink(true), style.MinHeight(0)).Role(ui.RoleGroup).Focusable().FocusRing(false).Label("直播画面，双击切换全屏")
	if !a.snap {
		video.Ref(&a.transportHandle)
		if a.focusVideo {
			video.Focus()
			a.focusVideo = false
		}
	}
	if a.companion {
		video.Style(style.Width(style.Fill))
	}
	if runtime.GOOS == "windows" || a.snap || a.audioOnly() || a.waitingForVideo() {
		video.Style(style.Background(style.Hex("#0b0b0e")))
	}
	width := frame.W

	if !a.snap && !a.controlsKeyboard && !a.playerMenuOpen() && !a.embedded {
		ui.Shortcut(0, ui.KeyTab, func() { a.revealControls(); a.focusControls = true; a.controlsKeyboard = true; redraw() })
	}
	video.OnKey(func(e ui.KeyEvent) bool {
		if !video.Focused() {
			return false
		}

		switch e.Key {
		case ui.KeyTab:
			a.revealControls()
			a.focusControls = true
			a.controlsKeyboard = true
			redraw()
			return true
		case ui.KeySpace:
			a.togglePause()
			return true
		}
		return false
	})
	video.OnPointerMove(func(x, y float32) {
		if a.pointerIn && x == a.pointerX && y == a.pointerY {
			return
		}
		wasHidden := !c.Now().Before(a.controlsUntil)
		a.pointerX, a.pointerY, a.pointerIn = x, y, true
		a.controlsKeyboard = false
		a.revealControls()
		if wasHidden {
			a.focusVideo = true
			redraw()
		}
	})
	doubleClick(video, func() {
		if a.win != nil {
			a.win.ToggleFullScreen()
			a.revealControls()
		}
	})
	video.OnClick(func() {
		video.Focus()
		if !c.Now().Before(a.controlsUntil) && !a.controlsKeyboard {
			a.focusVideo = true
			redraw()
		}
		a.controlsKeyboard = false
		a.revealControls()
	})
	held := a.controlsHeld || a.controlsKeyboard
	a.controlsHeld = false
	visible := !a.shown || a.busy || a.playerMenuOpen() || held || c.Now().Before(a.controlsUntil)
	target := float32(0)
	if visible {
		target = 1
	}
	opacity := target
	if visible && a.shown && !a.busy && !a.playerMenuOpen() {
		if remaining := a.controlsUntil.Sub(c.Now()); remaining > 0 {
			schedule(c, remaining)
		}
	}
	video.Children(func() {
		bitmap, fit := a.videoBitmap, ui.FillBox
		hasImage := !a.waitingForVideo()
		if a.returnFrame != nil && (a.snap || !a.cardOpenAt.IsZero()) {
			bitmap, fit = a.returnFrame, ui.Contain
			hasImage = true
			switch a.fitMode {
			case "填满":
				fit = ui.Cover
			case "拉伸":
				fit = ui.FillBox
			}
		}
		if hasImage && bitmap != nil && !a.audioOnly() {
			ui.Image(bitmap).Fit(fit).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(frame.W), style.Height(frame.H)).Role(ui.RoleNone).PassThrough(true)
		}
		a.barrageView(frame.W, frame.H)
		if a.audioOnly() {
			ui.Column().Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12)).Children(func() {
				ui.Icon(iconVolume).Style(style.Width(38), style.Height(38), style.TextColor(style.RGBA(255, 255, 255, .65)))
				ui.Text("只听声音").Style(style.FontSize(14), style.TextColor(style.RGBA(255, 255, 255, .8)))
				ui.Button("恢复画面").Style(style.Height(30), style.FontSize(12)).Disabled(a.audioModeChanging).OnClick(func() {
					defer redraw()
					a.setAudioOnly(false)
				})
			})
		}
		if a.companion {
			a.companionHeader(opacity)
		}
		if floatingHeader {
			owner := a
			if a.embedded {
				owner = a.parent
			}
			owner.immersiveHeader(a, opacity)
		}
		// 绘制层透明，原生视频就在其下；控制层始终位于视频内部。
		if opacity > .005 {
			ui.Box().Key("bottom-shade").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(132), style.Opacity(opacity), ui.GradientFill(ui.LinearGradient{Angle: 180, From: style.Transparent, To: style.RGBA(0, 0, 0, .28)}))
		}
		if a.shown || a.stream != nil || a.targetRoom.ID != "" {
			a.transportView(width, opacity)
		}
		if a.win != nil && a.win.IsFullScreen() {
			ui.Row().Key("full-top").Style(style.Position(style.Absolute), style.Left(18), style.Right(18), style.Top(16), style.Height(42), style.Opacity(opacity), style.Gap(10), style.Align(style.Center)).Hidden(opacity < .005).Children(func() {
				a.mediaButton(iconBack, "退出全屏").OnClick(func() {
					defer redraw()
					a.win.SetFullScreen(false)
				})
				ui.Text(a.title).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(style.RGB(255, 255, 255)), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				a.mediaButton(iconSearch, shortcutLabel("快捷搜索直播 · ⌘L")).OnClick(func() {
					defer redraw()
					if a.embedded {
						a.parent.openQuickSearch()
					} else {
						a.openQuickSearch()
					}
				})
			})
		}
	})
	if held && !a.controlsKeyboard && !a.controlsHeld {
		a.controlsUntil = c.Now().Add(2800 * time.Millisecond)
		schedule(c, 2800*time.Millisecond)
	}
	if a.surface != nil && (!a.snap || a.cardOpening()) {
		_, height := viewSize(c)
		if !a.surface.SetBounds(float64(frame.X), float64(frame.Y), float64(frame.W), float64(frame.H), float64(height)) {
			schedule(c, 12*time.Millisecond)
		}
		a.setSurfaceShown(a.surfaceShouldShow())
	}
}

func (a *app) setSurfaceShown(show bool) {
	if a.surface == nil {
		return
	}
	if a.lastAppliedSurfaceShow == nil || *a.lastAppliedSurfaceShow != show {
		a.surface.Show(show)
		v := show
		a.lastAppliedSurfaceShow = &v
	}
}

func (a *app) surfaceShouldShow() bool {
	if a.embedded {
		page := "player"
		if a.monitorKey != "" {
			page = "monitor"
		}
		return !a.closing && a.parent.page == page && !a.parent.minimized && a.shown && !a.audioOnly()
	}
	inPlayer := a.page == "player" || !a.cardOpenAt.IsZero()
	handoff := a.returnShrink && a.returnShrinkAt.IsZero()
	return (inPlayer || handoff) && a.shown && !a.minimized && !a.audioOnly()
}

func (a *app) mediaButton(icon *ui.SVG, label string, active ...bool) ui.Element {
	c := ui.Current()
	b := ui.ButtonBase().Style(style.Width(32), style.Height(32), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).Label(label).Tooltip(label)
	ink := style.RGBA(255, 255, 255, .79)
	if len(active) > 0 {
		b.Role(ui.RoleToggleButton).Checked(active[0])
		if active[0] {
			ink = style.RGB(255, 255, 255)
		}
	}
	bg := style.Transparent
	if len(active) > 0 && active[0] {
		bg = style.RGBA(255, 255, 255, .07)
	}
	b.Style(style.Background(bg))
	b.Style(style.Hover(style.Background(style.RGBA(255, 255, 255, .12))), style.Pressed(style.Background(style.RGBA(255, 255, 255, .2))))
	a.holdControls(b, c)
	b.Children(func() { ui.Icon(icon).Style(style.Width(17), style.Height(17), style.TextColor(ink)) })
	return b
}

func (a *app) mediaTextButton(text, label string) ui.Element {
	c := ui.Current()
	b := ui.ButtonBase().Style(style.Height(32), style.Padding(0, 8, 0, 8), style.Radius(7), style.Gap(4), style.Align(style.Center)).Label(label).Tooltip(label)
	b.Style(style.Hover(style.Background(style.RGBA(255, 255, 255, .12))), style.Pressed(style.Background(style.RGBA(255, 255, 255, .2))))
	a.holdControls(b, c)
	b.Children(func() {
		ui.Text(text).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.RGBA(255, 255, 255, .9)), style.SingleLine(true))
		ui.Icon(iconChevronDown).Style(style.Width(10), style.Height(10), style.TextColor(style.RGBA(255, 255, 255, .55)))
	})
	return b
}

func mediaDivider() {
	ui.Box().Style(style.Width(1), style.Height(18), style.Margin(0, 5, 0, 5), style.Background(style.RGBA(255, 255, 255, .12)))
}

func watchControlsWidth(width float32) float32 {
	return min(724, max(1, width-36))
}

var watchControlsBackground = style.RGBA(27, 28, 32, .87)
var watchControlsBorder = style.RGBA(255, 255, 255, .14)

func floatingWatchControls(panel ui.Element) ui.Element {
	return panel.Style(style.Radius(15), style.Background(watchControlsBackground), style.BorderWidth(1), style.BorderColor(watchControlsBorder))
}

func (a *app) transportView(width, opacity float32) {
	c := ui.Current()
	if a.companion {
		a.companionControls(width, opacity)
		return
	}
	compact := width < compactTransportWidth
	panelWidth := watchControlsWidth(width)
	panel := floatingWatchControls(ui.Column().Key("embedded-controls")).Style(style.Position(style.Absolute), style.Left((width-panelWidth)/2), style.Bottom(transportBottom), style.Width(panelWidth), style.Height(transportHeight(width)), style.Padding(9, 10), style.Opacity(opacity)).Hidden(opacity < .005)
	a.holdControls(panel, c)
	panel.Children(func() {
		ui.Row().Style(style.Height(32), style.Gap(3), style.Align(style.Center)).Children(func() {
			a.playbackButtons(!compact)
			ui.Box().Style(style.Grow(1), style.MinWidth(4))
			if !compact {
				a.streamControls(false)
			} else {
				status := "直播中"
				if a.stats.Paused {
					status = "已暂停"
				}
				ui.Box().Style(style.Width(4), style.Height(4), style.Radius(2), style.Background(style.Hex("#f47c88")))
				ui.Text(status).Style(style.FontSize(10.5), style.TextColor(style.RGBA(255, 255, 255, .65)), style.Margin(0, 6, 0, 6))
			}
		})
		if compact {
			ui.Row().Style(style.Height(32), style.Margin(6, 0, 0, 0), style.Gap(3), style.Align(style.Center)).Children(func() { a.streamControls(true) })
		}
	})
	if a.focusControls && opacity > .01 {

		a.playControl.Focus()
		a.focusControls = false
	}
}

func (a *app) playbackButtons(volumeSlider bool) {
	c := ui.Current()
	icon, label := iconPause, "暂停 · Space"
	if a.stats.Paused {
		icon, label = iconPlay, "继续 · Space"
	}
	a.mediaButton(icon, label).Ref(&a.playControl).Style(style.Width(35), style.Height(32)).Disabled(!a.shown).OnClick(func() {
		defer redraw()
		a.togglePause()
	})
	a.mediaButton(iconRefresh, shortcutLabel("重新连接 · ⌘R")).Disabled(a.busy || a.targetRoom.ID == "").OnClick(func() {
		defer redraw()
		a.reloadStream()
	})
	mediaDivider()
	volumeIcon := iconVolume
	if a.stats.Muted || a.volume == 0 {
		volumeIcon = iconMuted
	}
	a.mediaButton(volumeIcon, "静音 / 取消静音 · M").OnClick(func() {
		defer redraw()
		a.toggleMute()
	})
	if volumeSlider {
		// 白色的滑轨与圆形滑块，在深色控制条上保持足够对比。
		slider := boundVolumeSlider(&a.volume).Key("volume").Style(style.Width(66), style.Height(26), style.Padding(0, 5, 0, 5)).Label("播放音量")
		value := a.volume
		slider.Draw(func(p *ui.Painter, r ui.Rect) {
			w := r.W - 10
			x := r.X + 5 + w*float32(value/100)
			p.Fill(ui.Rect{X: r.X + 5, Y: r.Y + 11.5, W: w, H: 3}, style.RGBA(255, 255, 255, .24), 2)
			p.Fill(ui.Rect{X: r.X + 5, Y: r.Y + 11.5, W: x - r.X - 5, H: 3}, style.RGBA(255, 255, 255, .75), 2)
			p.Fill(ui.Rect{X: x - 4.5, Y: r.Y + 8.5, W: 9, H: 9}, style.RGB(255, 255, 255), 5)
		})
		a.holdControls(slider, c)
		slider.OnChange(func() {
			a.setVolume()
		})
	} else {
		volume := a.mediaTextButton(fmt.Sprintf("%.0f%%", a.volume), "播放音量")
		volume.OnClick(func() {
			defer redraw()
			a.volumeOpen = !a.volumeOpen
		})
		a.mediaPopover(volume, &a.volumeOpen, 190, func() {
			ui.Text("音量").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(colors(c.Theme()).text), style.Margin(0, 0, 12, 0))
			sliderValue(&a.volume, 0, 100).Style(style.Width(162)).Label("播放音量").OnChange(func() {
				a.setVolume()
			})
		})
	}
}

func (a *app) setVolume() {
	a.volume = max(0, min(100, a.volume))
	a.command("set", "volume", strconv.FormatFloat(a.volume, 'f', 0, 64))
	if a.volume > 0 {
		a.stats.Muted = false
		a.claimAudio()
		a.command("set", "mute", "no")
	}
	if a.library != nil {
		next := a.library.Preferences
		next.Volume = a.volume
		a.previewPreferences(next)
	}
}

func (a *app) streamControls(compact bool) {
	a.qualitySelector()
	a.sourceSelector()
	if compact {
		ui.Box().Style(style.Grow(1), style.MinWidth(1))
	}
	mediaDivider()
	if a.targetRoom.Platform == platforms.FLive {
		a.mediaButton(iconTune, "播放设置").OnClick(func() {
			defer redraw()
			a.settingsWindow(settingsPlayback)
		})
	} else {
		danmakuIcon, danmakuLabel := iconDanmaku, "关闭画面弹幕 · D"
		if !a.barrageVisible() {
			danmakuIcon, danmakuLabel = iconDanmakuOff, "开启画面弹幕 · D"
		}
		a.mediaButton(danmakuIcon, danmakuLabel, a.barrageVisible()).Disabled(a.audioOnly()).OnClick(func() {
			defer redraw()
			a.toggleBarrage()
		})
		settings := a.mediaButton(iconTune, "弹幕与画面设置")
		settings.OnClick(func() {
			defer redraw()
			a.danmakuOpen = !a.danmakuOpen
		})
		a.mediaPopover(settings, &a.danmakuOpen, 320, func() { a.barrageSettings() })
	}
	a.mediaButton(iconCompanion, "工作陪伴小窗").Disabled(!a.shown || a.embedded || a.hasSideViewer()).OnClick(func() {
		defer redraw()
		a.closePlayerMenus()
		a.toggleCompanion()
	})
	sleep := a.mediaButton(iconSleep, "睡眠定时", !a.sleepUntil.IsZero()).Disabled(!a.shown)
	sleep.Menu(a.sleepMenu)
	if !a.sleepUntil.IsZero() {
		sleep.Tooltip("睡眠定时 · " + a.sleepUntil.Format("15:04") + " 停止")
	}
	chatIcon, chatLabel := iconPanelRightClose, "收起弹幕列表"
	if !a.chatVisible() {
		chatIcon, chatLabel = iconPanelRightOpen, "展开弹幕列表"
	}
	if a.targetRoom.Platform == platforms.FLive {
		chatLabel = "收起线路列表"
		if !a.chatVisible() {
			chatLabel = "展开线路列表"
		}
	}
	a.mediaButton(chatIcon, chatLabel, a.chatVisible()).OnClick(func() {
		defer redraw()
		a.toggleChat()
	})
	if root := a.rootApp(); !a.companion && (a.parent == nil || a.embedded) && (a.win == nil || !a.win.IsFullScreen()) {
		a.mediaButton(iconImmersive, "沉浸式观看 · T", root.immersive).Disabled(root.page != "player").OnClick(func() {
			defer redraw()
			root.toggleImmersive()
		})
	}
	icon, label := iconFullscreen, shortcutLabel("全屏 · ⌃⌘F")
	if a.win != nil && a.win.IsFullScreen() {
		icon, label = iconExitFullscreen, "退出全屏 · Esc"
	}
	a.mediaButton(icon, label).Disabled(!a.shown).OnClick(func() {
		defer redraw()
		if a.win != nil {
			a.win.ToggleFullScreen()
		}
	})
}

func (a *app) mediaPopover(anchor ui.Element, open *bool, width float32, content func()) {
	c := ui.Current()
	p := colors(c.Theme())
	_, screenHeight := viewSize(c)
	sig := model(open)
	ui.Watch(sig.Get, func(show, prev bool) {
		if prev && !show {
			if a.monitorVolumeRoom != "" {
				a.monitorVolumeRoom = ""
			}
			a.revealControls()
			a.refreshUI()
		}
	})
	popoverSignal(anchor, sig, true, func(panel ui.Element) {
		panel.Style(style.Width(width), style.MaxHeight(max(220, min(560, screenHeight-50))))
		panel.Label("播放器选项面板")
		floatingPanel(panel, p)
		ui.Column().Style(style.Gap(3)).Children(content)
	})
}

func popupChoice(label, detail string, selected bool) ui.Element {
	c := ui.Current()
	p := colors(c.Theme())
	b := ui.ButtonBase().Style(style.Height(34), style.Padding(0, 9, 0, 9), style.Gap(10), style.Radius(7), style.Align(style.Center)).Label(label)
	buttonFeedback(b, p)
	if selected {
		b.Style(style.Background(p.selected))
	}
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.TextColor(p.text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		if detail != "" {
			ui.Text(detail).Style(style.FontSize(9.5), style.TextColor(p.muted))
		}
		if selected {
			ui.Icon(iconCheck).Style(style.Width(13), style.Height(13), style.TextColor(p.accent))
		} else {
			ui.Box().Style(style.Width(13), style.Height(13))
		}
	})
	return b
}

func (a *app) qualitySelector() {
	c := ui.Current()
	label := a.qualityLabel
	if label == "" {
		label = "清晰度"
	}
	anchor := a.mediaTextButton(label, "切换清晰度")
	anchor.Disabled(a.stream == nil || a.busy)
	anchor.OnClick(func() {
		defer redraw()
		a.qualityOpen = !a.qualityOpen
		a.sourceOpen = false
	})
	a.mediaPopover(anchor, &a.qualityOpen, 202, func() {
		p := colors(c.Theme())
		ui.Text("清晰度").Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.muted), style.Padding(8, 9))
		if a.stream == nil {
			return
		}
		ui.ScrollView().Style(style.MaxHeight(340)).Children(func() {
			ui.Column().Style(style.Gap(2)).Children(func() {
				for _, q := range a.stream.Qualities {
					popupChoice(q.Name, "", q.ID == a.stream.QualityID).OnClick(func() {
						defer redraw()
						a.qualityOpen = false
						a.resolveRoom(a.stream.Room.Platform, a.stream.Room.ID, q.ID, roomOpenOptions{rememberQuality: true}, a.stream.SourceID)
					})
				}
			})
		})
		if a.stream.Room.Platform == platforms.Douyu && !strings.HasPrefix(a.accountStatus[platforms.Douyu], "已保存") {
			ui.Text("部分高码率档位由平台按账号权限提供；未登录斗鱼时可能自动降档。").Style(style.FontSize(10.5), style.TextColor(p.muted), style.MaxLines(3), style.Padding(8, 9))
		}
	})
}

func (a *app) sourceSelector() {
	c := ui.Current()
	label := "线路"
	if a.stream != nil {
		for _, s := range a.stream.Sources {
			if s.ID == a.stream.SourceID {
				label = s.Name
				break
			}
		}
	}
	anchor := a.mediaTextButton(label, "切换播放线路")
	anchor.Disabled(a.stream == nil || a.busy)
	anchor.OnClick(func() {
		defer redraw()
		a.sourceOpen = !a.sourceOpen
		a.qualityOpen = false
	})
	a.mediaPopover(anchor, &a.sourceOpen, 224, func() {
		p := colors(c.Theme())
		ui.Text("播放线路").Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.muted), style.Padding(8, 9))
		if a.stream == nil {
			return
		}
		ui.ScrollView().Style(style.MaxHeight(280)).Children(func() {
			ui.Column().Style(style.Gap(2)).Children(func() {
				for _, s := range a.stream.Sources {
					popupChoice(s.Name, strings.ToUpper(s.Format), s.ID == a.stream.SourceID).OnClick(func() {
						defer redraw()
						a.sourceOpen = false
						a.changeSource(s.ID)
					})
				}
			})
		})
	})
}

func (a *app) changeSource(id string) {
	if a.stream == nil || a.busy || a.stream.SourceID == id {
		return
	}
	// 重新取流会刷新短期令牌，同时维持当前实际清晰度。
	a.resolve(a.stream.Room.Platform, a.stream.Room.ID, a.stream.QualityID, id)
}

func (a *app) setFit(mode string) {
	a.fitMode = mode
	a.doPlayer(func(p *player.Player) error {
		aspect, panscan := "yes", "0"
		if mode == "拉伸" {
			aspect = "no"
		}
		if mode == "填满" {
			panscan = "1"
		}
		if err := p.Command("set", "keepaspect", aspect); err != nil {
			return err
		}
		return p.Command("set", "panscan", panscan)
	}, func(err error) {
		if err != nil {
			a.toast = err.Error()
		}
	})
}

func (a *app) togglePause() {
	a.setPlaybackPaused(!a.stats.Paused, nil)
}

func (a *app) setPlaybackPaused(paused bool, recoverPlayback func()) {
	if !a.shown || a.player == nil {
		return
	}
	if paused {
		a.stopRecording()
	}
	a.pausedOnLeave = false
	a.revealControls()
	a.stats.Paused = paused
	a.updateSystemPlayback()
	value := "no"
	if a.stats.Paused {
		value = "yes"
	}
	generation := a.generation
	var next player.Stats
	a.doPlayerCritical(func(p *player.Player) error {
		if err := p.Command("set", "pause", value); err != nil {
			return err
		}
		next = p.Stats()
		return nil
	}, func(err error) {
		if a.generation != generation {
			return
		}
		if err != nil {
			a.toast = err.Error()
			if recoverPlayback != nil {
				recoverPlayback()
			}
			return
		}
		a.acceptStats(next)
	})
}
func (a *app) toggleMute() {
	if a.player == nil {
		return
	}
	a.revealControls()
	if a.volume == 0 && !a.stats.Muted {
		a.volume = 60
		a.setVolume()
		return
	}
	a.stats.Muted = !a.stats.Muted
	if !a.stats.Muted {
		a.claimAudio()
	}
	value := "no"
	if a.stats.Muted {
		value = "yes"
	}
	a.command("set", "mute", value)
}
func (a *app) reloadStream() {
	if a.busy {
		return
	}
	a.reconnectAttempts = 0
	if a.stream == nil {
		if a.targetRoom.ID != "" {
			a.resolve(a.targetRoom.Platform, a.targetRoom.ID, -1)
		}
		return
	}
	a.resolve(a.stream.Room.Platform, a.stream.Room.ID, a.stream.QualityID, a.stream.SourceID)
}

func (a *app) reloadStreamInPlace() {
	if a.stream != nil {
		r := a.stream
		a.reconnectAttempts = 0
		a.resolveRoom(r.Room.Platform, r.Room.ID, r.QualityID, roomOpenOptions{keepBrowsing: true}, r.SourceID)
	}
}
