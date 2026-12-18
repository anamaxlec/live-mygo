//go:build darwin || windows

package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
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

func (a *app) browseLeftInset(c *ui.Context) float32 {
	// 以开关右缘推导安全线；macOS 的开关先避开系统红绿灯。
	return max(contentInset, browseSidebarLeft(c)+30+7-a.contentNavWidth())
}

func (a *app) browseView(c *ui.Context) {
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
	ui.Column(c).Fill().Children(func() {
		left := a.browseLeftInset(c)
		// 浏览页与播放页共用标题栏中线，侧栏开关和系统按钮不再错层。
		ui.Row(c).Height(watchHeaderHeight).Padding(0, titlebarRight(c, contentInset), 0, left).Gap(12).AlignItems(ui.Center).DragWindow().Children(func() {
			if a.catalogQuery != "" {
				backButton(c, "end-search", "返回", "返回浏览", a.leaveSearch)
			}
			ui.Text(c, title).FontSize(23).FontWeight(650).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
			if local && len(rooms) > 0 {
				ui.Textf(c, "%d 个直播间", len(rooms)).FontSize(12).TextColor(p.muted)
			}
			if a.page == "favorites" {
				refreshButton(c, "refresh-favorites", "刷新开播状态", a.libraryRefreshing, a.libraryRefreshing || len(rooms) == 0, func() { a.refreshFavorites(true) })
			}
			if !local {
				if a.catalogQuery != "" {
					if ui.Select(c, &a.platformLabel, a.sourceLabels()).Width(100).Height(28).FontSize(12).Label("搜索平台").Changed() {
						a.catalog = nil
						a.grid = ui.ListState{}
						a.loadCatalog(1)
					}
				}
				refreshButton(c, "refresh", "刷新", a.catalogLoading, a.catalogLoading, func() { a.loadCatalog(1) })
			}
		})
		if !local && a.page == string(platforms.FLive) {
			a.raceCatalog(c, rooms)
			return
		}
		if local {
			ui.Row(c).Height(30).Margin(0, contentInset, 20, a.browseLeftInset(c)-filterTabPad).Gap(5).AlignItems(ui.Center).Children(func() {
				for _, source := range append([]platforms.Platform{""}, a.sourcePlatforms()...) {
					id, label := string(source), "全部"
					if source != "" {
						label = source.Name()
					}
					if filterButton(c.Key(id), label, a.libraryPlatform == id).Clicked() {
						a.libraryPlatform = id
						a.grid = ui.ListState{}
					}
				}
				if a.page == "favorites" && a.library != nil && len(a.library.FavoriteGroups()) > 0 {
					ui.Box(c).Grow(1)
					group := a.favoriteGroup
					if group == "" {
						group = "全部分组"
					}
					ui.Button(c, group).Width(126).Height(28).FontSize(11.5).Label("关注分组").Menu(func(m *ui.Menu) {
						if m.Item("全部分组").Checked(a.favoriteGroup == "").Chosen() {
							a.favoriteGroup = ""
							a.grid = ui.ListState{}
						}
						m.Separator()
						for _, name := range a.library.FavoriteGroups() {
							if m.Item(name).Checked(a.favoriteGroup == name).Chosen() {
								a.favoriteGroup = name
								a.grid = ui.ListState{}
							}
						}
					})
				}
			})
		} else if a.catalogQuery == "" && a.page != "home" {
			a.categoryBar(c)
		}
		if !local && a.catalogQuery == "" && a.category.ID == "" {
			a.discoveryView(c, rooms)
			return
		}
		if !local && a.catalogLoading && len(rooms) == 0 {
			a.roomGrid(c, nil, true, false)
			return
		}
		if !local && a.catalogError != "" && len(rooms) == 0 {
			emptyState(c, iconTV, "暂时无法加载直播", a.catalogError, func() { a.loadCatalog(1) })
			return
		}
		if len(rooms) == 0 {
			if !local && a.catalogQuery == "" && a.category.ID != "" {
				emptyStateAction(c, iconTV, "这个分区暂时没有直播", "", "查看全部直播", func() { a.selectCategory(platforms.Category{}) })
				return
			}
			heading, detail, icon := "没有找到直播间", "换一个主播名，或直接输入房间号。", iconSearch
			if a.page == "favorites" {
				heading, detail, icon = "还没有关注直播间", "点亮直播间的爱心，即可在这里找到它。", iconHeart
			} else if a.page == "history" {
				heading, detail, icon = "最近观看的直播会留在这里", "打开一个直播间，开始观看。", iconHistory
			}
			if local && a.libraryPlatform != "" {
				heading, detail = "这个平台暂时没有直播间", "切换到全部，查看其他平台的直播间。"
			}
			if a.page == "favorites" && a.favoriteGroup != "" {
				emptyStateAction(c, iconHeart, "没有匹配的关注直播间", "换一个来源或分组试试。", "查看全部关注", func() { a.libraryPlatform = ""; a.favoriteGroup = ""; a.grid = ui.ListState{} })
				return
			}
			if local {
				emptyStateAction(c, icon, heading, detail, "浏览直播", func() { a.pendingPage = string(a.platform()); c.After(time.Nanosecond) })
			} else {
				emptyStateAction(c, icon, heading, detail, "快捷搜索直播", a.openQuickSearch)
			}
			return
		}
		if !local && a.catalogError != "" {
			ui.Text(c, a.catalogError).FontSize(12).TextColor(p.danger).Margin(0, contentInset, 14, a.browseLeftInset(c))
		}
		a.roomGrid(c, rooms, false, !local && a.catalogMore)
	})
}

