//go:build darwin || windows

package app

import (
	"context"
	"log"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/library"
	"live-mygo/internal/platforms"
	"live-mygo/internal/player"
)

const monitorMaxRooms = 9

func playbackYesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func (a *app) monitorState() library.MonitorState {
	if a.library != nil && a.library.Monitor != nil {
		return *a.library.Monitor
	}
	return library.MonitorState{}
}

func (a *app) monitorRooms() []platforms.Room {
	var rooms []platforms.Room
	seen := make(map[string]bool)
	for _, room := range a.monitorState().Rooms {
		if room.Platform == "" || room.ID == "" || seen[roomKey(room)] {
			continue
		}
		rooms = append(rooms, room)
		seen[roomKey(room)] = true
		if len(rooms) == monitorMaxRooms {
			break
		}
	}
	return rooms
}

func (a *app) saveMonitor(state library.MonitorState) bool {
	a.cancelMonitorSave()
	if a.library == nil || a.library.SetMonitor(state) != nil {
		a.toast = "未能保存监控室"
		return false
	}
	return true
}

func (a *app) cancelMonitorSave() {
	if a.monitorSaveTimer != nil {
		a.monitorSaveTimer.Stop()
		a.monitorSaveTimer = nil
	}
}

// 音量拖动时只改内存，停下后合并写盘。
func (a *app) previewMonitor(state library.MonitorState) {
	if a.library == nil {
		return
	}
	a.library.Monitor = &state
	a.cancelMonitorSave()
	if a.win == nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(300*time.Millisecond, func() {
		a.win.Update(func() {
			defer a.refreshUI()
			if a.monitorSaveTimer == timer && a.library.Monitor != nil {
				a.saveMonitor(*a.library.Monitor)
			}
		})
	})
	a.monitorSaveTimer = timer
}

func (a *app) flushMonitor() {
	if a.monitorSaveTimer != nil && a.library != nil && a.library.Monitor != nil {
		a.saveMonitor(*a.library.Monitor)
	}
}

func (a *app) addMonitorRoom(room platforms.Room) {
	p, id, err := platforms.ParseRoom(room.Platform, room.ID)
	if err != nil || p == platforms.FLive && !a.raceMenuUnlocked() {
		a.toast = "无法添加这个直播间"
		return
	}
	room.Platform, room.ID = p, id
	rooms := a.monitorRooms()
	if slices.ContainsFunc(rooms, func(existing platforms.Room) bool { return roomKey(existing) == roomKey(room) }) {
		a.toast = "该直播间已在监控室"
		return
	}
	if len(rooms) >= monitorMaxRooms {
		a.toast = "监控室最多添加 9 路直播"
		return
	}
	next := a.monitorState()
	next.Rooms = append(rooms, room)
	if a.saveMonitor(next) {
		a.monitorSelected = roomKey(room)
		a.toast = "已加入监控室"
		if a.page == "monitor" {
			a.syncMonitorPlayback()
		}
		a.invalidateMonitor()
	}
}

func (a *app) removeMonitorRoom(key string) {
	next := a.monitorState()
	next.Rooms = slices.DeleteFunc(a.monitorRooms(), func(room platforms.Room) bool { return roomKey(room) == key })
	next.Audible = maps.Clone(next.Audible)
	delete(next.Audible, key)
	next.Layout = maps.Clone(next.Layout)
	delete(next.Layout, key)
	next.Settings = maps.Clone(next.Settings)
	delete(next.Settings, key)
	if a.saveMonitor(next) {
		if a.monitorDrag.key == key {
			a.monitorDrag = monitorDrag{}
		}
		if a.monitorVolumeRoom == key {
			a.monitorVolumeRoom = ""
		}
		if viewer := a.monitorViewer(key); viewer != nil {
			a.retireMonitorViewer(viewer)
		}
		a.invalidateMonitor()
	}
}

func (a *app) monitorAudioEnabled(key string) bool {
	return a.monitorState().Audible[key]
}

