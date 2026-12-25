//go:build darwin || windows

package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
	"time"
)

func (a *app) coverImage(raw string, radius ...float32) {
	a.coverImageMuted(raw, false, radius...)
}

func (a *app) coverImageMuted(raw string, muted bool, radius ...float32) {
	c := ui.Current()
	p := colors(c.Theme())
	image := a.cover(raw)
	box := ui.Box().Key(raw).Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip), s.Background(p.soft), roundCorners(radius))
	box.Children(func() {
		draw := func(image *ui.Bitmap) {
			if image == nil {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Icon(iconTV).Style(s.Width(24), s.Height(24), s.TextColor(p.faint)) })
			} else {
				picture := ui.Image(image).Fit(ui.Cover)
				picture.Style(s.Width(s.Fill), s.Height(s.Fill), roundCorners(radius))
				if muted {
					picture.Grayscale(true).Style(s.Opacity(offlineCoverOpacity))
				}
			}
		}
		if image != nil || !a.coverLoading[raw] {
			draw(image)
			return
		}
		if a.coverReady == nil {
			a.coverReady = map[string]*ui.Signal[*ui.Bitmap]{}
		}
		if a.coverReady[raw] == nil {
			a.coverReady[raw] = ui.NewSignal[*ui.Bitmap](nil)
		}
		ui.DynamicOn(a.coverReady[raw].Get, draw)
	})
}

type discoveryRow struct {
	key   string
	build func()
}

func (a *app) discoveryView(rooms []platforms.Room) {
	c := ui.Current()
	p := colors(c.Theme())
	width, _ := viewSize(c)
	available := width - a.contentNavWidth() - a.browseLeftInset() - contentInset - 1
	// 列数按侧栏展开时的宽度计算，收起过程中卡片平滑变宽而不跳列。
	columnWidth := width - sidebarWidth - 2*contentInset - 1
	columns := max(1, int((columnWidth+20)/256))
	coverHeight := (available - float32(columns-1)*20) / float32(columns) * 9 / 16
	rows := []discoveryRow{}
	seen := map[string]bool{}
	heading := func(key, title, page string) {
		rows = append(rows, discoveryRow{key, func() {
			c := ui.Current()
			ui.Row().Style(s.Height(42), s.Align(s.Center)).Children(func() {
				ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.text), s.Grow(1))
				if page != "" {
					all := ui.ButtonBase().Key("all-"+page).Style(s.Height(26), s.Padding(0, 7, 0, 7), s.Radius(6), s.Gap(3), s.Align(s.Center)).Label("查看全部" + title)
					bg, ink := s.Transparent, p.muted
					buttonFeedback(all, p)
					all.Style(s.Background(bg)).FocusRing(true)
					all.Children(func() {
						ui.Text("全部").Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(ink))
						ui.Icon(iconChevron).Style(s.Width(12), s.Height(12), s.TextColor(ink))
					})
					all.OnClick(func() {
						defer redraw()
						a.pendingPage = page
						schedule(c, time.Nanosecond)
					})
				}
				if key == "recommend-heading" {
					a.recommendationSettings()
				}
			})
		}})
	}
	personal := func(key, title, page string, list []platforms.Room, large bool) {
		if len(list) == 0 {
			return
		}
		heading(key+"-heading", title, page)
		limit := max(1, min(3, int((columnWidth+14)/260)))
		gap, bottom := float32(14), float32(13)
		if large {
			gap, bottom = 20, 22
		}
		list = list[:min(limit, len(list))]
		for _, r := range list {
			seen[roomKey(r)] = true
		}
		rows = append(rows, discoveryRow{key, func() {
			ui.Row().Style(s.Gap(gap), s.Padding(0, 0, bottom, 0)).Children(func() {
				for _, r := range list {
					cardWidth := (available - float32(limit-1)*gap) / float32(limit)
					ui.Column().Key(roomKey(r)).Style(s.Width(cardWidth), s.MinWidth(0)).Children(func() {
						if large {
							// 关注中且正在直播的内容与推荐卡片同级，首页第一眼就能看到。
							a.roomCard(r, cardWidth*9/16, false)
							return
						}
						a.personalRoom(r, false)
					})
				}
			})
		}})
	}
	live := []platforms.Room{}
	if a.page == "home" {
		// favoriteRooms 会用本次刷新的状态覆盖收藏；刷新尚未完成时仍可用上次保存的开播状态。
		for _, r := range a.favoriteRooms() {
			if r.Live {
				live = append(live, r)
			}
		}
		personal("live", "关注正在直播", "favorites", live, true)
		if a.library != nil {
			recent := []platforms.Room{}
			for _, r := range a.library.History {
				if !seen[roomKey(r)] {
					recent = append(recent, r)
				}
			}
			personal("recent", "最近观看", "history", recent, false)
		}
	}
	recommended := a.visibleRecommendations(rooms)
	recommendationTitle := a.platform().Name() + "推荐"
	if a.page == "home" {
		recommendationTitle = "为你推荐"
	}
	heading("recommend-heading", recommendationTitle, "")
	if len(recommended) == 0 {
		rows = append(rows, discoveryRow{"catalog-state", func() {
			if a.catalogLoading {
				ui.Row().Style(s.Height(190), s.Gap(20), s.Padding(0, 0, 18, 0)).Children(func() {
					for range min(2, columns) {
						ui.Box().Style(s.Grow(1), s.Height(170), s.Radius(11), s.Background(p.soft))
					}
				})
				return
			}
			title := "暂时没有直播间"
			if a.catalogError != "" {
				title = "暂时无法加载推荐"
			}
			ui.Column().Style(s.Height(170), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.muted))
				if a.catalogError != "" {
					ui.Text(a.catalogError).Style(s.FontSize(11), s.TextColor(p.faint), s.MaxWidth(400), s.MaxLines(2), s.TextAlign(s.Center))
				}
				ui.Button("重新加载推荐").Style(s.Height(28), s.FontSize(11.5)).OnClick(func() {
					defer redraw()
					a.loadCatalog(1)
				})
			})
		}})
	} else {
		if len(live) == 0 && (a.library == nil || len(a.library.History) == 0) {
			featured := recommended[0]
			recommended = recommended[1:]
			rows = append(rows, discoveryRow{"featured:" + roomKey(featured), func() { a.featuredRoom(featured, available) }})
		}
		for start := 0; start < len(recommended); start += columns {
			index := start
			end := min(len(recommended), start+columns)
			rows = append(rows, discoveryRow{"recommend:" + roomKey(recommended[start]), func() {
				ui.Row().Style(s.Gap(20), s.Padding(0, 0, 24, 0), s.Align(s.Stretch)).Children(func() {
					for col := 0; col < columns; col++ {
						ui.Column().Key(col).Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
							if index+col < end {
								a.roomCard(recommended[index+col], coverHeight, a.page == "home")
							}
						})
					}
				})
			}})
		}
	}
	if a.catalogMore {
		rows = append(rows, discoveryRow{"load-more", func() {
			ui.Box().Style(s.Height(60), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Button("加载更多直播").Style(s.FontSize(11.5), s.Height(29)).Disabled(a.catalogLoading).OnClick(func() {
					defer redraw()
					a.loadCatalog(a.catalogPage + 1)
				})
			})
		}})
	}
	a.grid.Key = func(i int) any { return rows[i].key }
	// 元信息晚于首页到达时，保持滚动位置，不能把新插入的关注分组藏在视口上方。
	a.grid.KeepOffset = true
	roomList(&a.grid, len(rows), func(i int) { rows[i].build() }).Key("discovery").Style(s.Grow(1), s.MinHeight(0), s.Padding(0, contentInset, 20, a.browseLeftInset()))
}

