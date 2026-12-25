//go:build darwin || windows

package app

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/accounts"
	"live-mygo/internal/library"
	"live-mygo/internal/platforms"
	"live-mygo/internal/player"
	"strings"
	"time"
)

const (
	settingsGeneral = iota
	settingsAccounts
	settingsAbout
	settingsPlayback
	settingsBarrage
	settingsChat
)

const (
	settingsSectionGap    = 24
	settingsControlWidth  = 170
	settingsControlHeight = 30
	settingsActionWidth   = 88
	settingsTextInset     = 15
)

type settingsState struct {
	tab                            int
	imported, message, selected    string
	manual                         bool
	versionTaps                    int
	backendRestartOpen             bool
	backupFormat, backupLANAddress string
	backupLANAddresses             []string
	backupLAN                      *library.BackupTransfer
	pendingLANBackup               []byte
}

func (a *app) accountsWindow() { a.settingsWindow(settingsAccounts) }

func (a *app) settingsWindow(initialTab int) {
	if a.vault != nil {
		a.refreshAccountStatus()
	}
	a.settings.tab = initialTab
	a.settings.message = ""
	a.settings.versionTaps = 0
	if a.accountWin != nil && !a.accountWin.IsDestroyed() {
		a.accountWin.Focus()
		a.settingsPanel.refresh()
		a.accountWin.Invalidate()
		return
	}
	a.settings.selected = "哔哩哔哩"
	a.settings.imported = ""
	a.settings.backupLANAddresses = library.BackupLANAddresses()
	a.accountWin = mygo.NewWindow(mygo.WindowOptions{Title: "设置 · Live MyGo", StateKey: "settings", Width: 820, Height: 640, MinWidth: 760, MinHeight: 540, TitleBarStyle: mygo.TitleBarHidden, BackgroundColor: "light-dark(#ffffff,#171719)", Parent: a.win, Content: ui.View(a.settingsView)})
	a.accountWin.OnClose(func(*mygo.CloseEvent) { a.settings.imported = "" })
	a.accountWin.OnClosed(func() {
		a.stopBackupLAN()
		a.settings.pendingLANBackup = nil
		if !a.closing && a.win != nil && !a.win.IsDestroyed() {
			a.win.Focus()
		}
	})
}

func (a *app) settingsView() { mountView(&a.settingsPanel, a.renderSettings) }
func (a *app) renderSettings() {
	c := ui.Current()
	a.applyTheme()
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		defer redraw()
		if a.accountWin != nil {
			a.accountWin.Close()
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		defer redraw()
		if a.accountWin != nil && !a.settings.backendRestartOpen {
			a.accountWin.Close()
		}
	})
	p := colors(c.Theme())
	tabs := []struct {
		id    int
		label string
		icon  *ui.SVG
	}{{settingsGeneral, "通用", iconSettings}, {settingsPlayback, "播放", iconPlay}, {settingsBarrage, "画面弹幕", iconDanmaku}, {settingsChat, "弹幕列表", iconChat}, {settingsAccounts, "账号", iconPerson}, {settingsAbout, "关于", iconTV}}
	title := "通用"
	for _, tab := range tabs {
		if tab.id == a.settings.tab {
			title = tab.label
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bg)).Children(func() {
		ui.Column().Style(s.Width(174), s.NoShrink(true), s.Height(s.Fill), s.Padding(65, 12, 18, 12), s.Gap(4), s.Background(p.soft)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 10, 36)).Children(func() {
				ui.Text("设置").Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(p.muted))
			})
			for _, tab := range tabs {
				b := ui.ButtonBase().Key(tab.id).Style(s.Width(s.Fill), s.Height(36), s.Radius(8), s.Padding(0, 10, 0, 10), s.Gap(10), s.Align(s.Center), s.Justify(s.Start)).Label("设置分类：" + tab.label)
				buttonFeedback(b, p)
				ink := p.muted
				if a.settings.tab == tab.id {
					ink = p.accent
				}
				b.Children(func() {
					navigationSelection("settings", a.settings.tab == tab.id, p)
					ui.Row().Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 10, 0, 10), s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Icon(tab.icon).Style(s.Width(16), s.Height(16), s.TextColor(ink))
						ui.Text(tab.label).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(p.text))
					})
				})
				b.OnClick(func() {
					defer redraw()
					a.settings.tab = tab.id
					a.settings.versionTaps = 0
					a.settings.message = ""
				})
			}
		})
		ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(p.line))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
			for _, tab := range tabs {
				if tab.id == a.settings.tab {
					title = tab.label
				}
			}
			ui.Row().Style(s.Height(76), s.Padding(20, titlebarRight(26+settingsTextInset), 12, 26+settingsTextInset), s.Align(s.Center)).DragWindow().Children(func() {
				ui.Text(title).Style(s.FontSize(21), s.FontWeight(650), s.TextColor(p.text), s.Grow(1))
			})
			ui.ScrollView().Key(a.settings.tab).Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 26, 26, 26)).Style(menuContentTransition.attributes()).Children(func() {
				if a.library == nil {
					emptyState(iconSettings, "偏好设置暂不可用", "无法读取本机配置文件。", nil)
					return
				}
				switch a.settings.tab {
				case settingsGeneral:
					a.generalSettings()
				case settingsPlayback:
					a.playbackSettings()
				case settingsBarrage:
					ui.Column().Style(s.Width(s.Fill), s.Gap(settingsSectionGap)).Children(func() {
						settingsGroup("", func() {
							preferenceSwitch(true, "显示画面弹幕", a.library.Preferences.Danmaku, func(v bool) { next := a.library.Preferences; next.Danmaku = v; a.savePreferences(next) })
						})
						ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() { a.barrageSettings(true) })
					})
				case settingsChat:
					a.chatSettingsContent(true)
				case settingsAccounts:
					a.accountSettings()
				case settingsAbout:
					a.aboutView()
				}
			})
		})
	})
	ui.AlertDialog(model(&a.settings.backendRestartOpen), "重启以切换播放内核？", "设置已保存。重启会停止当前播放，并使用新的播放内核。", ui.AlertButton{Label: "稍后再说"}, ui.AlertButton{Label: "立即重启", OnClick: func() {
		root := a.rootApp()
		root.restartAfterClose = true
		root.quit()
	}})
}

