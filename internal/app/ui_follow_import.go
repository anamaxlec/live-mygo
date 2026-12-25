//go:build darwin || windows

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"live-mygo/internal/accounts"
	"live-mygo/internal/platforms"
)

var followLinkDropOptions = transfer.DropOptions{Formats: []transfer.Format{transfer.HTML, transfer.URIList, transfer.Text}}

// 测试可替换：导入成功后触发一次关注状态刷新。
var followImportedRefresh = func(a *app) { a.refreshFavorites(true) }

func (a *app) followImportMenu() {
	ui.Button("导入关注").Style(s.Height(28), s.FontSize(12)).Disabled(a.library == nil).Menu(func(m *ui.Menu) {
		for _, p := range []platforms.Platform{platforms.Douyu, platforms.Bilibili} {
			m.Item("同步" + p.Name() + "关注").OnClick(func() { a.openFollowImport(p, nil) })
		}
		m.Separator()
		m.Item("从链接 / 网页文件导入…").OnClick(func() {
			rooms := roomsFromClipboard()
			a.openFollowImport("", rooms)
		})
	})
}

func roomsFromClipboard() []platforms.Room {
	data, err := mygo.Clipboard.Read(transfer.URIList, transfer.HTML, transfer.Text)
	if err != nil {
		return nil
	}
	return clipboardRooms(data)
}

type followImport struct {
	source          platforms.Platform
	win             *mygo.Window
	web             *mygo.WebView
	session         *mygo.Session
	ctx             context.Context
	panel           viewState
	rooms           []platforms.Room
	selected        map[string]*ui.Signal[bool]
	previewScroll   *ui.ScrollState
	query           *ui.Signal[string]
	showFollowed    bool // preview 阶段是否展示已关注主播（默认只看新主播）
	showWeb         bool // syncing 阶段是否展开 WebView（默认收起，隐藏挂载保持页面存活）
	pasteText       string
	manualHint      string
	manualBusy      bool
	progress        followProgress
	message         string
	busy, preview   bool
	clipboardWatch  bool
	clipboardOff    func()
	scrolling       bool
	scrollStop      chan struct{}
	scrollInterval  time.Duration
	autoSyncStarted bool
	syncCancel      context.CancelFunc
	testWeb         *ui.TestWebView
	pollInterval    time.Duration
	loginInterval   time.Duration
	navigateFn      func(string)
	probeFn         func() (followSnapshot, error)
	cookiesFn       func() ([]accounts.Cookie, error)
	saveLoginFn     func(platforms.Platform, []accounts.Cookie) error
	onProgress      func(followProgress)
	// 测试可注入点：默认走 web.Page().EvalContext 与 win.Update。
	eval     func(context.Context, string) (any, error)
	dispatch func(func())
}

func (f *followImport) post(fn func()) {
	if f.dispatch != nil {
		f.dispatch(fn)
		return
	}
	if f.win != nil {
		f.win.Update(fn)
		return
	}
	fn()
}

func (f *followImport) evaluate(ctx context.Context, script string) (any, error) {
	if f.eval != nil {
		return f.eval(ctx, script)
	}
	if f.web == nil {
		return "", errors.New("页面不可用")
	}
	return f.web.Page().EvalContext(ctx, script)
}

// add 合并新识别的房间并返回新增数/重复数；已有房间的占位名会被真实主播名补全。
func (f *followImport) add(rooms []platforms.Room) (int, int) {
	added, dup := 0, 0
	for _, r := range rooms {
		key := roomKey(r)
		if f.selected[key] != nil {
			dup++
			for i := range f.rooms {
				if roomKey(f.rooms[i]) == key && placeholderAnchor(f.rooms[i]) && !placeholderAnchor(r) {
					f.rooms[i].Anchor = r.Anchor
					break
				}
			}
			continue
		}
		if len(f.rooms) >= maxImportRooms {
			dup++
			continue
		}
		f.rooms = append(f.rooms, r)
		f.selected[key] = ui.NewSignal(true)
		added++
	}
	f.preview = len(f.rooms) > 0
	return added, dup
}

