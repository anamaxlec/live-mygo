//go:build darwin || windows

package app

import (
	"fmt"
	"image"
	"testing"
	"time"

	"live-mygo/internal/player"

	"github.com/egoist/mygo/ui"
	"live-mygo/internal/platforms"
)

func TestRoomCoverAndEmoteCachesAreIsolatedAndLRU(t *testing.T) {
	a := polishApp(t)
	defer func() { a.covers = imageCacheState{}; a.emotes = imageCacheState{} }()
	makeThumb := func() coverThumbnail {
		data := encodeCover(image.NewRGBA(image.Rect(0, 0, 16, 9)))
		bitmap, err := ui.DecodeBitmap(data)
		if err != nil {
			t.Fatal(err)
		}
		return coverThumbnail{bitmap: bitmap, data: data}
	}

	// 填满房间封面缓存
	covers := a.imageCache(roomCoverKind)
	for i := 0; i < roomCoverCacheLimit; i++ {
		key := fmt.Sprintf("https://img.example/cover-%d.jpg", i)
		covers.cache[key] = makeThumb()
		covers.order.touch(key)
	}
	// 命中一个较老的 key，触发 LRU 提升；再检查最近提升的保留
	oldestKept := "https://img.example/cover-1.jpg"
	covers.order.touch(oldestKept)
	if got := a.cover(oldestKept); got == nil {
		t.Fatal("LRU 命中应返回已缓存封面位图")
	}
	// 用表情洪峰灌满表情缓存（并超出表情容量），不得挤占任何房间封面
	emotes := a.imageCache(chatEmoteKind)
	for i := 0; i < chatEmoteCacheLimit+100; i++ {
		raw := fmt.Sprintf("https://i0.hdslb.com/bfs/emote/%d.png", i)
		a.finishImage(raw, makeThumb(), chatEmoteKind)
	}
	for i := 0; i < roomCoverCacheLimit; i++ {
		key := fmt.Sprintf("https://img.example/cover-%d.jpg", i)
		if _, ok := covers.cache[key]; !ok {
			t.Fatalf("表情下载挤掉了房间封面 %s", key)
		}
	}
	if len(emotes.cache) > chatEmoteCacheLimit {
		t.Fatalf("表情缓存超出容量上限：%d", len(emotes.cache))
	}
	// 插入新封面应淘汰最久未访问的 cover-0，而不是刚 touch 过的 cover-1
	for i := 0; i < 5; i++ {
		a.finishImage(fmt.Sprintf("https://img.example/new-%d.jpg", i), makeThumb(), roomCoverKind)
	}
	if _, ok := covers.cache["https://img.example/cover-0.jpg"]; ok {
		t.Fatal("LRU 未淘汰最久未使用的封面 cover-0")
	}
	if _, ok := covers.cache[oldestKept]; !ok {
		t.Fatal("LRU 命中提升后仍淘汰了最近使用的封面 cover-1")
	}
	if len(covers.cache) > roomCoverCacheLimit {
		t.Fatalf("封面缓存超出容量上限：%d", len(covers.cache))
	}
}

func TestPlayerCommandCoalescingAndNonBlocking(t *testing.T) {
	a := &app{player: &player.Player{}, ctx: t.Context()}
	// 连续入队 200 次音量设置：同键合并且永不阻塞
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			a.command("set", "volume", fmt.Sprint(i))
		}
		// 非关键非合并指令直接填队列也不阻塞
		for i := 0; i < 500; i++ {
			a.doPlayer(func(*player.Player) error { return nil }, nil)
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("doPlayer 在队列积压时阻塞了调用线程")
	}
	jobs := a.takePlayerOps()
	volumeCount := 0
	for _, op := range jobs {
		if op.key == "set volume" {
			volumeCount++
		}
	}
	if volumeCount != 1 {
		t.Fatalf("200 次音量设置合并后队列中应有 1 条 set volume，实际 %d 条", volumeCount)
	}
	a.enqueuePlayerOp(playerOp{key: "set volume", run: func(*player.Player) {}}, true)
	a.enqueuePlayerOp(playerOp{key: "set volume", run: func(*player.Player) {}}, true)
	if got := a.pendingPlayerOpsCount(); got != 1 {
		t.Fatalf("同键任务未合并：队列长度=%d", got)
	}
	// 关键指令不参与合并、不丢弃
	a.doPlayerCritical(func(*player.Player) error { return nil }, nil)
	a.doPlayerCritical(func(*player.Player) error { return nil }, nil)
	if got := a.pendingPlayerOpsCount(); got != 3 {
		t.Fatalf("关键指令被合并或丢弃：队列长度=%d", got)
	}
}

func TestVisibleFilterMemoReusesResult(t *testing.T) {
	a := polishApp(t)
	a.library.Preferences.FilterEnabled = true
	a.library.Preferences.BlockedKeywords = []string{"广告"}
	a.targetRoom = platforms.Room{Platform: platforms.Bilibili, ID: "1"}
	a.chatMessages = []platforms.ChatMessage{
		{ID: 1, User: "u1", Text: "正常消息"},
		{ID: 2, User: "u2", Text: "含广告内容"},
	}
	f := a.chatFilter.Get(a.library.Preferences)
	if f.Blocks(platforms.Bilibili, a.chatMessages[0]) || !f.Blocks(platforms.Bilibili, a.chatMessages[1]) {
		t.Fatal("预编译屏蔽结果错误")
	}
	// 同一规则二次获取命中缓存指针
	if a.chatFilter.Get(a.library.Preferences) != f {
		t.Fatal("FilterCache 未复用编译结果")
	}
}
