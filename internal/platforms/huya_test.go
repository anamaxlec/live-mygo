package platforms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHuyaSearchIgnoresUnrelatedArraySections(t *testing.T) {
	c := NewClient(nil)
	c.HTTP.Transport = chatTestTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"response":{"1026":[],"3":{"docs":[{"room_id":660000,"game_introduction":"比赛","game_nick":"赛事主播","game_screenshot":"https://example.com/cover.jpg"},{"room_id":660000,"game_introduction":"重复条目","game_nick":"赛事主播","game_screenshot":"https://example.com/cover.jpg"}],"numFound":31}}}`))}, nil
	})
	result, err := c.Search(context.Background(), Huya, "比赛", 1)
	if err != nil || len(result.Rooms) != 1 || result.Rooms[0].ID != "660000" || !result.HasMore {
		t.Fatalf("混合结构的搜索结果解析失败或未去重：%+v %v", result, err)
	}
}

func TestHuyaChatMessageAndTruncatedPackets(t *testing.T) {
	var sender, format, body, push, packet tars
	sender.number(0, 1234)
	sender.str(2, "观众")
	format.number(0, 0xabcdef)
	body.object(0, sender)
	body.str(3, "测试弹幕")
	body.object(6, format)
	push.number(1, 1400)
	push.data(2, body)
	packet.number(0, 7)
	packet.data(1, push)
	got, ok := decodeHuyaMessage(packet)
	if !ok || got.User != "观众" || got.Text != "测试弹幕" || got.UserID != "1234" || got.Color != 0xabcdef {
		t.Fatal("弹幕解码错误", got)
	}
	for i := 0; i < len(packet); i++ {
		if _, ok := decodeHuyaMessage(packet[:i]); ok {
			t.Fatal("截断数据被当成有效消息", i)
		}
	}
}
func TestHuyaLinksAndAntiCode(t *testing.T) {
	p, id, err := ParseRoom(Bilibili, "https://www.huya.com/660000")
	if err != nil || p != Huya || id != "660000" {
		t.Fatal(p, id, err)
	}
	q, err := huyaAnti("stream", 1234, "fm=cHJlZml4XyQwXyQxXyQyXyQz&wsTime=ffffffff&ctype=huya_pc_exe&t=100&fs=test", time.Unix(1700000000, 0))
	if err != nil || len(q.Get("wsSecret")) != 32 || q.Get("u") != "315904" {
		t.Fatal("签名字段错误", q, err)
	}
}

func TestHuyaFiltersVIP4KAndSkipsInvalidLinesWithHLSFallback(t *testing.T) {
	c := NewClient(nil)
	var tokenPacket tars
	tokenPacket.str(0, "wsSecret=0123456789abcdef0123456789abcdef&fm=cHJlZml4XyQwXyQxXyQyXyQz&wsTime=ffffffff&ctype=huya_pc_exe&t=100&fs=test")
	wupResp := append([]byte{0, 0, 0, byte(len(tokenPacket) + 4)}, tokenPacket...)
	c.HTTP.Transport = chatTestTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "mp.huya.com":
			body := `{"status":200,"data":{"liveStatus":"ON","liveData":{"profileRoom":"660000","introduction":"测试","nick":"主播","uid":1,"bitRateInfo":"[{\"sDisplayName\":\"4K\",\"iBitRate\":20000},{\"sDisplayName\":\"蓝光8M\",\"iBitRate\":8000},{\"sDisplayName\":\"蓝光8M重复\",\"iBitRate\":8000},{\"sDisplayName\":\"HDR\",\"iBitRate\":4000}]"},"stream":{"baseSteamInfoList":[{"sCdnType":"BAD","sStreamName":"s1","sFlvUrl":"://invalid","lPresenterUid":1},{"sCdnType":"TX","sStreamName":"s1","sFlvUrl":"","sHlsUrl":"http://tx.hls.example/live","lPresenterUid":1}]}}}`
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		case "wup.huya.com":
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(wupResp)))}, nil
		default:
			t.Fatalf("意外请求：%s", r.URL)
			return nil, nil
		}
	})
	s, err := c.Resolve(context.Background(), Huya, "660000", -1)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Qualities) != 1 || s.Qualities[0].Name != "蓝光8M" {
		t.Fatalf("虎牙清晰度过滤/去重错误：%+v", s.Qualities)
	}
	if len(s.Sources) != 1 || s.Sources[0].ID != "TX" || s.Format != "HLS" || !strings.HasPrefix(s.URL, "https://tx.hls.example/live/s1.m3u8?") {
		t.Fatalf("虎牙线路跳过或 HLS 兜底失败：%+v", s)
	}
}
