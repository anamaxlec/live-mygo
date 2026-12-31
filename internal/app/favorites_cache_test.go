//go:build darwin || windows

package app

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

// 回归：favoriteRooms 返回共享缓存，关注页「只看直播」过滤必须拷贝后再过滤，
// 否则关闭过滤后缓存里会出现重复与空房间。
func TestFavoriteRoomsCacheSurvivesLiveFilter(t *testing.T) {
	a := polishApp(t)
	a.page = "favorites"
	live1 := platforms.Room{Platform: platforms.Bilibili, ID: "1", Anchor: "直播甲", Live: true}
	off := platforms.Room{Platform: platforms.Douyu, ID: "2", Anchor: "离线乙", Live: false}
	live2 := platforms.Room{Platform: platforms.Bilibili, ID: "3", Anchor: "直播丙", Live: true}
	a.library.Favorites = []platforms.Room{live1, off, live2}
	a.libraryRooms = map[string]platforms.Room{roomKey(live1): live1, roomKey(off): off, roomKey(live2): live2}

	tester := ui.NewTester(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
			ui.Box().Key("content").Style(style.Grow(1), style.MinWidth(0)).Children(func() { a.browseView() })
		})
	}, 1180, 800)
	a.favoritesLiveOnly = true
	tester.Frame()
	a.favoritesLiveOnly = false
	tester.Frame()
	again := a.favoriteRooms()
	if len(again) != 3 {
		t.Fatalf("缓存被过滤破坏，长度变为 %d：%+v", len(again), again)
	}
	seen := map[string]bool{}
	for _, r := range again {
		if r.ID == "" || seen[r.ID] {
			t.Fatalf("缓存被过滤破坏：%+v", again)
		}
		seen[r.ID] = true
	}
}
