package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	sourceCacheDirName       = "source-cache"
	sourceCacheReadyFileName = "source-cache.ready"
)

// sourceCacheKey identifies one rule-set source by its mirror URL set. The
// order of mirrors does not matter, so reordering the mirrors keeps the cache.
// Subscription names are deliberately not part of the key: renaming a rule set
// must not make its downloaded rules disappear.
func sourceCacheKey(urls []string) string {
	seen := make(map[string]struct{}, len(urls))
	canonical := make([]string, 0, len(urls))
	for _, raw := range urls {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		canonical = append(canonical, u)
	}
	if len(canonical) == 0 {
		return ""
	}
	sort.Strings(canonical)
	return sha256Hex([]byte(strings.Join(canonical, "\n")))
}

// sourceCacheKeyForCategory keeps the legacy URL-only key for block lists and
// namespaces allow-list caches so identical mirror URLs cannot share a cache
// across the two rule categories.
func sourceCacheKeyForCategory(category string, urls []string) string {
	key := sourceCacheKey(urls)
	if key == "" {
		return ""
	}
	if canonicalSubscriptionCategory(category) == subscriptionCategoryAllow {
		return sha256Hex([]byte("allow\n" + key))
	}
	return key
}

func sourceCacheDir(dataDir string) string {
	return dataFile(dataDir, sourceCacheDirName)
}

func sourceCacheReadyPath(dataDir string) string {
	return dataFile(dataDir, filepath.Join("state", sourceCacheReadyFileName))
}

func sourceCacheReady(dataDir string) bool {
	return fileExists(sourceCacheReadyPath(dataDir))
}

func markSourceCacheReady(dataDir string) error {
	return atomicWrite(sourceCacheReadyPath(dataDir), []byte("v1\n"), 0644)
}

// validSourceCacheFileName guards the cleanup loop so it only ever removes
// cache files owned by this feature, never arbitrary files in the directory.
func validSourceCacheFileName(name string) bool {
	if !strings.HasSuffix(name, ".hosts") {
		return false
	}
	key := strings.TrimSuffix(name, ".hosts")
	if len(key) != 64 {
		return false
	}
	for _, c := range key {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func sourceCachePath(dataDir, key string) string {
	return filepath.Join(sourceCacheDir(dataDir), key+".hosts")
}

func loadSourceCacheDomains(dataDir string, urls []string) []string {
	return loadSourceCacheDomainsForCategory(dataDir, subscriptionCategoryBlock, urls)
}

func loadSourceCacheDomainsForCategory(dataDir, category string, urls []string) []string {
	key := sourceCacheKeyForCategory(category, urls)
	if key == "" {
		return nil
	}
	return loadDomainsFile(sourceCachePath(dataDir, key))
}

func writeSourceCacheDomains(dataDir string, urls []string, domains []string) error {
	return writeSourceCacheDomainsForCategory(dataDir, subscriptionCategoryBlock, urls, domains)
}

func writeSourceCacheDomainsForCategory(dataDir, category string, urls []string, domains []string) error {
	key := sourceCacheKeyForCategory(category, urls)
	if key == "" {
		return nil
	}
	if err := os.MkdirAll(sourceCacheDir(dataDir), 0755); err != nil {
		return err
	}
	set := make(map[string]struct{}, len(domains))
	for _, d := range domains {
		if d != "" {
			set[d] = struct{}{}
		}
	}
	return atomicWrite(sourceCachePath(dataDir, key), renderHostsFile(sortedSet(set)), 0644)
}

// validSourceCacheKeys returns cache keys for every subscription, including
// disabled ones. A disabled rule set keeps its cache so it can be re-enabled
// without downloading again, but it is not part of the active hosts union.
func validSourceCacheKeys(subs []Subscription) map[string]struct{} {
	keys := make(map[string]struct{}, len(subs))
	for _, s := range subs {
		if key := sourceCacheKeyForCategory(s.Category, s.URLs); key != "" {
			keys[key] = struct{}{}
		}
	}
	return keys
}

func cleanupSourceCaches(dataDir string, validKeys map[string]struct{}) error {
	dir := sourceCacheDir(dataDir)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !validSourceCacheFileName(entry.Name()) {
			continue
		}
		key := strings.TrimSuffix(entry.Name(), ".hosts")
		if _, ok := validKeys[key]; ok {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// loadRemoteFromSourceCaches builds the active remote union from the caches of
// the currently enabled source groups. The second result counts enabled groups
// whose cache is not available yet.
func loadRemoteFromSourceCaches(dataDir string, groups [][]string) ([]string, int) {
	return loadRemoteFromSourceCachesForCategory(dataDir, subscriptionCategoryBlock, groups)
}

func loadRemoteFromSourceCachesForCategory(dataDir, category string, groups [][]string) ([]string, int) {
	set := make(map[string]struct{})
	missing := 0
	for _, group := range groups {
		key := sourceCacheKeyForCategory(category, group)
		if key == "" {
			continue
		}
		path := sourceCachePath(dataDir, key)
		if !fileExists(path) {
			missing++
			continue
		}
		for _, d := range loadDomainsFile(path) {
			set[d] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil, missing
	}
	return sortedSet(set), missing
}

func sourceGroupCacheKeys(groups [][]string) map[string]struct{} {
	return sourceGroupCacheKeysForCategory(subscriptionCategoryBlock, groups)
}

func sourceGroupCacheKeysForCategory(category string, groups [][]string) map[string]struct{} {
	keys := make(map[string]struct{}, len(groups))
	for _, group := range groups {
		if key := sourceCacheKeyForCategory(category, group); key != "" {
			keys[key] = struct{}{}
		}
	}
	return keys
}

func enabledSubscriptionGroups(subs []Subscription) [][]string {
	return enabledSubscriptionGroupsForCategory(subs, subscriptionCategoryBlock)
}

func enabledSubscriptionGroupsForCategory(subs []Subscription, category string) [][]string {
	category = canonicalSubscriptionCategory(category)
	groups := make([][]string, 0, len(subs))
	for _, s := range subs {
		if !s.Enabled || subscriptionCategory(s) != category {
			continue
		}
		groups = append(groups, append([]string(nil), s.URLs...))
	}
	return groups
}

func mergeCacheKeySets(sets ...map[string]struct{}) map[string]struct{} {
	out := make(map[string]struct{})
	for _, set := range sets {
		for key := range set {
			out[key] = struct{}{}
		}
	}
	return out
}

func sourceCacheKeysRemoved(oldKeys, newKeys map[string]struct{}) bool {
	for key := range oldKeys {
		if _, ok := newKeys[key]; !ok {
			return true
		}
	}
	return false
}

func sourceCacheKeySetsEqual(a, b map[string]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if _, ok := b[key]; !ok {
			return false
		}
	}
	return true
}

// hasLegacyRemoteCache returns true when an aggregate pre-source-cache hosts
// snapshot exists and per-source caches have not been established yet.
func hasLegacyRemoteCache(dataDir string) bool {
	if sourceCacheReady(dataDir) {
		return false
	}
	return len(loadDomainsFile(dataFile(dataDir, hostsRemoteFileName))) > 0
}