func (f *followImport) querySignal() *ui.Signal[string] {
	if f.query == nil {
		f.query = ui.NewSignal("")
	}
	return f.query
}

// previewFilter 决定预览列表展示哪些行；默认只看未关注的新主播，打开 showFollowed 后包含已关注项。
func (f *followImport) previewFilter(existing map[string]bool, query string, showFollowed bool) []platforms.Room {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []platforms.Room
	for _, r := range f.rooms {
		if !showFollowed && existing[roomKey(r)] {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(r.Anchor), q) || strings.Contains(strings.ToLower(r.ID), q) ||
			strings.Contains(strings.ToLower(r.Platform.Name()), q) {
			out = append(out, r)
		}
	}
	return out
}

func (f *followImport) filteredRooms(query string) []platforms.Room {
	// 兼容既有测试调用：不过滤已关注。
	return f.previewFilter(nil, query, true)
}

func (f *followImport) existingFavorites(a *app) map[string]bool {
	out := map[string]bool{}
	if a.library != nil {
		for _, r := range a.library.Favorites {
			out[roomKey(r)] = true
		}
	}
	return out
}

// pendingRooms 返回当前可见（未关注或 showFollowed 打开时全部）且已勾选的新房间。
func (f *followImport) pendingRooms(existing map[string]bool) []platforms.Room {
	var rooms []platforms.Room
	for _, r := range f.rooms {
		if k := roomKey(r); !existing[k] && f.selected[k] != nil && f.selected[k].Get() {
			rooms = append(rooms, r)
		}
	}
	return rooms
}

// clearRooms 清空已读取的房间与勾选状态，不重置其它界面偏好。
func (f *followImport) clearRooms() {
	f.rooms = nil
	f.selected = map[string]*ui.Signal[bool]{}
	f.preview = false
}

// startManual 切到独立的外部导入页（链接 / 网页文件）。
func (f *followImport) startManual(a *app) {
	f.stopClipboardWatch()
	f.progress.Phase = followPhaseManual
	f.progress.Message = ""
	f.manualHint = ""
	f.preview = false
	if f.ctx != nil && f.win != nil {
		// 浏览器已能直接在本页完成登录的，保留上下文不导航；否则不创建页面。
	}
	f.panel.refresh()
}

// startManualSession 从菜单直接进入外部导入（没有平台 WebView 时的起始态）。
func (f *followImport) startManualSession() {
	f.progress.Phase = followPhaseManual
	f.progress.Platform = ""
	if f.source != "" {
		f.source = ""
	}
}

