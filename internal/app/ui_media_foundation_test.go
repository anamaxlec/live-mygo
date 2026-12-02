//go:build darwin || windows

package app

import (
	"testing"

	"live-mygo/internal/platforms"
)

func TestMediaFoundationSelectsOnlyPreviewableSources(t *testing.T) {
	const alternate = "https://cdn.example/alternate.m3u8"
	stream := &platforms.Stream{
		URL: "https://cdn.example/live.flv", Format: "FLV",
		Sources: []platforms.Source{
			{URL: "https://cdn.example/private.m3u8", Format: "HLS", Headers: map[string]string{"cookie": "session=fixture"}},
			{URL: "https://cdn.example/custom.m3u8", Format: "HLS", Headers: map[string]string{"X-Playback-Token": "fixture"}},
			{URL: "https://user@cdn.example/stream.m3u8", Format: "HLS"},
			{URL: "https://cdn.example/wrong.flv", Format: "HLS"},
			{URL: alternate, Format: "HLS", Headers: map[string]string{"Referer": "https://live.example/"}},
		},
	}
	if got := mediaFoundationSource(stream); got != alternate {
		t.Fatalf("试播应找到同画质的可尝试 HLS 线路：%q", got)
	}
	stream.Sources = stream.Sources[:len(stream.Sources)-1]
	if got := mediaFoundationSource(stream); got != "" {
		t.Fatalf("FLV 和需传凭据或自定义头的线路应留给 mpv：%q", got)
	}
	stream.URL, stream.Format = "https://cdn.example/current.mp4", ""
	if got := mediaFoundationSource(stream); got != stream.URL {
		t.Fatalf("可播放的当前线路优先：%q", got)
	}
}
