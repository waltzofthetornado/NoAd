package main

import (
	"encoding/json"
	"testing"
)

func TestShouldRewriteCoolapk(t *testing.T) {
	cases := []struct {
		host string
		path string
		want bool
	}{
		{"api.coolapk.com", "/v6/main/indexV8", true},
		{"API.COOLAPK.COM.", "/v6/feed/detail", true},
		{"api.coolapk.com", "/v8/page/dataList", true},
		{"api.coolapk.com", "/v6/feed/replyList", true},
		{"api.coolapk.com", "/v6/main/init", true},
		{"api.coolapk.com", "/v6/feed/detail/", true},
		{"api.coolapk.com", "/v6/feed/other", false},
		{"api.coolapk.com", "/v6/main/index", false},
		{"other.example", "/v6/main/indexV8", false},
		{"api.coolapk.com", "/v6/main/indexV8/extra", false},
	}
	for _, tc := range cases {
		if got := shouldRewriteCoolapk(tc.host, tc.path); got != tc.want {
			t.Fatalf("shouldRewriteCoolapk(%q, %q) = %v, want %v", tc.host, tc.path, got, tc.want)
		}
	}
}

func TestRewriteCoolapkDetail(t *testing.T) {
	input := []byte(`{
		"data": {
			"hotReplyRows": [{"id": "a", "content": "keep"}, {"content": "drop"}],
			"topReplyRows": [{"id": "b"}, {"id": ""}],
			"detailSponsorCard": [{"id": 1}],
			"include_goods": [{"id": "g"}],
			"include_goods_ids": ["g"],
			"normal": "keep"
		}
	}`)
	got, changed := rewriteCoolapkPayload("/v6/feed/detail", input)
	if !changed {
		t.Fatal("detail payload was not rewritten")
	}
	var root struct {
		Data struct {
			HotReplyRows      []map[string]any `json:"hotReplyRows"`
			TopReplyRows      []map[string]any `json:"topReplyRows"`
			DetailSponsorCard []any            `json:"detailSponsorCard"`
			IncludeGoods      []any            `json:"include_goods"`
			IncludeGoodsIDs   []any            `json:"include_goods_ids"`
			Normal            string           `json:"normal"`
		} `json:"data"`
	}
	if err := json.Unmarshal(got, &root); err != nil {
		t.Fatal(err)
	}
	if len(root.Data.HotReplyRows) != 1 || root.Data.HotReplyRows[0]["content"] != "keep" {
		t.Fatalf("unexpected hotReplyRows: %#v", root.Data.HotReplyRows)
	}
	if len(root.Data.TopReplyRows) != 1 || root.Data.TopReplyRows[0]["id"] != "b" {
		t.Fatalf("unexpected topReplyRows: %#v", root.Data.TopReplyRows)
	}
	if len(root.Data.DetailSponsorCard) != 0 || len(root.Data.IncludeGoods) != 0 || len(root.Data.IncludeGoodsIDs) != 0 {
		t.Fatal("detail sponsor/goods fields were not cleared")
	}
	if root.Data.Normal != "keep" {
		t.Fatal("unrelated detail field was modified")
	}
}

func TestRewriteCoolapkLists(t *testing.T) {
	cases := []struct {
		name string
		path string
		in   string
		keep []string
		drop []string
	}{
		{
			name: "reply list",
			path: "/v6/feed/replyList",
			in:   `{"data":[{"id":"keep","entityId":1},{"entityId":2}]}`,
			keep: []string{"keep"}, drop: []string{"2"},
		},
		{
			name: "main data list",
			path: "/v6/main/dataList",
			in:   `{"data":[{"id":"keep","entityTemplate":"feed"},{"id":"ad","entityTemplate":"sponsorCard"},{"id":"acc","title":"精选配件"}]}`,
			keep: []string{"keep"}, drop: []string{"ad", "acc"},
		},
		{
			name: "main index",
			path: "/v6/main/indexV8",
			in:   `{"data":[{"id":"keep","entityId":1,"title":"正常"},{"id":"ad1","entityTemplate":"sponsorCard"},{"id":"ad2","entityId":8639,"title":"推荐"},{"id":"ad3","title":"值得买"},{"id":"ad4","title":"领红包"}]}`,
			keep: []string{"keep"}, drop: []string{"ad1", "ad2", "ad3", "ad4"},
		},
		{
			name: "main init",
			path: "/v6/main/init",
			in:   `{"data":[{"id":"keep","entityId":1},{"id":"ad1","entityId":944},{"id":"ad2","entityId":"945"}]}`,
			keep: []string{"keep"}, drop: []string{"ad1", "ad2"},
		},
		{
			name: "page data list",
			path: "/v6/page/dataList",
			in:   `{"data":[{"id":"keep","title":"正文"},{"id":"ad","title":"酷安热搜"}]}`,
			keep: []string{"keep"}, drop: []string{"ad"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, changed := rewriteCoolapkPayload(tc.path, []byte(tc.in))
			if !changed {
				t.Fatal("payload was not rewritten")
			}
			var root struct {
				Data []struct {
					ID string `json:"id"`
				} `json:"data"`
			}
			if err := json.Unmarshal(out, &root); err != nil {
				t.Fatal(err)
			}
			got := make(map[string]bool, len(root.Data))
			for _, item := range root.Data {
				got[item.ID] = true
			}
			for _, id := range tc.keep {
				if !got[id] {
					t.Fatalf("expected %q to remain in %s", id, out)
				}
			}
			for _, id := range tc.drop {
				if got[id] {
					t.Fatalf("expected %q to be removed in %s", id, out)
				}
			}
		})
	}
}

func TestRewriteCoolapkInvalidPayload(t *testing.T) {
	if _, ok := rewriteCoolapkPayload("/v6/main/indexV8", []byte("not json")); ok {
		t.Fatal("invalid JSON should not be rewritten")
	}
	if _, ok := rewriteCoolapkPayload("/v6/main/indexV8", []byte(`{"data":null}`)); ok {
		t.Fatal("missing data array should not be rewritten")
	}
}