func (a *app) toggleMonitorAudio(key string) {
	next := a.monitorState()
	next.Audible = maps.Clone(next.Audible)
	if next.Audible == nil {
		next.Audible = make(map[string]bool)
	}
	enabled := !next.Audible[key]
	if enabled {
		next.Audible[key] = true
	} else {
		delete(next.Audible, key)
	}
	if a.saveMonitor(next) {
		a.monitorSelected = key
		if viewer := a.monitorViewer(key); viewer != nil {
			viewer.stats.Muted = !enabled
			viewer.command("set", "mute", playbackYesNo(!enabled))
		}
	}
}

func (a *app) soloMonitorAudio(key string) {
	next := a.monitorState()
	next.Audible = map[string]bool{key: true}
	if a.saveMonitor(next) {
		a.monitorSelected = key
		for _, viewer := range a.monitorViewers {
			muted := viewer.monitorKey != key
			viewer.stats.Muted = muted
			viewer.command("set", "mute", playbackYesNo(muted))
		}
	}
}

func (a *app) muteAllMonitorAudio() {
	next := a.monitorState()
	if len(next.Audible) == 0 {
		return
	}
	next.Audible = nil
	if a.saveMonitor(next) {
		for _, viewer := range a.monitorViewers {
			viewer.stats.Muted = true
			viewer.command("set", "mute", "yes")
		}
	}
}

func (a *app) monitorVolume(key string) float64 {
	if value := a.monitorState().Settings[key].Volume; value != nil {
		return max(0, min(100, *value))
	}
	if a.volume > 0 {
		return a.volume
	}
	return 60
}

func (a *app) saveMonitorRoomSettings(key string, settings library.MonitorRoomSettings) bool {
	next := a.monitorState()
	next.Settings = maps.Clone(next.Settings)
	if next.Settings == nil {
		next.Settings = make(map[string]library.MonitorRoomSettings)
	}
	next.Settings[key] = settings
	return a.saveMonitor(next)
}

func (a *app) setMonitorVolume(key string, volume float64) {
	next := a.monitorState()
	settings := next.Settings[key]
	settings.Volume = &volume
	next.Settings = maps.Clone(next.Settings)
	if next.Settings == nil {
		next.Settings = make(map[string]library.MonitorRoomSettings)
	}
	next.Settings[key] = settings
	a.previewMonitor(next)
	if viewer := a.monitorViewer(key); viewer != nil {
		viewer.volume = volume
		viewer.command("set", "volume", strconv.FormatFloat(volume, 'f', 0, 64))
	}
}

func (a *app) toggleMonitorDanmaku(key string) {
	settings := a.monitorState().Settings[key]
	settings.Danmaku = !settings.Danmaku
	if !a.saveMonitorRoomSettings(key, settings) {
		return
	}
	a.monitorSelected = key
	if viewer := a.monitorViewer(key); viewer != nil {
		if settings.Danmaku && viewer.shown {
			viewer.startChat(false)
		} else if !settings.Danmaku {
			viewer.resetChat("")
		}
	}
}

func (a *app) invalidateMonitor() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *app) monitorViewer(key string) *app {
	for _, viewer := range a.monitorViewers {
		if viewer.monitorKey == key && !viewer.closing {
			return viewer
		}
	}
	return nil
}

// 监控室各路只在进入、离开或增删房间时同步，不在每帧对齐。
func (a *app) syncMonitorPlayback() {
	if a.win == nil || a.closing {
		return
	}
	if a.page != "monitor" {
		a.monitorDrag = monitorDrag{}
		a.monitorVolumeRoom = ""
		a.flushMonitor()
		for _, viewer := range a.monitorViewers {
			a.retireMonitorViewer(viewer)
		}
		return
	}
	rooms := a.monitorRooms()
	for _, viewer := range a.monitorViewers {
		if !slices.ContainsFunc(rooms, func(room platforms.Room) bool { return roomKey(room) == viewer.monitorKey }) {
			a.retireMonitorViewer(viewer)
		}
	}
	for _, room := range rooms {
		if len(a.monitorViewers) >= monitorMaxRooms {
			break
		}
		if !slices.ContainsFunc(a.monitorViewers, func(viewer *app) bool { return viewer.monitorKey == roomKey(room) }) {
			a.startMonitorViewer(room)
		}
	}
}

