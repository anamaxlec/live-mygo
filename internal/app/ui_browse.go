//go:build darwin || windows

package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

func (a *app) contentNavWidth() float32 {
	if !a.navMeasured {
		if a.focusMode {
			return 0
		}
		return sidebarWidth
	}
	return a.navWidth
}

func (a *app) browseLeftInset() float32 {
	// 以开关右缘推导安全线；macOS 的开关先避开系统红绿灯。
	return max(contentInset, browseSidebarLeft()+30+7-a.contentNavWidth())
}

func (a *app) browseView() {
	c := ui.Current()
	p := colors(c.Theme())
	rooms, title := a.catalog, a.platformLabel
	if a.page == "home" {
		title = "首页"
	}
	local := a.page == "favorites" || a.page == "history"
	if local {
		title, rooms = "关注", nil
		if a.library != nil {
			if a.favoriteGroup != "" && !slices.Contains(a.library.FavoriteGroups(), a.favoriteGroup) {
				a.favoriteGroup = ""
			}
			rooms = a.favoriteRooms()
			if a.favoritesLiveOnly {
				// favoriteRooms 返回共享缓存，必须先拷贝再原地过滤，否则会破坏缓存。
				rooms = slices.DeleteFunc(slices.Clone(rooms), func(r platforms.Room) bool { return !a.libraryRooms[roomKey(r)].Live })
			}
		}
		if a.page == "history" {
			title = "最近观看"
			if a.library != nil {
				rooms = a.library.History
			}
		}
		if a.libraryPlatform != "" {
			filtered := make([]platforms.Room, 0, len(rooms))
			for _, r := range rooms {
				if string(r.Platform) == a.libraryPlatform {
					filtered = append(filtered, r)
				}
			}
			rooms = filtered
		}
		if a.page == "favorites" && a.favoriteGroup != "" {
			filtered := make([]platforms.Room, 0, len(rooms))
			for _, room := range rooms {
				if a.library.Details(room).Group == a.favoriteGroup {
					filtered = append(filtered, room)
				}
			}
			rooms = filtered
		}
	} else if a.catalogQuery != "" {
		title = "“" + a.catalogQuery + "”"
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		left := a.browseLeftInset()
		// 浏览页与播放页共用标题栏中线，侧栏开关和系统按钮不再错层。
		ui.Row().Style(s.Height(watchHeaderHeight), s.Padding(0, titlebarRight(contentInset), 0, left), s.Gap(12), s.Align(s.Center)).DragWindow().Children(func() {
			if a.catalogQuery != "" {
				backButton("end-search", "返回", "返回浏览", a.leaveSearch)
			}
			ui.Text(title).Style(s.FontSize(23), s.FontWeight(650), s.TextColor(p.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			if local && len(rooms) > 0 {
				ui.Textf("%d 个直播间", len(rooms)).Style(s.FontSize(12), s.TextColor(p.muted))
			}
			if a.page == "favorites" {
				filterButton("只看直播", a.favoritesLiveOnly).OnClick(func() { a.favoritesLiveOnly = !a.favoritesLiveOnly; a.grid = roomListState{}; redraw() })
				a.followImportMenu()
				refreshButton("refresh-favorites", "刷新开播状态", a.libraryRefreshing && !a.notificationRefresh, a.libraryRefreshing && !a.notificationRefresh || a.library == nil || len(a.library.Favorites) == 0, func() { a.refreshFavorites(true) })
			}
			if !local {
				if a.catalogQuery != "" {
					selectValue(&a.platformLabel, a.sourceLabels()).Style(s.Width(100), s.Height(28), s.FontSize(12)).Label("搜索平台").OnChange(func() {
						defer redraw()
						a.catalog = nil
						a.grid = roomListState{}
						a.loadCatalog(1)
					})
				}
				refreshButton("refresh", "刷新", a.catalogLoading, a.catalogLoading, func() { a.loadCatalog(1) })
			}
		})
		if !local && a.page == string(platforms.FLive) {
			a.raceCatalog(rooms)
			return
		}
		if local {
			ui.Row().Style(s.Height(30), s.Margin(0, contentInset, 20, a.browseLeftInset()-filterTabPad), s.Gap(5), s.Align(s.Center)).Children(func() {
				for _, source := range append([]platforms.Platform{""}, a.sourcePlatforms()...) {
					id, label := string(source), "全部"
					if source != "" {
						label = source.Name()
					}
					filterButton(label, a.libraryPlatform == id).OnClick(func() {
						defer redraw()
						a.libraryPlatform = id
						a.grid = roomListState{}
					})
				}
				if a.page == "favorites" && a.library != nil && len(a.library.FavoriteGroups()) > 0 {
					ui.Box().Style(s.Grow(1))
					group := a.favoriteGroup
					if group == "" {
						group = "全部分组"
					}
					ui.Button(group).Style(s.Width(126), s.Height(28), s.FontSize(11.5)).Label("关注分组").Menu(func(m *ui.Menu) {
						m.Item("全部分组").Checked(a.favoriteGroup == "").OnClick(func() {
							defer redraw()
							a.favoriteGroup = ""
							a.grid = roomListState{}
						})
						m.Separator()
						for _, name := range a.library.FavoriteGroups() {
							m.Item(name).Checked(a.favoriteGroup == name).OnClick(func() {
								defer redraw()
								a.favoriteGroup = name
								a.grid = roomListState{}
							})
						}
					})
				}
			})
		} else if a.catalogQuery == "" && a.page != "home" {
			a.categoryBar()
		}
		if !local && a.catalogQuery == "" && a.category.ID == "" {
			a.discoveryView(rooms)
			return
		}
		if !local && a.catalogLoading && len(rooms) == 0 {
			a.roomGrid(nil, true, false)
			return
		}
		if !local && a.catalogError != "" && len(rooms) == 0 {
			emptyState(iconTV, "暂时无法加载直播", a.catalogError, func() { a.loadCatalog(1) })
			return
		}
		if len(rooms) == 0 {
			if !local && a.catalogQuery == "" && a.category.ID != "" {
				emptyStateAction(iconTV, "这个分区暂时没有直播", "", "查看全部直播", func() { a.selectCategory(platforms.Category{}) })
				return
			}
			heading, detail, icon := "没有找到直播间", "换一个主播名，或直接输入房间号。", iconSearch
			if a.page == "favorites" && a.favoritesLiveOnly && a.library != nil && len(a.library.Favorites) > 0 {
				emptyStateAction(iconHeart, "当前没有确认开播的直播间", "可以刷新开播状态，或查看全部关注。", "查看全部关注", func() {
					a.favoritesLiveOnly = false
					a.libraryPlatform = ""
					a.favoriteGroup = ""
					a.grid = roomListState{}
				})
				return
			}
			if a.page == "favorites" {
				heading, detail, icon = "还没有关注直播间", "点亮直播间的爱心，即可在这里找到它。", iconHeart
			} else if a.page == "history" {
				heading, detail, icon = "最近观看的直播会留在这里", "打开一个直播间，开始观看。", iconHistory
			}
			if local && a.libraryPlatform != "" {
				heading, detail = "这个平台暂时没有直播间", "切换到全部，查看其他平台的直播间。"
			}
			if a.page == "favorites" && a.favoriteGroup != "" {
				emptyStateAction(iconHeart, "没有匹配的关注直播间", "换一个来源或分组试试。", "查看全部关注", func() { a.libraryPlatform = ""; a.favoriteGroup = ""; a.grid = roomListState{} })
				return
			}
			if local {
				emptyStateAction(icon, heading, detail, "浏览直播", func() {
					a.pendingPage = string(a.platform())
					schedule(c, time.Nanosecond)
				})
			} else {
				emptyStateAction(icon, heading, detail, "快捷搜索直播", a.openQuickSearch)
			}
			return
		}
		if !local && a.catalogError != "" {
			ui.Text(a.catalogError).Style(s.FontSize(12), s.TextColor(p.danger), s.Margin(0, contentInset, 14, a.browseLeftInset()))
		}
		a.roomGrid(rooms, false, !local && a.catalogMore)
	})
}

// refreshButton 用图标加文字说明操作对象，避免顶栏只浮着一个刷新图标。
func refreshButton(key, label string, loading, disabled bool, action func()) {
	c := ui.Current()
	p := colors(c.Theme())
	b := ui.ButtonBase().Key(key).Style(s.Height(28), s.Padding(0, 9, 0, 9), s.Radius(7), s.Gap(6), s.Align(s.Center)).Label(label).Tooltip(shortcutLabel(label + " · ⌘R")).Disabled(disabled)
	buttonFeedback(b, p)
	ink := p.muted
	b.Children(func() {
		ui.Box().Style(s.Width(14), s.Height(14), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if loading {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			} else {
				ui.Icon(iconRefresh).Style(s.Width(14), s.Height(14), s.TextColor(ink))
			}
		})
		ui.Text("刷新").Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(ink))
	})
	b.OnClick(func() {
		defer redraw()
		if !disabled {
			action()
		}
	})
}

