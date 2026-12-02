package app

import (
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

func (a *app) mediaFoundationMenu(m *ui.Menu) {
	if a.parent != nil || a.stream == nil {
		return
	}
	source := mediaFoundationSource(a.stream)
	disabled := source == "" || !a.shown || a.busy || a.audioOnly() || a.captureBusy || a.recordingPath != ""
	item := m.Item("Media Foundation 试播").Disabled(disabled)
	if disabled {
		reason := "当前房间无直连 HLS 线路"
		if a.captureBusy || a.recordingPath != "" {
			reason = "截屏或录制中不可切换试播"
		} else if a.audioOnly() {
			reason = "只听声音模式下不可试播画面"
		} else if !a.shown || a.busy {
			reason = "等待当前直播连接就绪"
		}
		item.Tooltip(reason)
	}
	if item.Chosen() {
		a.openMediaFoundationPreview(source, a.title, false)
	}
}

func (a *app) mediaFoundationSettings(c *ui.Context) {
	p := colors(c.Theme())
	settingsRow(c, "Media Foundation 试播", func() {
		if settingsAction(c, "选择视频").Clicked() {
			parent := a.accountWin
			go func() {
				files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent: parent, Title: "选择要试播的视频",
					Filters: []mygo.FileFilter{{Name: "视频文件", Extensions: []string{"mp4", "m4v", "mov"}}},
				})
				a.win.Update(func() {
					if a.closing {
						return
					}
					if err != nil {
						a.toast = "无法打开视频选择窗口"
					} else if len(files) > 0 {
						a.openMediaFoundationPreview(files[0], filepath.Base(files[0]), true)
					}
				})
			}()
		}
	})
	ui.Text(c, "用系统原生解码器试播本地 MP4、M4V 或 MOV 样片，不影响当前直播设置。").FontSize(10.5).TextColor(p.muted).MaxLines(2).Padding(0, 15, 14, 15)
	settingsDivider(c)
}

func (a *app) openMediaFoundationPreview(source, title string, local bool) {
	if a.mediaFoundationWin != nil {
		a.mediaFoundationWin.Focus()
		return
	}
	var playback *ui.VideoPlayer
	var err error
	if local {
		playback, err = video.Open(source)
	} else {
		playback, err = video.OpenURL(source)
	}
	if err != nil {
		a.toast = "系统播放器无法打开此视频"
		if !local {
			a.toast = "系统播放器无法打开此线路，继续使用 mpv"
		}
		a.win.Invalidate()
		return
	}
	playback.SetVolume(0)

	generation := a.generation
	opened, failed, pausedOriginal := false, false, false
	volume := a.volume
	muted := a.stats.Muted
	until := time.Now().Add(8 * time.Second)
	var window *mygo.Window
	applyVolume := func() {
		value := 0.0
		if opened && !muted {
			value = volume / 100
		}
		playback.SetVolume(value)
	}
	window = mygo.NewWindow(mygo.WindowOptions{
		Title: title + " · Media Foundation", Width: 960, Height: 580, MinWidth: 490, MinHeight: 320,
		BackgroundColor: "light-dark(#ffffff,#171719)",
		Content: ui.View(func(c *ui.Context) {
			a.applyTheme(c)
			p := colors(c.Theme())
			c.OnShortcut(0, ui.KeyEscape, func() { window.Close() })
			c.OnShortcut(0, ui.KeySpace, func() {
				if opened && !failed {
					toggleMediaFoundationPlayback(playback)
				}
			})
			c.OnShortcut(0, ui.KeyM, func() {
				if opened && !failed {
					muted = !muted
					applyVolume()
				}
			})
			ui.Column(c).Fill().Background(p.bg).Children(func() {
				ui.Box(c).Grow(1).FillWidth().MinHeight(0).Background(ui.Hex("#0b0b0e")).Center().Children(func() {
					ui.Video(c, playback).Fill().Fit(ui.Contain).Label("试播画面")
					switch {
					case failed:
						ui.Text(c, "系统播放器无法播放此视频").Absolute().TextColor(ui.Hex("#ffffff"))
					case playback.Err() != nil || !local && playback.Ended() || !opened && !playback.Ready() && !c.Now().Before(until):
						failed = true
						if !local {
							a.win.Update(func() {
								if a.mediaFoundationWin == window {
									a.toast = "系统播放器无法播放此线路，已返回 mpv"
									window.Close()
								}
							})
						} else {
							ui.Text(c, "系统播放器无法播放此视频").Absolute().TextColor(ui.Hex("#ffffff"))
						}
					case !playback.Ready():
						ui.Spinner(c).Absolute()
						c.After(100 * time.Millisecond)
					case !opened:
						opened = true
						a.win.Update(func() {
							if a.mediaFoundationWin != window || a.generation != generation || a.closing {
								return
							}
							if a.shown && !a.stats.Paused && !a.captureBusy && a.recordingPath == "" {
								a.setPlaybackPaused(true, nil)
								pausedOriginal = true
							} else if a.shown && !a.stats.Paused {
								muted = true
							}
							applyVolume()
						})
					case playback.Buffering():
						ui.Spinner(c).Absolute()
					}
				})
				ui.Row(c).Height(50).PaddingX(14).AlignItems(ui.Center).Gap(8).Background(p.sidebar).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
					playIcon, playLabel := iconPlay, "播放 · Space"
					if playback.Playing() {
						playIcon, playLabel = iconPause, "暂停 · Space"
					}
					if iconButton(c.Key("mf-play"), playIcon, playLabel).Disabled(!opened || failed).Clicked() {
						toggleMediaFoundationPlayback(playback)
					}
					muteIcon, muteLabel := iconVolume, "静音 · M"
					if muted || volume == 0 {
						muteIcon, muteLabel = iconMuted, "取消静音 · M"
					}
					if iconButton(c.Key("mf-mute"), muteIcon, muteLabel).Disabled(!opened || failed).Clicked() {
						muted = !muted
						applyVolume()
					}
					if ui.Slider(c, &volume, 0, 100).Width(110).Label("试播音量").Disabled(!opened || failed).Changed() {
						muted = false
						applyVolume()
					}
					ui.Box(c).Grow(1)
					label := "关闭"
					if !local {
						label = "返回 mpv"
					}
					if ui.Button(c, label).Height(30).FontSize(12).Clicked() {
						window.Close()
					}
				})
			})
		}),
	})
	a.mediaFoundationWin = window
	window.OnClosed(func() {
		playback.Close()
		a.mediaFoundationWin = nil
		if pausedOriginal && !a.closing && a.generation == generation && a.shown && a.stats.Paused {
			a.setPlaybackPaused(false, nil)
		}
	})
	window.Focus()
}

func toggleMediaFoundationPlayback(playback *ui.VideoPlayer) {
	if playback.Playing() {
		playback.Pause()
	} else {
		playback.Play()
	}
}
