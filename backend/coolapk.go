package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const maxCoolapkRewriteBytes = 8 << 20

// coolapkRewritePath matches the Coolapk API endpoints whose response body
// contains server-side feed/reply items. These are the paths used by the
// widely deployed Surge/Loon Coolapk ad-removal response scripts.
var coolapkRewritePath = regexp.MustCompile(`^/v[0-9]+/(?:feed/(?:detail|replyList)|main/(?:dataList|indexV[0-9]*|init)|page/dataList)/?$`)

func shouldRewriteCoolapk(host, path string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host != "api.coolapk.com" {
		return false
	}
	return coolapkRewritePath.MatchString(path)
}

type multiReadCloser struct {
	io.Reader
	io.Closer
}

// rewriteCoolapkResponse filters sponsored cards/rows from Coolapk feed API
// JSON responses when the request is decrypted in mitm mode. It only buffers
// recognized API responses and leaves all other traffic untouched.
func rewriteCoolapkResponse(resp *http.Response) error {
	if resp == nil || resp.Body == nil || resp.Request == nil || resp.Request.URL == nil {
		return nil
	}
	if resp.StatusCode != http.StatusOK || resp.Request.Method == http.MethodHead {
		return nil
	}
	path := resp.Request.URL.Path
	if !shouldRewriteCoolapk(resp.Request.URL.Hostname(), path) {
		return nil
	}
	encoding := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding")))
	if encoding != "" && encoding != "identity" {
		// A compressed body cannot be rewritten without decompressing it first.
		return nil
	}
	if resp.ContentLength > maxCoolapkRewriteBytes {
		return nil
	}

	origBody := resp.Body
	raw, err := io.ReadAll(io.LimitReader(origBody, maxCoolapkRewriteBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxCoolapkRewriteBytes {
		// The response is larger than the rewrite budget. Restore the original
		// stream so the client still receives every byte.
		resp.Body = multiReadCloser{Reader: io.MultiReader(bytes.NewReader(raw), origBody), Closer: origBody}
		return nil
	}
	_ = origBody.Close()
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	resp.ContentLength = int64(len(raw))
	resp.Header.Set("Content-Length", strconv.Itoa(len(raw)))

	rewritten, changed := rewriteCoolapkPayload(path, raw)
	if !changed {
		return nil
	}
	resp.Body = io.NopCloser(bytes.NewReader(rewritten))
	resp.ContentLength = int64(len(rewritten))
	resp.Header.Set("Content-Length", strconv.Itoa(len(rewritten)))
	// The body changed, so any validators tied to the old representation are
	// no longer valid.
	resp.Header.Del("ETag")
	resp.Header.Del("Content-MD5")
	return nil
}

// rewriteCoolapkPayload applies the response-body rules used by the common
// Coolapk ad-removal scripts. It returns the filtered JSON and true when the
// endpoint was recognized and the body was valid JSON.
func rewriteCoolapkPayload(path string, body []byte) ([]byte, bool) {
	if !coolapkRewritePath.MatchString(path) {
		return nil, false
	}
	path = strings.TrimSuffix(path, "/")

	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var root map[string]any
	if err := decoder.Decode(&root); err != nil {
		return nil, false
	}
	rawData, ok := root["data"]
	if !ok {
		return nil, false
	}

	switch {
	case strings.HasSuffix(path, "/feed/detail"):
		data, ok := rawData.(map[string]any)
		if !ok {
			return nil, false
		}
		for _, key := range []string{"hotReplyRows", "topReplyRows"} {
			if rows, ok := data[key].([]any); ok {
				data[key] = filterCoolapkArray(rows, func(item map[string]any) bool {
					return coolapkTruthy(item["id"])
				})
			}
		}
		for _, key := range []string{"detailSponsorCard", "include_goods", "include_goods_ids"} {
			if _, ok := data[key]; ok {
				data[key] = []any{}
			}
		}
	case strings.HasSuffix(path, "/feed/replyList"):
		rows, ok := rawData.([]any)
		if !ok {
			return nil, false
		}
		root["data"] = filterCoolapkArray(rows, func(item map[string]any) bool {
			return coolapkTruthy(item["id"])
		})
	case strings.HasSuffix(path, "/main/dataList"):
		rows, ok := rawData.([]any)
		if !ok {
			return nil, false
		}
		root["data"] = filterCoolapkArray(rows, func(item map[string]any) bool {
			if coolapkText(item["entityTemplate"]) == "sponsorCard" {
				return false
			}
			return coolapkText(item["title"]) != "精选配件"
		})
	case strings.Contains(path, "/main/indexV"):
		rows, ok := rawData.([]any)
		if !ok {
			return nil, false
		}
		root["data"] = filterCoolapkArray(rows, func(item map[string]any) bool {
			if coolapkText(item["entityTemplate"]) == "sponsorCard" {
				return false
			}
			switch coolapkEntityID(item) {
			case "8639", "29349", "33006", "32557":
				return false
			}
			title := coolapkText(item["title"])
			return !strings.Contains(title, "值得买") && !strings.Contains(title, "红包")
		})
	case strings.HasSuffix(path, "/main/init"):
		rows, ok := rawData.([]any)
		if !ok {
			return nil, false
		}
		root["data"] = filterCoolapkArray(rows, func(item map[string]any) bool {
			switch coolapkEntityID(item) {
			case "944", "945", "6390":
				return false
			}
			return true
		})
	case strings.HasSuffix(path, "/page/dataList"):
		rows, ok := rawData.([]any)
		if !ok {
			return nil, false
		}
		root["data"] = filterCoolapkArray(rows, func(item map[string]any) bool {
			return coolapkText(item["title"]) != "酷安热搜"
		})
	default:
		return nil, false
	}

	rewritten, err := json.Marshal(root)
	if err != nil {
		return nil, false
	}
	return rewritten, true
}

func filterCoolapkArray(items []any, keep func(map[string]any) bool) []any {
	filtered := make([]any, 0, len(items))
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok || keep(obj) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func coolapkTruthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return v != ""
	case bool:
		return v
	case json.Number:
		f, err := v.Float64()
		return err == nil && f != 0
	default:
		return true
	}
}

func coolapkText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		return ""
	}
}

func coolapkEntityID(item map[string]any) string {
	return coolapkText(item["entityId"])
}
