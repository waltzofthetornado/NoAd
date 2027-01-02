## 1.6.2 · 首页与本地查源测试版

- 首页三列数字和标题居中。今日 DNS 柱状图按小时汇总查询和拦截，按小时点选查看，升级前的历史不补算。
- 规则缓存为判定复用比例，响应缓存为上游缓存命中比例（含返回过期记录并后台刷新）；仅统计今日新版本采样。后端内存读取守护进程 RSS。
- 首页或日志页可查询本地 DNS 规则的匹配域名和来源；不进行联网探测，不反推历史查询、发起应用或 CNAME 路径。需配套后端。

# NoAd · 1.6.1 本地测试版

## NoAd 1.6.1 · 更新中心测试版

首页状态卡可查看模块与应用版本。点击版本行或「更多 → 更新中心」检查 GitHub 最新发布。首页提醒来自上次手动检查，不会定时联网。

- 模块：校验 SHA-256 后保存到 Download/NoAd，需在模块管理器手动刷入并重启。
- 应用：校验摘要、包名、版本和签名后交给 Android 系统安装器，需用户确认。无需单独更新模块。
- 未提供新版安装包时不显示下载按钮。升级前请备份，旧签名迁移仍遵循 1.6.0 规则。

下方为 1.6.0 正式版及回退链接。

# NoAd · 1.6.0

[下载正式模块包](https://github.com/waltzofthetornado/NoAd/releases/download/v1.6.0/NoAd-v1.6.0.zip) · [更新日志](CHANGELOG.md) · [故障排查](docs/TROUBLESHOOTING.md)

NoAd 是一个 Magisk / KernelSU 模块，在系统层提供 Hosts 规则、DNS 过滤、应用排除、规则订阅、广告缓存清理和运行状态诊断。它不安装 CA，不进行 HTTPS 解密；Private DNS、应用内 DoH 和部分 VPN 流量可能绕过端口 53 过滤。

## v1.6.0 重点

- 三架构后端：`arm64-v8a`、`armeabi-v7a`、`x86_64`。
- DNS 规则判定缓存与并发相同请求合并。
- 规则异常骤减保护，更新失败保留上一份有效规则。
- 守护进程异常重启退避、配置写入锁和日志大小限制。
- 设置应用提供首页统计、分项异常诊断、运行状态和脱敏报告导出。
- 保留 FinaSU / KernelSU 兼容的 Hosts 挂载保护。

## 安装

1. 备份 NoAd 配置和设置应用中的 AI API Key。
2. 从 Releases 下载 `NoAd-v1.6.0.zip`。
3. 在 FinaSU、KernelSU 或 Magisk 中覆盖安装。
4. 完整重启设备。
5. 打开 NoAd，检查“运行状态与诊断”，然后手动更新一次 Hosts 规则。

配置保存在 `/data/adb/noad`。应用迁移可能清除应用私有设置，但不会删除模块规则和配置。详细排查见 [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md)，架构见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)，开发说明见 [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)。

## 隐私与安全

- DNS 规则、Hosts 和统计默认在本机处理。
- API Key 仅用于用户主动配置的 AI 请求，不写入模块日志。
- 诊断报告不包含 API Key、完整 DNS 日志或订阅认证参数。
- 规则更新失败不会清空现有保护规则。

## 许可证

NoAd 使用 MIT 许可证；第三方规则、DNS 和过滤组件的许可证见 `licenses/` 与 `THIRD_PARTY_NOTICES.md`。
