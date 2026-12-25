package app

import (
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
	item.OnClick(func() {
		defer redraw()
		a.openMediaFoundationPreview(source, a.title, false)
	})
}

func (a *app) mediaFoundationSettings() {
	c := ui.Current()
	p := colors(c.Theme())
	settingsRow("Media Foundation 试播", func() {
		settingsAction("选择视频").OnClick(func() {
			defer redraw()
			parent := a.accountWin
			go func() {
				files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent: parent, Title: "选择要试播的视频",
					Filters: []mygo.FileFilter{{Name: "视频文件", Extensions: []string{"mp4", "m4v", "mov"}}},
				})
				a.win.Update(func() {
					defer a.refreshUI()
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
		})
	})
	ui.Text("用系统原生解码器试播本地 MP4、M4V 或 MOV 样片，不影响当前直播设置。").Style(s.FontSize(10.5), s.TextColor(p.muted), s.MaxLines(2), s.Padding(0, 15, 14, 15))
	settingsDivider()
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
		Content: ui.View(func() {
			panel := &viewState{}
			mountView(panel, func() {
				c := ui.Current()
				a.applyTheme()
				p := colors(c.Theme())
				ui.Shortcut(0, ui.KeyEscape, func() { defer redraw(); window.Close() })
				ui.Shortcut(0, ui.KeySpace, func() {
					defer redraw()
					if opened && !failed {
						toggleMediaFoundationPlayback(playback)
					}
				})
				ui.Shortcut(0, ui.KeyM, func() {
					defer redraw()
					if opened && !failed {
						muted = !muted
						applyVolume()
					}
				})
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bg)).Children(func() {
					ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Background(s.Hex("#0b0b0e")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Video(playback).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)).Label("试播画面")
						initialPlayback := [5]bool{playback.Ready(), playback.Playing(), playback.Buffering(), playback.Ended(), playback.Err() != nil}
						ui.Watch(func() [5]bool {
							return [5]bool{playback.Ready(), playback.Playing(), playback.Buffering(), playback.Ended(), playback.Err() != nil}
						}, func(v, prev [5]bool) {
							if v != prev && v != initialPlayback {
								panel.refresh()
							}
						})
						switch {
						case failed:
							ui.Text("系统播放器无法播放此视频").Style(s.Position(s.Absolute), s.TextColor(s.Hex("#ffffff")))
						case playback.Err() != nil || !local && playback.Ended() || !opened && !playback.Ready() && !c.Now().Before(until):
							failed = true
							if !local {
								a.win.Update(func() {
									defer a.refreshUI()
									if a.mediaFoundationWin == window {
										a.toast = "系统播放器无法播放此线路，已返回 mpv"
										window.Close()
									}
								})
							} else {
								ui.Text("系统播放器无法播放此视频").Style(s.Position(s.Absolute), s.TextColor(s.Hex("#ffffff")))
							}
						case !playback.Ready():
							ui.Spinner().Style(s.Position(s.Absolute))
							schedule(c, 100*time.Millisecond)
						case !opened:
							opened = true
							a.win.Update(func() {
								defer a.refreshUI()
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
							ui.Spinner().Style(s.Position(s.Absolute))
						}
					})
					ui.Row().Style(s.Height(50), s.Padding(0, 14, 0, 14), s.Align(s.Center), s.Gap(8), s.Background(p.sidebar), s.BorderColor(p.line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
						playIcon, playLabel := iconPlay, "播放 · Space"
						if playback.Playing() {
							playIcon, playLabel = iconPause, "暂停 · Space"
						}
						iconButton(playIcon, playLabel).Disabled(!opened || failed).OnClick(func() {
							defer redraw()
							toggleMediaFoundationPlayback(playback)
						})
						muteIcon, muteLabel := iconVolume, "静音 · M"
						if muted || volume == 0 {
							muteIcon, muteLabel = iconMuted, "取消静音 · M"
						}
						iconButton(muteIcon, muteLabel).Disabled(!opened || failed).OnClick(func() {
							defer redraw()
							muted = !muted
							applyVolume()
						})
						sliderValue(&volume, 0, 100).Style(s.Width(110)).Label("试播音量").Disabled(!opened || failed).OnChange(func() {
							muted = false
							applyVolume()
						})
						ui.Box().Style(s.Grow(1))
						label := "关闭"
						if !local {
							label = "返回 mpv"
						}
						ui.Button(label).Style(s.Height(30), s.FontSize(12)).OnClick(func() {
							defer redraw()
							window.Close()
						})
					})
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