func (a *app) openFollowImport(p platforms.Platform, rooms []platforms.Room) {
	if a.followWin != nil && !a.followWin.IsDestroyed() {
		a.followWin.Focus()
		return
	}
	initialPhase := followPhaseLogin
	if p == "" {
		initialPhase = followPhaseManual
	}
	f := &followImport{
		source:   p,
		selected: map[string]*ui.Signal[bool]{},
		progress: followProgress{Phase: initialPhase, Platform: p},
	}
	if initialPhase == followPhaseLogin {
		f.progress.Message = "请在下方登录，登录后将自动同步你的关注列表"
	}
	f.add(rooms)
	if initialPhase == followPhaseManual {
		f.preview = len(f.rooms) > 0
		if len(rooms) == 0 {
			f.manualHint = "粘贴直播间链接，或把浏览器保存的 .html 关注页文件拖进窗口"
		}
	}
	ctx, cancel := context.WithCancel(a.ctx)
	f.ctx = ctx
	f.win = mygo.NewWindow(mygo.WindowOptions{
		Title: "导入关注 · Live MyGo", Width: 1120, Height: 740, MinWidth: 900, MinHeight: 600, Parent: a.win,
		Content: ui.View(func() {
			ui.Shortcut(ui.Cmd, ui.KeyW, func() { f.win.Close() })
			ui.Shortcut(0, ui.KeyEscape, func() {
				f.handleEscape(a)
			})
			mountView(&f.panel, func() {
				ui.OnCleanup(func() {
					cancel()
					if f.web != nil {
						f.web.Destroy()
					}
				})
				a.applyTheme()
				f.view(a)
			})
		}),
	})
	a.followWin, a.followPlatform = f.win, p
	f.win.OnClosed(func() {
		f.stopClipboardWatch()
		f.stopSyncRun()
		cancel()
		if a.followWin == f.win {
			a.followWin = nil
			a.followPlatform = ""
		}
	})
	f.win.OnFileDrop(func(e *mygo.FileDropEvent) {
		f.importFiles(e.Paths)
	})
	if p == "" {
		return
	}
	session := mygo.NewEphemeralSession()
	f.session = session
	web, err := f.win.NewWebView(mygo.WebViewOptions{Page: mygo.PageOptions{Session: session, Untrusted: true, PreloadScript: followCaptureScript}})
	if err != nil {
		f.progress.Phase = followPhaseManual
		f.manualHint = "网页窗口不可用，可改用粘贴链接或拖入 .html 文件导入"
		f.panel.refresh()
		return
	}
	f.web = web
	restrictAccountPage(web, p)
	f.panel.refresh()
	go func() {
		cookies, err := a.vault.Load(p)
		reuse := err == nil && accounts.HasLogin(p, cookies)
		if reuse {
			for _, c := range cookies {
				if ctx.Err() != nil {
					return
				}
				if err = session.Cookies.Set(mygo.Cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Expires: c.Expires, Secure: c.Secure, HTTPOnly: c.HTTPOnly}); err != nil {
					break
				}
			}
		}
		if ctx.Err() != nil {
			return
		}
		initial := followPhaseSyncing
		if !reuse {
			initial = followPhaseLogin
		}
		f.post(func() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				f.progress.Message = "未能恢复本机登录，请在窗口中登录后会自动保存"
			} else if initial == followPhaseLogin {
				f.progress.Message = "请在窗口中登录" + p.Name() + "，登录后会自动同步关注"
			}
			target := followURL(p)
			if initial == followPhaseLogin {
				target = p.LoginURL()
			}
			if err := web.Page().LoadURL(target); err != nil {
				f.progress.Message = "页面加载失败，请检查网络后重试"
			}
			f.startAutoSync(a, initial, "")
			f.panel.refresh()
		})
	}()
}

func (f *followImport) handleEscape(a *app) {
	switch f.progress.Phase {
	case followPhasePreview:
		if f.source != "" {
			f.progress.Phase = followPhaseSyncing
			f.progress.Message = "正在同步关注…"
			f.preview = false
			f.panel.refresh()
		} else {
			f.win.Close()
		}
	case followPhaseManual:
		if f.source != "" {
			// 返回同步流程
			f.resumeSync(a)
		} else {
			f.win.Close()
		}
	case followPhaseSyncing:
		if f.showWeb {
			f.showWeb = false
			f.panel.refresh()
		} else {
			f.win.Close()
		}
	default:
		f.win.Close()
	}
}

func (f *followImport) pickFiles(a *app) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: f.win, Title: "选择保存的关注页文件",
		Filters: []mygo.FileFilter{{Name: "网页或文本文件", Extensions: []string{"html", "htm", "txt"}}},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	f.importFiles(paths)
}

func (f *followImport) stopSyncRun() {
	if f.syncCancel != nil {
		f.syncCancel()
		f.syncCancel = nil
	}
}

// resumeSync 从预览或外部导入切回网页自动同步；若引擎已跑过则重置并重新启动一轮。
func (f *followImport) resumeSync(a *app) {
	f.stopClipboardWatch()
	if f.autoSyncStarted {
		f.restartSync(a)
		return
	}
	f.preview = false
	f.showWeb = false
	f.startAutoSync(a, followPhaseSyncing, "")
	f.panel.refresh()
}

