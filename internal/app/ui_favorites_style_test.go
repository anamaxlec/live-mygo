//go:build darwin || windows

package app

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

func TestFavoritesGrayOutOfflineCovers(t *testing.T) {
	a := polishApp(t)
	a.page = "favorites"
	img := image.NewRGBA(image.Rect(0, 0, 32, 18))
	for y := range 18 {
		// 左半边红色用于检测灰度，右半边黑色转灰后不变，可单独检测透明度。
		for x := range 16 {
			img.SetRGBA(x+16, y, color.RGBA{A: 255})
			img.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	cover := ui.NewBitmap(img)
	live := platforms.Room{Platform: platforms.Bilibili, ID: "1", Anchor: "开播主播", Title: "正在直播", Live: true, Cover: "https://example.com/live.jpg"}
	offline := platforms.Room{Platform: platforms.Douyu, ID: "2", Anchor: "离线主播", Title: "暂未开播", Live: false, Cover: "https://example.com/offline.jpg"}
	a.library.Favorites = []platforms.Room{live, offline}
	a.libraryRooms = map[string]platforms.Room{roomKey(live): live, roomKey(offline): offline}
	a.imageCache(roomCoverKind).cache[live.Cover] = coverThumbnail{bitmap: cover}
	a.imageCache(roomCoverKind).cache[offline.Cover] = coverThumbnail{bitmap: cover}

	tester := ui.NewTester(a.view, 1180, 800)
	tester.Frame()
	tester.Advance(300 * time.Millisecond)
	tester.Frame()
	frame := tester.Image()
	sample := func(label string, x float32) color.RGBA {
		rect, ok := tester.Find(label)
		if !ok {
			t.Fatalf("缺少卡片 %q", label)
		}
		coverHeight := rect.W * 9 / 16
		return frame.RGBAAt(int(rect.X+rect.W*x), int(rect.Y+coverHeight*.55))
	}
	livePixel := sample("播放 开播主播 正在直播", .25)
	offlinePixel := sample("播放 离线主播 暂未开播", .25)
	if livePixel.R < 200 || livePixel.R <= livePixel.G+40 || livePixel.R <= livePixel.B+40 {
		t.Fatalf("正在直播的封面不应被淡化：%v", livePixel)
	}
	spread := max(offlinePixel.R, offlinePixel.G, offlinePixel.B) - min(offlinePixel.R, offlinePixel.G, offlinePixel.B)
	if spread > 4 {
		t.Fatalf("未开播的封面应显示为灰度：%v", offlinePixel)
	}
	liveBlack := sample("播放 开播主播 正在直播", .75)
	offlineBlack := sample("播放 离线主播 暂未开播", .75)
	// 浅色底 #f3f3f5 上覆盖 52% 不透明的黑色，红色通道约为 117。
	if liveBlack.R > 5 || offlineBlack.R < 110 || offlineBlack.R > 124 {
		t.Fatalf("黑色区域透明度异常：直播中 %v，未开播 %v", liveBlack, offlineBlack)
	}
}