func settingsGroup(title string, body func()) {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		if title != "" {
			ui.Text(title).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(p.muted), s.Padding(0, settingsTextInset, 0, settingsTextInset))
		}
		ui.Column().Style(s.Width(s.Fill), s.Radius(10), s.Background(p.soft), s.Overflow(s.Clip)).Children(body)
	})
}
func settingsDivider() {
	c := ui.Current()
	ui.Box().Style(s.Height(1), s.Margin(0, settingsTextInset, 0, settingsTextInset), s.Background(colors(c.Theme()).line))
}

func settingsAction(label string) ui.Element {
	return ui.Button(label).Style(s.Width(settingsActionWidth), s.Height(settingsControlHeight), s.Padding(0, 10, 0, 10), s.Radius(7), s.FontSize(12))
}

func preferenceSelect(full bool, label string, value *string, choices []string, change func()) {
	if !full {
		compactSelect(label, value, choices, change)
		return
	}
	settingsRow(label, func() {
		selectValue(value, choices).Style(s.Width(settingsControlWidth), s.Height(settingsControlHeight), s.FontSize(12)).Label(label).OnChange(func() { change(); redraw() })
	})
}
func preferenceSlider(full bool, label string, value, lo, hi float64, display string, save func(float64)) {
	c := ui.Current()
	if !full {
		compactSlider(label, value, lo, hi, display, save)
		return
	}
	settingsRow(label, func() {
		sliderValue(&value, lo, hi).Style(s.Width(120), s.Height(settingsControlHeight)).Label(label).OnChange(func() {
			save(value)
		})
		ui.Text(display).Style(s.Width(40), s.FontSize(11.5), s.TextColor(colors(c.Theme()).muted), s.TextAlign(s.End))
	})
}
func preferenceSwitch(full bool, label string, value bool, save func(bool)) {
	if !full {
		compactSwitch(label, value, save)
		return
	}
	settingsRow(label, func() {
		switchValue(&value, label).OnChange(func() {
			defer redraw()
			save(value)
		})
	})
}

func preferenceAction(full bool, label string) ui.Element {
	c := ui.Current()
	p := colors(c.Theme())
	height, inset, size := float32(35), float32(3), float32(12)
	if full {
		height, inset, size = 50, 15, 12.5
	}
	b := ui.ButtonBase().Style(s.Width(s.Fill), s.Height(height), s.Padding(0, inset, 0, inset), s.Gap(10), s.Radius(7), s.Align(s.Center), s.Justify(s.Start)).Label("打开" + label)
	buttonFeedback(b, p)
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(size), s.TextColor(p.text), s.Grow(1))
		ui.Icon(iconChevron).Style(s.Width(13), s.Height(13), s.TextColor(p.faint))
	})
	return b
}