// backButton 给搜索结果的标题栏一个明确的返回入口，不再只留一个无文字的 ×。
func backButton(key, label, tooltip string, action func()) {
	c := ui.Current()
	p := colors(c.Theme())
	b := ui.ButtonBase().Key(key).Style(s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(7), s.Gap(5), s.Align(s.Center)).Label(label).Tooltip(tooltip)
	buttonFeedback(b, p)
	ink := p.muted
	b.Children(func() {
		ui.Icon(iconBack).Style(s.Width(14), s.Height(14), s.TextColor(ink))
		ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(ink))
	})
	b.OnClick(func() {
		defer redraw()
		action()
	})
}

// filterTabPad 是分区胶囊的横向内边距；分区栏整体左移同样的距离，
// 让首个标签的文字与标题、分组标题落在同一条左边线上。
const filterTabPad float32 = 11

func filterButton(label string, selected bool, dropdown ...bool) ui.Element {
	c := ui.Current()
	p := colors(c.Theme())
	b := ui.ButtonBase().Style(s.Height(28), s.Padding(0, filterTabPad, 0, filterTabPad), s.Radius(7), s.Gap(5)).Label(label)
	bg, ink := s.Transparent, p.muted
	if selected {
		bg, ink = p.selected, p.text
	} else {
		buttonFeedback(b, p)
	}
	b.Style(s.Background(bg))
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(ink), s.SingleLine(true), s.MaxWidth(160))
		if len(dropdown) > 0 && dropdown[0] {
			ui.Icon(iconChevronDown).Style(s.Width(10), s.Height(10), s.TextColor(p.muted))
		}
	})
	return b
}

