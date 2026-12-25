//go:build darwin || windows

package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

var startupLabels = map[string]string{"home": "首页", "favorites": "关注", "history": "最近观看", "bilibili": "哔哩哔哩", "douyu": "斗鱼", "huya": "虎牙", "douyin": "抖音", "qie": "企鹅体育"}

func startupPage(page string) string {
	if _, ok := startupLabels[page]; ok {
		return page
	}
	return "home"
}

type homeCatalogState struct {
	rooms   []platforms.Room
	grid    roomListState
	updated time.Time
}

func (a *app) rememberHomeCatalog() {
	if a.page != "home" || a.catalogQuery != "" {
		return
	}
	a.homeCatalog.grid = a.grid
	if len(a.catalog) > 0 {
		a.homeCatalog.rooms = a.catalog
		if a.homeCatalog.updated.IsZero() {
			a.homeCatalog.updated = time.Now()
		}
	}
}

// 缓存与当前浏览列表分开保存，切换平台不会丢掉首页内容和滚动位置。
func (a *app) restoreHomeCatalog() bool {
	a.catalog = a.homeCatalog.rooms
	a.grid = a.homeCatalog.grid
	a.catalogPage, a.catalogMore, a.catalogError = 1, false, ""
	return !a.homeCatalog.updated.IsZero() && time.Since(a.homeCatalog.updated) < time.Minute
}

func (a *app) removeOfflineRecommendation(source platforms.Platform, id string) {
	remove := func(rooms []platforms.Room) []platforms.Room {
		out := make([]platforms.Room, 0, len(rooms))
		for _, room := range rooms {
			if room.Platform != source || room.ID != id {
				out = append(out, room)
			}
		}
		return out
	}
	a.homeCatalog.rooms = remove(a.homeCatalog.rooms)
	a.catalog = remove(a.catalog)
}

