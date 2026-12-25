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
			m.Item("从" + p.Name() + "关注页读取").OnClick(func() { a.openFollowImport(p, nil) })
		}
		m.Separator()
		m.Item("从剪贴板导入直播间链接").OnClick(func() {
			data, err := mygo.Clipboard.Read(transfer.URIList, transfer.HTML, transfer.Text)
			if err != nil {
				ui.Current().Toast("无法读取剪贴板")
				return
			}
			rooms := clipboardRooms(data)
			if len(rooms) == 0 {
				ui.Current().Toast("请先复制一个或多个直播间链接")
				return
			}
			a.openFollowImport("", rooms)
		})
	})
}

type followImport struct {
	source         platforms.Platform
	win            *mygo.Window
	web            *mygo.WebView
	session        *mygo.Session
	ctx            context.Context
	panel          viewState
	rooms          []platforms.Room
	selected       map[string]*ui.Signal[bool]
	previewScroll  *ui.ScrollState
	query          *ui.Signal[string]
	message        string
	busy, preview  bool
	clipboardWatch bool
	clipboardOff   func()
	scrolling      bool
	scrollStop     chan struct{}
	scrollInterval time.Duration
	// 自动同步状态机（阶段与进度在 UI 线程提交）。
	phase           followPhase
	progress        followProgress
	autoSyncStarted bool
	pollInterval    time.Duration
	loginInterval   time.Duration
	// 测试注入点：默认走 web.Page().EvalContext、win.Update、会话 Cookie 与 Vault。
	eval        func(context.Context, string) (any, error)
	dispatch    func(func())
	cookiesFn   func() ([]accounts.Cookie, error)
	navigateFn  func(string)
	saveLoginFn func(platforms.Platform, []accounts.Cookie) error
	probeFn     func() (followSnapshot, error)
	onProgress  func(followProgress)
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

func (f *followImport) filteredRooms(query string) []platforms.Room {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return f.rooms
	}
	out := make([]platforms.Room, 0, len(f.rooms))
	for _, r := range f.rooms {
		if strings.Contains(strings.ToLower(r.Anchor), q) || strings.Contains(strings.ToLower(r.ID), q) ||
			strings.Contains(strings.ToLower(r.Platform.Name()), q) || strings.Contains(strings.ToLower(string(r.Platform)), q) {
			out = append(out, r)
		}
	}
	return out
}