func (a *app) categoryBar() {
	groups := a.categories[a.platform()]
	ui.Row().Style(s.Height(30), s.Margin(0, contentInset, 20, a.browseLeftInset()-filterTabPad), s.Gap(4), s.Align(s.Center)).Children(func() {
		filterButton("全部直播", a.category.ID == "").OnClick(func() {
			defer redraw()
			a.selectCategory(platforms.Category{})
		})
		if len(groups) == 0 {
			if a.categoryLoading[a.platform()] {
				ui.Spinner().Style(s.Width(12), s.Height(12), s.Margin(0, 7))
			} else {
				filterButton("加载分区", false).OnClick(func() {
					defer redraw()
					a.loadCategories(a.platform())
				})
			}
			return
		}
		overflowSelected := a.category.ID != ""
		for _, group := range groups[:min(5, len(groups))] {
			selected := a.category.ParentID == group.ID
			if selected {
				overflowSelected = false
			}
			label := group.Name
			if selected {
				label = a.category.Name
			}
			b := filterButton(label, selected, true)
			b.Menu(func(m *ui.Menu) {
				for _, sub := range group.Children[:min(12, len(group.Children))] {
					m.Item(sub.Name).Checked(a.category.ID == sub.ID && a.category.ParentID == sub.ParentID).OnClick(func() {
						defer redraw()
						a.selectCategory(sub)
					})
				}
				if len(group.Children) > 12 {
					m.Separator()
					m.Item("查看全部分区…").OnClick(func() {
						defer redraw()
						a.categoryWindow(group.ID)
					})
				}
			})
		}
		if len(groups) > 5 {
			moreLabel := "更多"
			if overflowSelected && a.category.Name != "" {
				moreLabel = a.category.Name
			}
			b := filterButton(moreLabel, overflowSelected, true).Label("更多分区")
			b.OnClick(func() {
				defer redraw()
				a.categoryWindow(a.category.ParentID)
			})
		}
	})
}

func (a *app) selectCategory(category platforms.Category) {
	if category.ID == a.category.ID && category.ParentID == a.category.ParentID {
		return
	}
	a.category = category
	a.catalog = nil
	a.grid = roomListState{}
	a.loadCatalog(1)
}

func (a *app) clearSearch() {
	a.catalogQuery = ""
	a.roomInput = ""
	a.catalog = nil
	a.grid = roomListState{}
	a.loadCatalog(1)
}

// leaveSearch 退出搜索结果回到推荐页，并把侧栏展开，避免只剩左上角开关可操作。
func (a *app) leaveSearch() {
	a.focusMode = false
	a.clearSearch()
}

func (a *app) loadCategories(source platforms.Platform) {
	if a.categoryLoading[source] || len(a.categories[source]) > 0 {
		return
	}
	a.categoryLoading[source] = true
	go func() {
		groups, err := a.client.Categories(a.ctx, source)
		a.win.Update(func() {
			defer a.refreshUI()
			if a.closing {
				return
			}
			a.categoryLoading[source] = false
			if err == nil {
				a.categories[source] = groups
			}
		})
	}()
}

