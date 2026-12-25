//go:build darwin || windows

package app

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/library"
	"live-mygo/internal/platforms"
)

func initialPage(state *library.State, opts options) string {
	if opts.platform == string(platforms.FLive) {
		return opts.platform
	}
	if opts.platform != "" {
		return startupPage(opts.platform)
	}
	if state == nil {
		return "home"
	}
	if !state.WelcomeCompleted && opts.room == "" && opts.file == "" {
		return "welcome"
	}
	return startupPage(state.Preferences.StartupPage)
}

func (a *app) finishWelcome() {
	if err := a.library.CompleteWelcome(); err != nil {
		a.toast = "未能保存首次启动状态"
	}
	a.openPage("home")
}

func (a *app) welcomeView() {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Shortcut(ui.Cmd, ui.KeyComma, a.accountsWindow)
	ui.Shortcut(ui.Cmd, ui.KeyW, func() { defer redraw(); a.win.Close() })
	ui.Shortcut(0, ui.KeyEscape, a.finishWelcome)
	ui.Column().Key("welcome").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bg)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(watchHeaderHeight), s.NoShrink(true)).DragWindow()
		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 36, 38, 36), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Row().Style(s.Width(844), s.MaxWidth(s.Percent(100)), s.Gap(42), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Width(286), s.NoShrink(true), s.Gap(14)).Children(func() {
					playfulMascot()
					ui.Text("欢迎使用 Live MyGo").Style(s.FontSize(28), s.FontWeight(650), s.TextColor(p.text))
					ui.Text("登录对应平台后，可以使用账号支持的画质。").Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(p.muted))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(14)).Children(func() {
					ui.Text("登录平台账号").Style(s.FontSize(17), s.FontWeight(600), s.TextColor(p.text))
					ui.Column().Style(s.Width(s.Fill), s.Radius(12), s.Background(p.soft), s.Padding(15, 16), s.Gap(14)).Children(func() {
						for i, step := range [][2]string{
							{"选择平台", "打开账号设置，在对应平台一行点「登录」。"},
							{"在官网登录", "按官网提示完成登录，然后留在登录窗口。"},
							{"保存登录状态", "点右上角「完成并保存」，看到「Cookie 已保存」即可。"},
						} {
							ui.Row().Key(i).Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
								ui.Box().Style(s.Width(23), s.Height(23), s.NoShrink(true), s.Radius(7), s.Background(p.bg), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
									ui.Text(strconv.Itoa(i+1)).Style(s.FontSize(11), s.FontWeight(650), s.TextColor(p.accent))
								})
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
									ui.Text(step[0]).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(p.text))
									ui.Text(step[1]).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(p.muted))
								})
							})
						}
					})
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						ui.Text("Cookie 加密保存在本机，只随对应平台的请求发送。").Style(s.FontSize(11.5), s.TextColor(p.muted))
						ui.Text("已有 Cookie 可在账号设置里直接导入。").Style(s.FontSize(11.5), s.TextColor(p.muted))
					})
					ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
						ui.PrimaryButton("打开账号设置").Label("打开账号设置").Style(s.Grow(1), s.Basis(0), s.Height(34), s.Radius(7), s.BorderWidth(1), s.BorderColor(p.accent)).OnClick(func() {
							defer redraw()
							a.accountsWindow()
						})
						ui.Button("进入首页").Label("进入首页").Style(s.Grow(1), s.Basis(0), s.Height(34), s.Radius(7)).OnClick(func() {
							defer redraw()
							a.finishWelcome()
						})
					})
				})
			})
		})
	})
}
