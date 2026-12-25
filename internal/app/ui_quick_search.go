//go:build darwin || windows

package app

import (
	"context"
	"errors"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
	"strconv"
	"strings"
	"sync"
	"time"
)

type quickSearchState struct {
	visible *ui.Signal[bool]
	results *ui.Signal[uint64]

	open, focus, loading            bool
	query, platform, err, submitted string
	rooms                           []platforms.Room
	selected                        int
	hoveredKey                      string
	pointerX, pointerY              float32
	pointerKnown                    bool
	handle                          ui.Element
	cancel                          context.CancelFunc
	generation                      int
}

const allSearchSources = "全部来源"

type sourceSearchResult struct {
	rooms []platforms.Room
	err   error
}

func searchAcrossSources(ctx context.Context, sources []platforms.Platform, query string, search func(context.Context, platforms.Platform, string) ([]platforms.Room, error)) <-chan sourceSearchResult {
	results := make(chan sourceSearchResult, len(sources))
	var pending sync.WaitGroup
	for _, source := range sources {
		pending.Go(func() {
			rooms, err := search(ctx, source, query)
			results <- sourceSearchResult{rooms, err}
		})
	}
	go func() { pending.Wait(); close(results) }()
	return results
}

func mergeSearchRooms(existing, incoming []platforms.Room) []platforms.Room {
	seen := make(map[string]bool, len(existing))
	for _, room := range existing {
		seen[roomKey(room)] = true
	}
	for _, room := range incoming {
		if !seen[roomKey(room)] {
			existing = append(existing, room)
			seen[roomKey(room)] = true
		}
	}
	return existing
}

func (a *app) localSearchRooms(query string, source platforms.Platform) []platforms.Room {
	if a.library == nil {
		return nil
	}
	query = strings.ToLower(strings.TrimSpace(query))
	var matched []platforms.Room
	for _, rooms := range [][]platforms.Room{a.favoriteRooms(), a.library.History} {
		for _, room := range rooms {
			if source != "" && room.Platform != source {
				continue
			}
			if strings.Contains(strings.ToLower(room.Anchor+" "+room.Title+" "+room.ID+" "+a.library.Details(room).Alias), query) {
				matched = mergeSearchRooms(matched, []platforms.Room{room})
			}
		}
	}
	return matched[:min(8, len(matched))]
}

func (a *app) openQuickSearch() {
	if !a.quick.open {
		a.quick.platform = allSearchSources
		a.quick.query = ""
		a.quick.rooms = nil
		a.quick.selected = -1
		a.quick.hoveredKey = ""
		a.quick.pointerKnown = false
		a.quick.err, a.quick.submitted = "", ""
	}
	a.closePlayerMenus()
	a.chatSettingsOpen = false
	a.quick.open, a.quick.focus = true, true
	if a.quick.visible != nil {
		a.quick.visible.Set(true)
	}
}

func (a *app) closeQuickSearch() {
	a.quick.open = false
	if a.quick.visible != nil {
		a.quick.visible.Set(false)
	}
	a.quick.loading = false
	a.quick.hoveredKey = ""
	a.quick.pointerKnown = false
	a.quick.generation++
	if a.quick.cancel != nil {
		a.quick.cancel()
		a.quick.cancel = nil
	}
}

func directRoomQuery(query string) bool {
	_, err := strconv.ParseUint(query, 10, 64)
	return err == nil || strings.Contains(query, "://")
}

func (a *app) quickRoomPlatform() platforms.Platform {
	p := a.platform()
	if a.page == "player" && a.featuredViewer().targetRoom.Platform != "" {
		p = a.featuredViewer().targetRoom.Platform
	}
	for _, source := range a.sourcePlatforms() {
		if source.Name() == a.quick.platform {
			return source
		}
	}
	return p
}

