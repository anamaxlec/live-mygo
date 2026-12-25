//go:build darwin || windows

package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/library"
	"live-mygo/internal/platforms"
)

func compactSwitch(label string, value bool, save func(bool)) {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Row().Style(s.Height(35), s.Padding(0, 3, 0, 3), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(p.text), s.Grow(1))
		switchValue(&value, label).OnChange(func() {
			defer redraw()
			save(value)
		})
	})
}
func compactSlider(label string, value, lo, hi float64, display string, save func(float64)) {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Column().Style(s.Gap(6), s.Padding(8, 3)).Children(func() {
		ui.Row().Children(func() {
			ui.Text(label).Style(s.FontSize(11.5), s.TextColor(p.text), s.Grow(1))
			ui.Text(display).Style(s.FontSize(10.5), s.TextColor(p.muted))
		})
		sliderValue(&value, lo, hi).Style(s.Width(s.Fill), s.Height(20)).Label(label).OnChange(func() {
			save(value)
		})
	})
}

func (a *app) chatSettingsPopover(anchor ui.Element) {
	c := ui.Current()
	p := colors(c.Theme())
	animatedPopover(anchor, &a.chatSettingsOpen, false, func(panel ui.Element) {
		panel.Style(s.Width(260))
		panel.Label("弹幕列表选项面板")
		floatingPanel(panel, p)
		_, height := viewSize(c)
		ui.ScrollView().Key("chat-preferences").Style(s.MaxHeight(max(160, height-170))).Children(func() { a.chatSettingsContent(false) })
	})
}

func (a *app) chatSettingsContent(full bool) {
	c := ui.Current()
	if a.library == nil {
		return
	}
	p := colors(c.Theme())
	prefs := a.library.Preferences
	divider := func() {
		if full {
			settingsDivider()
		}
	}
	appearance := func() {
		style := "气泡"
		if prefs.ChatCompact {
			style = "紧凑"
		}
		preferenceSelect(full, "列表样式", &style, []string{"气泡", "紧凑"}, func() {
			next := a.library.Preferences
			next.ChatCompact = style == "紧凑"
			a.savePreferences(next)
		})
		divider()
		preferenceSlider(full, "文字大小", prefs.ChatSize, 11, 16, fmt.Sprintf("%.0f", prefs.ChatSize), func(v float64) { next := a.library.Preferences; next.ChatSize = v; a.previewPreferences(next) })
		divider()
		preferenceSwitch(full, "显示接收时间", prefs.ChatTime, func(v bool) { next := a.library.Preferences; next.ChatTime = v; a.savePreferences(next) })
		divider()
		preferenceSwitch(full, "显示粉丝牌", prefs.ChatBadges, func(v bool) { next := a.library.Preferences; next.ChatBadges = v; a.savePreferences(next) })
	}
	connection := func() {
		preferenceSwitch(full, "显示弹幕连接提示", prefs.ChatConnection, func(v bool) { next := a.library.Preferences; next.ChatConnection = v; a.savePreferences(next) })
	}
	filter := func() {
		preferenceSwitch(full, "屏蔽规则", prefs.FilterEnabled, func(v bool) {
			next := a.library.Preferences
			next.FilterEnabled = v
			a.savePreferences(next)
			a.clearFlyingChat()
		})
		divider()
		preferenceSwitch(full, "过滤重复消息", prefs.FilterDuplicates, func(v bool) { next := a.library.Preferences; next.FilterDuplicates = v; a.savePreferences(next) })
		divider()
		preferenceAction(full, "关键词与用户屏蔽").OnClick(func() {
			defer redraw()
			a.chatSettingsOpen = false
			a.filterWindow()
		})
	}
	if full {
		ui.Column().Style(s.Width(s.Fill), s.Gap(settingsSectionGap)).Children(func() {
			settingsGroup("显示", func() {
				preferenceSwitch(true, "显示弹幕列表", prefs.ChatPanel, func(v bool) {
					next := a.library.Preferences
					next.ChatPanel = v
					a.savePreferences(next)
					a.fitWindowToVideo(false)
				})
				settingsDivider()
				appearance()
			})
			settingsGroup("连接", connection)
			settingsGroup("屏蔽", filter)
		})
		return
	}
	ui.Column().Style(s.Gap(3)).Children(func() {
		ui.Text("弹幕列表").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text), s.Padding(0, 3, 10, 3))
		appearance()
		ui.Box().Style(s.Height(1), s.Margin(7, 0, 7, 0), s.Background(p.line))
		connection()
		ui.Box().Style(s.Height(1), s.Margin(7, 0, 7, 0), s.Background(p.line))
		filter()
		ui.Button("全部弹幕列表设置").Style(s.Width(s.Fill), s.Height(29), s.FontSize(11.5), s.Margin(8, 0, 0, 0)).OnClick(func() {
			defer redraw()
			a.chatSettingsOpen = false
			a.settingsWindow(settingsChat)
		})
	})
}