// restartSync 点击「重新同步」时停止旧循环、重置页面内驱动并重新跑一轮。
func (f *followImport) restartSync(a *app) {
	f.stopSyncRun()
	f.clearRooms()
	f.progress.Phase = followPhaseSyncing
	f.progress.Discovered = 0
	f.progress.CurrentPage = 0
	f.progress.TotalPage = 0
	f.progress.Message = "正在重新同步…"
	f.progress.LoggedIn = true
	f.showWeb = false
	f.autoSyncStarted = false
	if f.web != nil || f.eval != nil {
		go func() {
			ctx, cancel := context.WithTimeout(f.ctx, 3*time.Second)
			defer cancel()
			_, _ = f.evaluate(ctx, `globalThis.__mygoFollowSyncReset = true; true`)
			if f.ctx.Err() != nil {
				return
			}
			f.post(func() {
				if f.ctx.Err() != nil {
					return
				}
				f.startAutoSync(a, followPhaseSyncing, "")
			})
		}()
		f.panel.refresh()
		return
	}
	f.startAutoSync(a, followPhaseSyncing, "")
	f.panel.refresh()
}

// 只允许账号页在所属平台内跳转，仍禁用网页桥接、下载和新窗口。
func restrictAccountPage(web *mygo.WebView, p platforms.Platform) {
	web.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
		if !accountPageAllowed(p, e.URL) {
			e.PreventDefault()
		}
	})
}

func accountPageAllowed(p platforms.Platform, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host, domain := strings.ToLower(u.Hostname()), p.Domain()
	return domain != "" && (host == domain || strings.HasSuffix(host, "."+domain))
}

// 保留旧测试直接调用的自动滚动内部助手（UI 已不再暴露该按钮，同步由状态机全权驱动）。
func (f *followImport) toggleAutoScroll() {
	if f.scrolling {
		f.stopScroll()
		f.panel.refresh()
		return
	}
	if f.web == nil && f.eval == nil {
		return
	}
	stop := make(chan struct{})
	f.scrollStop, f.scrolling = stop, true
	interval := f.scrollInterval
	if interval <= 0 {
		interval = 350 * time.Millisecond
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-f.ctx.Done():
				f.finishScroll(stop)
				return
			case <-stop:
				f.finishScroll(stop)
				return
			case <-ticker.C:
				req, cancel := context.WithTimeout(f.ctx, 3*time.Second)
				value, err := f.evaluate(req, followScrollScript)
				cancel()
				if err != nil {
					f.finishScroll(stop)
					return
				}
				raw, _ := value.(string)
				var state struct {
					AtBottom bool `json:"atBottom"`
				}
				if json.Unmarshal([]byte(raw), &state) == nil && state.AtBottom {
					f.finishScroll(stop)
					return
				}
			}
		}
	}()
}

func (f *followImport) stopScroll() {
	if f.scrollStop != nil {
		close(f.scrollStop)
		f.scrollStop = nil
	}
	f.scrolling = false
}

func (f *followImport) finishScroll(stop chan struct{}) {
	f.post(func() {
		if f.scrollStop == stop {
			f.scrollStop = nil
			f.scrolling = false
			f.panel.refresh()
		}
	})
}

func (f *followImport) startClipboardWatch() {
	if f.clipboardOff != nil {
		return
	}
	f.clipboardWatch = true
	f.clipboardOff = mygo.Clipboard.OnChanged(func() {
		if f.ctx.Err() != nil {
			return
		}
		data, err := mygo.Clipboard.Read(transfer.URIList, transfer.HTML, transfer.Text)
		if err != nil {
			return
		}
		rooms := clipboardRooms(data)
		if len(rooms) == 0 {
			return
		}
		f.post(func() {
			if f.ctx.Err() != nil {
				return
			}
			added, _ := f.add(rooms)
			f.manualHint = fmt.Sprintf("已从剪贴板追加 %d 个新直播间，可直接确认导入", added)
			f.panel.refresh()
		})
	})
}

func (f *followImport) stopClipboardWatch() {
	if f.clipboardOff != nil {
		f.clipboardOff()
		f.clipboardOff = nil
	}
	f.clipboardWatch = false
}