func (a *app) submitQuickSearch() {
	query := strings.TrimSpace(a.quick.query)
	if query == "" {
		return
	}
	p := a.quickRoomPlatform()
	if directRoomQuery(query) {
		if parsed, id, err := platforms.ParseRoom(p, query); err != nil {
			a.quick.err = err.Error()
			return
		} else {
			if a.page == "monitor" {
				a.closeQuickSearch()
				a.addMonitorRoom(platforms.Room{Platform: parsed, ID: id})
				return
			}
			p = parsed
		}
		if a.player == nil {
			a.quick.err = "播放器正在初始化"
			return
		}
		a.closeQuickSearch()
		if a.page == "player" {
			a.featuredViewer().resolve(p, query, -1)
		} else {
			a.resolve(p, query, -1)
		}
		return
	}
	if a.quick.cancel != nil {
		a.quick.cancel()
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	a.quick.cancel = cancel
	a.quick.generation++
	gen := a.quick.generation
	a.quick.loading = true
	a.quick.err = ""
	a.quick.submitted = query
	a.quick.selected = 0
	selected := p
	if a.quick.platform == allSearchSources {
		selected = ""
	}
	a.quick.rooms = a.localSearchRooms(query, selected)
	sources := []platforms.Platform{p}
	if selected == "" {
		sources = []platforms.Platform{platforms.Bilibili, platforms.Douyu, platforms.Huya, platforms.Douyin, platforms.Qie}
	}
	go func() {
		defer cancel()
		completed, failures := 0, 0
		for result := range searchAcrossSources(ctx, sources, query, func(ctx context.Context, source platforms.Platform, query string) ([]platforms.Room, error) {
			page, err := a.client.Search(ctx, source, query, 1)
			return page.Rooms[:min(6, len(page.Rooms))], err
		}) {
			completed++
			if result.err != nil && !errors.Is(result.err, context.Canceled) {
				failures++
			}
			done, failed := completed == len(sources), failures
			a.win.Update(func() {
				defer a.refreshSearch()
				if a.closing || !a.quick.open || a.quick.generation != gen {
					return
				}
				a.quick.rooms = mergeSearchRooms(a.quick.rooms, result.rooms)
				a.quick.loading = !done
				if done && failed > 0 {
					a.quick.err = "部分来源暂时无法搜索"
					if failed == len(sources) && len(a.quick.rooms) == 0 {
						a.quick.err = "暂时无法搜索，请稍后重试或直接粘贴直播间链接。"
					}
				}
			})
		}
	}()
}

type quickRoomGroup struct {
	label string
	rooms []platforms.Room
}

func (a *app) quickRoomGroups() []quickRoomGroup {
	if a.quick.submitted != "" || a.quick.err != "" || a.library == nil {
		return []quickRoomGroup{{rooms: a.quick.rooms}}
	}
	if a.page != "monitor" {
		return []quickRoomGroup{{"最近观看", a.library.History[:min(4, len(a.library.History))]}}
	}
	accept := func(room platforms.Room) bool {
		return a.quick.platform == allSearchSources || room.Platform.Name() == a.quick.platform
	}
	var favorites, recent []platforms.Room
	seen := make(map[string]bool)
	for _, room := range a.favoriteRooms() {
		if accept(room) {
			favorites = append(favorites, room)
			seen[roomKey(room)] = true
		}
	}
	for _, room := range a.library.History {
		if len(recent) == 4 {
			break
		}
		if accept(room) && !seen[roomKey(room)] {
			recent = append(recent, room)
		}
	}
	return []quickRoomGroup{{"我的关注", favorites}, {"最近观看", recent}}
}

func (a *app) refreshSearch() {
	if sig := a.quick.results; sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}
func (a *app) quickSearchView() {
	// Overlay 根节点在关闭时仍保留，面板退出不改变底下的页面布局。
	c := ui.Current()

	a.quick.visible = ui.NewSignal(a.quick.open)
	a.quick.results = ui.NewSignal(uint64(0))
	ui.OnCleanup(func() { a.quick.visible = nil; a.quick.results = nil })
	ui.Watch(a.quick.visible.Get, func(open, prev bool) {
		if !open && a.quick.open {
			a.closeQuickSearch()
			if a.page == "player" {
				a.transportHandle.Focus()
			}
			if a.page == "monitor" {
				a.refreshUI()
			}
		}
	})
	ui.DialogBase(a.quick.visible, func(backdrop, panel ui.Element) {
		p := colors(c.Theme())
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .26)), s.Justify(s.Start), s.Padding(100, 24, 24, 24)).Style(motionTransition{Colors: true, Duration: 180 * time.Millisecond, Ease: ui.EaseOut, Enter: &motionPose{}, Exit: &motionPose{}}.attributes())
		panel.Style(s.Width(590), s.MaxWidth(s.Percent(100))).Label("快捷搜索直播")
		panel.Style(s.Origin(.5, 0)).Style(motionTransition{
			Size: true, Duration: 220 * time.Millisecond, Ease: ui.CubicBezier(.18, .9, .3, 1.08),
			Enter: &motionPose{Y: -12, Scale: .965}, Exit: &motionPose{Y: -8, Scale: .985},
		}.attributes())
		floatingPanel(panel, p)
		roomsNow := func() ([]quickRoomGroup, map[string]bool, []platforms.Room) {
			groups := a.quickRoomGroups()
			added := make(map[string]bool)
			if a.page == "monitor" {
				for _, room := range a.monitorRooms() {
					added[roomKey(room)] = true
				}
			}
			var flatRooms []platforms.Room
			for _, group := range groups {
				flatRooms = append(flatRooms, group.rooms...)
			}
			if a.quick.selected >= len(flatRooms) {
				a.quick.selected = len(flatRooms) - 1
			}
			return groups, added, flatRooms
		}
		openSelected := func(side bool) bool {
			_, added, flatRooms := roomsNow()
			if strings.TrimSpace(a.quick.query) != a.quick.submitted {
				return false
			}
			if a.quick.selected < 0 || a.quick.selected >= len(flatRooms) {
				return false
			}
			room := flatRooms[a.quick.selected]
			if a.page == "monitor" {
				if added[roomKey(room)] {
					return false
				}
				a.addMonitorRoom(room)
				a.refreshUI()
				a.quick.handle.Focus()
				a.quick.focus = true
				return true
			}
			if side && a.canAddSideRoom(room) {
				a.closeQuickSearch()
				a.openSideRoom(room)
				return true
			}
			a.closeQuickSearch()
			a.playRoom(room)
			return true
		}
		ui.Shortcut(0, ui.KeyDown, func() {
			defer a.refreshSearch()
			_, _, flatRooms := roomsNow()
			if len(flatRooms) == 0 {
				return
			}
			if a.quick.selected < 0 {
				a.quick.selected = 0
			} else {
				a.quick.selected = (a.quick.selected + 1) % len(flatRooms)
			}
		})
		ui.Shortcut(0, ui.KeyUp, func() {
			defer a.refreshSearch()
			_, _, flatRooms := roomsNow()
			if len(flatRooms) == 0 {
				return
			}
			if a.quick.selected <= 0 {
				a.quick.selected = len(flatRooms) - 1
			} else {
				a.quick.selected--
			}
		})
		ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
			defer func() {
				if a.quick.open {
					a.refreshSearch()
				} else {
					a.refreshUI()
				}
			}()
			openSelected(true)
		})
		ui.Column().Style(s.Gap(13)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Icon(iconSearch).Style(s.Width(18), s.Height(18), s.TextColor(p.muted))
				query := model(&a.quick.query)
				input := ui.TextInput(query).Placeholder("搜索主播、房间号或直播间链接")
				input.Ref(&a.quick.handle).Label("快捷搜索内容").Style(s.Grow(1), s.MinWidth(0), s.Height(34), s.FontSize(13))
				if a.quick.focus {
					a.quick.handle.Focus()
					a.quick.focus = false
				}
				input.OnChange(func() {
					a.quick.query = query.Peek()
					a.refreshSearch()
					a.quick.selected = -1
				})
				input.OnSubmit(func() {
					defer func() {
						if a.quick.open {
							a.refreshSearch()
						} else {
							a.refreshUI()
						}
					}()
					if !openSelected(false) {
						a.submitQuickSearch()
					}
				})
				iconButton(iconClose, "关闭快捷搜索 · Esc").OnClick(func() {
					a.closeQuickSearch()
				})
			})
			ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
				selectValue(&a.quick.platform, append([]string{allSearchSources}, a.sourceLabels()...)).Style(s.Width(116), s.Height(29), s.FontSize(11.5)).Label("快捷搜索平台").OnChange(func() {
					defer func() {
						if a.quick.open {
							a.refreshSearch()
						} else {
							a.refreshUI()
						}
					}()
					if a.quick.cancel != nil {
						a.quick.cancel()
					}
					a.quick.generation++
					a.quick.loading = false
					a.quick.rooms = nil
					a.quick.selected = -1
					a.quick.submitted = ""
					a.quick.err = ""
					if trimmed := strings.TrimSpace(a.quick.query); trimmed != "" && !directRoomQuery(trimmed) {
						a.submitQuickSearch()
					}
				})
				hint := "↑↓ 选择 · ↵ 打开"
				if a.page == "monitor" {
					hint = "↑↓ 选择 · ↵ 加入"
				}
				ui.Text(hint).Style(s.FontSize(10.5), s.TextColor(p.faint), s.Grow(1))
				ui.DynamicOn(a.quick.results.Get, func(uint64) {
					if a.quick.loading {
						ui.Spinner().Style(s.Width(13), s.Height(13))
					}
					label := "搜索"
					if directRoomQuery(strings.TrimSpace(a.quick.query)) {
						label = "打开直播间"
						if a.page == "monitor" {
							label = "加入监控室"
						}
					}
					ui.Button(label).Style(s.Height(29), s.FontSize(11.5)).Disabled(strings.TrimSpace(a.quick.query) == "" || a.quick.loading).OnClick(func() {
						defer func() {
							if a.quick.open {
								a.refreshSearch()
							} else {
								a.refreshUI()
							}
						}()
						a.submitQuickSearch()
					})
				})
			})
			ui.Box().Style(s.Height(1), s.Background(p.line))
			_, height := viewSize(c)
			ui.ScrollView().Key("results").Style(s.MaxHeight(max(100, min(360, height-285)))).Children(func() {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.DynamicOn(a.quick.results.Get, func(uint64) {
						groups, added, _ := roomsNow()
						roomCount := 0
						flatIndex := 0

						for _, group := range groups {
							if group.label != "" && len(group.rooms) > 0 {
								ui.Text(group.label).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(p.muted), s.Padding(2, 8, 5, 8))
							}
							roomCount += len(group.rooms)
							for _, room := range group.rooms {
								idx := flatIndex
								flatIndex++
								key := roomKey(room)
								action := "切换到 "
								alreadyAdded := added[key]
								if a.page == "monitor" {
									action = "加入监控室 "
									if alreadyAdded {
										action = "已添加 "
									}
								}
								b := ui.ButtonBase().Key(key).Style(s.Width(s.Fill), s.Height(62), s.Padding(8), s.Gap(11), s.Radius(8), s.Align(s.Center)).
									Label(action + a.displayRoomName(room) + " " + room.Title).Disabled(alreadyAdded)
								b.OnPointerMove(func(x, y float32) {
									if alreadyAdded || a.quick.hoveredKey == key && a.quick.pointerX == x && a.quick.pointerY == y {
										return
									}
									a.quick.hoveredKey, a.quick.pointerX, a.quick.pointerY = key, x, y
									a.quick.selected = idx
								})
								if idx == a.quick.selected && !alreadyAdded {
									b.Style(s.Background(p.selected)).FocusRing(true)
								} else {
									buttonFeedback(b, p)
								}
								if a.page != "monitor" && a.canAddSideRoom(room) {
									b.ContextMenu(func(m *ui.Menu) {
										m.Item("在副画面播放").OnClick(func() {
											defer func() {
												if a.quick.open {
													a.refreshSearch()
												} else {
													a.refreshUI()
												}
											}()
											a.closeQuickSearch()
											a.openSideRoom(room)
										})
									})
								}
								b.Children(func() {
									ui.Box().Style(s.Width(64), s.Height(40), s.Radius(6), s.Overflow(s.Clip), s.NoShrink(true)).Children(func() { a.coverImage(room.Cover, 6); sourceBadge(room.Platform, true) })
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
										ui.Text(a.displayRoomName(room)).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.text), s.SingleLine(true))
										ui.Text(room.Platform.Name()+" · "+room.Title).Style(s.FontSize(10.5), s.TextColor(p.muted), s.SingleLine(true))
									})
									if alreadyAdded {
										ui.Text("已添加").Style(s.FontSize(10.5), s.TextColor(p.muted))
									} else {
										icon := iconPlay
										if a.page == "monitor" {
											icon = iconPlus
										}
										ui.Icon(icon).Style(s.Width(13), s.Height(13), s.TextColor(p.muted))
									}
								})
								b.OnClick(func() {
									defer func() {
										if a.quick.open {
											a.refreshSearch()
										} else {
											a.refreshUI()
										}
									}()
									if a.page == "monitor" {
										a.addMonitorRoom(room)
										a.refreshUI()
										a.quick.handle.Focus()
										a.quick.focus = true
									} else {
										a.closeQuickSearch()
										a.playRoom(room)
									}
								})
							}
						}

						message := a.quick.err
						if message == "" && roomCount == 0 && !a.quick.loading {
							if a.quick.submitted != "" {
								message = "没有找到直播间，换个主播名或直接输入房间号。"
							} else if a.page == "monitor" {
								message = "搜索主播，或粘贴直播间链接加入监控室。"
							} else {
								message = "输入主播名搜索，粘贴链接或房间号直接打开。"
							}
						}
						if message != "" {
							ui.Text(message).Style(s.FontSize(11.5), s.TextColor(p.muted), s.MaxLines(3), s.Padding(10, 8))
						}
					})
				})
			})
		})
	})

}
