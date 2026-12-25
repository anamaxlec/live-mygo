//go:build darwin || windows

package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/library"
	"live-mygo/internal/platforms"
)

type favoriteEditorState struct {
	open, focus bool
	room        platforms.Room
	details     library.FavoriteDetails
	err         string
	handle      ui.Element
}

func (a *app) editFavorite(room platforms.Room) {
	if a.library == nil || !a.library.Has(room) {
		return
	}
	a.favoriteEditor = favoriteEditorState{open: true, focus: true, room: room, details: a.library.Details(room)}
}

func (a *app) displayRoomName(room platforms.Room) string {
	if a.library != nil {
		if alias := a.library.Details(room).Alias; alias != "" {
			return alias
		}
	}
	return roomLabel(room)
}

func (a *app) favoriteEditorView() {
	c := ui.Current()

	state := &a.favoriteEditor
	p := colors(c.Theme())
	ui.DialogBase(model(&state.open), func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .26)), s.Padding(24))
		floatingPanel(panel, p).Style(s.Width(420), s.MaxWidth(s.Percent(100)), s.Gap(14)).Style(menuContentTransition.attributes())
		ui.Text("编辑关注").Style(s.FontSize(16), s.FontWeight(600), s.TextColor(p.text))
		ui.Text(roomLabel(state.room)).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
		settingsRow("别名", func() {
			ui.TextInput(model(&state.details.Alias)).Placeholder("使用主播名").Ref(&state.handle).Style(s.Width(240), s.Height(30)).Label("关注别名")
			if state.focus {
				state.handle.Focus()
				state.focus = false
			}
		})
		settingsRow("分组", func() {
			ui.TextInput(model(&state.details.Group)).Placeholder("未分组").Style(s.Width(240), s.Height(30)).Label("关注分组名称")
		})
		settingsRow("置顶", func() {
			switchValue(&state.details.Pinned, "置顶这个关注")
		})
		settingsRow("开播通知", func() {
			switchValue(&state.details.Notify, "订阅这个关注的开播通知")
		})
		if state.err != "" {
			ui.Text(state.err).Style(s.FontSize(11.5), s.TextColor(p.danger), s.MaxLines(2))
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Button("取消").Style(s.Grow(1), s.Basis(0), s.Height(30)).OnClick(func() {
				defer redraw()
				state.open = false
			})
			ui.PrimaryButton("保存").Style(s.Grow(1), s.Basis(0), s.Height(30)).OnClick(func() {
				defer redraw()
				if err := a.saveFavoriteDetails(state.room, state.details); err != nil {
					state.err = err.Error()
				} else {
					state.open = false
					a.toast = "已保存关注设置"
				}
			})
		})
	})

}