// 主画面和副画面在监控室里看不到，暂停而不是只静音，避免后台继续拉流解码。
func (a *app) pauseForMonitor() {
	for _, viewer := range []*app{a, a.sideViewer} {
		if viewer != nil && !viewer.closing && viewer.shown && !viewer.stats.Paused {
			viewer.setPlaybackPaused(true, nil)
			viewer.pausedOnLeave = true
		}
	}
}

func (a *app) startMonitorViewer(room platforms.Room) {
	child := a.newRoomViewer(room)
	child.monitorKey, child.embedded, child.win = roomKey(room), true, a.win
	child.volume = a.monitorVolume(child.monitorKey)
	child.status = "正在初始化播放器"
	a.monitorViewers = append(a.monitorViewers, child)
	surface, err := player.NewMonitorSurface(a.win.NativeHandle())
	if err != nil {
		child.status = err.Error()
		return
	}
	child.surface = surface
	child.bindVideoFrames()
	child.playerDone = make(chan struct{})
	go child.runPlayer(surface)
}

func (a *app) retireMonitorViewer(viewer *app) {
	if viewer.closing {
		return
	}
	if viewer.player != nil {
		viewer.surface.Show(false)
	}
	viewer.quit()
}

func (a *app) removeMonitorViewer(viewer *app) {
	a.monitorViewers = slices.DeleteFunc(a.monitorViewers, func(child *app) bool { return child == viewer })
	if !a.closing {
		if a.page == "monitor" {
			a.syncMonitorPlayback()
		}
		a.invalidateMonitor()
	}
}

func (a *app) closeMonitor() {
	page := a.monitorReturnPage
	if page == "player" && a.stream == nil && a.targetRoom.ID == "" || page == "" || page == "monitor" {
		page = "home"
	}
	a.openPage(page)
}

// 从监控室打开一路：直接用这一路已解析的播放地址，不再重新解析房间；
// 其余各路随离开监控室释放，返回监控室时重新连接。
func (a *app) openMonitorRoom(room platforms.Room, frame ui.Rect) {
	c := ui.Current()
	if !a.cardOpenAt.IsZero() {
		return
	}
	if a.player == nil {
		a.toast = "播放器正在初始化"
		return
	}
	if a.monitorReturnPage == "player" {
		a.monitorReturnPage = a.returnPage
	}
	viewer := a.monitorViewer(roomKey(room))
	if viewer == nil || viewer.stream == nil || !viewer.shown {
		a.playRoomHere(room)
		return
	}
	stream := *viewer.stream
	bitmap := viewer.videoBitmap
	a.returnPage = "monitor"
	a.adoptStream(room, &stream)
	if bitmap != nil && !c.Preferences().ReduceMotion {
		// 从格子的位置展开到播放页，展开期间先显示格子里的最后一帧。
		a.returnFrame = bitmap
		a.openFromCard(frame)
	} else {
		a.enterPlayerFromCard(false)
	}
}

// adoptStream 用已取得的播放地址加载主播放器，沿用 resolveRoom 的成功路径但跳过网络解析。
func (a *app) adoptStream(room platforms.Room, s *platforms.Stream) {
	a.closeMediaFoundationPreview()
	if a.reconnectTimer != nil {
		a.reconnectTimer.Stop()
		a.reconnectTimer = nil
	}
	a.stopRecording()
	a.rememberHomeCatalog()
	a.focusMode = true
	if a.shown {
		a.command("stop")
	}
	a.reconnectAttempts = 0
	a.pausedOnLeave = false
	a.resetChat("等待直播间连接")
	a.clearFlyingChat()
	a.shown = false
	a.firstFrameMS = 0
	if s.Room.Anchor == "" {
		s.Room.Anchor = room.Anchor
	}
	if s.Room.Cover == "" {
		s.Room.Cover = room.Cover
	}
	a.selectTargetRoom(s.Room)
	if a.resolveCancel != nil {
		a.resolveCancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.resolveCancel = cancel
	a.generation++
	gen := a.generation
	a.busy = true
	a.stream = s
	a.title = s.Room.Title
	a.status = "正在连接直播流"
	if a.surface != nil {
		a.renderedAtStart = a.surface.Metrics().RenderedFrames
	}
	audioOnly := a.audioOnly()
	a.doPlayerCritical(func(p *player.Player) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		mode := "auto"
		if audioOnly {
			mode = "no"
		}
		if err := p.Command("set", "vid", mode); err != nil {
			return err
		}
		return p.Load(s.URL, s.Headers)
	}, func(err error) {
		if gen != a.generation {
			return
		}
		a.busy = false
		if err != nil {
			// 格子里的地址已经失效时退回正常解析。
			a.resolveRoom(room.Platform, room.ID, -1, roomOpenOptions{keepBrowsing: true})
			return
		}
		if a.library != nil {
			if err := a.library.WatchSession(s.Room, s.QualityID, s.SourceID); err != nil {
				log.Print("保存观看历史失败：", err)
			}
		}
		a.qualityLabel = ""
		for _, q := range s.Qualities {
			if q.ID == s.QualityID {
				a.qualityLabel = q.Name
			}
		}
		a.shown = true
		a.stats = player.Stats{Muted: a.stats.Muted}
		a.publishMediaInfo()
		a.revealControls()
		a.playStarted = time.Now()
		a.decodedMS = 0
		a.startChat(false)
	})
}