func settingsRow(label string, controls func()) {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Row().Style(s.Width(s.Fill), s.Height(50), s.Padding(0, settingsTextInset, 0, settingsTextInset), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(12.5), s.TextColor(p.text), s.Grow(1), s.MinWidth(0))
		controls()
	})
}

func (a *app) generalSettings() {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Column().Style(s.Width(s.Fill), s.Gap(settingsSectionGap)).Children(func() {
		settingsGroup("启动", func() {
			settingsRow("启动页", func() {
				label := startupLabels[startupPage(a.library.Preferences.StartupPage)]
				selectValue(&label, []string{"首页", "关注", "最近观看", "哔哩哔哩", "斗鱼", "虎牙", "抖音", "企鹅体育"}).Style(s.Width(settingsControlWidth), s.Height(settingsControlHeight), s.FontSize(12)).Label("启动页").OnChange(func() {
					defer redraw()
					next := a.library.Preferences
					for key, value := range startupLabels {
						if value == label {
							next.StartupPage = key
						}
					}
					a.savePreferences(next)
				})
			})
			settingsDivider()
			preferenceSwitch(true, "启动时恢复上次直播（静音）", a.library.Preferences.ResumeSession, func(value bool) { next := a.library.Preferences; next.ResumeSession = value; a.savePreferences(next) })
		})
		settingsGroup("外观", func() {
			settingsRow("应用外观", func() {
				label := map[string]string{"system": "跟随系统", "light": "浅色", "dark": "深色"}[a.library.Preferences.Appearance]
				if label == "" {
					label = "跟随系统"
				}
				selectValue(&label, []string{"跟随系统", "浅色", "深色"}).Style(s.Width(settingsControlWidth), s.Height(settingsControlHeight), s.FontSize(12)).Label("外观").OnChange(func() {
					defer redraw()
					next := a.library.Preferences
					next.Appearance = map[string]string{"跟随系统": "system", "浅色": "light", "深色": "dark"}[label]
					a.savePreferences(next)
				})
			})
		})
		settingsGroup("首页", func() {
			preferenceSwitch(true, "首页推荐筛选", a.homeRecommendationFilterEnabled(), func(value bool) {
				next := a.library.Preferences
				next.DisableHomeRecommendationFilter = !value
				a.savePreferences(next)
			})
		})
		a.backupSettings()
		a.notificationSettings()
		settingsGroup("键盘快捷键", func() {
			for i, shortcut := range [][2]string{{"快捷搜索直播", shortcutLabel("⌘L / ⌘K")}, {"搜索当前页面 / 观看时快捷搜索", shortcutLabel("⌘F")}, {"暂停 / 继续", "Space"}, {"唤出播放器控制条", "K / Tab"}, {"静音 / 取消静音", "M"}, {"切换画面弹幕", "D"}, {"刷新 / 重新连接", shortcutLabel("⌘R")}, {"全屏", shortcutLabel("⌃⌘F")}, {"切换页面", shortcutLabel("⌘1 — ⌘4")}, {"返回 / 退出全屏", "Esc"}} {
				if i > 0 {
					settingsDivider()
				}
				settingsRow(shortcut[0], func() {
					ui.Text(shortcut[1]).Style(s.FontSize(11.5), s.TextColor(p.muted), s.Width(settingsControlWidth), s.TextAlign(s.End))
				})
			}
		})
	})
}

var defaultQualityOptions = []struct{ Label, Value string }{
	{"最高画质", platforms.QualityHighest},
	{"原画", platforms.QualityOriginal},
	{"蓝光", platforms.QualityBluRay},
	{"超清", platforms.QualityUltra},
	{"高清", platforms.QualityHigh},
	{"流畅", platforms.QualitySmooth},
}

func defaultQualityLabel(value string) string {
	value = platforms.NormalizeQualityPreference(value)
	for _, option := range defaultQualityOptions {
		if option.Value == value {
			return option.Label
		}
	}
	return defaultQualityOptions[0].Label
}

