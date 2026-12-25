//go:build darwin || windows

package app

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/accounts"
	"live-mygo/internal/platforms"
)

func (a *app) loginWindow(platform platforms.Platform) {
	session := mygo.NewEphemeralSession()
	var web *mygo.WebView
	var win *mygo.Window
	panel := &viewState{}
	message := "在官方页面完成登录后保存"
	saving := false
	win = mygo.NewWindow(mygo.WindowOptions{Title: platform.Name() + "登录 · Live MyGo", Width: 1000, Height: 760, MinWidth: 760, MinHeight: 560, TitleBarStyle: mygo.TitleBarHidden, BackgroundColor: "light-dark(#ffffff, #171719)", Parent: a.accountWin, Content: ui.View(func() {
		mountView(panel, func() {
			c := ui.Current()
			a.applyTheme()
			ui.Shortcut(ui.Cmd, ui.KeyW, func() { defer redraw(); win.Close() })
			p := colors(c.Theme())
			bar := c.TitleBar().Get()
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bg)).Children(func() {
				ui.Row().Style(s.Height(48), s.Padding(0, titlebarRight(16), 0, max(bar.Left+10, float32(16))), s.Gap(8), s.Align(s.Center)).DragWindow().Children(func() {
					if web != nil {
						iconButton(iconBack, "返回").Disabled(!web.Page().CanGoBack()).OnClick(func() {
							defer redraw()
							web.Page().GoBack()
						})
						iconButton(iconRefresh, "重新加载").OnClick(func() {
							defer redraw()
							web.Page().Reload()
						})
					}
					ui.Text(platform.Name()).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text))
					ui.Box().Style(s.Grow(1))
					ui.Text(message).Style(s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true), s.MaxWidth(390))
					ui.PrimaryButton("完成并保存").Style(s.Height(30), s.FontSize(12)).Disabled(web == nil || saving).OnClick(func() {
						defer redraw()
						saving, message = true, "正在保存登录"
						go func() {
							cookies, err := session.Cookies.List(mygo.CookieFilter{Domain: platform.Domain()})
							var saved []accounts.Cookie
							for _, v := range cookies {
								saved = append(saved, accounts.Cookie{Name: v.Name, Value: v.Value, Domain: v.Domain, Path: v.Path, Expires: v.Expires, Secure: v.Secure, HTTPOnly: v.HTTPOnly})
							}
							if err == nil && platform == platforms.Qie && !accounts.HasLogin(platform, saved) {
								ctx, cancel := context.WithTimeout(a.ctx, 4*time.Second)
								var value any
								value, err = web.Page().EvalContext(ctx, qieLoginStorageScript)
								cancel()
								if data, ok := value.(map[string]any); ok {
									for _, name := range []string{"token", "tokenId", "uid"} {
										if value, ok := data[name].(string); ok && value != "" {
											saved = append(saved, accounts.Cookie{Name: name, Value: value, Domain: ".qie.tv", Path: "/", Secure: true, HTTPOnly: true})
										}
									}
								}
							}
							if err == nil {
								err = a.vault.Save(platform, saved)
							}
							win.Update(func() {
								defer panel.refresh()
								saving = false
								if err != nil {
									message = err.Error()
									return
								}
								a.refreshAccountStatus()
								if a.accountWin != nil && !a.accountWin.IsDestroyed() {
									a.settingsPanel.refresh()
									a.accountWin.Invalidate()
								}
								a.refreshUI()
								a.win.Invalidate()
								win.Close()
							})
						}()
					})
				})
				ui.Box().Style(s.Height(1), s.Background(p.line))
				if web != nil {
					ui.WebView(web).Style(s.Grow(1))
				} else {
					ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Spinner().Style(s.Width(18), s.Height(18)) })
				}
			})
		})
	})})
	var err error
	web, err = win.NewWebView(mygo.WebViewOptions{Page: mygo.PageOptions{Session: session, Untrusted: true}})
	if err == nil {
		restrictAccountPage(web, platform)
		err = web.Page().LoadURL(platform.LoginURL())
	}
	if err != nil {
		message = "登录页面打开失败"
	}
	panel.refresh()
	win.Invalidate()
}

// 新官网将 token 放在自己的 localStorage 中，读取后沿用本机加密账号存储。
const qieLoginStorageScript = `
if (location.protocol !== "https:" || !["www.qie.tv", "qie.tv"].includes(location.hostname)) return null;
const account = JSON.parse(localStorage.getItem("QieNext::") || "{}");
return {token: String(account.token || ""), tokenId: String(account.tokenId || ""), uid: String(account.uid || "")};`
