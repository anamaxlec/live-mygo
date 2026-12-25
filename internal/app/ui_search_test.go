//go:build darwin || windows

package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

func TestLocalSearchPrefersFavoritesAndKeepsSourceIdentity(t *testing.T) {
	a := polishApp(t)
	favorite := platforms.Room{Platform: platforms.Douyu, ID: "1", Anchor: "测试主播"}
	other := platforms.Room{Platform: platforms.Bilibili, ID: "1", Anchor: "测试主播"}
	a.library.Favorites = []platforms.Room{favorite}
	a.library.History = []platforms.Room{other, favorite}
	rooms := a.localSearchRooms("测试", "")
	if len(rooms) != 2 || rooms[0].Platform != platforms.Douyu {
		t.Fatal("本地结果丢失来源身份或关注优先级", rooms)
	}
	if filtered := a.localSearchRooms("测试", platforms.Bilibili); len(filtered) != 1 || filtered[0].Platform != platforms.Bilibili {
		t.Fatal("来源筛选失效", filtered)
	}
}

func TestUnifiedSearchReturnsFastSourceWithoutWaitingForSlowSource(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	results := searchAcrossSources(ctx, []platforms.Platform{platforms.Bilibili, platforms.Douyu}, "主播", func(ctx context.Context, p platforms.Platform, query string) ([]platforms.Room, error) {
		if p == platforms.Bilibili {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return []platforms.Room{{Platform: p, ID: "1"}}, nil
	})
	select {
	case result := <-results:
		if len(result.rooms) != 1 || result.rooms[0].Platform != platforms.Douyu {
			t.Fatal("较慢来源阻塞了结果", result)
		}
	case <-time.After(time.Second):
		t.Fatal("没有及时返回较快来源")
	}
	cancel()
	for range results {
	}
}

func TestQuickSearchHoverDoesNotOverrideKeyboardSelection(t *testing.T) {
	a := polishApp(t)
	a.page = "monitor"
	r1 := platforms.Room{Platform: platforms.Bilibili, ID: "1", Anchor: "主播一", Title: "房间一"}
	r2 := platforms.Room{Platform: platforms.Douyu, ID: "2", Anchor: "主播二", Title: "房间二"}
	a.library.History = []platforms.Room{r1, r2}
	a.openQuickSearch()

	view := ui.NewTester(a.view, 1180, 780)
	view.Advance(250 * time.Millisecond)

	first, ok := view.Find("加入监控室 主播一 房间一")
	if !ok {
		t.Fatal("未找到第一条快捷搜索结果")
	}
	view.MoveTo(ui.Point{X: first.X + first.W/2, Y: first.Y + first.H/2})
	if a.quick.selected != 0 {
		t.Fatalf("悬停第一条结果应选中索引 0，实际=%d", a.quick.selected)
	}

	view.Key(0, ui.KeyDown)
	view.Frame()
	if a.quick.selected != 1 {
		t.Fatalf("悬停在第一条时按 ↓ 不应被悬停覆盖：got=%d want=1", a.quick.selected)
	}

	view.Key(0, ui.KeyEnter)
	rooms := a.monitorRooms()
	if len(rooms) != 1 || roomKey(rooms[0]) != roomKey(r2) {
		t.Fatalf("按回车应打开键盘选中的第二条结果：got=%+v", rooms)
	}

	view.MoveTo(ui.Point{X: first.X + first.W/2 + 4, Y: first.Y + first.H/2})
	if a.quick.selected != 0 {
		t.Fatalf("指针实际移动后应重新选中悬停项：got=%d want=0", a.quick.selected)
	}
}

func TestQuickSearchCmdEnterChecksQueryConsistency(t *testing.T) {
	a := polishApp(t)
	a.page = "monitor"
	oldRoom := platforms.Room{Platform: platforms.Bilibili, ID: "101", Anchor: "旧主播", Title: "旧房间"}
	a.openQuickSearch()
	a.quick.query = "旧主播"
	a.quick.submitted = "旧主播"
	a.quick.rooms = []platforms.Room{oldRoom}
	a.quick.selected = 0

	view := ui.NewTester(a.view, 1180, 780)
	view.Advance(250 * time.Millisecond)

	// 修改搜索词但未提交时，⌘↵ 不得操作上一轮结果。
	a.quick.query = "新主播"
	view.Frame()
	view.Key(ui.Cmd, ui.KeyEnter)
	if got := a.monitorRooms(); len(got) != 0 {
		t.Fatalf("修改搜索词未提交时 ⌘↵ 不应加入旧房间：got=%+v", got)
	}

	// 查询与已提交结果一致时，⌘↵ 正常操作当前选中项。
	a.quick.query = "旧主播"
	view.Frame()
	view.Key(ui.Cmd, ui.KeyEnter)
	if got := a.monitorRooms(); len(got) != 1 || roomKey(got[0]) != roomKey(oldRoom) {
		t.Fatalf("查询一致时 ⌘↵ 应加入选中房间：got=%+v", got)
	}
}
