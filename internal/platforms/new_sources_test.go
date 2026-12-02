package platforms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestNewSourceLinksAndQieSignature(t *testing.T) {
	for _, tc := range []struct {
		URL      string
		Platform Platform
		ID       string
	}{
		{"https://live.douyin.com/172066210996", Douyin, "172066210996"},
		{"https://live.douyin.com/172066210996.", Douyin, "172066210996"},
		{"https://www.qie.tv/10208562", Qie, "10208562"},
		{"https://live.qq.com/10208562", Qie, "10208562"},
	} {
		p, id, err := ParseRoom(Bilibili, tc.URL)
		if err != nil || p != tc.Platform || id != tc.ID {
			t.Fatalf("%s: %s %s %v", tc.URL, p, id, err)
		}
	}
	if _, _, err := ParseRoom(Douyin, "https://live.douyin.com.example.com/123"); err == nil {
		t.Fatal("accepted unrelated host")
	}
	if got := qieSignature("10005196", "30000000"); got != "1d654fbfdd32c6f4cf12562af23c2b70" {
		t.Fatal("官网签名样本不匹配", got)
	}
}

func TestRecommendationFeedsExcludeOfflineRooms(t *testing.T) {
	for _, source := range []Platform{Douyin, Qie} {
		t.Run(string(source), func(t *testing.T) {
			c := NewClient(nil)
			c.HTTP.Transport = chatTestTransport(func(req *http.Request) (*http.Response, error) {
				header := make(http.Header)
				var body string
				switch req.URL.Host {
				case "ttwid.bytedance.com":
					header.Set("Set-Cookie", "ttwid=anonymous-test; Domain=.douyin.com; Path=/; Secure")
				case "live.douyin.com":
					body = `{"data":[{"web_rid":"1","data":{"title":"正在直播","status":0}},{"web_rid":"2","data":{"title":"已下播","status":4}}]}`
				case "www.qie.tv":
					body = `<script id="__NEXT_DATA__">{"props":{"initialState":{"homeInfo":{"data":{"live_room":[{"room_id":"1","room_name":"正在直播","show_status":"1"},{"room_id":"2","room_name":"已下播","show_status":"2","is_live":"1"}]}}}}}</script>`
				default:
					t.Errorf("unexpected request: %s", req.URL.Host)
				}
				return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			catalog, err := c.Recommend(context.Background(), source, 1)
			if err != nil || len(catalog.Rooms) != 1 || catalog.Rooms[0].ID != "1" || !catalog.Rooms[0].Live {
				t.Fatalf("未开播房间混入推荐：%+v %v", catalog, err)
			}
		})
	}
}

func TestFlightDataSupportsBothPagePrefixes(t *testing.T) {
	for _, prefix := range []string{"__pace_f", "__next_f"} {
		args, _ := json.Marshal([]any{1, `e:["$","$L13",null,{"state":{"roomStore":{"roomInfo":{"roomId":"123","room":{"title":"标题中含有 ] 和引号 \"","status":2}}}}}]`})
		page := []byte(`<script nonce="test">self.` + prefix + `.push(` + string(args) + `)</script>`)
		var state douyinPageState
		if err := flightValue(page, "state", &state); err != nil || state.RoomStore.Info.ID != "123" || !strings.Contains(state.RoomStore.Info.Room.Title, "引号") {
			t.Fatal(prefix, state, err)
		}
	}
}

func TestDouyinUsesPageQualityURLsWithoutSendingCookiesToCDN(t *testing.T) {
	c := NewClient(nil)
	c.HTTP.Transport = chatTestTransport(func(req *http.Request) (*http.Response, error) {
		header := make(http.Header)
		body := ""
		if req.URL.Host == "ttwid.bytedance.com" {
			header.Set("Set-Cookie", "ttwid=anonymous-test; Domain=.douyin.com; Path=/; Secure")
		} else {
			if !strings.Contains(req.Header.Get("Cookie"), "ttwid=anonymous-test") {
				t.Fatal("缺少独立匿名会话")
			}
			room := `e:["$",null,null,{"state":{"roomStore":{"roomInfo":{"roomId":"999","room":{"status":2,"title":"测试","stream_url":{"flv_pull_url":{"FULL_HD1":"https://cdn.example.com/original.flv","SD1":"https://cdn.example.com/hd.flv"},"hls_pull_url_map":{"FULL_HD1":"https://cdn.example.com/original.m3u8"}}}}}}}]`
			args, _ := json.Marshal([]any{1, room})
			body = `<script>self.__pace_f.push(` + string(args) + `)</script>`
		}
		return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s, err := c.Resolve(context.Background(), Douyin, "123", 2)
	if err != nil || s.QualityID != 2 || s.URL != "https://cdn.example.com/hd.flv" {
		t.Fatal(s, err)
	}
	if s.Headers["Cookie"] != "" {
		t.Fatal("匿名会话泄露至 CDN")
	}
}

func TestQieFrameAndProtobufRejectTruncation(t *testing.T) {
	packet := qiePacket(2000, []byte(`{"from":{"u":1,"n":"观众"},"msg":{"content":"消息"}}`))
	for i := 0; i < len(packet); i++ {
		called := false
		qieFrames(packet[:i], 0, func(uint32, []byte) { called = true })
		if called {
			t.Fatal("accepted truncated Qie frame", i)
		}
	}
	called := false
	qieFrames(packet, 0, func(op uint32, _ []byte) { called = op == 2000 })
	if !called {
		t.Fatal("valid Qie frame lost")
	}
	proto := protoBytes(nil, 8, []byte("payload"))
	proto = protoNumber(proto, 2, 42)
	fields, err := readProto(proto)
	if err != nil || fields.first(2).Number != 42 || string(fields.first(8).Bytes) != "payload" {
		t.Fatal(fields, err)
	}
	if _, err = readProto([]byte{0x42, 0xff, 0xff}); err == nil {
		t.Fatal("accepted invalid protobuf size")
	}
}

func TestQieResolveUsesServerSourceAndFailsWithoutAddress(t *testing.T) {
	for _, withURL := range []bool{true, false} {
		c := NewClient(nil)
		c.HTTP.Transport = chatTestTransport(func(req *http.Request) (*http.Response, error) {
			body := `<script id="__NEXT_DATA__">{"props":{"initialState":{"roomInfo":{"roomInfo":{"room_info":{"room_id":"1","room_name":"房间","show_status":"1"}}}}}}</script>`
			if strings.Contains(req.URL.Path, "swf_api") {
				q := req.URL.Query()
				if q.Get("sign") != qieSignature("1", q.Get("_t")) {
					t.Fatal("签名参数不匹配")
				}
				data := map[string]any{"rtmp_url": "", "rtmp_live": "", "rtmp_cdn": "bak2", "cdns": []string{"ws", "bak2"}}
				if withURL {
					data["rtmp_url"] = "https://cdn.example.com/live"
					data["rtmp_live"] = "video.flv?token=test"
				}
				b, _ := json.Marshal(map[string]any{"error": 0, "data": data})
				body = string(b)
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		s, err := c.Resolve(context.Background(), Qie, "1", -1, "bak2")
		if withURL {
			if err != nil || s.SourceID != "bak2" || s.URL != "https://cdn.example.com/live/video.flv?token=test" {
				t.Fatal(s, err)
			}
		} else if err == nil || s != nil {
			t.Fatal("空地址被当成可播放", s, err)
		}
	}
}

func TestDouyinChatResponseKeepsUserIdentity(t *testing.T) {
	user := protoNumber(nil, 1, 123)
	user = protoBytes(user, 3, []byte("观众"))
	chat := protoBytes(nil, 2, user)
	chat = protoBytes(chat, 3, []byte("中文弹幕"))
	envelope := protoBytes(nil, 1, []byte("WebcastChatMessage"))
	envelope = protoBytes(envelope, 2, chat)
	response, err := douyinResponse(protoBytes(nil, 1, envelope))
	if err != nil {
		t.Fatal(err)
	}
	var got []ChatMessage
	visitDouyinMessages(response, func(m ChatMessage) { got = append(got, m) })
	if len(got) != 1 || got[0].UserID != "123" || got[0].User != "观众" || got[0].Text != "中文弹幕" {
		t.Fatal(got)
	}
}

type qieTestCookies struct{}

func (qieTestCookies) Header(p Platform, target string) (string, error) {
	if p == Qie && strings.HasPrefix(target, "https://www.qie.tv/") {
		return "token=synthetic-session; tokenId=synthetic-id", nil
	}
	return "", nil
}

func TestQieLoginAndQualityUseOfficialResponse(t *testing.T) {
	c := NewClient(qieTestCookies{})
	c.HTTP.Transport = chatTestTransport(func(req *http.Request) (*http.Response, error) {
		if !strings.Contains(req.Header.Get("Cookie"), "token=synthetic-session") {
			t.Fatal("官网请求没有使用已保存的登录")
		}
		body := `<script id="__NEXT_DATA__">{"props":{"initialState":{"roomInfo":{"roomInfo":{"room_info":{"room_id":"1","show_status":"1"}}}}}}</script>`
		if strings.Contains(req.URL.Path, "swf_api") {
			if req.Header.Get("Token") != "synthetic-session" {
				t.Fatal("取流请求缺少官网要求的 token 请求头")
			}
			body = `{"error":0,"data":{"rtmp_url":"https://cdn.example.com/live","rtmp_live":"original.flv?sig=base","rtmp_multi_bitrate":{"2":"hd-specific.flv?sig=hd","1":"high-specific.flv?sig=high"}}}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s, err := c.Resolve(context.Background(), Qie, "1", 1)
	if err != nil || len(s.Qualities) != 3 || s.URL != "https://cdn.example.com/live/high-specific.flv?sig=high" {
		t.Fatal("未使用接口返回的画质地址", s, err)
	}
	if s.Headers["Cookie"] != "" || s.Headers["Token"] != "" {
		t.Fatal("账号凭据被附加到视频 CDN")
	}
}

func TestDouyinFallsBackToEnterAPIAndUsesBackupSources(t *testing.T) {
	c := NewClient(nil)
	c.HTTP.Transport = chatTestTransport(func(req *http.Request) (*http.Response, error) {
		header := make(http.Header)
		switch {
		case req.URL.Host == "ttwid.bytedance.com":
			header.Set("Set-Cookie", "ttwid=anonymous-test; Domain=.douyin.com; Path=/; Secure")
			return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		case req.URL.Path == "/123":
			return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(`<html>no flight state</html>`))}, nil
		case req.URL.Path == "/webcast/room/web/enter/":
			sd := `{"data":{"origin":{"main":{"flv":"https://cdn.example.com/main.flv","hls":"https://cdn.example.com/main.m3u8"},"backup":{"flv":"https://bak.example.com/bak.flv"}}}}`
			payload, _ := json.Marshal(map[string]any{
				"status_code": 0,
				"data": map[string]any{
					"enter_room_id": "777",
					"user":          map[string]any{"nickname": "主播甲"},
					"data": []any{map[string]any{
						"id_str": "777",
						"title":  "回退测试",
						"status": 2,
						"stream_url": map[string]any{
							"live_core_sdk_data": map[string]any{
								"pull_data": map[string]any{
									"stream_data": sd,
									"options": map[string]any{
										"qualities": []any{map[string]any{"name": "原画", "sdk_key": "origin", "level": 4}},
									},
								},
							},
						},
					}},
				},
			})
			return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(string(payload)))}, nil
		default:
			t.Fatalf("意外请求：%s", req.URL)
			return nil, nil
		}
	})
	s, err := c.Resolve(context.Background(), Douyin, "123", -1)
	if err != nil || s.Room.Anchor != "主播甲" || s.URL != "https://cdn.example.com/main.flv" || len(s.Sources) != 3 {
		t.Fatalf("抖音 enter 回退或备用流失败：%+v %v", s, err)
	}
	if !s.SelectSource("flv-backup") || s.URL != "https://bak.example.com/bak.flv" {
		t.Fatalf("未能切换至备用 FLV 线路：%+v", s)
	}
}

func TestDouyinRecommendationDoesNotAdvertiseUnsupportedPagination(t *testing.T) {
	c := NewClient(testCookiesByURL{"https://live.douyin.com/": "ttwid=anonymous-test"})
	c.HTTP.Transport = chatTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/webcast/feed/" {
			t.Fatalf("意外请求：%s", req.URL)
		}
		body := `{"extra":{"has_more":true},"data":[{"web_rid":"42","data":{"title":"测试直播","status":2}}]}`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	result, err := c.Recommend(context.Background(), Douyin, 1)
	if err != nil || len(result.Rooms) != 1 || result.Rooms[0].ID != "42" || result.HasMore {
		t.Fatalf("抖音推荐应返回当前列表并停在本页：%+v %v", result, err)
	}
}

func TestDouyinPlatformRecommendationUsesHotPartitionOffsets(t *testing.T) {
	c := NewClient(testCookiesByURL{"https://live.douyin.com/": "ttwid=anonymous-test"})
	var offsets []string
	pageOf := func(prefix string, count int) []map[string]any {
		rooms := make([]map[string]any, 0, count)
		for i := range count {
			rooms = append(rooms, map[string]any{
				"web_rid": prefix + string(rune('a'+i)),
				"room":    map[string]any{"title": "测试直播", "status": 2},
			})
		}
		return rooms
	}
	c.HTTP.Transport = chatTestTransport(func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query()
		if req.URL.Path != "/webcast/web/partition/detail/room/v2/" || q.Get("partition") != "720" ||
			q.Get("partition_type") != "1" || q.Get("count") != "15" || q.Get("a_bogus") == "" {
			t.Fatalf("意外的热门分区请求：%s", req.URL)
		}
		offset := q.Get("offset")
		offsets = append(offsets, offset)
		rooms := pageOf("first", 15)
		if offset == "15" {
			rooms = pageOf("second", 1)
		}
		data, err := json.Marshal(map[string]any{"data": map[string]any{"data": rooms}})
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})
	first, err := c.CategoryRooms(context.Background(), Douyin, Category{}, 1)
	if err != nil || len(first.Rooms) != 15 || !first.HasMore {
		t.Fatalf("热门分区第一页应有下一页：%+v %v", first, err)
	}
	second, err := c.CategoryRooms(context.Background(), Douyin, Category{}, 2)
	if err != nil || len(second.Rooms) != 1 || second.Rooms[0].ID == first.Rooms[0].ID || second.HasMore {
		t.Fatalf("热门分区第二页应返回不同房间并结束分页：%+v %v", second, err)
	}
	if !reflect.DeepEqual(offsets, []string{"0", "15"}) {
		t.Fatalf("分页 offset 错误：%v", offsets)
	}
}

func TestDouyinPlatformRecommendationFallsBackToSinglePage(t *testing.T) {
	c := NewClient(testCookiesByURL{"https://live.douyin.com/": "ttwid=anonymous-test"})
	var paths []string
	c.HTTP.Transport = chatTestTransport(func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		status, body := http.StatusForbidden, ""
		if req.URL.Path == "/webcast/feed/" {
			status, body = http.StatusOK, `{"extra":{"has_more":true},"data":[{"web_rid":"42","data":{"status":2}}]}`
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	out, err := c.CategoryRooms(context.Background(), Douyin, Category{}, 1)
	if err != nil || len(out.Rooms) != 1 || out.HasMore {
		t.Fatalf("分区不可用时应回退到单页推荐：%+v %v", out, err)
	}
	if !reflect.DeepEqual(paths, []string{"/webcast/web/partition/detail/room/v2/", "/webcast/feed/"}) {
		t.Fatalf("回退请求顺序错误：%v", paths)
	}
}