// refreshButton 用图标加文字说明操作对象，避免顶栏只浮着一个刷新图标。
func refreshButton(c *ui.Context, key, label string, loading, disabled bool, action func()) {
	p := colors(c.Theme())
	b := ui.ButtonBase(c.Key(key)).Height(28).PaddingX(9).Radius(7).Gap(6).AlignItems(ui.Center).Label(label).Tooltip(shortcutLabel(label + " · ⌘R")).Disabled(disabled)
	bg := ui.Transparent
	if b.Hovered() && !disabled {
		bg = p.hover
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 110 * time.Millisecond}))
	ink := p.muted
	if b.Hovered() && !disabled {
		ink = p.text
	}
	b.Children(func() {
		ui.Box(c).Size(14, 14).Center().Children(func() {
			if loading {
				ui.Spinner(c).Size(12, 12)
			} else {
				ui.Icon(c, iconRefresh).Size(14, 14).TextColor(ink)
			}
		})
		ui.Text(c, "刷新").FontSize(11.5).FontWeight(500).TextColor(ink)
	})
	if b.Clicked() && !disabled {
		action()
	}
}

// backButton 给搜索结果的标题栏一个明确的返回入口，不再只留一个无文字的 ×。
func backButton(c *ui.Context, key, label, tooltip string, action func()) {
	p := colors(c.Theme())
	b := ui.ButtonBase(c.Key(key)).Height(28).PaddingX(8).Radius(7).Gap(5).AlignItems(ui.Center).Label(label).Tooltip(tooltip)
	bg := ui.Transparent
	if b.Hovered() {
		bg = p.hover
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 110 * time.Millisecond}))
	ink := p.muted
	if b.Hovered() {
		ink = p.text
	}
	b.Children(func() {
		ui.Icon(c, iconBack).Size(14, 14).TextColor(ink)
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(ink)
	})
	if b.Clicked() {
		action()
	}
}

// filterTabPad 是分区胶囊的横向内边距；分区栏整体左移同样的距离，
// 让首个标签的文字与标题、分组标题落在同一条左边线上。
const filterTabPad float32 = 11

func filterButton(c *ui.Context, label string, selected bool, dropdown ...bool) ui.Element {
	p := colors(c.Theme())
	b := ui.ButtonBase(c).Height(28).PaddingX(filterTabPad).Radius(7).Gap(5).Label(label)
	bg, ink := ui.Transparent, p.muted
	if selected {
		bg, ink = p.selected, p.text
	} else if b.Hovered() || b.FocusVisible() {
		bg = p.hover
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 110 * time.Millisecond}))
	b.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(ink).SingleLine().MaxWidth(160)
		if len(dropdown) > 0 && dropdown[0] {
			ui.Icon(c, iconChevronDown).Size(10, 10).TextColor(p.muted)
		}
	})
	return b
}

