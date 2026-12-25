//go:build darwin || windows

package app

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

func (a *app) categoryWindow(parent string) {
	if a.categoryWin != nil && !a.categoryWin.IsDestroyed() {
		a.categoryWin.Focus()
		return
	}
	source := a.platform()
	groups := a.categories[source]
	if len(groups) == 0 {
		return
	}
	if parent == "" {
		parent = groups[0].ID
	}
	query := ui.NewSignal("")
	selected := ui.NewSignal(parent)
	var win *mygo.Window
	win = mygo.NewWindow(mygo.WindowOptions{Title: "选择分区 · Live MyGo", Width: 760, Height: 560, MinWidth: 640, MinHeight: 420, TitleBarStyle: mygo.TitleBarHidden, BackgroundColor: "light-dark(#ffffff,#171719)", Parent: a.win, Content: ui.View(func() {
		c := ui.Current()
		a.applyTheme()
		ui.Shortcut(ui.Cmd, ui.KeyW, func() { defer redraw(); win.Close() })
		ui.Shortcut(0, ui.KeyEscape, func() {
			defer redraw()
			if query.Peek() != "" {
				query.Set("")
			} else {
				win.Close()
			}
		})
		p := colors(c.Theme())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bg)).Children(func() {
			ui.Row().Style(s.Height(48), s.Padding(0, titlebarRight(12), 0, max(12, c.TitleBar().Get().Left+12)), s.Align(s.Center), s.Justify(s.Center)).DragWindow().Children(func() {
				ui.Text("选择分区").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.text))
			})
			ui.Row().Style(s.Padding(5, 22, 18, 22)).Children(func() {
				ui.Row().Style(s.Grow(1), s.Height(32), s.Gap(7), s.Padding(0, 10, 0, 10), s.Radius(8), s.Background(p.soft), s.Align(s.Center)).Children(func() {
					ui.Icon(iconSearch).Style(s.Width(15), s.Height(15), s.TextColor(p.muted))
					ui.TextInput(query).Placeholder("搜索分区").Label("搜索所有分区").Style(s.FontSize(12.5), s.Grow(1), s.Height(30), s.Background(s.Transparent), s.BorderWidth(0, 0, 0, 0))
				})
			})
			clearQuery := func() { query.Set("") }
			ui.Dynamic(func() {
				parent, query := selected.Get(), query.Get()
				ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
					ui.ScrollView().Style(s.Width(153), s.Background(p.soft), s.Padding(10)).Children(func() {
						ui.Column().Style(s.Gap(3)).Children(func() {
							for _, group := range groups {
								b := ui.ButtonBase().Key(group.ID).Style(s.Height(33), s.Justify(s.Start), s.Padding(0, 10, 0, 10), s.Radius(7)).Label(group.Name)
								ink := p.muted
								if parent == group.ID && query == "" {
									b.Style(s.Background(p.selected))
									ink = p.text
								} else {
									buttonFeedback(b, p)
								}
								b.Children(func() {
									ui.Text(group.Name).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(ink))
								})
								b.OnClick(func() {
									defer redraw()
									selected.Set(group.ID)
									clearQuery()
								})
							}
						})
					})
					ui.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.Padding(14, 22, 24, 22)).Children(func() {
						ui.Column().Style(s.Gap(15)).Children(func() {
							var choices []platforms.Category
							title := "搜索结果"
							for _, group := range groups {
								if query == "" {
									if group.ID == parent {
										title = group.Name
										choices = group.Children
									}
									continue
								}
								for _, sub := range group.Children {
									if strings.Contains(strings.ToLower(sub.Name), strings.ToLower(strings.TrimSpace(query))) {
										choices = append(choices, sub)
									}
								}
							}
							ui.Text(title).Style(s.FontSize(17), s.FontWeight(600), s.TextColor(p.text))
							if len(choices) == 0 {
								ui.Text("没有找到这个分区").Style(s.FontSize(12.5), s.TextColor(p.muted))
							}
							ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
								for _, sub := range choices {
									b := ui.ButtonBase().Key(sub.ParentID+":"+sub.ID).Style(s.Padding(8, 11), s.MinWidth(68), s.Radius(7), s.BorderWidth(1), s.BorderColor(p.line)).Label(sub.Name)
									ink := p.text
									if a.category.ID == sub.ID && a.category.ParentID == sub.ParentID {
										b.Style(s.Background(p.accent.Alpha(.09)))
										ink = p.accent
									} else {
										buttonFeedback(b, p)
									}
									b.Children(func() {
										ui.Text(sub.Name).Style(s.FontSize(12), s.TextColor(ink))
									})
									b.OnClick(func() {
										defer redraw()
										a.selectCategory(sub)
										a.refreshUI()
										a.win.Invalidate()
										win.Close()
									})
								}
							})
						})
					})
				})
			})
		})
	})})
	a.categoryWin = win
}