func (a *app) roomGrid(rooms []platforms.Room, skeleton, more bool) {
	a.grid.Key = nil
	c := ui.Current()
	p := colors(c.Theme())
	w, _ := viewSize(c)
	available := w - a.contentNavWidth() - a.browseLeftInset() - contentInset - 1
	const gap float32 = 20
	columnWidth := w - sidebarWidth - 2*contentInset - 1
	columns := max(1, int((columnWidth+gap)/(236+gap)))
	coverHeight := (available - float32(columns-1)*gap) / float32(columns) * 9 / 16
	count := len(rooms)
	if skeleton {
		count = columns * 2
	}
	rows := (count + columns - 1) / columns
	total := rows
	if more {
		total++
	}
	roomList(&a.grid, total, func(row int) {
		if row == rows {
			ui.Row().Style(s.Height(62), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				label := "加载更多"
				if a.catalogLoading {
					label = "正在加载"
					ui.Spinner().Style(s.Width(12), s.Height(12), s.Margin(0, 8))
				}
				ui.Button(label).Style(s.Height(29), s.FontSize(12)).Disabled(a.catalogLoading).OnClick(func() {
					defer redraw()
					a.loadCatalog(a.catalogPage + 1)
				})
			})
			return
		}
		ui.Row().Style(s.Gap(gap), s.Padding(0, 0, 25, 0), s.Align(s.Stretch)).Children(func() {
			for column := range columns {
				i := row*columns + column
				ui.Column().Key(column).Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					if i >= count {
						return
					}
					if skeleton {
						ui.Column().Style(s.Gap(11)).Children(func() {
							ui.Box().Style(s.Height(coverHeight), s.Radius(9), s.Background(p.soft))
							ui.Box().Style(s.Height(12), s.Width(s.Percent(86)), s.Radius(4), s.Background(p.soft))
							ui.Box().Style(s.Height(10), s.Width(s.Percent(48)), s.Radius(4), s.Background(p.soft))
							ui.Box().Style(s.Height(10))
						})
					} else {
						a.roomCard(rooms[i], coverHeight, false)
					}
				})
			}
		})
	}).Key("room-grid").
		Style(s.Grow(1), s.Padding(0, contentInset, 20, a.browseLeftInset()))
}

func (a *app) roomCard(r platforms.Room, coverHeight float32, recommended bool) {
	c := ui.Current()
	p := colors(c.Theme())
	fresh, known := a.libraryRooms[roomKey(r)]
	offline := a.page == "favorites" && known && !fresh.Live
	titleInk := p.text
	if offline {
		titleInk = p.muted
	}
	ui.Column().Key(string(r.Platform) + ":" + r.ID).Style(s.Gap(4)).Children(func() {
		menu := func(m *ui.Menu) { a.roomMenu(m, r, recommended) }
		b := ui.ButtonBase().Key("open").Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Width(s.Percent(100)), s.MinWidth(0), s.Gap(7), s.Radius(9)).Label("播放 " + r.Anchor + " " + r.Title).Disabled(a.player == nil)
		b.Children(func() {
			ui.Box().Style(s.Height(coverHeight), s.Radius(9), s.Background(p.soft)).Children(func() {
				a.coverImageMuted(r.Cover, offline, 9)
				coverPlayCue(b)
				if a.page == "favorites" {
					if known && fresh.Live {
						ui.Row().Key("state").Style(s.Position(s.Absolute), s.Top(8), s.Right(8), s.Padding(4, 7), s.Gap(4), s.Radius(5), s.Align(s.Center), s.Background(liveBadge)).Children(func() {
							ui.Box().Style(s.Width(5), s.Height(5), s.Radius(2.5), s.Background(s.RGBA(255, 255, 255, .95)))
							ui.Text("直播中").Style(s.FontSize(10), s.FontWeight(600), s.TextColor(s.Hex("#ffffff")))
						})
					} else {
						state := "待刷新"
						if offline {
							state = "未开播"
						} else if a.failedFavorites[roomKey(r)] {
							state = "刷新失败"
						}
						ui.Text(state).Style(s.FontSize(10), s.TextColor(p.muted), s.Padding(4, 7), s.Background(p.bg), s.Radius(5), s.Position(s.Absolute), s.Top(8), s.Right(8))
					}
				}
				if r.Heat > 0 {
					ui.Row().Style(s.Position(s.Absolute), s.Bottom(8), s.Right(8), s.Padding(3, 6), s.Radius(5), s.Gap(4), s.Align(s.Center), s.Background(s.RGBA(0, 0, 0, 0.42))).Tooltip("平台热度").Children(func() {
						ui.Icon(iconSignal).Style(s.Width(11), s.Height(11), s.TextColor(s.Hex("#ffffff")))
						ui.Text(heatLabel(r.Heat)).Style(s.FontSize(10), s.TextColor(s.Hex("#ffffff")))
					})
				}
				sourceBadge(r.Platform, false)
			})
			ui.Text(r.Title).Style(s.FontSize(13), s.FontWeight(500), s.LineHeight(1.32), s.MaxLines(2), s.Width(s.Percent(100)), s.MinWidth(0), s.TextColor(titleInk))
		})
		b.OnClick(func() {
			defer redraw()
			a.playRoom(r)
		})
		b.ContextMenu(menu)
		ui.Row().Style(s.Height(22), s.Gap(5), s.Align(s.Center)).Children(func() {
			ui.Text(a.displayRoomName(r)).Style(s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			if a.library != nil {
				icon, label := iconHeart, "关注 "+a.displayRoomName(r)
				if a.library.Has(r) {
					icon, label = iconHeartFilled, "取消关注 "+a.displayRoomName(r)
				}
				iconButton(icon, label).Style(s.Width(25), s.Height(22)).OnClick(func() {
					defer redraw()
					a.toggleFavorite(r)
				})
				if recommended && a.homeRecommendationFilterEnabled() {
					iconButton(iconMore, "推荐操作 · "+a.displayRoomName(r)).Style(s.Width(25), s.Height(22)).Menu(menu)
				}
			}
		})
	})
}