func (a *app) categoryBar(c *ui.Context) {
	groups := a.categories[a.platform()]
	ui.Row(c).Height(30).Margin(0, contentInset, 20, a.browseLeftInset(c)-filterTabPad).Gap(4).AlignItems(ui.Center).Children(func() {
		if filterButton(c.Key("all"), "全部直播", a.category.ID == "").Clicked() {
			a.selectCategory(platforms.Category{})
		}
		if len(groups) == 0 {
			if a.categoryLoading[a.platform()] {
				ui.Spinner(c).Size(12, 12).Margin(0, 7)
			} else if filterButton(c, "加载分区", false).Clicked() {
				a.loadCategories(a.platform())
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
			b := filterButton(c.Key(group.ID), label, selected, true)
			b.Menu(func(m *ui.Menu) {
				for _, sub := range group.Children[:min(12, len(group.Children))] {
					if m.Item(sub.Name).Checked(a.category.ID == sub.ID && a.category.ParentID == sub.ParentID).Chosen() {
						a.selectCategory(sub)
					}
				}
				if len(group.Children) > 12 {
					m.Separator()
					if m.Item("查看全部分区…").Chosen() {
						a.categoryWindow(group.ID)
					}
				}
			})
		}
		if len(groups) > 5 {
			moreLabel := "更多"
			if overflowSelected && a.category.Name != "" {
				moreLabel = a.category.Name
			}
			b := filterButton(c.Key("more-categories"), moreLabel, overflowSelected, true).Label("更多分区")
			if b.Clicked() {
				a.categoryWindow(a.category.ParentID)
			}
		}
	})
}

func (a *app) selectCategory(category platforms.Category) {
	if category.ID == a.category.ID && category.ParentID == a.category.ParentID {
		return
	}
	a.category = category
	a.catalog = nil
	a.grid = ui.ListState{}
	a.loadCatalog(1)
}

func (a *app) clearSearch() {
	a.catalogQuery = ""
	a.roomInput = ""
	a.catalog = nil
	a.grid = ui.ListState{}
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

func (a *app) roomGrid(c *ui.Context, rooms []platforms.Room, skeleton, more bool) {
	p := colors(c.Theme())
	w, _ := c.Size()
	available := w - a.contentNavWidth() - a.browseLeftInset(c) - contentInset - 1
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
	ui.List(c.Key("room-grid"), &a.grid, total, func(row int) {
		if row == rows {
			ui.Row(c).Height(62).Center().Children(func() {
				label := "加载更多"
				if a.catalogLoading {
					label = "正在加载"
					ui.Spinner(c).Size(12, 12).Margin(0, 8)
				}
				if ui.Button(c, label).Height(29).FontSize(12).Disabled(a.catalogLoading).Clicked() {
					a.loadCatalog(a.catalogPage + 1)
				}
			})
			return
		}
		ui.Row(c).Gap(gap).Padding(0, 0, 25, 0).AlignItems(ui.Stretch).Children(func() {
			for column := range columns {
				i := row*columns + column
				ui.Column(c.Key(column)).Grow(1).Basis(0).MinWidth(0).Children(func() {
					if i >= count {
						return
					}
					if skeleton {
						ui.Column(c).Gap(11).Children(func() {
							ui.Box(c).Height(coverHeight).Radius(9).Background(p.soft)
							ui.Box(c).Height(12).WidthPercent(86).Radius(4).Background(p.soft)
							ui.Box(c).Height(10).WidthPercent(48).Radius(4).Background(p.soft)
							ui.Box(c).Height(10)
						})
					} else {
						a.roomCard(c, rooms[i], coverHeight, false)
					}
				})
			}
		})
	}).Grow(1).Padding(0, contentInset, 20, a.browseLeftInset(c))
}

func (a *app) roomCard(c *ui.Context, r platforms.Room, coverHeight float32, recommended bool) {
	p := colors(c.Theme())
	// 关注页区分开播状态：未开播的封面转灰并淡化，标题降一级，正在直播的保持原色。
	offline := false
	if a.page == "favorites" {
		if fresh, ok := a.libraryRooms[roomKey(r)]; ok && !fresh.Live {
			offline = true
		}
	}
	titleInk, nameInk := p.text, p.muted
	if offline {
		titleInk, nameInk = p.muted, p.faint
	}
	ui.Column(c.Key(string(r.Platform) + ":" + r.ID)).Gap(4).Children(func() {
		menu := func(m *ui.Menu) { a.roomMenu(c, m, r, recommended) }
		b := ui.ButtonBase(c.Key("open")).Column().AlignItems(ui.Stretch).Justify(ui.Start).WidthPercent(100).MinWidth(0).Gap(7).Radius(9).Label("播放 " + r.Anchor + " " + r.Title).Disabled(a.player == nil)
		b.Children(func() {
			ui.Box(c).Height(coverHeight).Radius(9).Background(p.soft).Children(func() {
				a.coverImageMuted(c, r.Cover, offline, 9)
				coverPlayCue(c, b)
				if a.page == "favorites" {
					if fresh, ok := a.libraryRooms[roomKey(r)]; ok && fresh.Live {
						ui.Row(c.Key("state")).Absolute().Top(8).Right(8).Padding(4, 7).Gap(4).Radius(5).AlignItems(ui.Center).Background(liveBadge).Children(func() {
							ui.Box(c).Size(5, 5).Radius(2.5).Background(ui.RGBA(255, 255, 255, .95))
							ui.Text(c, "直播中").FontSize(10).FontWeight(600).TextColor(ui.Hex("#ffffff"))
						})
					} else {
						state, ink := "待刷新", p.faint
						if offline {
							state, ink = "未开播", p.muted
						}
						ui.Text(c, state).FontSize(10).TextColor(ink).Padding(4, 7).Background(p.bg).Radius(5).Absolute().Top(8).Right(8)
					}
				}
				if r.Heat > 0 {
					ui.Row(c).Absolute().Bottom(8).Right(8).Padding(3, 6).Radius(5).Gap(4).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.42)).Tooltip("平台热度").Children(func() {
						ui.Icon(c, iconSignal).Size(11, 11).TextColor(ui.Hex("#ffffff"))
						ui.Text(c, heatLabel(r.Heat)).FontSize(10).TextColor(ui.Hex("#ffffff"))
					})
				}
				sourceBadge(c, r.Platform, false)
			})
			ui.Text(c, r.Title).FontSize(13).FontWeight(500).LineHeight(1.32).MaxLines(2).WidthPercent(100).MinWidth(0).TextColor(titleInk)
		})
		if b.Clicked() {
			a.playRoom(r)
		}
		b.ContextMenu(menu)
		ui.Row(c).Height(22).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.displayRoomName(r)).FontSize(11.5).TextColor(nameInk).SingleLine().Grow(1).MinWidth(0)
			if a.library != nil {
				icon, label := iconHeart, "关注 "+a.displayRoomName(r)
				if a.library.Has(r) {
					icon, label = iconHeartFilled, "取消关注 "+a.displayRoomName(r)
				}
				if iconButton(c.Key("follow"), icon, label).Size(25, 22).Clicked() {
					a.toggleFavorite(r)
				}
				if recommended && a.homeRecommendationFilterEnabled() {
					iconButton(c.Key("recommendation-actions"), iconMore, "推荐操作 · "+a.displayRoomName(r)).Size(25, 22).Menu(menu)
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

func (a *app) roomMenu(c *ui.Context, m *ui.Menu, r platforms.Room, recommended bool) {
	if m.Item("播放直播间").Disabled(a.player == nil).Chosen() {
		a.playRoom(r)
	}
	if m.Item("新窗口观看").Disabled(a.player == nil || a.extraWindowLimitReached()).Chosen() {
		a.openExtraRoom(r)
	}
	if m.Item("加入监控室").Disabled(a.library == nil).Chosen() {
		a.rootApp().addMonitorRoom(r)
	}
	if root := a.rootApp(); (a.parent == nil || a.embedded) && root.canAddSideRoom(r) {
		if m.Item("在副画面播放").Chosen() {
			root.openSideRoom(c, r)
		}
	}
	if a.library != nil {
		label := "关注直播间"
		if a.library.Has(r) {
			label = "取消关注"
		}
		if m.Item(label).Chosen() {
			a.toggleFavorite(r)
		}
		if a.library.Has(r) {
			if m.Item("置顶关注").Checked(a.library.Details(r).Pinned).Chosen() {
				details := a.library.Details(r)
				details.Pinned = !details.Pinned
				if err := a.saveFavoriteDetails(r, details); err != nil {
					a.toast = "关注设置未能保存"
				}
			}
			if m.Item("编辑关注").Chosen() {
				a.editFavorite(r)
			}
		}
	}
	if !a.coverRetry[r.Cover].IsZero() {
		if m.Item("重新加载封面").Chosen() {
			delete(a.coverRetry, r.Cover)
		}
	}
	m.Separator()
	if m.Item("复制直播间链接").Chosen() {
		mygo.Clipboard.WriteText(roomURL(r))
		a.toast = "已复制直播间链接"
	}
	if m.Item("在官网打开").Chosen() {
		c.OpenURL(roomURL(r))
	}
	if recommended && a.homeRecommendationFilterEnabled() {
		m.Separator()
		if m.Item("少推荐这个主播").Chosen() {
			a.hideRecommendation(c, r)
		}
	}
}