func (a *app) playbackSettings() {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Column().Style(s.Width(s.Fill), s.Gap(settingsSectionGap)).Children(func() {
		settingsGroup("内核与画质", func() {
			if player.NativeBackendAvailable() {
				settingsRow("播放内核", func() {
					label := "mpv"
					if player.NormalizeBackend(a.library.Preferences.PlayerBackend) == "vt" {
						label = "原生硬解（测试）"
					}
					selectValue(&label, []string{"mpv", "原生硬解（测试）"}).Style(s.Width(settingsControlWidth), s.Height(settingsControlHeight), s.FontSize(12)).Label("播放内核").OnChange(func() {
						defer redraw()
						next := a.library.Preferences
						next.PlayerBackend = "mpv"
						if label == "原生硬解（测试）" {
							next.PlayerBackend = "vt"
						}
						a.savePreferences(next)
						a.settings.backendRestartOpen = player.NormalizeBackend(a.library.Preferences.PlayerBackend) != a.runningPlayerBackend()
					})
				})
				ui.Row().Style(s.Padding(0, 15, 12, 15), s.Gap(12), s.Align(s.Center)).Children(func() {
					current := "mpv"
					if a.runningPlayerBackend() == "vt" {
						current = "原生硬解"
					}
					ui.Text("当前使用："+current).Style(s.FontSize(10.5), s.TextColor(p.muted), s.Grow(1))
					if player.NormalizeBackend(a.library.Preferences.PlayerBackend) != a.runningPlayerBackend() {
						settingsAction("重启生效").OnClick(func() {
							defer redraw()
							a.settings.backendRestartOpen = true
						})
					}
				})
				settingsDivider()
			} else if reason := player.NativeBackendUnavailableReason(); reason != "" {
				settingsRow("播放内核", func() {
					ui.Text(reason).Style(s.FontSize(12), s.TextColor(p.muted))
				})
				settingsDivider()
			}
			a.mediaFoundationSettings()
			settingsRow("默认画质", func() {
				label := defaultQualityLabel(a.library.Preferences.DefaultQuality)
				choices := make([]string, len(defaultQualityOptions))
				for i, option := range defaultQualityOptions {
					choices[i] = option.Label
				}
				selectValue(&label, choices).Style(s.Width(settingsControlWidth), s.Height(settingsControlHeight), s.FontSize(12)).Label("默认画质").OnChange(func() {
					defer redraw()
					next := a.library.Preferences
					for _, option := range defaultQualityOptions {
						if option.Label == label {
							next.DefaultQuality = option.Value
						}
					}
					a.savePreferences(next)
				})
			})
			ui.Text("进入直播间时自动选择；平台缺少所选档位时会使用最接近的可用清晰度。").Style(s.FontSize(10.5), s.TextColor(p.muted), s.MaxLines(3), s.Padding(0, 15, 14, 15))
		})
		settingsGroup("观看", func() {
			preferenceSwitch(true, "记住每个直播间的观看设置", !a.library.Preferences.DisableRoomPlaybackMemory, func(value bool) {
				next := a.library.Preferences
				next.DisableRoomPlaybackMemory = !value
				a.savePreferences(next)
			})
			settingsDivider()
			settingsRow("只听声音", func() {
				enabled := a.audioOnly()
				switchValue(&enabled, "只听声音").Disabled(a.audioModeChanging).OnChange(func() {
					defer redraw()
					a.setAudioOnly(enabled)
				})
			})
			settingsDivider()
			settingsRow("播放音量", func() {
				sliderValue(&a.volume, 0, 100).Style(s.Width(120), s.Height(settingsControlHeight)).Label("播放音量").OnChange(func() {
					a.setVolume()
				})
				ui.Textf("%.0f%%", a.volume).Style(s.Width(40), s.FontSize(11.5), s.TextAlign(s.End), s.TextColor(p.muted))
			})
			settingsDivider()
			settingsRow("离开直播间时暂停", func() {
				v := a.library.Preferences.PauseWhenBrowsing
				switchValue(&v, "离开直播间时暂停").OnChange(func() {
					defer redraw()
					next := a.library.Preferences
					next.PauseWhenBrowsing = v
					a.savePreferences(next)
				})
			})
			settingsDivider()
			settingsRow("返回动效", func() {
				label := "收拢到卡片"
				if a.classicReturn() {
					label = "展开侧栏"
				}
				selectValue(&label, []string{"收拢到卡片", "展开侧栏"}).Style(s.Width(settingsControlWidth), s.Height(settingsControlHeight), s.FontSize(12)).Label("返回动效").OnChange(func() {
					defer redraw()
					next := a.library.Preferences
					next.ClassicReturn = label == "展开侧栏"
					a.savePreferences(next)
				})
			})
			settingsDivider()
			settingsRow("窗口跟随画面比例", func() {
				v := a.library.Preferences.FollowVideo
				switchValue(&v, "窗口跟随画面比例").OnChange(func() {
					defer redraw()
					a.toggleFollowVideo()
				})
			})
		})
		settingsGroup("连接", func() {
			settingsRow("斗鱼弹幕兼容连接", func() {
				v := a.library.Preferences.DouyuLegacyTLS
				switchValue(&v, "斗鱼弹幕兼容连接").OnChange(func() {
					defer redraw()
					next := a.library.Preferences
					next.DouyuLegacyTLS = v
					a.savePreferences(next)
				})
			})
			ui.Text("斗鱼公开弹幕使用旧式 RSA AES-GCM，缺少前向保密。仅用于公开弹幕，不发送账号 Cookie，仍校验证书与主机名。").Style(s.FontSize(10.5), s.TextColor(p.muted), s.MaxLines(4), s.Padding(0, 15, 14, 15))
		})
	})
}

