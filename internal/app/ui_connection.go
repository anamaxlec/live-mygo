//go:build darwin || windows

package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
	"strings"
)

type connectionStep struct{ title, detail, state string }

func (a *app) connectionOverlay(opacity float32) {
	if opacity <= .005 {
		return
	}
	// 叠层的空白区域穿透点击，只有卡片本身接收操作。
	ui.Box().Key("connection-layer").Style(s.Position(s.Absolute), s.Left(10), s.Right(10), s.Top(10), s.Bottom(10), s.Justify(s.End), s.Opacity(opacity)).PassThrough(true).Children(func() {
		a.connectionCard()
	})
}

func (a *app) connectionCard() {
	c := ui.Current()
	p := colors(c.Theme())
	ui.ScrollView().Style(s.MaxHeight(s.Percent(100)), s.Radius(10), s.Background(p.bg), s.BorderWidth(1), s.BorderColor(p.line), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 18, Spread: 0, Color: s.RGBA(0, 0, 0, .12)})).Children(func() { a.connectionStatus() })
}

func (a *app) connectionSteps() []connectionStep {
	room := connectionStep{"解析房间", "正在获取房间信息", "active"}
	video := connectionStep{"连接视频", "等待房间解析", "waiting"}
	if a.audioOnly() {
		video.title = "连接音频"
	}
	chat := connectionStep{"连接弹幕", "等待视频连接", "waiting"}
	if a.targetRoom.Platform == platforms.FLive {
		room.title = "解析频道"
		video.title = "连接信号"
	}
	resolved := a.stream != nil && roomKey(a.stream.Room) == roomKey(a.targetRoom)
	if resolved {
		room.detail, room.state = "房间已确认", "done"
		video.detail, video.state = "正在等待视频画面", "active"
	}
	if a.shown && (a.decodedMS > 0 || a.playStarted.IsZero() || a.audioOnly() && a.stats.AudioCodec != "") {
		video.detail, video.state = "播放中", "done"
		if a.stats.Paused {
			video.detail = "已暂停"
		}
	}
	if !a.connectionBusy() && !a.shown {
		if resolved {
			video.detail, video.state = a.status, "failed"
		} else {
			room.detail, room.state = a.status, "failed"
		}
	}
	if a.targetRoom.Platform == platforms.FLive {
		return []connectionStep{room, video}
	}
	if a.chatRoomKey == roomKey(a.targetRoom) {
		chat.detail = a.chatStatus
		if a.chatStatus == "已连接" {
			chat.state = "done"
		} else if a.chatStatus == "正在连接" || strings.Contains(a.chatStatus, "秒后重连") {
			chat.state = "active"
		} else {
			chat.state = "failed"
		}
	}
	return []connectionStep{room, video, chat}
}

func (a *app) connectionBusy() bool {
	return a.busy || a.snap && a.returnShrink && a.returnWasBusy
}

func (a *app) waitingForVideo() bool {
	if a.audioOnly() {
		return !a.shown || a.stats.AudioCodec == ""
	}
	return !a.shown || !a.playStarted.IsZero() && a.decodedMS == 0
}

func (a *app) connectionPending(showChatStatus bool) bool {
	return a.targetRoom.ID != "" && (a.waitingForVideo() || showChatStatus && a.targetRoom.Platform != platforms.FLive && a.chatRoomKey == roomKey(a.targetRoom) && a.chatStatus != "已连接")
}

func roomOfflineStatus(message string) bool {
	return strings.Contains(message, "未开播") || strings.Contains(message, "未直播")
}

func connectionRows(steps []connectionStep) {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Row().Style(s.Width(s.Fill), s.Padding(9, 2), s.Radius(8), s.Background(p.soft)).Children(func() {
		for i, step := range steps {
			ui.Column().Key(step.title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(5), s.Align(s.Center)).Label(step.title + "：" + step.detail).Children(func() {
				ink := p.faint
				if step.state == "active" || step.state == "done" {
					ink = p.accent
				} else if step.state == "failed" {
					ink = p.danger
				}
				ui.Box().Style(s.Width(18), s.Height(18), s.Radius(9), s.Background(ink.Alpha(.09)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					switch step.state {
					case "active":
						ui.Spinner().Style(s.Width(11), s.Height(11))
					case "done":
						ui.Icon(iconCheck).Style(s.Width(11), s.Height(11), s.TextColor(ink))
					case "failed":
						ui.Icon(iconClose).Style(s.Width(10), s.Height(10), s.TextColor(ink))
					default:
						ui.Text(string(rune('1'+i))).Style(s.FontSize(9), s.FontWeight(600), s.TextColor(ink))
					}
				})
				ui.Text(step.title).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(p.muted), s.SingleLine(true))
			})
		}
	})
}

func connectionSummary(steps []connectionStep) (title, detail string, failed bool) {
	for i, step := range steps {
		if step.state == "failed" {
			if roomOfflineStatus(step.detail) {
				return "直播间未开播", "", true
			}
			title = "暂时无法连接"
			if i == 2 {
				title = "弹幕暂未连接"
			}
			return title, step.detail, true
		}
	}
	for _, step := range steps {
		if step.state == "active" {
			return "正在" + step.title, "", false
		}
	}
	return "连接完成", "", false
}

