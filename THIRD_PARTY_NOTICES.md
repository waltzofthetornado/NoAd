# Third-party notices

NoAd 的原始代码、文档和项目自有视觉素材以 **MIT** 许可证发布（见 [LICENSE](LICENSE)）。
以下第三方内容仍受其各自许可证约束；完整许可证文本保存在 [`licenses/`](licenses/) 中。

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

`module/bin/` 与发布 ZIP 中分发的后端二进制由 Go 1.22 编译，静态包含 Go 运行时与标准库。
Go 运行时与标准库版权归 The Go Authors 所有，使用 BSD-3-Clause 许可证：

- 许可证全文：`licenses/LICENSE-Go.txt`
- 专利授权：`licenses/PATENTS-Go.txt`

## 应用图标

NoAd 应用启动图标及其文档预览由项目所有者提供的原图生成，随本项目以 MIT 许可证一并发布；
如果你再分发该图标，请自行确认原图的授权链。