func (f *followImport) finishImported(rooms []platforms.Room, source string) {
	defer f.panel.refresh()
	f.manualBusy = false
	f.busy = false
	if len(rooms) == 0 {
		f.manualHint = source + "里没有找到有效的直播间链接，换一批链接或文件试试"
		return
	}
	added, _ := f.add(rooms)
	f.manualHint = ""
	f.showFollowed = true
	if added == 0 {
		f.manualHint = "这些直播间都已在刚才的列表里，可直接确认导入"
	}
}

func (f *followImport) importFiles(paths []string) {
	if len(paths) == 0 {
		return
	}
	f.manualBusy = true
	f.manualHint = "正在读取文件…"
	f.panel.refresh()
	go func() {
		rooms := followFileRooms(paths, nil)
		f.post(func() {
			if f.ctx.Err() != nil {
				return
			}
			f.finishImported(rooms, "文件")
		})
	}()
}

func (f *followImport) importDropped(data transfer.Data) {
	f.manualBusy = true
	f.manualHint = "正在解析内容…"
	f.panel.refresh()
	go func() {
		rooms := droppedFollowRooms(data)
		f.post(func() {
			if f.ctx.Err() != nil {
				return
			}
			f.finishImported(rooms, "拖入的内容")
		})
	}()
}

// commitImport 合并所选房间并触发一次关注状态刷新，不改动用户当前的筛选条件。
func (f *followImport) commitImport(a *app, rooms []platforms.Room) (int, error) {
	count, err := a.library.ImportFavorites(rooms)
	if err != nil {
		return 0, err
	}
	a.grid = roomListState{}
	a.toast = fmt.Sprintf("已导入 %d 个直播间", count)
	followImportedRefresh(a)
	a.refreshUI()
	return count, nil
}

// --- 极简向导 UI ---

func (f *followImport) view(a *app) {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bg)).OnDataDrop(followLinkDropOptions, func(drop transfer.Drop) {
		f.importDropped(drop.Data)
	}).Children(func() {
		switch f.progress.Phase {
		case followPhaseLogin:
			f.loginTopBar(a, p)
			f.webContainer(true)
		case followPhaseSyncing:
			if f.showWeb && (f.web != nil || f.testWeb != nil) {
				f.webContainer(true)
				f.syncBottomBar(p)
			} else {
				// 收起网页但保持挂载：.Hidden(true) 不销毁页面，JS 定时器与 EvalContext 实测继续运行。
				f.webContainer(false)
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(32)).Children(func() {
					f.syncCard(a, p)
				})
			}
		case followPhasePreview:
			f.webContainer(false)
			f.previewView(a)
		case followPhaseManual:
			f.webContainer(false)
			f.manualView(a, p)
		}
	})
}

func (f *followImport) webContainer(show bool) {
	ui.Box().Key("follow-web-container").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Hidden(!show).Children(func() {
		if f.web != nil {
			ui.WebView(f.web).Style(s.Width(s.Fill), s.Height(s.Fill))
		} else if f.testWeb != nil {
			ui.WebView(f.testWeb).Style(s.Width(s.Fill), s.Height(s.Fill))
		}
	})
}

func (f *followImport) syncBottomBar(p palette) {
	ui.Row().Style(s.Height(56), s.NoShrink(true), s.Padding(0, 20), s.Gap(12), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.line), s.Background(p.bg)).Children(func() {
		prog := f.progress
		ui.ProgressBar(syncBarValue(prog)).Style(s.Width(160))
		ui.Text(syncStatusLine(prog)).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(p.text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		ui.Button("收起网页").Style(s.Height(28), s.FontSize(12)).OnClick(func() {
			f.showWeb = false
			f.panel.refresh()
		})
	})
}