func (a *app) personalRoom(r platforms.Room, live bool) {
	c := ui.Current()
	p := colors(c.Theme())
	b := ui.ButtonBase().Style(s.Width(s.Fill), s.Height(86), s.Padding(10), s.Gap(10), s.Align(s.Center), s.Radius(10), s.BorderWidth(1), s.BorderColor(p.line), s.Background(p.bg)).Label("打开 " + r.Anchor + " " + r.Title).Disabled(a.player == nil)
	buttonFeedback(b, p)
	b.Children(func() {
		ui.Box().Style(s.Width(80), s.Height(50), s.Radius(7), s.Overflow(s.Clip), s.NoShrink(true)).Children(func() { a.coverImage(r.Cover, 7); sourceBadge(r.Platform, true) })
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Text(a.displayRoomName(r)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.text), s.SingleLine(true))
			ui.Text(r.Title).Style(s.FontSize(10.5), s.TextColor(p.muted), s.SingleLine(true))
			if live {
				ui.Row().Style(s.Gap(5)).Children(func() {
					ui.Box().Style(s.Width(4), s.Height(4), s.Radius(2), s.Margin(3, 0, 0, 0), s.Background(s.Hex("#5ba789")))
					ui.Text("直播中").Style(s.FontSize(9.5), s.TextColor(p.faint))
				})
			}
		})
	})
	b.OnClick(func() {
		defer redraw()
		a.playRoom(r)
	})
	b.ContextMenu(func(m *ui.Menu) { a.roomMenu(m, r, false) })
}
func (a *app) featuredRoom(r platforms.Room, width float32) {
	c := ui.Current()
	p := colors(c.Theme())
	coverWidth := min(float32(330), width*.47)
	height := coverWidth * 9 / 16
	ui.Box().Style(s.Padding(0, 0, 22, 0)).Children(func() {
		b := ui.ButtonBase().Style(s.Width(s.Fill), s.Height(height), s.Gap(22), s.Align(s.Center), s.Radius(12), s.Background(p.soft), s.Overflow(s.Clip)).Label("精选直播 " + r.Anchor + " " + r.Title).Disabled(a.player == nil)
		b.Children(func() {
			ui.Box().Style(s.Width(coverWidth), s.Height(height), s.NoShrink(true), s.Overflow(s.Clip)).Children(func() { a.coverImage(r.Cover, 12, 0, 0, 12); sourceBadge(r.Platform, false) })
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(16, 20, 16, 0), s.Gap(10)).Children(func() {
				ui.Text(r.Title).Style(s.FontSize(18), s.FontWeight(600), s.LineHeight(1.35), s.MaxLines(3), s.TextColor(p.text))
				ui.Text(a.displayRoomName(r)).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(iconPlay).Style(s.Width(12), s.Height(12), s.TextColor(p.accent))
					ui.Text("进入直播间").Style(s.FontSize(11), s.FontWeight(500), s.TextColor(p.accent))
				})
			})
		})
		b.OnClick(func() {
			defer redraw()
			a.playRoom(r)
		})
		recommended := a.page == "home"
		menu := func(m *ui.Menu) { a.roomMenu(m, r, recommended) }
		b.ContextMenu(menu)
		if recommended && a.homeRecommendationFilterEnabled() {
			iconButton(iconMore, "推荐操作 · "+a.displayRoomName(r)).Style(s.Width(26), s.Height(24), s.Position(s.Absolute), s.Top(8), s.Right(8)).Menu(menu)
		}
	})
}
