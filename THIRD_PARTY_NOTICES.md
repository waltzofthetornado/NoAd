# Third-party notices

NoAd 的原始代码、文档和项目自有视觉素材以 **MIT** 许可证发布（见 [LICENSE](LICENSE)）。
以下第三方内容仍受其各自许可证约束；完整许可证文本保存在 [`licenses/`](licenses/) 中。

## DNS 过滤核心

- **AdGuard dnsproxy** — Apache License 2.0 — https://github.com/AdguardTeam/dnsproxy
  NoAd 的 DNS 服务端、监听与请求处理使用 dnsproxy v0.87.1，依赖通过 `backend/vendor/` 分发。
  许可证全文：`licenses/LICENSE-dnsproxy.txt`。
- **AdGuard URL Filter** — GNU General Public License 3.0 only — https://github.com/AdguardTeam/urlfilter
  DNS 规则匹配使用 urlfilter v0.23.4，依赖通过 `backend/vendor/` 分发。
  许可证全文：`licenses/LICENSE-urlfilter.txt`。
- **AdBlock Pro (abp-dns)** — GNU General Public License 3.0 only — https://github.com/Ccmra404/AdBlock-Pro
  NoAd 保留其 `core/abp-dns` 的 `upstream`、`bootstrap`、`socketmark` 组件，源码位于 `backend/abp/`，用于带 `SO_MARK` 的上游传输、轮询与缓存；`rules`、`server`、`tproxy` 已不再使用。
  许可证全文：`licenses/LICENSE-AdBlock-Pro.txt`。
  因为包含 GPL-3.0-only 的 URL Filter 与 AdBlock Pro 上游组件，包含这些组件的 NoAd 分发包整体按 GPL-3.0-only 提供；NoAd 自有代码仍保留 MIT 许可。

## 规则来源

- **1Hosts (Lite)** — Mozilla Public License 2.0 — https://github.com/badmojr/1Hosts  
  项目内快照：`assets/1hosts-lite.txt`、`module/config/hosts.base`（合并后的基础规则）。
  许可证全文：`licenses/LICENSE-1Hosts.txt`。
- **AdAway default blocklist** — Creative Commons Attribution 3.0 — https://adaway.org/hosts.txt  
  项目内快照：`assets/adaway-hosts.txt`、`module/config/hosts.base`。
  许可证全文：`licenses/LICENSE-AdAway.txt`。
- **StevenBlack/hosts** — MIT — 仅作为常用规则集订阅 URL 预设引用，不随仓库分发规则内容。
- **HaGeZi DNS blocklists** — GPL-3.0 — 仅作为常用规则集订阅 URL 预设引用，不随仓库分发规则内容。

规则集订阅下载的内容由对应用户自行选择；再分发时请遵循所下载规则集自身的许可证。

## 界面图标

`app/res/drawable/` 中部分矢量图标路径参考/改编自 Google Material Icons
（Apache License 2.0）：https://fonts.google.com/icons 。
许可证全文：`licenses/LICENSE-Apache-2.0.txt`。

## Go 运行时

`module/bin/` 与发布 ZIP 中分发的后端二进制由 Go 1.27.4+ 编译，静态包含 Go 运行时与标准库。
Go 运行时与标准库版权归 The Go Authors 所有，使用 BSD-3-Clause 许可证：

- 许可证全文：`licenses/LICENSE-Go.txt`
- 专利授权：`licenses/PATENTS-Go.txt`

## Go 依赖

后端通过 `backend/vendor/` 分发依赖，主要直接依赖包括以下模块；完整版本见 `backend/go.mod`，许可证全文随各模块的 `LICENSE` 文件保留：

- `github.com/AdguardTeam/dnsproxy` v0.87.1 — Apache-2.0
- `github.com/AdguardTeam/urlfilter` v0.23.4 — GPL-3.0-only
- `github.com/miekg/dns` v1.1.73 — BSD-3-Clause
- `golang.org/x/crypto` v0.59.0、`golang.org/x/net` v0.62.0、`golang.org/x/sys` v0.50.0、`golang.org/x/sync` v0.25.0、`golang.org/x/text` v0.44.0 — BSD-3-Clause

## 应用图标

NoAd 应用启动图标及其文档预览由项目所有者提供的原图生成，随本项目以 MIT 许可证一并发布；
如果你再分发该图标，请自行确认原图的授权链。
