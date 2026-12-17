package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	subscriptionCategoryBlock = "block"
	subscriptionCategoryAllow = "allow"

	subscriptionsFileName   = "subscriptions.json"
	maxSubscriptions        = 64
	maxSubscriptionURLs     = 16
	maxSubscriptionURLLen   = 2048
	maxSubscriptionNameRune = 80
)

// Subscription is one external hosts rule set. URLs are tried in order as
// mirrors of the same rule set; a rule set is considered successful when any
// of its URLs can be fetched.
type Subscription struct {
	Name     string   `json:"name"`
	URLs     []string `json:"urls"`
	Enabled  bool     `json:"enabled"`
	Category string   `json:"category"`
}

type subscriptionStore struct {
	Subscriptions []Subscription `json:"subscriptions"`
}

func subscriptionsPath(dataDir string) string {
	return dataFile(dataDir, subscriptionsFileName)
}

func defaultSubscriptionName(urls []string) string {
	joined := strings.ToLower(strings.Join(urls, " "))
	switch {
	case strings.Contains(joined, "adaway.org"):
		return "AdAway"
	case strings.Contains(joined, "1hosts") && strings.Contains(joined, "lite"):
		return "1Hosts Lite"
	case strings.Contains(joined, "1hosts"):
		return "1Hosts"
	}
	if len(urls) > 0 {
		if u, err := url.Parse(urls[0]); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}
	return "规则集"
}

func normalizeSubscriptionCategory(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", subscriptionCategoryBlock:
		return subscriptionCategoryBlock, nil
	case subscriptionCategoryAllow:
		return subscriptionCategoryAllow, nil
	default:
		return "", fmt.Errorf("规则集分类无效（只支持 block 或 allow）")
	}
}

func canonicalSubscriptionCategory(raw string) string {
	category, err := normalizeSubscriptionCategory(raw)
	if err != nil {
		return subscriptionCategoryBlock
	}
	return category
}

func subscriptionCategory(s Subscription) string {
	return canonicalSubscriptionCategory(s.Category)
}

func normalizeSubscription(s Subscription) (Subscription, error) {
	category, err := normalizeSubscriptionCategory(s.Category)
	if err != nil {
		return Subscription{}, err
	}
	name := strings.TrimSpace(s.Name)
	if strings.ContainsAny(name, "\r\n") {
		return Subscription{}, fmt.Errorf("规则集名称不能换行")
	}
	if utf8.RuneCountInString(name) > maxSubscriptionNameRune {
		return Subscription{}, fmt.Errorf("规则集名称过长（最多 %d 个字符）", maxSubscriptionNameRune)
	}
	seen := make(map[string]struct{})
	urls := make([]string, 0, len(s.URLs))
	for _, raw := range s.URLs {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		if len(u) > maxSubscriptionURLLen {
			return Subscription{}, fmt.Errorf("订阅地址过长")
		}
		if strings.ContainsAny(u, " \t\r\n|") {
			return Subscription{}, fmt.Errorf("订阅地址不能包含空白或 |：%s", u)
		}
		parsed, err := url.Parse(u)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return Subscription{}, fmt.Errorf("订阅地址格式无效：%s", u)
		}
		scheme := strings.ToLower(parsed.Scheme)
		if scheme != "http" && scheme != "https" {
			return Subscription{}, fmt.Errorf("订阅地址只支持 http/https：%s", u)
		}
		if parsed.Hostname() == "" {
			return Subscription{}, fmt.Errorf("订阅地址缺少主机名：%s", u)
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		urls = append(urls, u)
	}
	if len(urls) == 0 {
		return Subscription{}, fmt.Errorf("规则集至少需要一个订阅地址")
	}
	if len(urls) > maxSubscriptionURLs {
		return Subscription{}, fmt.Errorf("规则集最多支持 %d 个地址", maxSubscriptionURLs)
	}
	if name == "" {
		name = defaultSubscriptionName(urls)
	}
	return Subscription{Name: name, URLs: urls, Enabled: s.Enabled, Category: category}, nil
}

func normalizeSubscriptions(subs []Subscription) ([]Subscription, error) {
	if len(subs) > maxSubscriptions {
		return nil, fmt.Errorf("最多支持 %d 个规则集", maxSubscriptions)
	}
	out := make([]Subscription, 0, len(subs))
	for i, s := range subs {
		n, err := normalizeSubscription(s)
		if err != nil {
			return nil, fmt.Errorf("第 %d 个规则集: %w", i+1, err)
		}
		out = append(out, n)
	}
	return out, nil
}