func (f *followImport) loginTopBar(a *app, p palette) {
	ui.Row().Style(s.Height(56), s.NoShrink(true), s.Padding(0, 22), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Text("登录"+f.source.Name()+"账号").Style(s.FontSize(16), s.FontWeight(600), s.TextColor(p.text), s.NoShrink(true))
		ui.Text("登录后将自动同步你的关注列表，无需手动操作").Style(s.FontSize(12.5), s.TextColor(p.muted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		ui.Button("从链接 / 网页文件导入").Style(s.Height(30), s.FontSize(12)).OnClick(func() {
			f.startManual(a)
		})
	})
}

func (f *followImport) syncCard(a *app, p palette) {
	ui.Column().Style(s.Align(s.Center), s.Gap(18)).Children(func() {
		prog := f.progress
		ui.Text("正在同步"+prog.Platform.Name()+"关注…").Style(s.FontSize(22), s.FontWeight(650), s.TextColor(p.text))
		ui.Text(syncDetailLine(prog)).Style(s.FontSize(14), s.TextColor(p.muted)).Label("同步进度详情")
		ui.ProgressBar(syncBarValue(prog)).Style(s.Width(360), s.Height(6))

		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Button("查看网页").Style(s.Height(32), s.FontSize(12.5)).OnClick(func() {
				f.showWeb = true
				f.panel.refresh()
			})
			if len(f.rooms) > 0 {
				ui.PrimaryButton(fmt.Sprintf("先去勾选（已发现 %d 位）", len(f.rooms))).Style(s.Height(32), s.FontSize(12.5)).OnClick(func() {
					f.stopSyncRun()
					f.progress.Phase = followPhasePreview
					f.progress.Message = ""
					f.preview = true
					f.panel.refresh()
				})
			}
			ui.Button("从链接 / 文件导入").Style(s.Height(32), s.FontSize(12.5)).OnClick(func() {
				f.startManual(a)
			})
			ui.Button("取消").Style(s.Height(32), s.FontSize(12.5)).OnClick(func() { f.win.Close() })
		})
		if f.progress.Message != "" {
			ui.Text(f.progress.Message).Style(s.FontSize(12), s.TextColor(p.faint)).Label("同步状态提示")
		}
	})
}

func syncStatusLine(prog followProgress) string {
	if prog.TotalPage > 0 {
		return fmt.Sprintf("正在同步… 第 %d/%d 页，已发现 %d 位主播", max(prog.CurrentPage, 1), prog.TotalPage, prog.Discovered)
	}
	return fmt.Sprintf("正在同步… 已发现 %d 位主播", prog.Discovered)
}

func syncDetailLine(prog followProgress) string {
	if prog.TotalPage > 0 {
		return fmt.Sprintf("第 %d / %d 页 · 已发现 %d 位主播", max(prog.CurrentPage, 1), prog.TotalPage, prog.Discovered)
	}
	if prog.Discovered > 0 {
		return fmt.Sprintf("已发现 %d 位主播，正在读取后续内容…", prog.Discovered)
	}
	return "正在读取关注列表，请稍候…"
}

func syncBarValue(prog followProgress) float64 {
	if prog.TotalPage > 0 {
		return float64(max(prog.CurrentPage, 1)) / float64(prog.TotalPage)
	}
	return -1
}