const monitorToolbarHeight = watchHeaderHeight

func (a *app) toggleMonitorImmersive(now time.Time) {
	if a.page != "monitor" || !a.cardOpenAt.IsZero() || a.monitorDrag.key != "" {
		return
	}
	next := a.monitorState()
	next.Immersive = !next.Immersive
	if a.saveMonitor(next) {
		a.monitorControlsUntil = now.Add(watchControlsTimeout)
		a.invalidateMonitor()
	}
}

func (a *app) monitorLayer() {
	// 返回时保留同一层，退出动效才能覆盖已经恢复的浏览页。
	c := ui.Current()
	ui.Box().Key("monitor-layer").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip)).PassThrough(true).Children(func() {
		ui.Show(func() bool { a.mainView.revision.Get(); return a.page == "monitor" }, func() {
			width, _ := viewSize(c)
			transition := motionTransition{Duration: 260 * time.Millisecond, Ease: ui.EaseInOut}
			if a.cardOpenAt.IsZero() {
				transition.Exit = &motionPose{X: width, Opacity: 1}
			}
			page := ui.Box().Key("monitor-page").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).Style(transition.attributes())
			page.Children(func() {
				ui.DynamicOn(func() struct {
					rev  uint64
					size ui.Size
				} {
					return struct {
						rev  uint64
						size ui.Size
					}{a.mainView.revision.Get(), c.Size().Get()}
				}, func(_ struct {
					rev  uint64
					size ui.Size
				}) {
					state := a.monitorState()
					if state.Immersive {
						page.OnPointerMove(func(x, y float32) {
							expired := !c.Now().Before(a.monitorControlsUntil)
							a.monitorControlsUntil = c.Now().Add(watchControlsTimeout)
							if expired && !a.monitorBarHeld {
								redraw()
							}
						})
					}
					a.monitorView(page, state)
				})
			})
		})
	})
}

func (a *app) monitorView(page ui.Element, state library.MonitorState) {
	c := ui.Current()
	rooms := a.monitorRooms()
	width, height := viewSize(c)
	target := float32(0)
	if state.Immersive {
		target = 1
	}
	progress := animatedValue("immersive-layout", target, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseInOut})
	fullScreen := a.win != nil && a.win.IsFullScreen()
	a.syncWatchWindowButtons(!fullScreen && (state.Immersive || progress > .005))
	top := monitorToolbarHeight * (1 - progress)
	canvas := ui.Rect{Y: top, W: max(1, width), H: max(1, height-top)}
	selected := slices.IndexFunc(rooms, func(room platforms.Room) bool { return roomKey(room) == a.monitorSelected })
	if selected < 0 && len(rooms) > 0 {
		selected = len(rooms) - 1
		a.monitorSelected = roomKey(rooms[selected])
	}
	frames := monitorFrames(canvas, rooms, state, a.monitorSelected)
	if a.surface != nil && a.cardOpenAt.IsZero() {
		a.surface.Show(false)
	}
	background := style.Hex("#111114")
	if len(rooms) == 0 {
		background = colors(c.Theme()).bg
	}
	ui.Box().Key("monitor-canvas").Style(style.Position(style.Absolute), style.Top(canvas.Y), style.Bottom(0), style.Left(0), style.Right(0), style.Background(background), style.Overflow(style.Clip)).Children(func() {
		if len(rooms) == 0 {
			emptyStateAction(iconMonitor, "监控室", "从关注中添加直播间，或将链接拖到这里。", "添加直播间", a.openQuickSearch)
			return
		}
		drawRoom := func(room platforms.Room) {
			key := roomKey(room)
			frame := frames[key]
			if a.monitorDrag.key == key {
				frame = a.monitorDrag.frame
			}
			a.monitorTile(room, frame, canvas, state.Immersive)
		}
		for i, room := range rooms {
			if i != selected {
				drawRoom(room)
			}
		}
		drawRoom(rooms[selected])
	})
	a.monitorToolbar(len(rooms), state, progress, fullScreen)
}