// LoadSubscriptions returns the subscription list. When subscriptions.json has
// not been created yet, the old sources.txt is used as the migration source so
// existing installations keep their configured rules.
func LoadSubscriptions(dataDir string) ([]Subscription, error) {
	raw, err := os.ReadFile(subscriptionsPath(dataDir))
	if err == nil {
		var store subscriptionStore
		if err := json.Unmarshal(raw, &store); err != nil {
			return nil, fmt.Errorf("subscriptions.json 格式错误: %w", err)
		}
		return normalizeSubscriptions(store.Subscriptions)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	groups, readErr := readSourceGroups(dataDir)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return nil, fmt.Errorf("读取 sources.txt 失败: %w", readErr)
	}
	if readErr != nil {
		groups = nil
	}
	allowGroups, allowErr := readAllowSourceGroups(dataDir)
	if allowErr != nil && !errors.Is(allowErr, os.ErrNotExist) {
		return nil, fmt.Errorf("读取 sources-allow.txt 失败: %w", allowErr)
	}
	if allowErr != nil {
		allowGroups = nil
	}
	subs := make([]Subscription, 0, len(groups)+len(allowGroups))
	for _, urls := range groups {
		subs = append(subs, Subscription{
			Name:     defaultSubscriptionName(urls),
			URLs:     append([]string(nil), urls...),
			Enabled:  true,
			Category: subscriptionCategoryBlock,
		})
	}
	for _, urls := range allowGroups {
		subs = append(subs, Subscription{
			Name:     defaultSubscriptionName(urls),
			URLs:     append([]string(nil), urls...),
			Enabled:  true,
			Category: subscriptionCategoryAllow,
		})
	}
	return subs, nil
}

func renderSubscriptions(subs []Subscription) []byte {
	return renderSubscriptionsForCategory(subs, subscriptionCategoryBlock)
}

