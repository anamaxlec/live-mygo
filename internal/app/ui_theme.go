//go:build darwin || windows

package app

import (
	"github.com/egoist/mygo"

	"github.com/egoist/mygo/ui"
	"live-mygo/internal/library"
	"time"
)

func (a *app) customAppearance() bool {
	return a.library != nil && a.library.Preferences.Appearance != "system" && a.library.Preferences.Appearance != ""
}

func (a *app) applyTheme() {
	c := ui.Current()
	if !a.customAppearance() {
		return
	}

	t := ui.LightTheme()
	if a.library.Preferences.Appearance == "dark" {
		t = ui.DarkTheme()
	}
	t.Accent, t.AccentHover, t.AccentPressed, t.Focus = c.Theme().Accent, c.Theme().AccentHover, c.Theme().AccentPressed, c.Theme().Focus
	c.SetTheme(t)
}

func (a *app) savePreferences(next library.Preferences) bool {
	if a.library == nil {
		return false
	}
	before := a.library.Preferences
	if err := a.library.SetPreferences(next); err != nil {
		a.toast = "偏好设置未能保存"
		if a.win != nil {
			a.refreshUI()
			a.win.Invalidate()
		}
		return false
	}
	a.applySavedPreferences(before, next)
	return true
}

func (a *app) applySavedPreferences(before, next library.Preferences) {
	root := a.rootApp()
	for _, viewer := range root.allPlaybackWindows() {
		if !viewer.closing {
			viewer.applyLocalPreferences(before, next)
		}
	}
}

func (a *app) applyLocalPreferences(before, next library.Preferences) {
	if a.parent == nil && a.win != nil && before.Appearance != next.Appearance {
		// 同时更新 AppKit 材质、窗口底色与原生菜单，不能只更换 UI 画布的颜色。
		mygo.Theme.SetSource(mygo.ThemeSource(next.Appearance))
	}
	if a.parent == nil && before.NotifyEnabled != next.NotifyEnabled {
		a.notificationKnown = nil
		a.armNotifications()
		if next.NotifyEnabled {
			a.refreshFavoriteRooms(true, true)
		}
	}
	if before.AudioOnly != next.AudioOnly && !a.audioModeChanging && a.monitorKey == "" {
		a.stopRecording()
		mode := "auto"
		if next.AudioOnly {
			mode = "no"
			a.clearFlyingChat()
		}
		a.command("set", "vid", mode)
	}
	if a.preferencesTimer != nil {
		a.preferencesTimer.Stop()
		a.preferencesTimer = nil
	}
	a.preferencesDeadline = time.Time{}
	if a.client != nil && before.DouyuLegacyTLS != next.DouyuLegacyTLS {
		a.client.SetDouyuChatCompatibility(next.DouyuLegacyTLS)
		if a.stream != nil && a.stream.Room.Platform == "douyu" {
			a.startChat(true)
		}
	}
	a.updateCaptionPreferences(before, next)
	if a.win != nil {
		a.refreshUI()
		a.win.Invalidate()
	}
	if a.accountWin != nil && !a.accountWin.IsDestroyed() {
		a.settingsPanel.refresh()
		a.accountWin.Invalidate()
	}
	if a.filterWin != nil && !a.filterWin.IsDestroyed() {
		a.filterWin.Invalidate()
	}
}

func (a *app) leavePlayer() {
	if a.page != "player" && a.cardOpenAt.IsZero() {
		return
	}
	a.suspendImmersive()
	if a.busy {
		a.generation++
		if a.resolveCancel != nil {
			a.resolveCancel()
			a.resolveCancel = nil
		}
		if a.reconnectTimer != nil {
			a.reconnectTimer.Stop()
			a.reconnectTimer = nil
		}
		a.busy = false
		if !a.shown {
			a.status = "已取消连接"
		}
	}
	if a.library != nil && a.library.Preferences.PauseWhenBrowsing && a.shown && !a.stats.Paused {
		a.togglePause()
		a.pausedOnLeave = true
	}
	if a.hasSideViewer() && a.sideViewer.player != nil {
		side := a.sideViewer
		side.surface.Show(false)
		if a.library != nil && a.library.Preferences.PauseWhenBrowsing && side.shown && !side.stats.Paused {
			side.setPlaybackPaused(true, nil)
			side.pausedOnLeave = true
		}
	}
}

// 滑块即时预览，停下后合并写盘，避免拖动时每一帧都同步文件。
func (a *app) previewPreferences(next library.Preferences) {
	if a.library == nil {
		return
	}
	before := a.library.Preferences
	a.library.Preferences = next
	a.updateCaptionPreferences(before, next)
	if a.preferencesTimer != nil {
		a.preferencesTimer.Stop()
	}
	a.preferencesDeadline = time.Now().Add(250 * time.Millisecond)
	if a.win == nil {
		return
	}
	if sig := a.captionRevision; sig != nil {
		sig.Set(sig.Peek() + 1)
	}
	a.preferencesTimer = time.AfterFunc(250*time.Millisecond, func() {
		a.win.Update(func() {
			defer a.refreshUI()
			if !a.closing && !time.Now().Before(a.preferencesDeadline) {
				a.savePreferences(a.library.Preferences)
			}
		})
	})
}
