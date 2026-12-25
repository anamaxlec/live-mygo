//go:build darwin || windows

package app

import (
	"context"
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
	source        platforms.Platform
	win           *mygo.Window
	web           *mygo.WebView
	panel         viewState
	rooms         []platforms.Room
	selected      map[string]*ui.Signal[bool]
	previewScroll *ui.ScrollState
	message       string
	busy, preview bool
}

func (f *followImport) add(rooms []platforms.Room) {
	for _, r := range rooms {
		key := roomKey(r)
		if f.selected[key] != nil {
			continue
		}
		if len(f.rooms) == maxImportRooms {
			break
		}
		f.rooms = append(f.rooms, r)
		f.selected[key] = ui.NewSignal(true)
	}
	f.preview = len(f.rooms) > 0
}

func (a *app) openFollowImport(p platforms.Platform, rooms []platforms.Room) {
	if a.followWin != nil && !a.followWin.IsDestroyed() {
		a.followWin.Focus()
		return
	}
	f := &followImport{source: p, selected: map[string]*ui.Signal[bool]{}, busy: p != ""}
	f.add(rooms)
	ctx, cancel := context.WithCancel(a.ctx)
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
			mountView(&f.panel, func() { a.applyTheme(); f.view(a, ctx) })
		})})
	a.followWin, a.followPlatform = f.win, p
	f.win.OnClosed(func() {
		cancel()
		if a.followWin == f.win {
			a.followWin = nil
			a.followPlatform = ""
		}
	})
	if p == "" {
		return
	}
	session := mygo.NewEphemeralSession()
	var err error
	f.web, err = f.win.NewWebView(mygo.WebViewOptions{Page: mygo.PageOptions{Session: session, Untrusted: true}})
	if err != nil {
		f.busy = false
		f.message = "无法打开关注页，可从剪贴板导入链接"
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
		f.win.Update(func() {
			if ctx.Err() != nil {
				return
			}
			f.busy = false
			// 先装好导航限制并恢复会话，避免匿名首屏和登录后的请求互相覆盖。
			if loadErr := f.web.Page().LoadURL(followURL(p)); loadErr != nil {
				f.message = "页面加载失败，请重试"
			} else if err != nil {
				f.message = "未能恢复登录，请在本窗口登录"
			}
			f.panel.refresh()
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

func (f *followImport) read(ctx context.Context) {
	f.busy = true
	f.message = "正在读取本页…"
	f.panel.refresh()
	go func() {
		req, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		result, err := f.web.Page().EvalContext(req, followPageScript)
		if ctx.Err() != nil {
			return
		}
		f.win.Update(func() {
			if ctx.Err() != nil {
				return
			}
			defer f.panel.refresh()
			f.busy = false
			if err != nil {
				f.message = "读取失败，请等页面载入后重试"
				return
			}
			rooms, err := followPageRooms(f.source, result)
			if err != nil {
				f.message = err.Error()
				return
			}
			f.message = ""
			f.add(rooms)
		})
	}()
}

func (f *followImport) view(a *app, ctx context.Context) {
	p := colors(ui.Current().Theme())
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bg)).Children(func() {
		if f.preview {
			f.previewView(a)
			return
		}
		ui.Row().Style(s.Height(54), s.Padding(0, 16), s.Align(s.Center), s.Gap(10)).Children(func() {
			tip := f.message
			if tip == "" {
				tip = "登录后读取当前页，翻页可继续添加。"
			}
			ui.Text(tip).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12), s.TextColor(p.muted))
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
			if len(f.rooms) > 0 {
				ui.Button(fmt.Sprintf("预览 (%d)", len(f.rooms))).Disabled(f.busy).OnClick(func() { f.preview = true; f.panel.refresh() })
			}
			ui.PrimaryButton("读取本页").Disabled(f.busy).OnClick(func() { f.read(ctx) })
		})
		if f.web != nil {
			ui.WebView(f.web).Style(s.Grow(1), s.MinHeight(0))
		}
	})
}

func (f *followImport) previewView(a *app) {
	p := colors(ui.Current().Theme())
	existing := map[string]bool{}
	for _, r := range a.library.Favorites {
		existing[roomKey(r)] = true
	}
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
		ui.Text(fmt.Sprintf("识别到 %d 个直播间", len(f.rooms))).Style(s.Grow(1), s.FontSize(15), s.FontWeight(600))
		for _, on := range []bool{true, false} {
			label := "全选"
			if !on {
				label = "取消全选"
			}
			ui.Button(label).OnClick(func() {
				for key, sig := range f.selected {
					if !existing[key] {
						sig.Set(on)
					}
				}
			})
		}
	})
	// 最多 1000 行使用虚拟化 List 而非 ScrollView 全量构建；复用单个滚动位置状态。
	if f.previewScroll == nil {
		f.previewScroll = ui.NewScrollState()
	}
	ui.List(f.rooms, func(room platforms.Room) string { return roomKey(room) }, func(room platforms.Room, _ ui.ListRow) {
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
			count, err := a.library.ImportFavorites(selected())
			if err != nil {
				ui.Current().Toast("保存失败，原关注未变更")
				return
			}
			a.favoriteGroup, a.libraryPlatform, a.favoritesLiveOnly = "", "", false
			a.grid = roomListState{}
			a.toast = fmt.Sprintf("已导入 %d 个直播间", count)
			a.refreshUI()
			f.win.Close()
		})
	})
}