func renderSubscriptionsForCategory(subs []Subscription, category string) []byte {
	category = canonicalSubscriptionCategory(category)
	var b strings.Builder
	if category == subscriptionCategoryAllow {
		b.WriteString("# NoAd allow rule sources generated by the app's rule-set subscriptions. Do not edit by hand.\n")
	} else {
		b.WriteString("# NoAd Hosts rule sources generated by the app's rule-set subscriptions. Do not edit by hand.\n")
	}
	b.WriteString("# One rule-set per line; multiple mirror URLs are separated by |.\n")
	for _, s := range subs {
		if !s.Enabled || subscriptionCategory(s) != category {
			continue
		}
		b.WriteString("# ")
		b.WriteString(s.Name)
		b.WriteByte('\n')
		b.WriteString(strings.Join(s.URLs, " | "))
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

const sourceMigrationTimeout = 60 * time.Second

// SaveSubscriptions validates and atomically writes both subscriptions.json and
// the runtime sources.txt. It holds the same hosts lock as a rule build so a
// daemon auto-update cannot read a source list that is being replaced.
//
// Deleting or disabling a rule set must also remove its rules from the mounted
// hosts file. Per-source caches make that possible without a download after the
// one-time legacy migration. If the old aggregate cache is still in use, this
// function performs a bounded refresh of the remaining enabled rule sets and
// retires the aggregate snapshot, so rules from a deleted rule set cannot stay
// behind. When all remaining downloads fail, the unattributed aggregate is still
// retired; the next successful update repopulates the remaining caches.
func SaveSubscriptions(dataDir string, subs []Subscription) ([]Subscription, error) {
	normalized, err := normalizeSubscriptions(subs)
	if err != nil {
		return nil, err
	}
	if normalized == nil {
		normalized = []Subscription{}
	}
	err = withFileLock(dataFile(dataDir, filepath.Join("state", "hosts.lock")), func() error {
		oldGroups, _ := readSourceGroups(dataDir)
		oldAllowGroups, _ := readAllowSourceGroups(dataDir)
		oldEnabledKeys := mergeCacheKeySets(
			sourceGroupCacheKeysForCategory(subscriptionCategoryBlock, oldGroups),
			sourceGroupCacheKeysForCategory(subscriptionCategoryAllow, oldAllowGroups),
		)
		oldSubs, oldErr := LoadSubscriptions(dataDir)
		oldAnyKeys := validSourceCacheKeys(oldSubs)
		if oldErr != nil {
			appendLog(dataDir, "hosts.log", "读取旧规则集列表失败: %v", oldErr)
			oldAnyKeys = make(map[string]struct{}, len(oldEnabledKeys))
			for k := range oldEnabledKeys {
				oldAnyKeys[k] = struct{}{}
			}
		}

		if err := writeJSONAtomic(
			subscriptionsPath(dataDir),
			subscriptionStore{Subscriptions: normalized},
			0600,
		); err != nil {
			return fmt.Errorf("写入 subscriptions.json 失败: %w", err)
		}
		if err := atomicWrite(
			dataFile(dataDir, sourcesFileName),
			renderSubscriptions(normalized),
			0600,
		); err != nil {
			return fmt.Errorf("写入 sources.txt 失败: %w", err)
		}
		if err := atomicWrite(
			dataFile(dataDir, sourcesAllowFileName),
			renderSubscriptionsForCategory(normalized, subscriptionCategoryAllow),
			0600,
		); err != nil {
			return fmt.Errorf("写入 sources-allow.txt 失败: %w", err)
		}

		newGroups := enabledSubscriptionGroupsForCategory(normalized, subscriptionCategoryBlock)
		newAllowGroups := enabledSubscriptionGroupsForCategory(normalized, subscriptionCategoryAllow)
		newEnabledKeys := mergeCacheKeySets(
			sourceGroupCacheKeysForCategory(subscriptionCategoryBlock, newGroups),
			sourceGroupCacheKeysForCategory(subscriptionCategoryAllow, newAllowGroups),
		)
		newAnyKeys := validSourceCacheKeys(normalized)
		removedAny := sourceCacheKeysRemoved(oldAnyKeys, newAnyKeys)
		removedEnabled := sourceCacheKeysRemoved(oldEnabledKeys, newEnabledKeys)
		enabledChanged := !sourceCacheKeySetsEqual(oldEnabledKeys, newEnabledKeys)

		if err := cleanupSourceCaches(dataDir, newAnyKeys); err != nil {
			// Stale cache files are not part of the active union, so this is
			// safe to defer. Never fail the save because of cleanup I/O.
			appendLog(dataDir, "hosts.log", "清理规则集缓存失败: %v", err)
		}

		cacheReady := sourceCacheReady(dataDir)
		if !cacheReady && hasLegacyRemoteCache(dataDir) && (removedAny || removedEnabled) {
			// One-time migration from the old aggregate hosts.remote cache.
			if len(newGroups) > 0 || len(newAllowGroups) > 0 {
				ctx, cancel := context.WithTimeout(context.Background(), sourceMigrationTimeout)
				refresh, refreshErr := refreshSourceCachesLocked(ctx, dataDir)
				cancel()
				if refreshErr != nil {
					appendLog(dataDir, "hosts.log", "迁移规则集缓存失败: %v", refreshErr)
				} else {
					appendLog(dataDir, "hosts.log", "迁移规则集缓存: 成功 %d/%d 个规则集", refresh.SourcesOK, refresh.SourcesTotal)
				}
			}
			if err := markSourceCacheReady(dataDir); err != nil {
				return fmt.Errorf("写入规则集缓存状态失败: %w", err)
			}
			appendLog(dataDir, "hosts.log", "已停用旧版聚合规则缓存，重新按规则集缓存重建 Hosts")
			if _, err := buildHostsLocked(dataDir, false); err != nil {
				return fmt.Errorf("重建 Hosts 失败: %w", err)
			}
			return nil
		}

		// With source caches established, any enabled-set change can be applied
		// immediately from the per-rule-set caches. Newly added rule sets simply
		// have no cache until the next update.
		if cacheReady && enabledChanged {
			if _, err := buildHostsLocked(dataDir, false); err != nil {
				return fmt.Errorf("重建 Hosts 失败: %w", err)
			}
			appendLog(dataDir, "hosts.log", "规则集启用状态变化，已从本地缓存重建 Hosts")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return normalized, nil
}

func decodeSubscriptionPayload(raw []byte) ([]Subscription, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("subscriptions JSON 为空")
	}
	if trimmed[0] == '[' {
		var subs []Subscription
		if err := json.Unmarshal(trimmed, &subs); err != nil {
			return nil, fmt.Errorf("subscriptions JSON 格式错误: %w", err)
		}
		return subs, nil
	}
	var store subscriptionStore
	if err := json.Unmarshal(trimmed, &store); err != nil {
		return nil, fmt.Errorf("subscriptions JSON 格式错误: %w", err)
	}
	return store.Subscriptions, nil
}

func cmdSubscriptions(args []string) int {
	if len(args) == 0 {
		printJSON(map[string]any{"ok": false, "error": "usage: subscriptions get | subscriptions set FILE"})
		return 1
	}
	dd := envDataDir()
	switch args[0] {
	case "get":
		subs, err := LoadSubscriptions(dd)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		printJSON(map[string]any{"ok": true, "subscriptions": subs})
		return 0
	case "set":
		if len(args) != 2 {
			printJSON(map[string]any{"ok": false, "error": "usage: subscriptions set FILE"})
			return 1
		}
		payload, err := readLimitedFile(args[1], 1<<20)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": "读取订阅文件失败: " + err.Error()})
			return 1
		}
		subs, err := decodeSubscriptionPayload(payload)
		if err != nil {
			printJSON(map[string]any{"ok": false, "error": err.Error()})
			return 1
		}
		saved, err := SaveSubscriptions(dd, subs)
		if err != nil {
			message := err.Error()
			if err == errBusy {
				message = "规则正在自动更新，请稍后重试"
			}
			printJSON(map[string]any{"ok": false, "error": message})
			return 1
		}
		printJSON(map[string]any{"ok": true, "subscriptions": saved})
		return 0
	default:
		printJSON(map[string]any{"ok": false, "error": "unknown subscriptions action " + args[0]})
		return 1
	}
}