func (a *app) loadHome() {
	if a.catalogCancel != nil {
		a.catalogCancel()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.catalogCancel = cancel
	a.catalogGeneration++
	gen := a.catalogGeneration
	a.catalogLoading = true
	a.catalogError = ""
	a.catalogPage, a.catalogMore = 1, false
	a.refreshFavorites(false)
	sources := []platforms.Platform{platforms.Bilibili, platforms.Douyu, platforms.Huya, platforms.Douyin, platforms.Qie}
	results := make([][]platforms.Room, len(sources))
	failures := make([]string, len(sources))
	remaining, succeeded := len(sources), false
	for _, room := range a.homeCatalog.rooms {
		for i, source := range sources {
			if room.Platform == source {
				results[i] = append(results[i], room)
				break
			}
		}
	}
	for i, source := range sources {
		go func(i int, source platforms.Platform) {
			request, done := context.WithTimeout(ctx, 12*time.Second)
			defer done()
			result, err := a.client.Recommend(request, source, 1)
			a.win.Update(func() {
				defer a.refreshUI()
				if a.closing || gen != a.catalogGeneration || ctx.Err() != nil {
					return
				}
				remaining--
				if err != nil {
					failures[i] = source.Name() + "：" + err.Error()
				} else {
					succeeded = true
					results[i] = result.Rooms
				}
				// 各来源到达后立即补入；刷新期间其他来源的已有卡片留在原处。
				a.catalog = mergeRecommendations(results)
				a.homeCatalog.rooms = a.catalog
				a.catalogLoading = remaining > 0
				if remaining == 0 {
					if succeeded {
						a.homeCatalog.updated = time.Now()
					}
					if len(a.catalog) == 0 {
						var errors []string
						for _, failure := range failures {
							if failure != "" {
								errors = append(errors, failure)
							}
						}
						a.catalogError = strings.Join(errors, "\n")
					}
				}
			})
		}(i, source)
	}
}
func mergeRecommendations(groups [][]platforms.Room) []platforms.Room {
	out := []platforms.Room{}
	seen := map[string]bool{}
	for i := 0; ; i++ {
		added := false
		for _, g := range groups {
			if i < len(g) {
				added = true
				r := g[i]
				if r.Live && !seen[roomKey(r)] {
					out = append(out, r)
					seen[roomKey(r)] = true
				}
			}
		}
		if !added {
			return out
		}
	}
}

const minChatWidth float32 = 192
const maxChatWidth float32 = 560

func (a *app) preferredChatWidth() float32 {
	if a.library != nil && a.library.Preferences.ChatWidth > 0 {
		return max(minChatWidth, min(maxChatWidth, float32(a.library.Preferences.ChatWidth)))
	}
	return chatPanelWidth
}
func (a *app) chatWidth(side float32) float32 {
	c := ui.Current()
	w, _ := viewSize(c)
	return min(a.preferredChatWidth(), max(minChatWidth, (w-side)*.48))
}
func (a *app) chatResizeHandle(width, edge float32) {
	c := ui.Current()
	grip := ui.Box().Key("chat-resize").Style(s.Position(s.Absolute), s.Top(edge), s.Bottom(edge), s.Right(width+edge-4), s.Width(8), s.Cursor(s.CursorResizeEW)).Label("调整弹幕栏宽度")
	if a.snap {
		return
	}
	grip.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		pressed := ev.Kind == ui.PointerPress || ev.Kind == ui.PointerMove
		if pressed && a.library != nil {
			// 分隔条跟随布局移动，拖动基准固定在窗口坐标系。
			px := ev.Window.X
			if !a.chatResizing {
				a.chatResizing = true
				a.chatDragPx, a.chatDragWidth = px, width
			}
			target := max(minChatWidth, min(maxChatWidth, a.chatDragWidth+a.chatDragPx-px))
			if target != float32(a.library.Preferences.ChatWidth) {
				next := a.library.Preferences
				next.ChatWidth = float64(target)
				a.previewPreferences(next)
			}
		} else if a.chatResizing {
			a.chatResizing = false
			a.fitWindowToVideo(true)
		}
		if !pressed {
			redraw()
		}
	})
	grip.Style(s.Hover(s.Background(colors(c.Theme()).line)))
}
func (a *app) closePlayback() {
	if a.monitorKey != "" {
		a.stop()
		return
	}
	if a.embedded {
		a.parent.closeSideViewer(true)
		return
	}
	if a.parent != nil {
		a.quit()
		return
	}
	a.cancelSleep()
	a.pausedOnLeave = false
	if a.companion {
		a.toggleCompanion()
	}
	a.stop()
	if a.page == "player" {
		a.suspendImmersive()
		a.page = "home"
		a.skipBrowseEnterPage = a.page
		a.focusMode = false
		if !a.classicReturn() {
			a.navReturn++
		}
		fresh := a.restoreHomeCatalog()
		if a.win != nil && !fresh {
			a.loadCatalog(1)
		}
	}
}
func (a *app) cancelSleep() {
	if a.sleepTimer != nil {
		a.sleepTimer.Stop()
		a.sleepTimer = nil
	}
	a.sleepUntil = time.Time{}
}
func (a *app) setSleep(minutes int) {
	a.cancelSleep()
	if minutes <= 0 {
		return
	}
	a.sleepUntil = time.Now().Add(time.Duration(minutes) * time.Minute)
	deadline := a.sleepUntil
	a.sleepTimer = time.AfterFunc(time.Until(deadline), func() {
		a.win.Update(func() {
			defer a.refreshUI()
			a.finishSleep(deadline)
		})
	})
}

