package bilibili_test

import (
	"slices"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/bilibili"
)

func TestParseJSON_MarkHubUnifiedFoldersAndFollowings(t *testing.T) {
	t.Parallel()

	payload := `{
		"schema_version": 1,
		"folders": [
			{
				"id": 1001,
				"title": "软路由与折腾",
				"items": [
					{
						"bvid": "BV17x411w7KC",
						"aid": 170001,
						"title": "OpenWrt 旁路由完整教程",
						"intro": "从零配置家庭网关",
						"cover": "//i0.hdslb.com/bfs/archive/openwrt.jpg",
						"duration": 812,
						"attr": 0,
						"pubtime": 1700000000,
						"fav_time": 1701000200,
						"link": "bilibili://video/170001",
						"upper": {"mid": 539418077, "name": "折腾实验室"}
					},
					{
						"bvid": "BV1xx411c7mD",
						"title": "已失效视频",
						"attr": 9,
						"fav_time": 1701000300
					}
				]
			},
			{
				"id": 1002,
				"title": "稍后精看",
				"items": [
					{
						"bvid": "BV17x411w7KC",
						"title": "OpenWrt 旁路由完整教程",
						"fav_time": 1701000100
					}
				]
			}
		],
		"followings": [
			{
				"mid": 539418077,
				"uname": "折腾实验室",
				"sign": "专注家庭网络与自托管",
				"face": "http://i0.hdslb.com/bfs/face/up.jpg",
				"mtime": 1701000500,
				"tags": ["技术UP"]
			}
		]
	}`

	p := bilibili.New()
	entries, err := p.ParseJSON([]byte(payload))
	if err != nil {
		t.Fatalf("ParseJSON unified: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 deduplicated entries (2 videos + 1 UP account), got %d: %+v", len(entries), entries)
	}

	// Video 1 appeared in two folders -> deduplicated with both folder names and earliest fav_time.
	v1 := entries[0]
	if v1.URL != "https://www.bilibili.com/video/BV17x411w7KC" {
		t.Fatalf("v1.URL = %q", v1.URL)
	}
	if v1.ExternalID != "BV17x411w7KC" {
		t.Fatalf("v1.ExternalID = %q", v1.ExternalID)
	}
	if !slices.Equal(v1.GroupNames, []string{"软路由与折腾", "稍后精看"}) {
		t.Fatalf("v1.GroupNames = %v, want both folders merged", v1.GroupNames)
	}
	if v1.ThumbnailSourceURL != "https://i0.hdslb.com/bfs/archive/openwrt.jpg" {
		t.Fatalf("expected protocol-relative cover normalized to https, got %q", v1.ThumbnailSourceURL)
	}
	if v1.SourceCreatedAt == nil || v1.SourceCreatedAt.Unix() != 1701000100 {
		t.Fatalf("expected earliest fav_time 1701000100, got %v", v1.SourceCreatedAt)
	}
	if v1.Meta["uploader"] != "折腾实验室" || v1.Meta["is_invalid"] != false {
		t.Fatalf("unexpected v1 meta: %+v", v1.Meta)
	}

	// Video 2 is invalidated (attr=9).
	v2 := entries[1]
	if v2.Meta["is_invalid"] != true || v2.Meta["attr"] != int64(9) {
		t.Fatalf("expected invalid video metadata on v2, got %+v", v2.Meta)
	}

	// Entry 3 is followed UP account.
	up := entries[2]
	if up.URL != "https://space.bilibili.com/539418077" {
		t.Fatalf("up.URL = %q", up.URL)
	}
	if up.ExternalID != "539418077" || up.Title != "折腾实验室" {
		t.Fatalf("unexpected UP entry: %+v", up)
	}
	if up.ThumbnailSourceURL != "https://i0.hdslb.com/bfs/face/up.jpg" {
		t.Fatalf("expected http hdslb face upgraded to https, got %q", up.ThumbnailSourceURL)
	}
	if !slices.Equal(up.GroupNames, []string{"技术UP"}) {
		t.Fatalf("up.GroupNames = %v", up.GroupNames)
	}
	if up.Meta["bio"] != "专注家庭网络与自托管" {
		t.Fatalf("expected bio in meta, got %+v", up.Meta)
	}
}

func TestParseJSON_BiliShelfAndRawAPIFormats(t *testing.T) {
	t.Parallel()

	p := bilibili.New()

	// 1. BiliShelf flat array export
	flatArray := `[
		{
			"bvid": "BV1GJ411x7h7",
			"title": "经典视频",
			"folder_title": "默认收藏夹",
			"upper": {"mid": 123, "name": "UP甲"},
			"fav_time": 1700000100
		}
	]`
	entries, err := p.ParseJSON([]byte(flatArray))
	if err != nil {
		t.Fatalf("ParseJSON flat array: %v", err)
	}
	if len(entries) != 1 || !slices.Equal(entries[0].GroupNames, []string{"默认收藏夹"}) {
		t.Fatalf("unexpected flat array entries: %+v", entries)
	}

	// 2. BiliShelf backup format referencing folder_ids
	backupObj := `{
		"data": {
			"folders": [{"id": 77, "title": "Rust 学习"}],
			"videos": [
				{"bvid": "BV1xx411c7mD", "title": "Rust Ownership", "folder_ids": [77]}
			]
		}
	}`
	entries2, err := p.ParseJSON([]byte(backupObj))
	if err != nil {
		t.Fatalf("ParseJSON backup object: %v", err)
	}
	if len(entries2) != 1 || !slices.Equal(entries2[0].GroupNames, []string{"Rust 学习"}) {
		t.Fatalf("unexpected folder_ids resolution: %+v", entries2)
	}

	// 3. Raw Bilibili API fav resource list response
	rawFavAPI := `{
		"code": 0,
		"data": {
			"info": {"id": 88, "title": "AI 教程"},
			"medias": [
				{"id": 170001, "bvid": "BV17x411w7KC", "title": "LLM 原理", "link": "bilibili://video/170001"}
			]
		}
	}`
	entries3, err := p.ParseJSON([]byte(rawFavAPI))
	if err != nil {
		t.Fatalf("ParseJSON raw fav API: %v", err)
	}
	if len(entries3) != 1 || entries3[0].URL != "https://www.bilibili.com/video/BV17x411w7KC" || !slices.Equal(entries3[0].GroupNames, []string{"AI 教程"}) {
		t.Fatalf("unexpected raw fav API entries: %+v", entries3)
	}

	// 4. Raw Bilibili API followings list response
	rawFollowAPI := `{
		"code": 0,
		"data": {
			"list": [
				{"mid": 999888, "uname": "架构师老王", "sign": "后端架构", "face": "https://i0.hdslb.com/a.jpg", "mtime": 1702000000}
			]
		}
	}`
	entries4, err := p.ParseJSON([]byte(rawFollowAPI))
	if err != nil {
		t.Fatalf("ParseJSON raw followings API: %v", err)
	}
	if len(entries4) != 1 || entries4[0].URL != "https://space.bilibili.com/999888" || entries4[0].ExternalID != "999888" {
		t.Fatalf("unexpected raw followings entries: %+v", entries4)
	}
}

func TestParseJSON_InvalidInputs(t *testing.T) {
	t.Parallel()

	p := bilibili.New()
	for _, bad := range []string{"", "   ", "not json", `"string"`, "123"} {
		if _, err := p.ParseJSON([]byte(bad)); err == nil {
			t.Fatalf("expected error for invalid payload %q", bad)
		}
	}
}