func (a *app) runningPlayerBackend() string {
	if a.surface != nil && a.surface.Metrics().Backend == "videotoolbox-metal" {
		return "vt"
	}
	return "mpv"
}

func (a *app) accountSettings() {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Column().Style(s.Width(s.Fill), s.Gap(settingsSectionGap)).Children(func() {
		settingsGroup("登录", func() {
			for i, source := range loginPlatforms {
				if i > 0 {
					settingsDivider()
				}
				ui.Row().Key(string(source)).Style(s.Width(s.Fill), s.Height(72), s.Padding(0, 15, 0, 15), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(32), s.Height(32), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Icon(platformLogo(source)).Style(s.Width(24), s.Height(24), s.TextColor(p.muted))
					})
					status := a.accountStatus[source]
					if status == "" {
						status = "未登录"
					}
					saved := strings.HasPrefix(status, "已保存")

					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text(source.Name()).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(p.text))
						ui.Text(status).Style(s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true)).Tooltip(status)
					})
					if status != "未登录" {
						iconButton(iconClose, "移除本机登录").Style(s.Width(settingsControlHeight), s.Height(settingsControlHeight)).OnClick(func() {
							defer redraw()
							if err := a.vault.Remove(source); err != nil {
								a.settings.message = err.Error()
							} else {
								a.refreshAccountStatus()
								if a.followPlatform == source && a.followWin != nil {
									a.followWin.Close()
								}
								a.refreshUI()
								a.settings.message = "已移除本机登录"
							}
						})
					}
					label := "登录"
					if saved {
						label = "重新登录"
					}
					settingsAction(label).Label(label + source.Name()).OnClick(func() {
						defer redraw()
						a.loginWindow(source)
					})
				})
			}
		})
		settingsGroup("", func() {
			b := ui.ButtonBase().Key("import").Style(s.Width(s.Fill), s.Height(50), s.Padding(0, 15, 0, 15), s.Gap(10), s.Align(s.Center), s.Justify(s.Start)).Label("导入已有 Cookie")
			buttonFeedback(b, p)
			b.Children(func() {
				ui.Text("导入已有 Cookie").Style(s.FontSize(12.5), s.TextColor(p.text), s.Grow(1))
				angle := float32(0)
				if a.settings.manual {
					angle = 90
				}
				ui.Icon(iconChevron).Style(s.Width(13), s.Height(13), s.TextColor(p.faint)).Style(s.Rotate(angle))
			})
			b.OnClick(func() {
				defer redraw()
				a.settings.manual = !a.settings.manual
				a.settings.message = ""
			})
			form := ui.Column().Key("manual-cookie").Style(s.Width(s.Fill), s.NoShrink(true), s.Overflow(s.Clip))
			const cookieFormHeight = 1 + 50 + settingsControlHeight + 15
			targetHeight := float32(0)
			if a.settings.manual {
				targetHeight = cookieFormHeight
			}
			height := animatedValue("height", targetHeight, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseInOut})
			form.Style(s.Height(height)).Hidden(height <= .1).Children(func() {
				if height <= .1 {
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Height(cookieFormHeight), s.NoShrink(true)).Children(func() {
					settingsDivider()
					settingsRow("来源", func() {
						labels := make([]string, len(loginPlatforms))
						for i, p := range loginPlatforms {
							labels[i] = p.Name()
						}
						selectValue(&a.settings.selected, labels).Style(s.Width(settingsControlWidth), s.Height(settingsControlHeight), s.FontSize(12)).Label("Cookie 所属平台").Disabled(!a.settings.manual)
					})
					ui.Row().Style(s.Width(s.Fill), s.Padding(0, 15, 15, 15), s.Gap(10), s.Align(s.Center)).Children(func() {
						cookie := model(&a.settings.imported)
						ui.TextInput(cookie).Password(true).Placeholder("粘贴 Cookie").Label("手动导入 Cookie").Style(s.FontSize(12), s.Grow(1), s.MinWidth(0), s.Height(settingsControlHeight)).Disabled(!a.settings.manual)
						settingsAction("保存").Label("保存导入 Cookie").Disabled(func() bool { return !a.settings.manual || strings.TrimSpace(cookie.Get()) == "" }).OnClick(func() {
							defer redraw()
							var source platforms.Platform
							for _, p := range loginPlatforms {
								if a.settings.selected == p.Name() {
									source = p
									break
								}
							}
							var cookies []accounts.Cookie
							for _, part := range strings.Split(a.settings.imported, ";") {
								name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
								if ok {
									cookies = append(cookies, accounts.Cookie{Name: name, Value: value, Domain: "." + source.Domain(), Path: "/", Secure: true})
								}
							}
							if err := a.vault.Save(source, cookies); err != nil {
								a.settings.message = err.Error()
							} else {
								a.settings.imported = ""
								a.settings.message = "已保存本机 Cookie"
								a.refreshAccountStatus()
								a.win.Invalidate()
							}
						})
					})
				})
			})
		})
		ui.Text("Cookie 加密保存在此设备。").Style(s.FontSize(11.5), s.TextColor(p.muted), s.Padding(0, 15, 0, 15))
		if a.settings.message != "" {
			ui.Text(a.settings.message).Style(s.FontSize(11.5), s.MaxLines(3), s.TextColor(p.muted), s.Padding(0, 15, 0, 15))
		}
	})
}

