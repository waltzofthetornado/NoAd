package main

import (
	"fmt"
	"net"
	"strings"
)

// Trace runs only on request, outside the DNS query path. Never expose mirror URLs.
func traceLocal(dd, host string) (string, error) {
	host = normalizeHost(host)
	if !isValidDomain(host) || net.ParseIP(host) != nil {
		return "", fmt.Errorf("请输入有效域名，不含协议、路径或端口")
	}
	active, err := loadHostSet(dd)
	if err != nil {
		return "", fmt.Errorf("无法读取生效规则")
	}
	m := active.Match(host)
	verdict := "未命中"
	rule := ""
	if m.IsAllowed() {
		verdict = "放行"
		rule = m.AllowRule
	} else if m.IsBlocked() {
		verdict = "拦截"
		rule = m.BlockRule
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nDNS 规则判定：%s", host, verdict)
	if rule != "" {
		fmt.Fprintf(&b, "\n匹配域名：%s", rule)
	}
	b.WriteString("\n\n本地来源（含被覆盖规则）")
	found := false
	scan := func(label string, domains []string) {
		best := ""
		for _, d := range domains {
			if (host == d || strings.HasSuffix(host, "."+d)) && len(d) > len(best) {
				best = d
			}
		}
		if best != "" {
			found = true
			fmt.Fprintf(&b, "\n• %s · %s", label, best)
		}
	}
	scan("用户放行", loadAllowlistFile(dataFile(dd, allowlistFileName)))
	scan("自定义拦截", loadDomainsFile(dataFile(dd, customHostsFileName)))
	scan("内置拦截库", loadDomainsFile(dataFile(dd, hostsBaseFileName)))
	subs, err := LoadSubscriptions(dd)
	if err != nil {
		b.WriteString("\n订阅信息不可用")
	}
	for _, s := range subs {
		if !s.Enabled {
			continue
		}
		label := "拦截"
		if s.Category == subscriptionCategoryAllow {
			label = "放行"
		}
		scan(label+"订阅："+s.Name, loadSourceCacheDomainsForCategory(dd, s.Category, s.URLs))
	}
	if !found {
		b.WriteString("\n未定位到具体来源")
	}
	b.WriteString("\n\n仅查询本机当前规则，不代表历史请求或 CNAME 链的实际处理结果。")
	return b.String(), nil
}
func cmdTrace(args []string) int {
	if len(args) != 1 {
		printJSON(map[string]any{"ok": false, "error": "请输入域名"})
		return 1
	}
	text, err := traceLocal(envDataDir(), args[0])
	if err != nil {
		printJSON(map[string]any{"ok": false, "error": err.Error()})
		return 1
	}
	printJSON(map[string]any{"ok": true, "report": text})
	return 0
}