// 顶栏只放影响整个监控室的操作；每一路的声音、弹幕和音量在各自画面上调整。
func (a *app) monitorToolbar(roomCount int, state library.MonitorState, progress float32, fullScreen bool) {
	c := ui.Current()
	p := colors(c.Theme())
	dark := colors(ui.DarkTheme())
	background := p.sidebar.Mix(watchControlsBackground, progress)
	p.text = p.text.Mix(dark.text, progress)
	p.muted = p.muted.Mix(dark.muted, progress)
	p.hover = p.hover.Mix(dark.hover, progress)
	p.selected = p.selected.Mix(dark.selected, progress)
	left := titlebarLeft()
	if fullScreen {
		left = 12
	}
	inset := 12 * progress
	bar := ui.Row().Key("monitor-toolbar").Style(style.Position(style.Absolute), style.Top(transportBottom*progress), style.Left(inset), style.Right(inset), style.Height(monitorToolbarHeight-6*progress), style.Padding(0, max(12+6*progress, titlebarRight(12)-inset), 0, left+(18-left)*progress), style.Gap(8), style.Align(style.Center), style.Radius(15*progress), style.Background(background), style.BorderWidth(progress), style.BorderColor(watchControlsBorder)).
		DragWindow().Label("监控室工具栏")
	bar.OnHover(func(over bool) {
		a.monitorBarHeld = over
		if !over && state.Immersive {
			a.monitorControlsUntil = c.Now().Add(watchControlsTimeout)
			c.After(watchControlsTimeout, a.refreshUI)
		}
	})
	var target float32
	if !state.Immersive || roomCount == 0 || a.monitorBarHeld || a.quick.open || c.Now().Before(a.monitorControlsUntil) {
		target = 1
	}
	opacity := target
	keepVisible := func(button ui.Element) ui.Element {
		if state.Immersive && button.FocusVisible() {
			a.monitorControlsUntil = c.Now().Add(watchControlsTimeout)
		}
		return button
	}
	bar.Style(ui.LiveOpacity(opacity)).Hidden(opacity < .005).Children(func() {
		backLabel := "退出监控室 · Esc"
		if state.Immersive || fullScreen {
			backLabel = "退出监控室"
		}
		keepVisible(paletteIconButton(p, iconBack, backLabel)).OnClick(func() {
			defer redraw()
			a.closeMonitor()
		})
		ui.Text("监控室").Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text), style.NoShrink(true))
		if roomCount > 0 {
			ui.Text(strconv.Itoa(roomCount)+" / "+strconv.Itoa(monitorMaxRooms)).Style(style.FontSize(11), style.TextColor(p.muted), style.NoShrink(true))
		}
		ui.Box().Style(style.Grow(1))
		label := monitorArrangementLabel(state.Arrange)
		if len(state.Layout) != 0 {
			label = "自由布局"
		}
		arrange := keepVisible(ui.ButtonBase().Key("monitor-arrange").Style(style.Height(30), style.Padding(0, 9, 0, 9), style.Gap(6), style.Align(style.Center), style.Radius(7)).
			Label("监控室布局").Tooltip("选择固定排列；拖动画面可自由摆放").Disabled(roomCount == 0))
		buttonFeedback(arrange, p)
		arrange.Children(func() {
			ui.Icon(iconMonitor).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(p.muted))
			ui.Text(label).Style(style.SingleLine(true), style.FontSize(11.5), style.TextColor(p.text))
			ui.Icon(iconChevronDown).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(p.muted))
		})
		arrange.Menu(func(m *ui.Menu) {
			if len(state.Layout) != 0 {
				m.Item("自由布局").Radio(true)
				m.Separator()
			}
			for _, item := range monitorArrangements {
				m.Item(item.label).Radio(len(state.Layout) == 0 && state.Arrange == item.id).OnClick(func() {
					defer redraw()
					a.setMonitorArrangement(item.id)
				})
			}
		})
		add := keepVisible(ui.ButtonBase().Key("monitor-add").Style(style.Height(30), style.Padding(0, 13, 0, 13), style.Align(style.Center), style.Justify(style.Center), style.Radius(7), style.BorderWidth(1), style.BorderColor(c.Theme().Border.Mix(watchControlsBorder, progress))).Label("添加直播间").Disabled(roomCount >= monitorMaxRooms))
		buttonFeedback(add, p)
		add.Children(func() {
			ui.Text("添加直播间").Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(500), style.TextColor(p.text))
		})
		add.OnClick(func() {
			defer redraw()
			a.openQuickSearch()
		})
		if len(state.Audible) > 0 {
			keepVisible(paletteIconButton(p, iconMuted, "全部静音")).OnClick(func() {
				defer redraw()
				a.muteAllMonitorAudio()
			})
		}
		keepVisible(paletteIconButton(p, iconImmersive, "沉浸式观看 · T", state.Immersive).Role(ui.RoleToggleButton).Checked(state.Immersive)).OnClick(func() {
			defer redraw()
			a.toggleMonitorImmersive(c.Now())
		})
		icon, label := iconFullscreen, "全屏显示监控室"
		if fullScreen {
			icon, label = iconExitFullscreen, "退出全屏"
		}
		keepVisible(paletteIconButton(p, icon, label).Disabled(a.win == nil)).OnClick(func() {
			defer redraw()
			a.win.ToggleFullScreen()
		})
	})
	if remaining := a.monitorControlsUntil.Sub(c.Now()); state.Immersive && !a.monitorBarHeld && remaining > 0 {
		schedule(c, remaining)
	}
}