func (a *app) openFollowImport(p platforms.Platform, rooms []platforms.Room) {
	if a.followWin != nil && !a.followWin.IsDestroyed() {
		a.followWin.Focus()
		return
	}
	f := &followImport{source: p, selected: map[string]*ui.Signal[bool]{}, busy: p != ""}
	f.add(rooms)
	ctx, cancel := context.WithCancel(a.ctx)
	f.ctx = ctx
	f.win = mygo.NewWindow(mygo.WindowOptions{Title: "导入关注 · Live MyGo", Width: 980, Height: 720, MinWidth: 780, MinHeight: 480, Parent: a.win,
		Content: ui.View(func() {
			ui.Shortcut(ui.Cmd, ui.KeyW, func() { f.win.Close() })
			ui.Shortcut(0, ui.KeyEscape, func() {
				if f.preview && f.web != nil && len(f.rooms) < maxImportRooms {
					f.preview = false
					f.panel.refresh()
				} else {
					f.win.Close()
				}
			})
			mountView(&f.panel, func() { a.applyTheme(); f.view(a) })
		})})
	a.followWin, a.followPlatform = f.win, p
	f.win.OnClosed(func() {
		f.stopScroll()
		f.stopClipboardWatch()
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
	var err error
	f.web, err = f.win.NewWebView(mygo.WebViewOptions{Page: mygo.PageOptions{Session: session, Untrusted: true, PreloadScript: followCaptureScript}})
	if err != nil {
		f.busy = false
		f.message = "无法打开关注页，可从剪贴板导入链接或拖入整页 HTML 文件"
		f.panel.refresh()
		return
	}
	restrictAccountPage(f.web, p)
	f.panel.refresh()
	go func() {
		cookies, err := a.vault.Load(p)
		reuse := err == nil && accounts.HasLogin(p, cookies)
		if reuse {
			for _, c := range cookies {
				if ctx.Err() != nil {
					return
				}
				err = session.Cookies.Set(mygo.Cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Expires: c.Expires, Secure: c.Secure, HTTPOnly: c.HTTPOnly})
				if err != nil {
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
			f.busy = false
			// 先装好导航限制并恢复会话，避免匿名首屏和登录后的请求互相覆盖。
			target := followURL(p)
			if initial == followPhaseLogin {
				target = p.LoginURL()
			}
			if loadErr := f.web.Page().LoadURL(target); loadErr != nil {
				f.message = "页面加载失败，请重试"
			}
			f.panel.refresh()
			// 已保存登录：直接打开关注页并自动同步；未登录/已过期：在登录页等待，登录后自动保存并继续。
			f.startAutoSync(a, initial, "")
		})
	}()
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

func (f *followImport) read() {
	f.busy = true
	f.message = "正在读取本页…"
	f.panel.refresh()
	go func() {
		req, cancel := context.WithTimeout(f.ctx, 6*time.Second)
		defer cancel()
		result, err := f.evaluate(req, followPageScript)
		if f.ctx.Err() != nil {
			return
		}
		f.post(func() {
			if f.ctx.Err() != nil {
				return
			}
			defer f.panel.refresh()
			f.busy = false
			if err != nil {
				f.message = "读取失败，请等页面载入后重试"
				return
			}
			read, err := followPageResult(f.source, result)
			if err != nil {
				f.message = err.Error()
				return
			}
			added, dup := f.add(read.Rooms)
			f.message = fmt.Sprintf("本页识别 %d 个（旁路捕获 %d）：新增 %d，重复 %d，已跳过 %d", len(read.Rooms), read.Captured, added, dup, read.Skipped)
		})
	}()
}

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
			added, dup := f.add(rooms)
			f.message = fmt.Sprintf("剪贴板追加：新增 %d，重复 %d", added, dup)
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

func (f *followImport) saveLogin(a *app) {
	if f.session == nil || f.source == "" {
		return
	}
	f.busy = true
	f.message = "正在保存登录…"
	f.panel.refresh()
	go func() {
		cookies, err := f.session.Cookies.List(mygo.CookieFilter{Domain: f.source.Domain()})
		var saved []accounts.Cookie
		for _, v := range cookies {
			saved = append(saved, accounts.Cookie{Name: v.Name, Value: v.Value, Domain: v.Domain, Path: v.Path, Expires: v.Expires, Secure: v.Secure, HTTPOnly: v.HTTPOnly})
		}
		if err == nil {
			err = a.vault.Save(f.source, saved)
		}
		f.post(func() {
			f.busy = false
			if err != nil {
				f.message = "保存登录失败：" + err.Error()
			} else {
				a.refreshAccountStatus()
				f.message = "已保存" + f.source.Name() + "登录"
			}
			f.panel.refresh()
		})
	}()
}

func (f *followImport) finishImported(rooms []platforms.Room, source string) {
	defer f.panel.refresh()
	f.busy = false
	if len(rooms) == 0 {
		f.message = source + "里没有找到直播间链接"
		return
	}
	added, dup := f.add(rooms)
	f.message = fmt.Sprintf("%s读取 %d 个：新增 %d，重复 %d", source, len(rooms), added, dup)
}

func (f *followImport) importFiles(paths []string) {
	if len(paths) == 0 {
		return
	}
	f.busy = true
	f.message = "正在读取拖入的文件…"
	f.panel.refresh()
	go func() {
		rooms := followFileRooms(paths, nil)
		f.post(func() {
			if f.ctx.Err() != nil {
				return
			}
			f.finishImported(rooms, "拖入文件")
		})
	}()
}

func (f *followImport) importDropped(data transfer.Data) {
	f.busy = true
	f.message = "正在解析拖入内容…"
	f.panel.refresh()
	go func() {
		rooms := droppedFollowRooms(data)
		f.post(func() {
			if f.ctx.Err() != nil {
				return
			}
			f.finishImported(rooms, "拖入内容")
		})
	}()
}

func (f *followImport) view(a *app) {
	p := colors(ui.Current().Theme())
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bg)).OnDataDrop(followLinkDropOptions, func(drop transfer.Drop) {
		f.importDropped(drop.Data)
	}).Children(func() {
		if f.preview {
			f.previewView(a)
			return
		}
		ui.Row().Style(s.Height(54), s.Padding(0, 16), s.Align(s.Center), s.Gap(10)).Children(func() {
			tip := f.message
			if tip == "" {
				tip = "登录后读取当前页，翻页可继续添加；可拖入整页 .html 文件。"
			}
			ui.Text(tip).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.TextColor(p.muted)).Tooltip(tip)
			if f.web == nil {
				return
			}
			for _, target := range []struct{ label, link string }{{"登录", f.source.LoginURL()}, {"关注页", followURL(f.source)}} {
				ui.Button(target.label).Disabled(f.busy).OnClick(func() {
					f.message = ""
					if f.web.Page().LoadURL(target.link) != nil {
						f.message = "页面加载失败，请重试"
					}
					f.panel.refresh()
				})
			}
			scrollLabel := "自动滚动"
			if f.scrolling {
				scrollLabel = "停止滚动"
			}
			ui.Button(scrollLabel).Disabled(f.busy).OnClick(func() {
				f.toggleAutoScroll()
			})
			if f.session != nil {
				ui.Button("保存登录").Disabled(f.busy).OnClick(func() { f.saveLogin(a) })
			}
			if f.clipboardWatch {
				ui.Button("停止监听剪贴板").OnClick(func() {
					f.stopClipboardWatch()
					f.panel.refresh()
				})
			} else {
				ui.Button("监听剪贴板").OnClick(func() {
					f.startClipboardWatch()
					f.panel.refresh()
				})
			}
			if len(f.rooms) > 0 {
				ui.Button(fmt.Sprintf("预览 (%d)", len(f.rooms))).Disabled(f.busy).OnClick(func() { f.preview = true; f.panel.refresh() })
			}
			ui.PrimaryButton("读取本页").Disabled(f.busy).OnClick(func() { f.read() })
		})
		if f.web != nil {
			ui.WebView(f.web).Style(s.Grow(1), s.MinHeight(0))
		}
	})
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

func (f *followImport) previewView(a *app) {
	p := colors(ui.Current().Theme())
	existing := map[string]bool{}
	for _, r := range a.library.Favorites {
		existing[roomKey(r)] = true
	}
	query := f.querySignal()
	selected := func() []platforms.Room {
		var rooms []platforms.Room
		for _, r := range f.rooms {
			if k := roomKey(r); !existing[k] && f.selected[k].Get() {
				rooms = append(rooms, r)
			}
		}
		return rooms
	}
	ui.Row().Style(s.Height(56), s.Padding(0, 18), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text(fmt.Sprintf("识别到 %d 个直播间", len(f.rooms))).Style(s.FontSize(15), s.FontWeight(600), s.NoShrink(true))
		ui.TextInput(query).Placeholder("搜索主播或房间号").Label("搜索预览直播间").Style(s.Width(210), s.Height(32), s.FontSize(12))
		ui.Button("清空已读取").OnClick(func() {
			f.rooms = nil
			f.selected = map[string]*ui.Signal[bool]{}
			f.preview = false
			f.message = "已清空读取结果，可重新读取或导入"
			f.panel.refresh()
		})
		for _, on := range []bool{true, false} {
			label := "全选"
			if !on {
				label = "取消全选"
			}
			ui.Button(label).OnClick(func() {
				for _, r := range f.filteredRooms(query.Peek()) {
					if key := roomKey(r); !existing[key] && f.selected[key] != nil {
						f.selected[key].Set(on)
					}
				}
			})
		}
	})
	// 最多 1000 行使用虚拟化 List 而非 ScrollView 全量构建；复用单个滚动位置状态。
	if f.previewScroll == nil {
		f.previewScroll = ui.NewScrollState()
	}
	ui.Dynamic(func() {
		visible := f.filteredRooms(query.Get())
		if len(visible) == 0 {
			ui.Text("没有匹配的直播间").Style(s.Grow(1), s.FontSize(13), s.TextColor(p.muted), s.Padding(24, 18, 0, 18))
			return
		}
		ui.List(visible, func(room platforms.Room) string { return roomKey(room) }, func(room platforms.Room, _ ui.ListRow) {
			key := roomKey(room)
			ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Gap(14), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.line)).Children(func() {
				if existing[key] {
					ui.Text("已关注").Style(s.FontSize(12), s.TextColor(p.muted))
					ui.Text(room.Anchor).Style(s.Grow(1), s.SingleLine(true), s.MinWidth(0))
				} else {
					ui.Checkbox(f.selected[key], room.Anchor).Label("导入 "+room.Platform.Name()+" "+room.ID).Style(s.Grow(1), s.MinWidth(0))
				}
				ui.Text(room.Platform.Name()+" · "+room.ID).Style(s.FontSize(12), s.TextColor(p.muted))
			})
		}).RowHeight(45).TrackScroll(f.previewScroll).Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 18))
	})
	ui.Row().Style(s.Height(60), s.Padding(0, 18), s.Align(s.Center), s.Gap(10)).Children(func() {
		if len(f.rooms) == maxImportRooms {
			ui.Text(fmt.Sprintf("每次最多导入 %d 个，请分批导入", maxImportRooms)).Style(s.FontSize(12), s.TextColor(p.muted))
		} else if f.web != nil {
			ui.Button("返回网页继续读取").OnClick(func() { f.preview = false; f.panel.refresh() })
		}
		ui.Dynamic(func() {
			ui.Text(fmt.Sprintf("已选 %d 个，已有关注将跳过", len(selected()))).Style(s.Grow(1), s.FontSize(12), s.TextColor(p.muted))
		})
		ui.Button("取消").OnClick(func() { f.win.Close() })
		ui.PrimaryButton("确认导入").Disabled(func() bool { return len(selected()) == 0 }).OnClick(func() {
			if _, err := f.commitImport(a, selected()); err != nil {
				ui.Current().Toast("保存失败，原关注未变更")
				return
			}
			f.win.Close()
		})
	})
}