func (a *app) connectionStatus() {
	c := ui.Current()
	p := colors(c.Theme())
	steps := a.connectionSteps()
	if a.shown && !a.waitingForVideo() && len(steps) > 2 && steps[2].state == "failed" {
		a.compactChatFailure(steps[2])
		return
	}
	title, detail, failed := connectionSummary(steps)
	ui.Column().Key("room-connection").Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(14), s.Gap(12)).Label("直播间连接状态").Children(func() {
		ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(p.soft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if title == "连接完成" {
					ui.Icon(iconCheck).Style(s.Width(15), s.Height(15), s.TextColor(p.accent))
				} else if failed {
					ui.Icon(iconTV).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
				} else {
					ui.Spinner().Style(s.Width(13), s.Height(13))
				}
			})
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text), s.Grow(1), s.MinWidth(0), s.MaxLines(2))
		})
		if detail != "" {
			ui.Text(detail).Style(s.FontSize(11), s.TextColor(p.muted), s.MaxLines(3))
		}
		connectionRows(steps)
		if !a.connectionBusy() && !a.shown {
			if a.reconnectAttempts >= 3 {
				ui.Text("自动恢复未成功，可以手动重试或切换播放内核。").Style(s.FontSize(11), s.TextColor(p.muted), s.MaxLines(2))
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				if a.targetRoom.ID != "" {
					ui.PrimaryButton("重新连接").Label("重新连接").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(0), s.Height(30), s.Radius(7), s.FontSize(11.5)).OnClick(func() {
						defer redraw()
						a.reloadStream()
					})
				}
				back := ui.Button("返回列表").Label("返回直播列表").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(0), s.Height(30), s.Radius(7), s.BorderWidth(0), s.BorderColor(s.Transparent), s.FontSize(11.5), s.TextColor(p.muted))
				back.OnClick(func() {
					defer redraw()
					if !a.snap {
						a.backToBrowse()
					}
				})
			})
			if a.reconnectAttempts >= 3 {
				ui.Button("播放设置").Style(s.Width(s.Fill), s.Height(30), s.FontSize(11.5)).OnClick(func() {
					defer redraw()
					a.settingsWindow(settingsPlayback)
				})
			}
			if a.reconnectAttempts >= 3 {
				ui.Button("导出诊断").Style(s.Width(s.Fill), s.Height(30), s.FontSize(11.5)).Disabled(a.diagnosticsExporting).OnClick(func() {
					defer redraw()
					a.exportDiagnostics()
				})
			}
		} else if a.shown && a.chatRoomKey == roomKey(a.targetRoom) && len(steps) > 2 && steps[2].state == "failed" {
			ui.PrimaryButton("重新连接弹幕").Style(s.Width(s.Fill), s.Height(30), s.FontSize(11.5)).OnClick(func() {
				defer redraw()
				a.startChat(true)
			})
		}
		if a.targetRoom.Platform == "douyu" && a.library != nil && !a.library.Preferences.DouyuLegacyTLS && strings.Contains(a.chatStatus, "加密连接失败") {
			ui.Button("斗鱼连接兼容设置").Style(s.FontSize(11), s.Height(28), s.Margin(6, 0, 0, 0)).OnClick(func() {
				defer redraw()
				a.settingsWindow(settingsPlayback)
			})
		}
	})
}

func (a *app) compactChatFailure(step connectionStep) {
	c := ui.Current()
	p := colors(c.Theme())
	ui.Column().Key("compact-chat-failure").Style(s.Width(s.Fill), s.Padding(10), s.Gap(7)).Label("直播间连接状态").Children(func() {
		b := ui.ButtonBase().Style(s.Width(s.Fill), s.Height(26), s.Gap(7), s.Align(s.Center)).Label("展开弹幕连接详情")
		b.Children(func() {
			ui.Icon(iconChat).Style(s.Width(14), s.Height(14), s.TextColor(p.muted))
			ui.Text("弹幕暂未连接").Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.text), s.Grow(1))
			angle := float32(0)
			if a.chatFailureExpanded {
				angle = 90
			}
			ui.Icon(iconChevron).Style(s.Width(12), s.Height(12), s.TextColor(p.muted)).Style(s.Rotate(angle))
		})
		b.OnClick(func() {
			defer redraw()
			a.chatFailureExpanded = !a.chatFailureExpanded
		})
		ui.Box().Style(s.Width(0), s.Height(0)).Label(step.title + "：" + step.detail)
		if a.chatFailureExpanded {
			ui.Text(step.detail).Style(s.FontSize(11), s.TextColor(p.muted), s.MaxLines(3)).Style(menuContentTransition.attributes())
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
			ui.Button("重新连接弹幕").Style(s.Grow(1), s.Basis(0), s.Height(28), s.FontSize(11)).OnClick(func() {
				defer redraw()
				a.startChat(true)
			})
			if a.chatFailureExpanded {
				ui.Button("导出诊断").Style(s.Grow(1), s.Basis(0), s.Height(28), s.FontSize(11)).Disabled(a.diagnosticsExporting).OnClick(func() {
					defer redraw()
					a.exportDiagnostics()
				})
			}
		})
		if a.chatFailureExpanded && a.targetRoom.Platform == platforms.Douyu && a.library != nil && !a.library.Preferences.DouyuLegacyTLS && strings.Contains(a.chatStatus, "加密连接失败") {
			ui.Button("斗鱼连接兼容设置").Style(s.Width(s.Fill), s.Height(28), s.FontSize(11)).OnClick(func() {
				defer redraw()
				a.settingsWindow(settingsPlayback)
			})
		}
	})
}