func (a *app) aboutView() {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Column().Style(s.Width(s.Fill), s.Gap(settingsSectionGap)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(8, 0, 8, 0)).Children(func() {
			playfulMascot()
			ui.Text("Live MyGo").Style(s.FontSize(20), s.FontWeight(650), s.TextColor(p.text))
			version := ui.ButtonBase().Style(s.Height(settingsControlHeight), s.Padding(0, 10, 0, 10), s.Radius(7), s.Align(s.Center), s.Justify(s.Center)).Label("版本号")
			buttonFeedback(version, p)
			version.Children(func() {
				ui.Text(strings.TrimSpace(appVersion)+" · 测试版").Style(s.FontSize(12), s.TextColor(p.muted))
			})
			version.OnClick(func() {
				defer redraw()
				if a.unlockRaceMenu() {
					c.Toast("赛事入口已开启")
				}
			})
			ui.Text("原生播放器练手项目").Style(s.FontSize(12), s.TextColor(p.muted), s.Margin(2, 0, 0, 0))
		})
		a.updateControls()
		settingsGroup("致谢", func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(50), s.Padding(0, 8, 0, 8)).Children(func() {
				for _, reference := range [][2]string{{"MyGo", "https://github.com/egoist/mygo"}, {"Pure Live", "https://github.com/liuchuancong/pure_live"}, {"Simple Live", "https://github.com/xuanxuan123xuan/dart_simple_live"}, {"Lucide Icons", "https://lucide.dev/"}, {"mpv", "https://mpv.io/"}} {
					b := ui.ButtonBase().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(settingsControlHeight), s.Radius(7), s.Align(s.Center), s.Justify(s.Center)).Label("打开 " + reference[0] + " 项目").Tooltip("打开 " + reference[0] + " 项目")
					buttonFeedback(b, p)
					b.Children(func() {
						ui.Text(reference[0]).Style(s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true))
					})
					b.OnClick(func() {
						defer redraw()
						c.OpenURL(reference[1])
					})
				}
			})
		})
	})
}