func (a *app) blockChatUser(msg platforms.ChatMessage) {
	if a.library == nil {
		return
	}
	next := a.library.Preferences
	entry := library.BlockedUser{Platform: a.targetRoom.Platform, ID: msg.UserID, Name: msg.User}
	for _, user := range next.BlockedUsers {
		if user.Platform == entry.Platform && ((entry.ID != "" && user.ID == entry.ID) || (entry.ID == "" && strings.EqualFold(user.Name, entry.Name))) {
			return
		}
	}
	next.BlockedUsers = append(append([]library.BlockedUser(nil), next.BlockedUsers...), entry)
	next.FilterEnabled = true
	a.savePreferences(next)
	a.clearFlyingChat()
	a.toast = "已在本机屏蔽 " + msg.User
}

func (a *app) filterWindow() {
	if a.filterWin != nil && !a.filterWin.IsDestroyed() {
		a.filterWin.Focus()
		a.filterWin.Invalidate()
		return
	}
	tab := 0
	a.filterWin = mygo.NewWindow(mygo.WindowOptions{Title: "弹幕屏蔽 · Live MyGo", Width: 580, Height: 520, MinWidth: 500, MinHeight: 420, TitleBarStyle: mygo.TitleBarHidden, Parent: a.win, BackgroundColor: "light-dark(#ffffff,#171719)", Content: ui.View(func() {
		mountView(&viewState{}, func() {
			c := ui.Current()
			a.applyTheme()
			ui.Shortcut(ui.Cmd, ui.KeyW, func() { defer redraw(); a.filterWin.Close() })
			ui.Shortcut(0, ui.KeyEscape, func() { defer redraw(); a.filterWin.Close() })
			p := colors(c.Theme())
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bg)).Children(func() {
				ui.Row().Style(s.Height(48), s.Padding(0, titlebarRight(12), 0, max(12, c.TitleBar().Get().Left+12)), s.Align(s.Center), s.Justify(s.Center)).DragWindow().Children(func() {
					ui.Text("弹幕屏蔽").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text))
				})
				if a.library == nil {
					return
				}
				ui.Row().Style(s.Padding(8, 24, 15, 24), s.Gap(8), s.Align(s.Center)).Children(func() {
					for i, label := range []string{"关键词", "用户"} {
						filterButton(label, tab == i).OnClick(func() {
							defer redraw()
							tab = i
						})
					}
					ui.Box().Style(s.Grow(1))
					value := a.library.Preferences.FilterEnabled
					ui.Text("启用屏蔽").Style(s.FontSize(11.5), s.TextColor(p.muted))
					switchValue(&value, "启用屏蔽").OnChange(func() {
						defer redraw()
						next := a.library.Preferences
						next.FilterEnabled = value
						a.savePreferences(next)
						a.clearFlyingChat()
					})
				})
				ui.Box().Style(s.Height(1), s.Background(p.line))
				if tab == 0 {
					ui.Row().Style(s.Padding(18, 24, 12, 24), s.Gap(9)).Children(func() {
						draft := model(&a.filterDraft)
						field := ui.TextInput(draft).Placeholder("输入要屏蔽的关键词")
						field.Label("屏蔽关键词").Style(s.FontSize(12.5), s.Height(32), s.Grow(1))
						add := ui.Button("添加").Style(s.Height(32)).Disabled(func() bool { return strings.TrimSpace(draft.Get()) == "" })
						field.OnSubmit(func() { a.addBlockedKeyword(); redraw() })
						add.OnClick(func() {
							defer redraw()
							a.addBlockedKeyword()
						})
					})
				}
				ui.ScrollView().Key(tab).Style(s.Grow(1), s.MinHeight(0), s.Padding(12, 24, 20, 24)).Children(func() {
					ui.Column().Style(s.Gap(7)).Children(func() {
						if tab == 0 {
							keywords := a.library.Preferences.BlockedKeywords
							if len(keywords) == 0 {
								ui.Text("暂无屏蔽关键词").Style(s.FontSize(12), s.TextColor(p.faint), s.Padding(22, 0, 22, 0))
							}
							for i, word := range keywords {
								ui.Row().Key(word).Style(s.Height(39), s.Padding(0, 11, 0, 11), s.Radius(8), s.Background(p.soft), s.Gap(10), s.Align(s.Center)).Children(func() {
									ui.Text(word).Style(s.FontSize(12), s.TextColor(p.text), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(word)
									iconButton(iconClose, "移除关键词 "+word).Style(s.Width(24), s.Height(24)).OnClick(func() {
										defer redraw()
										next := a.library.Preferences
										next.BlockedKeywords = append(append([]string(nil), keywords[:i]...), keywords[i+1:]...)
										a.savePreferences(next)
									})
								})
							}
						} else {
							users := a.library.Preferences.BlockedUsers
							if len(users) == 0 {
								ui.Text("在弹幕上点右键可屏蔽用户").Style(s.FontSize(12), s.TextColor(p.faint), s.Padding(22, 0, 22, 0))
							}
							for i, user := range users {
								ui.Row().Key(string(user.Platform)+user.ID+user.Name).Style(s.Height(47), s.Padding(0, 11, 0, 11), s.Radius(8), s.Background(p.soft), s.Gap(10), s.Align(s.Center)).Children(func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
										ui.Text(user.Name).Style(s.FontSize(12), s.TextColor(p.text), s.SingleLine(true))
										ui.Text(user.Platform.Name()).Style(s.FontSize(10), s.TextColor(p.faint))
									})
									iconButton(iconClose, "取消屏蔽 "+user.Name).Style(s.Width(24), s.Height(24)).OnClick(func() {
										defer redraw()
										next := a.library.Preferences
										next.BlockedUsers = append(append([]library.BlockedUser(nil), users[:i]...), users[i+1:]...)
										a.savePreferences(next)
									})
								})
							}
						}
					})
				})
				ui.Text("规则同时应用于列表和画面弹幕，仅在此设备生效。").Style(s.FontSize(10.5), s.TextColor(p.faint), s.Padding(13, 24), s.BorderColor(p.line), s.BorderWidth(1, 0, 0, 0))
			})
		})
	})})
}

func (a *app) addBlockedKeyword() {
	word := strings.TrimSpace(a.filterDraft)
	if a.library == nil || word == "" {
		return
	}
	if len([]rune(word)) > 80 {
		a.toast = "关键词最多 80 个字"
		return
	}
	next := a.library.Preferences
	for _, old := range next.BlockedKeywords {
		if strings.EqualFold(old, word) {
			a.filterDraft = ""
			return
		}
	}
	next.BlockedKeywords = append(append([]string(nil), next.BlockedKeywords...), word)
	next.FilterEnabled = true
	a.savePreferences(next)
	a.filterDraft = ""
	a.clearFlyingChat()
}
