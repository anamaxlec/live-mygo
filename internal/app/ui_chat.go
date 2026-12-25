//go:build darwin || windows

package app

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/library"
	"live-mygo/internal/platforms"
)

type recentChat struct {
	Text string
	At   time.Time
}

var chatFollowAnimation = ui.Animation{
	Spring: ui.SpringOptions{
		Duration:  320 * time.Millisecond,
		Bounce:    0,
		Precision: 0.2,
	},
}

func chatBatchLimit(queued int) int {
	if queued <= 4 {
		return 1
	}
	return min(64, (queued+5)/6)
}

func (a *app) chatVisible() bool {
	return a.library != nil && a.roomPlaybackPreferences(a.library.Preferences).ChatPanel
}
func (a *app) barrageVisible() bool {
	if a.monitorKey != "" {
		return a.targetRoom.Platform != platforms.FLive && a.parent.monitorState().Settings[a.monitorKey].Danmaku
	}
	if a.parent != nil && a.companion {
		return false
	}
	return a.targetRoom.Platform != platforms.FLive && a.library != nil && a.roomPlaybackPreferences(a.library.Preferences).Danmaku && !a.audioOnly()
}

func (a *app) toggleChat() {
	if a.library != nil {
		visible := !a.chatVisible()
		if a.targetRoom.ID != "" {
			a.roomChatPanel = &visible
			a.rememberRoomPlayback(false)
		} else {
			next := a.library.Preferences
			next.ChatPanel = visible
			a.savePreferences(next)
		}
		a.revealControls()
		a.fitWindowToVideo(false)
	}
}
func (a *app) toggleBarrage() {
	if a.audioOnly() {
		a.toast = "只听声音时不显示画面弹幕"
		return
	}
	if a.targetRoom.Platform == platforms.FLive {
		return
	}
	if a.library != nil {
		visible := !a.roomPlaybackPreferences(a.library.Preferences).Danmaku
		if a.targetRoom.ID != "" {
			a.roomDanmaku = &visible
			a.rememberRoomPlayback(false)
			if !visible {
				a.clearFlyingChat()
			}
		} else {
			next := a.library.Preferences
			next.Danmaku = visible
			a.savePreferences(next)
		}
		a.revealControls()
	}
}