func (a *app) monitorTile(room platforms.Room, frame, canvas ui.Rect, immersive bool) {
	c := ui.Current()
	key := roomKey(room)
	viewer := a.monitorViewer(key)
	ready := viewer != nil && !viewer.waitingForVideo()
	name := a.displayRoomName(room)
	if ready && viewer.targetRoom.Anchor != "" {
		name = a.displayRoomName(viewer.targetRoom)
	}
	selected := key == a.monitorSelected
	tile := ui.Box().Key("monitor:"+key).Style(style.Position(style.Absolute), style.Left(frame.X-canvas.X), style.Top(frame.Y-canvas.Y), style.Width(frame.W), style.Height(frame.H), style.Overflow(style.Clip), style.Background(style.Hex("#0b0b0e"))).Label("监控画面 " + a.displayRoomName(room))
	hovered := ui.NewSignal(false)
	tile.OnHover(hovered.Set)
	tile.OnClick(func() {

		defer redraw()
		a.monitorSelected = key
	})
	doubleClick(tile, func() {
		a.openMonitorRoom(room, frame)
	})
	tile.ContextMenu(func(m *ui.Menu) {
		label := "开启此路声音"
		if a.monitorAudioEnabled(key) {
			label = "关闭此路声音"
		}
		m.Item(label).OnClick(func() {
			defer redraw()
			a.toggleMonitorAudio(key)
		})
		m.Item("仅听此路声音").OnClick(func() {
			defer redraw()
			a.soloMonitorAudio(key)
		})
		a.monitorRoomMenu(m, room, viewer, frame)
	})
	tile.Children(func() {
		if viewer != nil {
			viewer.takeVideoFrame()
			if ready && viewer.videoBitmap != nil {
				ui.Image(viewer.videoBitmap).Fit(ui.Contain).Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).PassThrough(true)
				viewer.barrageView(frame.W, frame.H)
			}
		}
		if !ready {
			status := "正在连接直播间"
			if viewer != nil && viewer.status != "" {
				status = viewer.status
			}
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(12), style.Gap(7)).Children(func() {
				ui.Text(name).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.RGB(255, 255, 255)), style.SingleLine(true))
				ui.Text(status).Style(style.FontSize(11), style.TextColor(style.RGBA(255, 255, 255, .72)), style.MaxLines(2))
			})
		}
		audible := a.monitorAudioEnabled(key)
		if audible {
			// 出声的画面常驻标签，不用悬停也能看出哪几路在响以及对应主播。
			ui.Row().Key("audible").Style(style.Position(style.Absolute), style.Top(8), style.Left(8), style.Height(24), style.Padding(0, 8, 0, 8), style.Gap(5), style.Radius(12), style.Align(style.Center), style.Background(style.RGBA(15, 15, 18, .72))).Label(name + " 正在出声").Children(func() {
				ui.Icon(iconVolume).Style(style.Width(12), style.Height(12), style.TextColor(style.RGB(255, 255, 255)))
				if !immersive && frame.W >= 220 {
					ui.Text(name).Style(style.SingleLine(true), style.MaxWidth(min(132, frame.W-64)), style.FontSize(10.5), style.FontWeight(500), style.TextColor(style.RGBA(255, 255, 255, .92)))
				}
			})
		} else if !immersive && ready && frame.W >= 220 {
			ui.Row().Key("badge").Style(style.Position(style.Absolute), style.Top(8), style.Left(8), style.Height(22), style.Padding(0, 8, 0, 8), style.Radius(11), style.Align(style.Center), style.Background(style.RGBA(15, 15, 18, .54))).PassThrough(true).Role(ui.RoleNone).Children(func() {
				ui.Text(name).Style(style.SingleLine(true), style.MaxWidth(min(132, frame.W-48)), style.FontSize(10.5), style.FontWeight(500), style.TextColor(style.RGBA(255, 255, 255, .78)))
			})
		}
		a.monitorTileControls(room, viewer, name, frame, canvas, func() bool {
			return !ready || a.monitorDrag.key == key || a.monitorVolumeRoom == key || hovered.Get() && (!immersive || c.Now().Before(a.monitorControlsUntil))
		}, immersive)
		if selected {
			ink := colors(c.Theme()).accent
			ui.Box().Key("selected").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).PassThrough(true).Role(ui.RoleNone).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Border(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, ink, 2, 0)
			})
		} else {
			ui.Box().Key("divider").Style(style.Position(style.Absolute), style.Width(style.Fill), style.Height(style.Fill)).PassThrough(true).Role(ui.RoleNone).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Border(ui.Rect{X: r.X + .25, Y: r.Y + .25, W: r.W - .5, H: r.H - .5}, style.RGBA(255, 255, 255, .09), .5, 0)
			})
		}
	})
	if viewer != nil && viewer.player != nil && !viewer.closing {
		_, height := viewSize(c)
		if !viewer.surface.SetBounds(float64(frame.X), float64(frame.Y), float64(frame.W), float64(frame.H), float64(height)) {
			schedule(c, 12*time.Millisecond)
		}
		viewer.setSurfaceShown(viewer.surfaceShouldShow())
	}
}