func (f *followImport) manualView(a *app, p palette) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(28, 32, 24, 32), s.Gap(18), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(680), s.Gap(10)).Children(func() {
			ui.Text("从链接 / 网页文件导入").Style(s.FontSize(20), s.FontWeight(650), s.TextColor(p.text))
			ui.Text("在自己常用的浏览器里登录关注页，保存网页或复制链接，拖到这里即可识别。").Style(s.FontSize(13), s.TextColor(p.muted))
		})
		// 粘贴链接输入区 + 识别按钮
		box := ui.Column().Style(s.Width(680), s.Gap(12), s.Padding(20), s.Radius(12), s.Background(p.soft))
		box.Children(func() {
			ui.Text("粘贴直播间链接（每行一个，或直接混在文字里）").Style(s.FontSize(12.5), s.TextColor(p.muted))
			ui.TextInput(model(&f.pasteText)).Multiline(true).Placeholder("例如：https://live.bilibili.com/12345\nhttps://www.douyu.com/12345").Label("粘贴直播间链接").Style(s.Width(s.Fill), s.Height(120), s.FontSize(13))
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.PrimaryButton("识别链接并预览").Disabled(f.manualBusy).OnClick(func() {
					c := newFollowCollector()
					textLinkRooms(f.pasteText, c)
					htmlAnchorRooms([]byte(f.pasteText), c)
					rooms := c.rooms
					if len(rooms) == 0 {
						f.manualHint = "没有识别到直播间链接，请检查后再试"
						f.panel.refresh()
						return
					}
					f.add(rooms)
					f.showFollowed = true
					f.progress.Phase = followPhasePreview
					f.progress.Message = ""
					f.panel.refresh()
				})
				ui.Button("从剪贴板读取").Disabled(f.manualBusy).OnClick(func() {
					rooms := roomsFromClipboard()
					if len(rooms) == 0 {
						f.manualHint = "剪贴板里没有识别到直播间链接"
					} else {
						f.add(rooms)
						f.showFollowed = true
						f.progress.Phase = followPhasePreview
						f.progress.Message = ""
					}
					f.panel.refresh()
				})
				ui.Box().Style(s.Grow(1))
				ui.Button("选择网页文件…").Style(s.Height(30), s.FontSize(12.5)).OnClick(func() {
					f.pickFiles(a)
				})
			})
		})
		// 文件与自动监听区域
		ui.Column().Style(s.Width(680), s.Gap(12)).Children(func() {
			ui.Text("也可以直接把浏览器保存的 .html 关注页文件或 .txt 链接文件拖进这个窗口。").Style(s.FontSize(12.5), s.TextColor(p.muted))
			if f.manualHint != "" {
				ui.Text(f.manualHint).Style(s.FontSize(12.5), s.TextColor(p.text)).Label("手动导入提示")
			}
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				if f.clipboardWatch {
					ui.Button("关闭剪贴板自动识别").OnClick(func() {
						f.stopClipboardWatch()
						f.panel.refresh()
					})
					ui.Text("已开启：复制链接会自动加入列表").Style(s.FontSize(12), s.TextColor(p.muted))
				} else {
					ui.Button("开启剪贴板自动识别").OnClick(func() {
						f.startClipboardWatch()
						f.panel.refresh()
					})
				}
				ui.Box().Style(s.Grow(1))
				if len(f.rooms) > 0 {
					ui.PrimaryButton(fmt.Sprintf("预览已识别的 %d 个直播间", len(f.rooms))).OnClick(func() {
						f.showFollowed = true
						f.progress.Phase = followPhasePreview
						f.progress.Message = ""
						f.panel.refresh()
					})
				}
				if f.source != "" {
					ui.Button("返回自动同步").OnClick(func() { f.resumeSync(a) })
				}
			})
		})
	})
}