func (a *app) startChat(force bool) {
	if a.monitorKey != "" && !a.barrageVisible() {
		return
	}
	if a.stream == nil {
		return
	}
	room := a.stream.Room
	if room.Platform == platforms.FLive {
		if a.chatCancel != nil {
			a.chatCancel()
			a.chatCancel = nil
		}
		a.chatGeneration++
		a.chatRoomKey = roomKey(room)
		a.chatStatus = ""
		a.clearChat()
		return
	}
	key := string(room.Platform) + ":" + room.ID
	if !force && a.chatRoomKey == key && a.chatCancel != nil && (a.chatStatus == "已连接" || a.chatStatus == "正在连接") {
		return
	}
	if a.chatCancel != nil {
		a.chatCancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.chatCancel = cancel
	a.chatGeneration++
	gen := a.chatGeneration
	if a.chatRoomKey != key {
		a.clearChat()
		a.chatDropped = 0
		a.chatFailureExpanded = false
	}
	a.chatRoomKey = key
	a.chatStatus = "正在连接"
	// 醒目留言独立排队，普通弹幕高峰不会把它们挤出接收队列。
	events, priority := make(chan platforms.ChatMessage, 256), make(chan platforms.ChatMessage, 128)
	var dropped atomic.Uint64
	postStatus := func(status string) {
		a.win.Update(func() {
			defer a.refreshUI()
			if !a.closing && a.chatGeneration == gen {
				a.chatStatus = status
				if strings.Contains(status, "失败") || strings.Contains(status, "断开") {
					a.recordFailure("chat", status)
				}
			}
		})
	}
	go func() {
		defer cancel()
		reconnectChat(ctx, func(connected func()) error {
			return a.client.ListenChat(ctx, room.Platform, room.ID, func(v platforms.ChatMessage) {
				queue := events
				if v.Kind == "superchat" {
					queue = priority
				}
				select {
				case queue <- v:
				default:
					dropped.Add(1)
				}
			}, func(status string) {
				if status == "已连接" {
					connected()
				}
				postStatus(status)
			})
		}, postStatus, chatRetryDelay)
	}()
	go func() {
		const pace = 33 * time.Millisecond
		timer := time.NewTimer(time.Hour)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		defer timer.Stop()
		for {
			var first platforms.ChatMessage
			select {
			case first = <-priority:
			default:
				select {
				case <-ctx.Done():
					return
				case first = <-priority:
				case first = <-events:
				}
			}
			batch := make([]platforms.ChatMessage, 1, 16)
			batch[0] = first
			for len(batch) < 64 {
				select {
				case msg := <-priority:
					batch = append(batch, msg)
				default:
					goto paceNormal
				}
			}
		paceNormal:
			limit := chatBatchLimit(len(events) + 1)
			for len(batch) < limit {
				select {
				case msg := <-events:
					batch = append(batch, msg)
				default:
					goto drained
				}
			}
		drained:
			lost := dropped.Swap(0)
			a.win.Update(func() { a.acceptChatMessages(gen, room.Platform, batch, lost) })
			timer.Reset(pace)
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
	}()
}

// 先作废旧连接的回调，再取消网络订阅；解析新房间失败也不会混入旧消息。
func (a *app) resetChat(status string) {
	a.chatGeneration++
	if a.chatCancel != nil {
		a.chatCancel()
		a.chatCancel = nil
	}
	a.chatRoomKey = ""
	a.chatStatus = status
	a.chatDropped = 0
	a.clearChat()
}

func (a *app) acceptChatMessages(gen int, platform platforms.Platform, batch []platforms.ChatMessage, dropped uint64) {
	if a.closing || gen != a.chatGeneration {
		return
	}
	a.chatDropped += dropped
	accepted := make([]platforms.ChatMessage, 0, len(batch))
	for _, msg := range batch {
		if a.library != nil && a.chatFilter.Get(a.library.Preferences).Blocks(platform, msg) {
			continue
		}
		duplicate := false
		var key string
		if msg.Kind != "superchat" && a.library != nil && a.library.Preferences.FilterDuplicates {
			key = strings.ToLower(strings.Join(strings.Fields(msg.Text), " "))
			for _, last := range a.chatRecent {
				if key == last.Text && time.Since(last.At) < 10*time.Second {
					duplicate = true
					break
				}
			}
		}
		if duplicate {
			continue
		}
		if msg.Kind != "superchat" {
			a.chatRecent = append(a.chatRecent, recentChat{Text: key, At: time.Now()})
			if len(a.chatRecent) > 50 {
				a.chatRecent = a.chatRecent[len(a.chatRecent)-50:]
			}
		}
		a.chatNext++
		msg.ID = a.chatNext
		msg.Received = time.Now()
		accepted = append(accepted, msg)
	}
	if len(accepted) > 0 {
		a.chatMessages = retainChat(a.chatMessages, accepted)
	}
	a.queueCaptions(accepted)
	if len(accepted) > 0 {
		a.refreshMessages()
	}
}
func (a *app) refreshMessages() {
	for _, sig := range []*ui.Signal[uint64]{a.chatRevision, a.captionRevision} {
		if sig != nil {
			sig.Set(sig.Peek() + 1)
		}
	}
}

// 普通消息与醒目留言分别保留 500 / 100 条，并保持抵达顺序与滚动锚点。
func retainChat(previous, batch []platforms.ChatMessage) []platforms.ChatMessage {
	all := make([]platforms.ChatMessage, 0, len(previous)+len(batch))
	all = append(all, previous...)
	all = append(all, batch...)
	normal, special, drop := 0, 0, 0
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Kind == "superchat" {
			special++
			if special > 100 {
				drop++
				continue
			}
		} else {
			normal++
			if normal > 500 {
				drop++
				continue
			}
		}
	}
	if drop == 0 {
		return all
	}
	kept := make([]platforms.ChatMessage, len(all)-drop)
	j := len(kept) - 1
	normal, special = 0, 0
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Kind == "superchat" {
			special++
			if special > 100 {
				continue
			}
		} else {
			normal++
			if normal > 500 {
				continue
			}
		}
		kept[j] = all[i]
		j--
	}
	return kept
}