func (a *app) monitorTileControls(room platforms.Room, viewer *app, name string, frame, canvas ui.Rect, shown func() bool, immersive bool) {
	c := ui.Current()
	key := roomKey(room)
	ink := style.RGBA(255, 255, 255, .84)
	bar := ui.Row().Key("monitor-controls").Style(style.Position(style.Absolute), style.Left(6), style.Right(6), style.Bottom(6), style.Height(32), style.Padding(0, 4, 0, 4), style.Gap(2), style.Align(style.Center), style.Radius(8), style.Background(watchControlsBackground))
	bar.OnPointerMove(func(x, y float32) { a.monitorControlsUntil = c.Now().Add(watchControlsTimeout) })
	bar.Hidden(func() bool { return !shown() }).Children(func() {
		move := ui.Row().Key("move").Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(0, 5, 0, 5), style.Gap(4), style.Align(style.Center), style.Cursor(style.CursorMove)).Label("移动 " + a.displayRoomName(room)).Tooltip("拖动移动画面")
		a.dragMonitorTile(move, key, frame, canvas, false)
		move.Children(func() {
			ui.Icon(iconGrip).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(style.RGBA(255, 255, 255, .48))).PassThrough(true)
			ui.Text(name).Style(style.SingleLine(true), style.FontSize(11), style.FontWeight(550), style.TextColor(ink)).PassThrough(true)
		})
		playIcon, playLabel := iconPause, "暂停此路"
		if viewer != nil && viewer.stats.Paused {
			playIcon, playLabel = iconPlay, "继续此路"
		}
		a.mediaButton(playIcon, playLabel).Style(style.Width(26), style.Height(26)).Disabled(viewer == nil || !viewer.shown).OnClick(func() {
			defer redraw()
			a.monitorSelected = key
			viewer.togglePause()
		})
		audible := a.monitorAudioEnabled(key)
		soundIcon, soundLabel := iconMuted, "开启此路声音"
		if audible {
			soundIcon, soundLabel = iconVolume, "关闭此路声音"
		}
		a.mediaButton(soundIcon, soundLabel+" · "+name, audible).Style(style.Width(26), style.Height(26)).OnClick(func() {
			defer redraw()
			a.toggleMonitorAudio(key)
		})
		if audible && frame.W >= 360 {
			a.monitorVolumeSlider(key, name, 64)
		}
		danmaku := a.monitorState().Settings[key].Danmaku
		danmakuIcon, danmakuLabel := iconDanmakuOff, "开启此路弹幕"
		if danmaku {
			danmakuIcon, danmakuLabel = iconDanmaku, "关闭此路弹幕"
		}
		danmakuButton := a.mediaButton(danmakuIcon, danmakuLabel+" · "+name, danmaku).
			Style(style.Width(26), style.Height(26)).Disabled(room.Platform == platforms.FLive)
		if danmaku && viewer != nil && viewer.chatStatus != "" {
			danmakuButton.Tooltip(danmakuLabel + " · " + viewer.chatStatus)
		}
		danmakuButton.OnClick(func() {
			defer redraw()
			a.toggleMonitorDanmaku(key)
		})
		more := a.mediaButton(iconMore, "直播间操作 · "+name).Style(style.Width(26), style.Height(26))
		more.Menu(func(m *ui.Menu) {
			a.monitorRoomMenu(m, room, viewer, frame)
		})
		if a.monitorVolumeRoom == key {
			open := true
			a.mediaPopover(more, &open, 190, func() {
				ui.Text(name).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true))
				a.monitorVolumeSlider(key, name, 162)
			})
			if !open {
				a.monitorVolumeRoom = ""
			}
		}
		resize := ui.Box().Key("resize").Style(style.Width(22), style.Height(26), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorResizeNWSE)).
			Label("缩放 " + a.displayRoomName(room)).Tooltip("拖动调整画面大小")
		a.dragMonitorTile(resize, key, frame, canvas, true)
		resize.Draw(func(p *ui.Painter, r ui.Rect) {
			var path ui.Path
			x, y := r.X+6, r.Y+7
			path.MoveTo(x, y+10).LineTo(x+10, y).MoveTo(x+5, y+10).LineTo(x+10, y+5)
			p.StrokePath(&path, 1, ink)
		})
	})
}

func (a *app) monitorVolumeSlider(key, name string, width float32) {
	volume := a.monitorVolume(key)
	sliderValue(&volume, 0, 100).Style(style.Width(width)).Label("调整 " + name + " 的音量").OnChange(func() {
		a.setMonitorVolume(key, volume)
	})
}

func (a *app) monitorRoomMenu(m *ui.Menu, room platforms.Room, viewer *app, frame ui.Rect) {
	key := roomKey(room)
	m.Item("调整音量").OnClick(func() {
		defer redraw()
		a.monitorVolumeRoom = key
	})
	m.Item("打开直播间").Disabled(a.player == nil).OnClick(func() {
		defer redraw()
		a.openMonitorRoom(room, frame)
	})
	m.Item("重新连接此路").Disabled(viewer == nil || viewer.busy).OnClick(func() {
		defer redraw()
		if viewer.player == nil {
			a.retireMonitorViewer(viewer)
		} else if viewer.stream != nil {
			viewer.reloadStream()
		} else {
			viewer.playRoomHere(room)
		}
	})
	m.Separator()
	m.Item("移出监控室").OnClick(func() {
		defer redraw()
		a.removeMonitorRoom(key)
	})
}