func (f *followImport) previewView(a *app) {
	c := ui.Current()
	p := colors(c.Theme())
	existing := f.existingFavorites(a)
	followedCount := 0
	for _, r := range f.rooms {
		if existing[roomKey(r)] {
			followedCount++
		}
	}
	showFollowed := f.showFollowed
	if followedCount == 0 {
		showFollowed = true
	}

	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		// 顶部简洁工具栏
		ui.Row().Style(s.Height(58), s.NoShrink(true), s.Padding(0, 20), s.Gap(10), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.line)).Children(func() {
			query := f.querySignal()
			ui.TextInput(query).Placeholder("搜索主播或房间号").Label("搜索预览直播间").Style(s.Width(220), s.Height(32), s.FontSize(12.5))
			if followedCount > 0 {
				label := fmt.Sprintf("显示已关注（%d）", followedCount)
				if f.showFollowed {
					label = fmt.Sprintf("隐藏已关注（%d）", followedCount)
				}
				ui.Button(label).Style(s.Height(30), s.FontSize(12)).OnClick(func() {
					f.showFollowed = !f.showFollowed
					f.panel.refresh()
				})
			}
			ui.Box().Style(s.Grow(1))
			ui.Button("全选").Style(s.Height(30), s.FontSize(12)).OnClick(func() {
				rows := f.previewFilter(existing, query.Peek(), showFollowed)
				for _, r := range rows {
					if key := roomKey(r); !existing[key] && f.selected[key] != nil {
						f.selected[key].Set(true)
					}
				}
			})
			ui.Button("取消全选").Style(s.Height(30), s.FontSize(12)).OnClick(func() {
				rows := f.previewFilter(existing, query.Peek(), showFollowed)
				for _, r := range rows {
					if key := roomKey(r); !existing[key] && f.selected[key] != nil {
						f.selected[key].Set(false)
					}
				}
			})
			if f.source != "" {
				ui.Button("重新同步").Style(s.Height(30), s.FontSize(12)).Disabled(f.web == nil).OnClick(func() {
					f.restartSync(a)
				})
				ui.Button("从链接 / 文件添加").Style(s.Height(30), s.FontSize(12)).OnClick(func() { f.startManual(a) })
			}
		})

		// 列表与空态统一放进一个 Dynamic，跟随搜索词变化同时刷新。
		if f.previewScroll == nil {
			f.previewScroll = ui.NewScrollState()
		}
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				rows := f.previewFilter(existing, f.querySignal().Get(), f.showFollowed || followedCount == 0)
				if len(rows) == 0 {
					msg := "没有匹配的直播间"
					if len(f.rooms) == 0 {
						msg = "还没有发现直播间，请确认已登录并打开了关注页"
					} else if !f.showFollowed && followedCount == len(f.rooms) {
						msg = "这些主播都已经在你的关注列表里了，没有需要新增的关注"
					}
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(msg).Style(s.FontSize(14), s.TextColor(p.muted)).Label("预览空状态提示")
					})
					return
				}
				ui.List(rows, func(room platforms.Room) string { return roomKey(room) }, func(room platforms.Room, _ ui.ListRow) {
					key := roomKey(room)
					ui.Row().Style(s.Width(s.Fill), s.Height(46), s.Gap(14), s.Align(s.Center), s.Padding(0, 18), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.line)).Children(func() {
						if existing[key] {
							ui.Text("已关注").Style(s.FontSize(12), s.TextColor(p.muted), s.Width(48), s.NoShrink(true))
							ui.Text(room.Anchor).Style(s.Grow(1), s.SingleLine(true), s.MinWidth(0), s.TextColor(p.muted))
						} else {
							ui.Checkbox(f.selected[key], room.Anchor).Label("导入 "+room.Platform.Name()+" "+room.ID).Style(s.Grow(1), s.MinWidth(0))
						}
						ui.Text(room.Platform.Name()+" · "+room.ID).Style(s.FontSize(12), s.TextColor(p.muted), s.NoShrink(true))
					})
				}).RowHeight(47).TrackScroll(f.previewScroll).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(0, 8))
			})
		})

		// 底部主操作栏
		ui.Row().Style(s.Height(66), s.NoShrink(true), s.Padding(0, 20), s.Gap(12), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.line)).Children(func() {
			ui.Dynamic(func() {
				count := len(f.pendingRooms(existing))
				text := fmt.Sprintf("已选 %d 位新主播", count)
				ui.Text(text).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(p.text), s.Grow(1)).Label("待导入计数")
			})
			ui.Button("取消").Style(s.Height(32), s.FontSize(12.5)).OnClick(func() { f.win.Close() })
			ui.PrimaryButton(func() string {
				n := len(f.pendingRooms(existing))
				if n == 0 {
					return "导入新主播"
				}
				return fmt.Sprintf("导入 %d 位新主播", n)
			}).Disabled(func() bool { return len(f.pendingRooms(existing)) == 0 }).Label("确认导入新主播").Style(s.Height(36), s.FontSize(13.5), s.Padding(0, 18)).OnClick(func() {
				if _, err := f.commitImport(a, f.pendingRooms(existing)); err != nil {
					ui.Current().Toast("保存失败，原关注未变更")
					return
				}
				if f.win != nil {
					f.win.Close()
				}
			})
		})
	})
}