func (a *app) chatView(width float32) {
	c := ui.Current()
	p := colors(c.Theme())
	prefs := library.Preferences{ChatConnection: true}
	if a.library != nil {
		prefs = a.library.Preferences
	}
	backdrop := p.bg
	rev := ui.NewSignal(uint64(0))
	if !a.snap {
		a.chatRevision = rev
		ui.OnCleanup(func() {
			if a.chatRevision == rev {
				a.chatRevision = nil
			}
		})
	}
	// 引用缓存：仅当消息批次、过滤开关或编译后规则指针变化时才重新过滤。
	type visibleCache struct {
		valid    bool
		rev      uint64
		onlySC   bool
		platform platforms.Platform
		filter   *library.ChatFilter
		rows     []platforms.ChatMessage
	}
	cache := &visibleCache{}
	visible := func() []platforms.ChatMessage {
		r := rev.Get()
		filter := a.chatFilter.Get(a.libraryPreferencesOrDefault())
		if cache.valid && cache.rev == r && cache.onlySC == a.chatOnlySC && cache.platform == a.targetRoom.Platform && cache.filter == filter {
			return cache.rows
		}
		rows := a.chatMessages
		if a.chatOnlySC || filter != nil {
			rows = make([]platforms.ChatMessage, 0, len(a.chatMessages))
			for _, msg := range a.chatMessages {
				if a.chatOnlySC && msg.Kind != "superchat" {
					continue
				}
				if filter.Blocks(a.targetRoom.Platform, msg) {
					continue
				}
				rows = append(rows, msg)
			}
		}
		cache.valid = true
		cache.rev = r
		cache.onlySC = a.chatOnlySC
		cache.platform = a.targetRoom.Platform
		cache.filter = filter
		cache.rows = rows
		return rows
	}
	radius := watchFrameRadius - watchFrameBorder
	if a.win != nil && a.win.IsFullScreen() {
		radius = 0
	}
	// 白底自身也收圆角，避免原生合成路径只裁切子内容时留下白色方角。
	listLabel := "弹幕列表"
	if a.targetRoom.Platform == platforms.FLive {
		listLabel = "播放线路列表"
	}
	ui.Column().Key("docked-chat").Style(s.Width(s.Fill), s.Height(s.Fill), s.NoShrink(true), s.Overflow(s.Clip), s.Background(backdrop), s.BorderColor(p.line), s.BorderWidth(0, 0, 0, .5), s.Radius(0, radius, radius, 0)).Label(listLabel).Children(func() {
		header := ui.Row().Style(s.Height(44), s.NoShrink(true), s.Padding(0, 11, 0, 14), s.Gap(5), s.Align(s.Center))
		tabPad := filterTabPad
		if width < 224 {
			header.Style(s.Padding(0, 7), s.Gap(3))
			tabPad = 7
		}
		header.Children(func() {
			if a.targetRoom.Platform == platforms.FLive {
				ui.Text("播放线路").Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.text))
				return
			}
			if a.targetRoom.Platform == platforms.Bilibili || a.targetRoom.Platform == platforms.Douyu {
				for _, onlySC := range []bool{false, true} {
					label := "全部"
					if onlySC {
						label = "醒目留言"
					}
					filterButton(label, a.chatOnlySC == onlySC).Style(s.Height(24), s.Padding(0, tabPad, 0, tabPad)).OnClick(func() {
						defer redraw()
						a.chatOnlySC = onlySC
						a.chatList = roomListState{FollowEnd: true}
					})
				}
			} else {
				ui.Text("弹幕").Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.text))
			}
			ui.Box().Style(s.Grow(1))
			settings := iconButton(iconChatStyle, "弹幕列表设置")
			settings.OnClick(func() {
				defer redraw()
				a.chatSettingsOpen = !a.chatSettingsOpen
			})
			a.chatSettingsPopover(settings)
			more := iconButton(iconMore, "弹幕列表操作")
			more.Menu(func(m *ui.Menu) {
				if a.chatDropped > 0 {
					m.Item(fmt.Sprintf("高峰队列已省略 %d 条消息", a.chatDropped)).Disabled(true)
					m.Separator()
				}
				m.Item("自动滚动").Checked(a.chatList.FollowEnd).OnClick(func() {
					defer redraw()
					a.chatList.FollowEnd = !a.chatList.FollowEnd
					if a.chatList.FollowEnd {
						a.chatList.ScrollToEnd()
					}
				})
				m.Item("重新连接弹幕").OnClick(func() {
					defer redraw()
					a.startChat(true)
				})
				m.Separator()
				m.Item("复制可见消息").Disabled(len(visible()) == 0).OnClick(func() {
					defer redraw()
					var lines []string
					for _, msg := range visible() {
						lines = append(lines, msg.User+"："+msg.Text)
					}
					mygo.Clipboard.WriteText(strings.Join(lines, "\n"))
					a.toast = "已复制弹幕"
				})
				m.Item("清空当前弹幕").Disabled(len(a.chatMessages) == 0).OnClick(func() {
					defer redraw()
					a.clearChatWithMotion()
				})
				m.Separator()
				m.Item("关键词与用户屏蔽").OnClick(func() {
					defer redraw()
					a.filterWindow()
				})
				m.Item("收起弹幕列表").OnClick(func() {
					defer redraw()
					a.toggleChat()
				})
			})
		})
		ui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(p.line))
		area := ui.Box().Key(chatAreaID(roomKey(a.targetRoom))).Style(s.Grow(1), s.MinHeight(0))
		target := float32(0)
		if a.connectionPending(prefs.ChatConnection) {
			target = 1
		}
		opacity := animatedValue("connection-opacity", target, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
		area.Children(func() {
			bounds := area.Bounds()
			ui.Box().Key(chatContentID(a.chatClearRun)).Style(s.Width(s.Fill), s.Height(s.Fill)).Style(motionTransition{
				Duration: 520 * time.Millisecond, Ease: ui.CubicBezier(.45, 0, .7, 1),
				Exit: &motionPose{Scale: .035, X: bounds.W * .1, Y: bounds.H * .3, Rotate: -14, Opacity: .15},
			}.attributes()).Children(func() {
				if a.targetRoom.Platform == platforms.FLive {
					a.raceSourceList()
				} else {
					ui.Show(func() bool { rev.Get(); return len(a.chatMessages) > 0 && len(visible()) > 0 }, func() {
						if a.chatList.scroll == nil {
							a.chatList.scroll = ui.NewScrollState()
						}
						list := ui.List(visible, func(m platforms.ChatMessage) uint64 { return m.ID }, func(m platforms.ChatMessage, _ ui.ListRow) { a.chatBubble(m, max(140, width-28)) })
						if a.chatList.FollowEnd {
							list.FollowEnd().FollowAnimation(chatFollowAnimation)
						}
						a.chatList.list = list
						list.TrackScroll(a.chatList.scroll).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(9, 0, 9, 0))
					}, a.chatEmptyView)
				}
			})
			a.chatEnvelope(area)
			ui.Dynamic(func() {
				rev.Get()
				if a.chatList.AtEnd() && a.chatList.FollowEnd {
					a.chatSeen = a.chatNext
					return
				}
				if len(visible()) > 0 {
					ui.Row().Key("chat-latest-row").Style(s.Position(s.Absolute), s.Bottom(12), s.Left(0), s.Right(0), s.Justify(s.Center)).Style(motionTransition{
						Duration: 180 * time.Millisecond, Ease: ui.EaseOut, Colors: true,
						Enter: &motionPose{Opacity: 0, Y: 10},
						Exit:  &motionPose{Opacity: 0, Y: 10},
					}.attributes()).Children(func() {
						label := "回到最新弹幕"
						if count := a.chatNext - a.chatSeen; count > 0 {
							label = fmt.Sprintf("%d 条新弹幕", count)
						}
						b := ui.ButtonBase().Key("chat-latest").Style(s.Height(30), s.Padding(0, 13, 0, 13), s.Gap(6), s.Radius(15), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.line), s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: s.RGBA(0, 0, 0, .09)}), s.Align(s.Center)).Label("回到最新弹幕")
						b.Children(func() {
							ui.Icon(iconChevronDown).Style(s.Width(13), s.Height(13), s.TextColor(p.accent))
							ui.Text(label).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(p.text))
						})
						b.OnClick(func() {
							defer redraw()
							a.chatList.FollowEnd = true
							a.chatList.ScrollToEnd()
							a.chatSeen = a.chatNext
						})
					})
				}
			})
			a.connectionOverlay(opacity)
		})
	})
}