func heatLabel(n int64) string {
	if n >= 10000 {
		return fmt.Sprintf("%.1f万", float64(n)/10000)
	}
	return fmt.Sprint(n)
}

func roomURL(r platforms.Room) string {
	if r.Platform == platforms.FLive {
		return "https://flive.dpdns.org/player?channelId=" + r.ID
	}
	if r.Platform == platforms.Douyin {
		return "https://live.douyin.com/" + r.ID
	}
	if r.Platform == platforms.Qie {
		return "https://www.qie.tv/" + r.ID
	}
	if r.Platform == platforms.Huya {
		return "https://www.huya.com/" + r.ID
	}
	if r.Platform == platforms.Douyu {
		return "https://www.douyu.com/" + r.ID
	}
	return "https://live.bilibili.com/" + r.ID
}

func (a *app) roomMenu(m *ui.Menu, r platforms.Room, recommended bool) {
	c := ui.Current()
	m.Item("播放直播间").Disabled(a.player == nil).OnClick(func() {
		defer redraw()
		a.playRoom(r)
	})
	m.Item("新窗口观看").Disabled(a.player == nil || a.extraWindowLimitReached()).OnClick(func() {
		defer redraw()
		a.openExtraRoom(r)
	})
	m.Item("加入监控室").Disabled(a.library == nil).OnClick(func() {
		defer redraw()
		a.rootApp().addMonitorRoom(r)
	})
	if root := a.rootApp(); (a.parent == nil || a.embedded) && root.canAddSideRoom(r) {
		m.Item("在副画面播放").OnClick(func() {
			defer redraw()
			root.openSideRoom(r)
		})
	}
	if a.library != nil {
		label := "关注直播间"
		if a.library.Has(r) {
			label = "取消关注"
		}
		m.Item(label).OnClick(func() {
			defer redraw()
			a.toggleFavorite(r)
		})
		if a.library.Has(r) {
			m.Item("置顶关注").Checked(a.library.Details(r).Pinned).OnClick(func() {
				defer redraw()
				details := a.library.Details(r)
				details.Pinned = !details.Pinned
				if err := a.saveFavoriteDetails(r, details); err != nil {
					a.toast = "关注设置未能保存"
				}
			})
			m.Item("编辑关注").OnClick(func() {
				defer redraw()
				a.editFavorite(r)
			})
		}
	}
	if !a.imageCache(roomCoverKind).retry[r.Cover].IsZero() {
		m.Item("重新加载封面").OnClick(func() {
			defer redraw()
			delete(a.imageCache(roomCoverKind).retry, r.Cover)
		})
	}
	m.Separator()
	m.Item("复制直播间链接").OnClick(func() {
		defer redraw()
		mygo.Clipboard.WriteText(roomURL(r))
		a.toast = "已复制直播间链接"
	})
	m.Item("在官网打开").OnClick(func() {
		defer redraw()
		c.OpenURL(roomURL(r))
	})
	if recommended && a.homeRecommendationFilterEnabled() {
		m.Separator()
		m.Item("少推荐这个主播").OnClick(func() {
			defer redraw()
			a.hideRecommendation(r)
		})
	}
}