func (a *app) finishSleep(deadline time.Time) {
	if !a.closing && a.sleepUntil == deadline {
		a.closePlayback()
		a.toast = "睡眠定时已停止播放"
	}
}
func (a *app) sleepMenu(m *ui.Menu) {
	if !a.sleepUntil.IsZero() {
		remaining := max(1, int(time.Until(a.sleepUntil).Minutes()+.999))
		m.Item(fmt.Sprintf("剩余 %d 分钟 · %s 停止", remaining, a.sleepUntil.Format("15:04"))).Disabled(true)
		m.Item("取消定时").OnClick(func() {
			defer redraw()
			a.cancelSleep()
		})
		m.Separator()
	}
	for _, minutes := range []int{15, 30, 60, 90, 120} {
		m.Item(fmt.Sprintf("%d 分钟后停止", minutes)).OnClick(func() {
			defer redraw()
			a.setSleep(minutes)
		})
	}
}
func (a *app) toggleCompanion() {
	if a.win == nil {
		return
	}
	if a.closeSystemPicture() {
		return
	}
	if a.win.IsFullScreen() {
		a.win.SetFullScreen(false)
	}
	if !a.companion && a.immersive {
		a.suspendImmersive()
		a.featuredViewer().closePlayerMenus()
	}
	a.companion = !a.companion
	if a.parent != nil {
		if a.companion {
			if a.chatCancel != nil {
				a.chatCancel()
				a.chatCancel = nil
			}
			a.chatGeneration++
			a.chatRoomKey = ""
			a.clearFlyingChat()
		} else if a.stream != nil {
			a.startChat(false)
		}
	}
	a.win.SetAlwaysOnTop(a.companion)
	if a.companion {
		a.companionBounds = a.win.ContentBounds()
		a.page = "player"
		a.win.SetMinimumSize(320, 210)
		r := a.companionBounds
		r.Width, r.Height = 480, 270
		if a.stats.Width > 0 && a.stats.Height > 0 {
			r.Height = max(210, int(480*float64(a.stats.Height)/float64(a.stats.Width)))
		}
		a.win.SetContentBounds(r)
	} else {
		a.win.SetMinimumSize(680, 360)
		a.win.SetContentBounds(a.companionBounds)
		// AppKit 显示窗口按钮后可能重新布局标题栏，交回 MyGo 恢复红绿灯位置。
		a.win.Update(func() {
			defer a.refreshUI()
			if !a.closing && !a.companion {
				a.win.SetTitle(a.win.Title())
			}
		})
	}
	if a.surface != nil {
		// 放在窗口尺寸变化之后，避免 MyGo 重新布局标题栏时又把按钮显示出来。
		a.watchButtonsHidden = false
		a.surface.SetWindowButtonsVisible(!a.companion)
	}
	if a.companion {
		a.controlsUntil = time.Time{}
		a.controlsHeld, a.controlsKeyboard = false, false
	} else {
		a.restoreImmersive()
		a.syncWatchWindowButtons(a.immersive)
		a.revealControls()
	}
	a.win.Invalidate()
}
func (a *app) companionView() {
	c := ui.Current()
	w, h := viewSize(c)
	if a.surface != nil {
		a.surface.SetCorners(0, false)
	}
	a.videoView(ui.Rect{W: w, H: h}, false)
}

func (a *app) companionHeader(opacity float32) {
	c := ui.Current()
	bar := ui.Row().Key("companion-title").Style(s.Position(s.Absolute), s.Top(8), s.Left(8), s.Right(8), s.Height(34), s.Padding(0, 6, 0, 6), s.Gap(5), s.Align(s.Center), s.Radius(10), s.Background(s.RGBA(24, 24, 28, .8)), s.Opacity(opacity)).DragWindow().Hidden(opacity < .005).Label("小窗标题栏")
	a.holdControls(bar, c)
	bar.Children(func() {
		ui.Text(a.title).Style(s.FontSize(11), s.TextColor(s.RGBA(255, 255, 255, .9)), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.Margin(0, 4, 0, 4))
		a.mediaButton(iconExitFullscreen, "返回完整窗口").Style(s.Width(26), s.Height(26)).OnClick(func() {
			defer redraw()
			a.toggleCompanion()
		})
		a.mediaButton(iconClose, "关闭当前直播").Style(s.Width(26), s.Height(26)).OnClick(func() {
			defer redraw()
			a.closePlayback()
		})
	})
}
func (a *app) companionControls(width, opacity float32) {
	c := ui.Current()
	panel := ui.Row().Key("companion-controls").Style(s.Position(s.Absolute), s.Bottom(12), s.Left((width-84)/2), s.Width(84), s.Height(40), s.Padding(0, 6, 0, 6), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Background(s.RGBA(24, 24, 28, .85)), s.Opacity(opacity)).Hidden(opacity < .005)
	a.holdControls(panel, c)
	panel.Children(func() {
		icon := iconPause
		if a.stats.Paused {
			icon = iconPlay
		}
		a.mediaButton(icon, "暂停 / 继续").Ref(&a.playControl).OnClick(func() {
			defer redraw()
			a.togglePause()
		})
		icon = iconVolume
		if a.stats.Muted || a.volume == 0 {
			icon = iconMuted
		}
		a.mediaButton(icon, "快速静音").OnClick(func() {
			defer redraw()
			a.toggleMute()
		})
	})
	if a.focusControls && opacity > .01 {
		a.playControl.Focus()
		a.focusControls = false
	}
}