func (a *app) chatEmptyView() {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(25), s.Gap(10)).Children(func() {
		ui.Box().Style(s.Width(42), s.Height(42), s.Radius(14), s.Background(p.hover), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconChat).Style(s.Width(21), s.Height(21), s.TextColor(p.faint))
		})
		title := "等一条新弹幕"
		if a.chatOnlySC {
			title = "还没有醒目留言"
		}
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.muted))
	})
}

func (a *app) chatBubble(msg platforms.ChatMessage, maxWidth float32) {
	c := ui.Current()
	p := colors(c.Theme())
	prefs := library.Preferences{ChatSize: 13, ChatBadges: true}
	if a.library != nil {
		prefs = a.library.Preferences
	}
	font := float32(prefs.ChatSize)
	if font < 11 {
		font = 13
	}
	kind := msg.Kind == "superchat"
	bubble := p.soft
	edge := p.line
	if kind {
		bubble = p.accent.Alpha(.08)
		edge = p.accent.Alpha(.2)
	}
	menu := func(m *ui.Menu) {
		m.Item("复制消息").OnClick(func() {
			defer redraw()
			mygo.Clipboard.WriteText(msg.User + "：" + msg.Text)
			a.toast = "已复制消息"
		})
		m.Item("复制昵称").OnClick(func() {
			defer redraw()
			mygo.Clipboard.WriteText(msg.User)
			a.toast = "已复制昵称"
		})
		m.Separator()
		m.Item("在本机屏蔽该用户").OnClick(func() {
			defer redraw()
			a.blockChatUser(msg)
		})
		m.Item("屏蔽关键词…").OnClick(func() {
			defer redraw()
			a.filterDraft = msg.Text
			a.filterWindow()
		})
	}
	fresh := !msg.Received.IsZero()
	if fresh {
		elapsed := c.Now().Sub(msg.Received)
		fresh = elapsed > -time.Second && elapsed < 600*time.Millisecond
	}
	enter := motionTransition{
		Duration: 180 * time.Millisecond, Ease: ui.EaseOut, Colors: true,
		Enter: &motionPose{Opacity: 0, Y: 6},
	}
	if prefs.ChatCompact && !kind {
		box := ui.Box().Key(msg.ID).Style(s.Width(s.Fill), s.Padding(4, 14)).Label(msg.User + "：" + msg.Text).ContextMenu(menu)
		box.Children(func() {
			inner := ui.Box().Key("compact").Style(s.Width(s.Fill))
			if fresh {
				inner.Style(enter.attributes())
			}
			inner.Children(func() { a.chatBody(msg, font, maxWidth, true).ContextMenu(menu) })
		})
		doubleClick(box, func() {
			mygo.Clipboard.WriteText(msg.User + "：" + msg.Text)
			a.toast = "已复制消息"
		})
		return
	}
	ui.Row().Key(msg.ID).Style(s.Padding(4, 13), s.Align(s.Start)).Children(func() {
		box := ui.Column().Key("bubble").Style(s.MaxWidth(maxWidth), s.MinWidth(104), s.Padding(9, 11), s.Gap(5), s.Background(bubble), s.BorderWidth(.5), s.BorderColor(edge), s.Radius(11, 11, 11, 4)).Label(msg.User + "：" + msg.Text).ContextMenu(menu)
		if fresh {
			box.Style(enter.attributes())
		}
		box.Children(func() {
			ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
				ui.Text(msg.User).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(p.muted), s.SingleLine(true), s.MinWidth(0), s.MaxWidth(max(80, maxWidth-95))).Tooltip(msg.User)
				if prefs.ChatBadges && msg.Medal != "" {
					ui.Textf("%s %d", msg.Medal, msg.MedalLevel).Style(s.FontSize(8.5), s.FontWeight(500), s.TextColor(p.accent), s.Background(p.accent.Alpha(.075)), s.Radius(3), s.Padding(2, 3), s.SingleLine(true))
				}
				if prefs.ChatTime && !msg.Received.IsZero() {
					ui.Text(msg.Received.Format("15:04")).Style(s.FontSize(9), s.TextColor(p.faint), s.MarginStart(4))
				}
			})
			if kind {
				ui.Textf("醒目留言  ¥%g", msg.Price).Style(s.FontSize(10), s.FontWeight(600), s.TextColor(p.accent))
			}
			a.chatBody(msg, font, max(120, maxWidth-22)).ContextMenu(menu)
		})
		doubleClick(box, func() {
			mygo.Clipboard.WriteText(msg.User + "：" + msg.Text)
			a.toast = "已复制消息"
		})
	})
}

