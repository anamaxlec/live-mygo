//go:build darwin || windows

package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

func (a *app) raceMenuUnlocked() bool { return a.library != nil && a.library.Preferences.RaceMenu }

func (a *app) unlockRaceMenu() bool {
	if a.library == nil || a.raceMenuUnlocked() {
		return false
	}
	a.settings.versionTaps++
	if a.settings.versionTaps < 5 {
		return false
	}
	a.settings.versionTaps = 0
	next := a.library.Preferences
	next.RaceMenu = true
	a.savePreferences(next)
	return a.raceMenuUnlocked()
}

func (a *app) sourcePlatforms() []platforms.Platform {
	out := []platforms.Platform{platforms.Bilibili, platforms.Douyu, platforms.Huya, platforms.Douyin, platforms.Qie}
	if a.raceMenuUnlocked() {
		out = append(out, platforms.FLive)
	}
	return out
}

func (a *app) sourceLabels() []string {
	var out []string
	for _, p := range a.sourcePlatforms() {
		out = append(out, p.Name())
	}
	return out
}

func (a *app) raceCatalog(rooms []platforms.Room) {
	c := ui.Current()
	if len(rooms) == 0 {
		if a.catalogLoading {
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Spinner().Style(s.Width(18), s.Height(18)) })
		} else {
			emptyState(logoFLive, "暂时没有可用频道", a.catalogError, func() { a.loadCatalog(1) })
		}
		return
	}
	p := colors(c.Theme())
	a.grid.Key = func(i int) any { return roomKey(rooms[i]) }
	roomList(&a.grid, len(rooms), func(i int) {
		room := rooms[i]
		ui.Box().Style(s.Width(s.Fill), s.Padding(0, contentInset, 8, a.browseLeftInset())).Children(func() {
			button := ui.ButtonBase().Key(roomKey(room)).Style(s.Width(s.Fill), s.Height(64), s.Padding(0, 14, 0, 14), s.Gap(12), s.Radius(10), s.Align(s.Center)).Label("播放赛事频道 " + room.Title)
			buttonFeedback(button, p)
			button.Children(func() {
				ui.Box().Style(s.Width(36), s.Height(36), s.NoShrink(true), s.Radius(10), s.Background(p.soft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(logoFLive).Style(s.Width(23), s.Height(23), s.TextColor(p.muted))
				})
				ui.Text(room.Title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.text), s.MaxLines(2), s.Grow(1), s.MinWidth(0))
				status, ink := "离线", p.faint
				if room.Live {
					status, ink = "在线", p.accent
				}
				ui.Box().Style(s.Width(4), s.Height(4), s.Radius(2), s.Background(ink))
				ui.Text(status).Style(s.FontSize(11), s.TextColor(p.muted))
				ui.Icon(iconChevron).Style(s.Width(12), s.Height(12), s.TextColor(p.faint))
			})
			button.OnClick(func() {
				defer redraw()
				if a.player != nil {
					a.resolve(platforms.FLive, room.ID, -1)
				}
			})
		})
	}).Style(s.Grow(1), s.MinHeight(0))
}

func (a *app) raceSourceList() {
	raceSourceList(a.stream, a.busy, func(id string) {
		// 选中态立即跟随用户操作；resolve 会取消上一条线路的请求。
		room := a.stream.Room
		a.stream.SourceID = id
		a.resolve(room.Platform, room.ID, -1, id)
	})
}

func raceSourceList(stream *platforms.Stream, busy bool, choose func(string)) {
	c := ui.Current()
	p := colors(c.Theme())
	if stream == nil || len(stream.Sources) == 0 {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
			ui.Icon(logoFLive).Style(s.Width(25), s.Height(25), s.TextColor(p.faint))
			ui.Text("选择频道后查看线路").Style(s.FontSize(12), s.TextColor(p.muted))
		})
		return
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Padding(10), s.Gap(6)).Children(func() {
			for _, source := range stream.Sources {
				selected := source.ID == stream.SourceID
				button := ui.ButtonBase().Key(source.ID).Style(s.Width(s.Fill), s.MinHeight(44), s.Padding(10, 12), s.Radius(8), s.Gap(10), s.Align(s.Center)).Label("切换赛事线路 " + source.Name)
				bg := s.Transparent
				if selected {
					bg = p.soft
				} else {
					buttonFeedback(button, p)
				}
				button.Style(s.Background(bg)).FocusRing(true).Children(func() {
					ui.Text(source.Name).Style(s.FontSize(11.5), s.TextColor(p.text), s.Grow(1), s.MinWidth(0), s.MaxLines(2))
					if selected {
						if busy {
							ui.Spinner().Style(s.Width(13), s.Height(13))
						} else {
							ui.Icon(iconCheck).Style(s.Width(13), s.Height(13), s.TextColor(p.accent))
						}
					}
				})
				button.OnClick(func() {
					defer redraw()
					if !selected || !busy {
						choose(source.ID)
					}
				})
			}
		})
	})

}
