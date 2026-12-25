package library

import (
	"live-mygo/internal/platforms"
	"strconv"
	"testing"
)

func TestChatBlockingUsesPlatformAndStableUserIdentity(t *testing.T) {
	prefs := Preferences{FilterEnabled: true, BlockedKeywords: []string{"广告", "spam"}, BlockedUsers: []BlockedUser{{Platform: platforms.Bilibili, ID: "42", Name: "旧昵称"}}}
	cases := []struct {
		platform platforms.Platform
		msg      platforms.ChatMessage
		blocked  bool
	}{
		{platforms.Bilibili, platforms.ChatMessage{UserID: "42", User: "新昵称", Text: "正常发言"}, true},
		{platforms.Douyu, platforms.ChatMessage{UserID: "42", User: "新昵称", Text: "正常发言"}, false},
		{platforms.Bilibili, platforms.ChatMessage{UserID: "43", User: "旧昵称", Text: "正常发言"}, false},
		{platforms.Douyu, platforms.ChatMessage{Text: "SPAM 测试"}, true},
		{platforms.Bilibili, platforms.ChatMessage{Text: "广告测试"}, true},
	}
	for _, tc := range cases {
		if got := prefs.Blocks(tc.platform, tc.msg); got != tc.blocked {
			t.Fatalf("%+v blocked=%v", tc, got)
		}
	}
	prefs.FilterEnabled = false
	if prefs.Blocks(platforms.Bilibili, cases[0].msg) {
		t.Fatal("禁用规则后仍屏蔽消息")
	}
}

func TestCompiledChatFilterMatchesLegacyRules(t *testing.T) {
	prefs := Preferences{
		FilterEnabled:   true,
		BlockedKeywords: []string{" 广告 ", "SPAM", "", "   "},
		BlockedUsers: []BlockedUser{
			{Platform: platforms.Bilibili, ID: "42", Name: "旧昵称"},
			{Platform: platforms.Bilibili, ID: "", Name: " 坏蛋 "},
			{Platform: platforms.Douyu, ID: "", Name: ""},
		},
	}
	filter := CompileChatFilter(prefs)
	cases := []struct {
		platform platforms.Platform
		msg      platforms.ChatMessage
	}{
		{platforms.Bilibili, platforms.ChatMessage{UserID: "42", User: "新昵称", Text: "正常发言"}},
		{platforms.Douyu, platforms.ChatMessage{UserID: "42", User: "旧昵称", Text: "正常发言"}},
		{platforms.Bilibili, platforms.ChatMessage{UserID: "43", User: "旧昵称", Text: "正常发言"}},
		{platforms.Douyu, platforms.ChatMessage{Text: "SPAM 测试"}},
		{platforms.Bilibili, platforms.ChatMessage{Text: "含 广告 词"}},
		{platforms.Bilibili, platforms.ChatMessage{UserID: "77", User: "坏蛋", Text: "hi"}},
		{platforms.Bilibili, platforms.ChatMessage{UserID: "78", User: " 坏蛋 ", Text: "hi"}},
		{platforms.Douyu, platforms.ChatMessage{User: "坏蛋", Text: "hi"}},
	}
	for _, tc := range cases {
		if got, want := filter.Blocks(tc.platform, tc.msg), prefs.Blocks(tc.platform, tc.msg); got != want {
			t.Fatalf("%+v filter=%v legacy=%v", tc, got, want)
		}
	}
	// 禁用或空规则返回 nil，快速放行
	prefs.FilterEnabled = false
	if f := CompileChatFilter(prefs); f != nil || f.Blocks(platforms.Bilibili, cases[1].msg) {
		t.Fatal("禁用屏蔽时不应产生过滤对象或拦截消息")
	}

	// FilterCache 在规则未变时复用指针，规则变化时重建
	cache := &FilterCache{}
	prefs.FilterEnabled = true
	f1 := cache.Get(prefs)
	if cache.Get(prefs) != f1 {
		t.Fatal("未变化的规则没有命中 FilterCache")
	}
	next := prefs
	next.BlockedKeywords = []string{"新词"}
	f2 := cache.Get(next)
	if f2 == f1 || !f2.Blocks(platforms.Douyu, platforms.ChatMessage{Text: "新词出现"}) {
		t.Fatal("规则更新后 FilterCache 未刷新")
	}
}

func BenchmarkLegacyBlocksBatch(b *testing.B) {
	keywords := make([]string, 20)
	for i := range keywords {
		keywords[i] = "屏蔽关键词测试" + strconv.Itoa(i)
	}
	prefs := Preferences{FilterEnabled: true, BlockedKeywords: keywords, BlockedUsers: []BlockedUser{{Platform: platforms.Bilibili, ID: "42"}}}
	msg := platforms.ChatMessage{UserID: "43", User: "观众甲", Text: "这是一条正常的直播弹幕消息内容"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for range 600 {
			prefs.Blocks(platforms.Bilibili, msg)
		}
	}
}

func BenchmarkCompiledChatFilterBatch(b *testing.B) {
	keywords := make([]string, 20)
	for i := range keywords {
		keywords[i] = "屏蔽关键词测试" + strconv.Itoa(i)
	}
	prefs := Preferences{FilterEnabled: true, BlockedKeywords: keywords, BlockedUsers: []BlockedUser{{Platform: platforms.Bilibili, ID: "42"}}}
	filter := CompileChatFilter(prefs)
	msg := platforms.ChatMessage{UserID: "43", User: "观众甲", Text: "这是一条正常的直播弹幕消息内容"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for range 600 {
			filter.Blocks(platforms.Bilibili, msg)
		}
	}
}