func (a *app) chatBody(msg platforms.ChatMessage, size, maxWidth float32, compact ...bool) ui.Element {
	p := colors(ui.Current().Theme())
	build := func() ui.Element {
		remaining := msg.Text
		var spans []ui.Span
		var objects map[int]*ui.Bitmap
		runes := 0
		if len(compact) > 0 && compact[0] {
			prefix := msg.User + "："
			if a.library != nil && a.library.Preferences.ChatTime && !msg.Received.IsZero() {
				prefix = msg.Received.Format("15:04") + " " + prefix
			}
			spans = append(spans, ui.Span{Text: prefix, Style: s.Of(s.FontSize(size-1), s.FontWeight(600), s.TextColor(p.muted))})
			runes = utf8.RuneCountInString(prefix)
			if a.library != nil && a.library.Preferences.ChatBadges && msg.Medal != "" {
				badge := fmt.Sprintf("[%s %d] ", msg.Medal, msg.MedalLevel)
				spans = append(spans, ui.Span{Text: badge, Style: s.Of(s.FontSize(size-2), s.TextColor(p.accent))})
				runes += utf8.RuneCountInString(badge)
			}
		}
		for remaining != "" {
			pos := -1
			var chosen platforms.ChatEmote
			var bitmap *ui.Bitmap
			for _, emote := range msg.Emotes {
				if emote.Text == "" {
					continue
				}
				index := strings.Index(remaining, emote.Text)
				if index >= 0 && (pos < 0 || index < pos) {
					if img := a.emoteImage(emote.URL); img != nil {
						pos, chosen, bitmap = index, emote, img
					}
				}
			}
			if pos < 0 {
				spans = append(spans, ui.Span{Text: remaining})
				break
			}
			if pos > 0 {
				spans = append(spans, ui.Span{Text: remaining[:pos]})
				runes += utf8.RuneCountInString(remaining[:pos])
			}
			spans = append(spans, ui.Span{Text: "\uFFFC", ObjectWidth: size * 1.65, ObjectHeight: size * 1.5, ObjectDescent: 3})
			if objects == nil {
				objects = map[int]*ui.Bitmap{}
			}
			objects[runes] = bitmap
			runes++
			remaining = remaining[pos+len(chosen.Text):]
		}
		return ui.RichText(func() {
			at := 0
			for _, span := range spans {
				if img := objects[at]; img != nil {
					ui.Image(img).Fit(ui.Contain).Style(s.Width(span.ObjectWidth), s.Height(span.ObjectHeight), s.BaselineShift(-3))
				} else {
					ui.Text(span.Text)
				}
				at += utf8.RuneCountInString(span.Text)
			}
		}).Style(s.FontSize(size), s.LineHeight(1.45), s.MaxWidth(maxWidth), s.TextColor(p.text)).Selectable().Tooltip(msg.Text)
	}
	if len(msg.Emotes) == 0 {
		return build()
	}
	// 表情下载完成后递增 emoteRev，只重建含表情的可见 RichText 节点，不触发整页刷新。
	emoteRev := a.emoteRevisionSignal()
	return ui.Box().Style(s.MaxWidth(maxWidth)).Children(func() {
		ui.Dynamic(func() {
			emoteRev.Get()
			build()
		})
	})
}

func (a *app) clearChat() {
	a.chatClearActive = false
	a.chatMessages = nil
	a.chatRecent = nil
	a.chatSeen = a.chatNext
	a.chatList = roomListState{FollowEnd: true}
	a.clearFlyingChat()
}

func (a *app) libraryPreferencesOrDefault() library.Preferences {
	if a.library != nil {
		return a.library.Preferences
	}
	return library.Preferences{}
}

func (a *app) emoteRevisionSignal() *ui.Signal[uint64] {
	if a.emoteRev == nil {
		a.emoteRev = ui.NewSignal(uint64(0))
	}
	return a.emoteRev
}
