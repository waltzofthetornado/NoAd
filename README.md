# NoAd · 1.5.5

[下载正式模块包](https://github.com/waltzofthetornado/NoAd/releases/download/v1.5.5/NoAd-v1.5.5.zip) · [更新日志](CHANGELOG.md)

## NoAd v1.5.5 · 原包名重签版

**刷入前请备份。** 名称恢复为 `NoAd`，包名恢复为 `com.noad.app`，正式版 1.5.5（155）使用新签名。原 v1.5.5 用户需手动重新下载同版本 ZIP；应用内不一定提示更新。

**迁移会清除被卸载 App 的私有设置、API Key 和本地日志。** 请事先保存必要信息。模块配置及规则目录 `/data/adb/noad` 不会因应用卸载被清除。刷入 `NoAd-v1.5.5.zip` 并完整重启后，等待系统启动完成，再打开 NoAd 并按需重新授权 Root 和通知权限。

- 先尝试正常安装；若系统明确报告签名冲突，仅对已核验的 1.5.1 旧版普通应用自动卸载重装。新版安装验证成功后清理已知预览版。多用户签名冲突、系统应用或未知旧版需手动处理，日志见 `/data/adb/noad/log/apk-install.log`。失败时尝试回装旧 APK，不能恢复私有数据。
- 保留 1.5.5 三架构后端、DNS 规则判定缓存、首页统计、异常诊断与日志搜索改进。已通过安装流程模拟和签名检查，新签名迁移尚未经真机验证。
- 新证书 SHA-256：`c07664f20f16a7d468de94180f6435edc5b78501ba74b672ce7cda10ffdf530b`。

### 安装兼容性
- 安装时验证文件，延迟到重启再初始化，不直接写入正在运行的规则库。
- 设置应用改为普通 APK，取消 priv-app 文件挂载。按 APK 自身版本判断更新，安装失败可以手动安装 app/NoAd.apk。
- 启动时检查并原子恢复 hosts.clean，拒绝在运行数据源被挂载覆盖时重建规则。切换前检查现有挂载来源。
- 不直接编辑管理器维护的 modules_update 或正式目录；不能保证修复管理器自身更新失败。建议先导出配置，完成上一次更新的重启后再安装，安装后再次重启。

以下为 1.5.1 基线文档；安装方式和版本以本页顶部为准。

![NoAd 应用图标](docs/icon.png)

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Android 8.0+](https://img.shields.io/badge/Android-8.0%2B-3DDC84?logo=android&logoColor=white)](https://github.com/waltzofthetornado/NoAd)
[![Magisk / KernelSU](https://img.shields.io/badge/Magisk-KernelSU-00A98F)](https://github.com/waltzofthetornado/NoAd)

**NoAd** 是一个 Magisk / KernelSU 模块：在系统层组合 **Hosts 规则、DNS 过滤**，可按应用排除，并每 24 小时清理一次应用缓存里的广告 SDK 数据。DNS 过滤使用 AdGuard 的 **dnsproxy + URL Filter** 核心，并复用带 fwmark 的上游客户端，支持在 App 中配置上游 DNS。刷入时和开机后，模块会自动安装/更新名为 **NoAd** 的 HyperOS Miuix 风格设置应用（支持莫奈/壁纸动态取色与预设配色），无需手动安装；重启后它也会作为系统应用出现。

> 版本 1.5.1 · Android 8.0+ (API 26) · Magisk / KernelSU · `arm64-v8a` / `armeabi-v7a` / `x86_64`

---

## 功能一览

| 功能 | 说明 |
| --- | --- |
| Hosts 规则 | 内置 **204,528** 条广告/追踪域名（1Hosts Lite + AdAway 快照），以系统级 bind mount 覆盖 `/system/etc/hosts`，可随时开关。 |
| 规则集订阅 | 在 App 内添加、编辑、启停外部规则集，分为**拦截规则**与**放行规则**两类，可在订阅页分别导入；每个规则集支持多个 HTTP/HTTPS 镜像地址。订阅页不显示推荐列表；推荐规则集（AdAway、1Hosts Lite、StevenBlack Unified、HaGeZi Light / Normal / Pro，以及 HaGeZi Allowlist Referral / URL Shortener）位于**导入规则集页面**底部的“推荐规则集”折叠菜单，点击“使用”填充表单后保存。每个规则集独立缓存，删除或停用后会立即重建生效规则。保存后按类别生成 `sources.txt` / `sources-allow.txt`，并可在订阅页立即更新规则。首次升级时从已有 `sources.txt` 自动迁移（旧订阅默认归为拦截规则）。 |
| 远程规则更新 | 按规则集从 `sources.txt`（拦截）与 `sources-allow.txt`（放行）下载并更新各自的缓存；同一规则集内按顺序尝试镜像，远程失败时保留该规则集自己的旧缓存。活跃 Hosts 只合并当前启用拦截规则集的缓存，并从活跃 Hosts 中按后缀剔除放行规则命中的域名；放行规则同时写入供 DNS 判断使用的放行列表。默认每周自动更新一次，也可在 App 内立即更新。 |
| DNS 过滤 | iptables 将本机 UDP/TCP 53 重定向到 `127.0.0.1:5353`；由 **AdGuard dnsproxy**（DNS 服务端与请求处理）+ **URL Filter**（规则匹配）核心完成过滤，上游传输复用带 fwmark 的 AdBlock Pro upstream 客户端。命中规则时 A/AAAA 返回 `0.0.0.0`/`::`，其他类型返回空的 NOERROR；支持白名单、自定义上游、缓存、IPv4/IPv6 与 CNAME 链拦截。 |
| DNS 上游设置 | 在 App 的“规则 → DNS 上游”中管理最多 8 个普通 DNS 服务器（IPv4/IPv6，可带端口），支持测试与恢复推荐值；保存后守护进程热重载并重新自检。不支持 DoH / DoT / 域名地址。 |
| VPN / 加速器兼容 | 仅在存在实际 UP 的 VPN 接口，并且系统连通性明确报告活动 VPN 网络时完整暂停 NoAd（Hosts 切到干净文件、关闭本地 DNS 并撤销重定向），退出 VPN 后自动恢复；普通移动/Wi-Fi 接口（`ccmni*`、`pdp*`、`clat*`、`v4-*` 等）、`tunl0`/`ip_vti0` 回退隧道、裸 `tun`、仅安装 VPN 应用、`vpn_management` 预配置项、`VpnTransportInfo` 或未连接的 `VpnService` 服务记录不会触发暂停。默认开启。 |
| 排除应用 | 在“规则 → 排除应用”中选择要放行的应用；启用排除时全局 Hosts 暂停，DNS 过滤对其他应用继续生效，被排除应用的 UID 绕过 DNS 重定向。若 UID 无法解析或系统不支持 owner match，则暂停透明过滤以避免断网。 |
| 广告缓存清理 | 每 24 小时扫描 `/data/user`、`/data/user_de`、`/data/media/*/Android/data` 中的 App `cache` 目录，只删除名称符合广告 SDK 特征的子目录/文件，不碰应用数据、数据库与普通缓存。 |
| 定时可靠性 | 上次清理时间写入 `state/cleanup.json`；即使频繁重启，也不会出现“每次开机都清一次”，离线或错过后会在下一次守护进程检查时补做。 |
| 故障安全 | 应用重定向前后用带 fwmark 的 DNS 请求自检；重定向后再用保留测试规则 `noad-selftest.invalid` 验证本地 DNS 链路。自检失败（离线、路由策略不兼容、防火墙链被清除等）会主动撤掉重定向；守护进程每 30 秒重试，并每 60 秒做一次运行期巡检。后台守护进程使用单实例锁，重复启动的实例会直接退出，不会争抢 `5353` 本地端口或清理当前实例已生效的重定向。 |
| 设置 App | HyperOS Miuix 风格自绘界面：浮动胶囊底栏、圆角卡片、Material 开关/对话框/操作表，以及 `防护 / 规则 / 日志 / 更多` 底部导航；支持浅色/深色模式。默认自动取色：Android 12+ 使用系统莫奈色，旧版本从壁纸提取主色；也可在“更多 → 外观”选择六种固定配色。支持 Hosts 规则编辑、拦截/放行分类规则集订阅、域名 AI 解析与模型 API、排除应用、DNS 上游、备份与恢复、通知栏统计与运行日志。权限：`INTERNET`、`QUERY_ALL_PACKAGES`，以及通知栏统计可选的 `POST_NOTIFICATIONS`、`FOREGROUND_SERVICE`、`FOREGROUND_SERVICE_SPECIAL_USE`、`RECEIVE_BOOT_COMPLETED`；所有系统操作通过 `su` 调用固定控制脚本。 |
| 运行日志 | 日志在底栏拥有独立入口（`日志`），进入后保留**规则**（`rule-matches.log`，逐条记录 DNS 规则命中与未命中）、**清理**（`clean.log`）与**应用**（App 日志与模块日志汇总）三个标签页。日志中的域名会高亮并可点击，点击后自动填入顶部共用域名输入框，供“AI 解析域名”或“放行规则”“拦截规则”直接使用；该输入框与操作栏在三个日志标签页均显示，可直接添加白名单或 `0.0.0.0` 自定义 Hosts 规则。应用页汇总守护进程/启动、Hosts 规则、挂载、APK 安装、初始化等模块日志及 App 日志。规则/清理页最多 2000 行，应用页 App 日志最多 1000 行、每类模块日志最多 400 行；支持关键字搜索、清除、刷新与复制当前筛选结果。命中日志单文件达到 2 MiB 后自动轮换为 `.old`；日志会包含访问的域名，请勿随意公开分享。后端日志时间跟随 Android 系统时区显示（取不到系统时区时回退为北京时间）。 |
| 域名 AI 解析 | 在 `规则` 页的“域名 AI 解析”进入独立页面，输入域名或完整 URL，由用户配置的 OpenAI Chat Completions 兼容 API 分析广告/追踪风险；支持填写并保存 API 地址、模型名称与 API Key。解析结果仅供参考，可手动加入拦截或放行规则，**不会自动修改规则**。API Key 仅保存在 App 私有 SharedPreferences；只有点击解析时才会把域名与提示内容发送到该 API。 |
| 通知栏常驻统计 | 默认关闭；在“更多 → 通知栏统计”中授权通知权限后可开启，前台服务以低优先级通知常驻显示今日/累计 DNS 拦截、Hosts 域名数与当前防护状态；仅在屏幕点亮时每 15 秒刷新，屏幕关闭暂停刷新，关闭开关立即移除通知。 |
| 备份与恢复 | 在“更多 → 数据”中通过系统文件选择器导出/导入未加密 JSON，无需存储权限；包含设置、自定义规则、规则集订阅与排除应用，导入前显示摘要并明确确认覆盖，写入或重建 Hosts 失败时回滚；不包含 AI 配置/API Key、日志、统计、缓存和二进制文件。 |
| App 内更新 | 在 App 的“关于”中检查 GitHub Releases 最新版本：优先读取发布资产 `update.json`（不调用会限流的 GitHub API），缺失时回退到 `/releases/latest` 重定向；发现新版本时显示当前版本、最新版本、更新包和可滚动的更新说明。点击“下载更新包”校验 SHA-256 后保存到 `/sdcard/Download/NoAd/NoAd-<tag>.zip`；**不会自动安装**，请在 Magisk / KernelSU 中手动刷入并重启。 |
| 自动安装设置 | 安装脚本与开机服务调用 `scripts/install-apk.sh`，通过 Android 包管理器 `pm install -r` 自动安装/更新内置 APK；已安装版本的 `versionCode` 不低于模块版本时跳过。日志写入 `/data/adb/noad/log/apk-install.log`，失败时由开机服务重试。 |

---

## 安装

1. 下载发布包 `NoAd-v1.5.5.zip`（本仓库 Releases，或自行执行构建脚本生成）。
2. 在 **Magisk / KernelSU 管理器 → 模块 → 从本地安装**，选择该 zip。
3. 安装完成后 **重启设备**。刷入脚本会尝试通过 `pm install -r` 立即安装/更新内置 NoAd 设置应用；若刷入环境无法使用 `pm`，开机的 `service.sh` 会自动重试，日志在 `/data/adb/noad/log/apk-install.log`。
4. 桌面会出现 **NoAd** 图标；第一次打开需要在 root 管理器弹窗中授予 Root 权限。
5. 打开后查看顶部状态卡片，确认“保护已开启”。如果 DNS 自检因开机时网络尚未就绪而暂未通过，等网络连接后数秒到 30 秒会自动恢复；也可点击右上角刷新。

> 模块不修改真实 `/system` 分区；移除模块并重启即可恢复原状。
>
> KernelSU 解压模块文件时会统一使用 `0644` 权限，模块的安装脚本会先设置后端执行权限再检查。内置 APK 会由自动安装脚本通过包管理器安装；若要让 `system/priv-app/NoAd/NoAd.apk` 以系统应用形式直接挂载，可安装提供 system 挂载的 metamodule（如 meta-overlayfs）。自动安装失败时，开机服务会再次尝试。

### 更新与卸载

- **更新**：在 Magisk / KernelSU 中直接刷入新版本 zip，重启即可。刷入脚本和开机服务会自动安装/更新内置 APK（`pm install -r`，已是最新版本时跳过；安装日志见 `/data/adb/noad/log/apk-install.log`）。`/data/adb/noad/` 下的配置、规则、缓存清理记录、日志会保留；新版本的内置基础规则会在升级时合并（`custom-hosts.txt` 等用户规则不会被覆盖）。升级到 v1.4.0 时，内置的国内常用非广告域名放行清单会一次性合并到 `allowlist.txt`，已存在的条目不会重复，之后可以在 App“规则 → Hosts 规则管理”中编辑。旧版本基于证书的 HTTPS 解密功能、之后的 HTTPS SNI 过滤和 HTTP 域名过滤均已移除：升级会清理旧 CA 私钥、系统挂载、用户证书库中的 NoAd 中间 CA、旧 `mitm` 状态、`url-rules.txt` 与 `https-bypass.txt`；当前版本不再生成或信任 NoAd CA，也不再监听 `18443`/`18080`。升级到 v1.0.18 时，旧订阅默认按“拦截规则”处理；如需放行规则，请新建“放行规则”分类并点击更新。更新后请务必重启：旧版本的守护进程不会在安装过程中自动停止，未重启时可能继续占用 `5353` 端口。
- **App 内更新**：打开 NoAd → “关于” → “检查更新”。发现新版本后会弹出更新窗口，显示当前版本、最新版本、更新包和可滚动的更新说明；点击“下载更新包”后校验并下载完整模块 ZIP，保存到 `/sdcard/Download/NoAd/NoAd-<tag>.zip`。**App 不会自动安装更新包**，请手动在 Magisk / KernelSU 中刷入该 ZIP 并重启。版本信息优先来自发布资产 `update.json`，不调用 GitHub API；若旧版本发布没有 `update.json`，会回退到 `/releases/latest` 重定向并按下发版本名推导资产地址。需要仓库可公开访问 GitHub Releases。
- **卸载**：在 Magisk / KernelSU 中移除 NoAd 模块并重启。`uninstall.sh` 会写入卸载标记，先停止服务循环，再等待守护进程退出（超时强制结束），随后清除防火墙链与 `5353` 监听、卸载 hosts，并验证清理结果；确认释放 DNS 与挂载后才删除 `/data/adb/noad`（配置、规则、日志与缓存清理记录），清理失败时保留数据供重试。系统应用会在重启后消失。
- 如果只想临时停用，关闭 App 顶部的总开关，或在 Magisk / KernelSU 中禁用模块后重启；禁用模块不会删除数据。

---

## 工作方式

```text
                      ┌──────────────────────────────┐
                      │  NoAd App (system/priv-app)   │
                      │  su → noad-ctl.sh (JSON)      │
                      └──────────────┬───────────────┘
                                     │ 配置、规则、清理、状态
┌────────────────────────────────────▼──────────────────────────────────┐
│ /data/adb/noad/bin/noad daemon (root, service.sh 守护)                │
│                                                                       │
│  iptables nat: NOAD_OUT                                               │
│  └─ DNS  UDP/TCP 53 → :5353                                           │
│                                                                       │
│  AdGuard DNS 核心 :5353 ──URL 规则 / 上游缓存──▶ 223.5.5.5 ...        │
│  Hosts（/system/etc/hosts bind mount）                                │
│                                                                       │
│  定时器：Hosts 自动更新、24h 广告缓存清理                              │
└───────────────────────────────────────────────────────────────────────┘
```

- 只有标记为 `0x04000000` 的 NoAd 自身出站 DNS 套接字绕过重定向；这是高位的非网络选择 fwmark，不改变 Android 的默认网络选择。重定向前后与运行期都有自检，见上文。
- DNS 只监听 `127.0.0.1`/`::1`，不向局域网暴露；IPv6 监听不可用时不会安装 IPv6 DNS 重定向，IPv4 过滤继续工作。
- 启用 VPN / 加速器兼容时，守护进程只在系统存在真实 UP 的 VPN 接口时才视为活动，并且会排除 `tunl0`、`ip_vti0`、`ip6_vti0` 等内核回退隧道、裸 `tun` 以及 `ccmni*`、`pdp*`、`clat*`、`v4-*`、`v6-*`、`rmnet*`、`wlan*` 等普通数据接口；`dumpsys connectivity` 必须给出明确的 VPN 包名或 `Transports: ... VPN` 证据，`vpn_management` 预配置项、`VpnTransportInfo`、仅安装的 VPN 应用、已创建但未连接的 `VpnService` 服务记录以及单独的接口名都只作元数据，不触发暂停。检测到正在运行的 VPN/加速器时完整暂停 NoAd：Hosts 切到干净文件、关闭本地 DNS 并撤销重定向，退出 VPN 后自动恢复，避免无 VPN 时误显示“已避让”。这样可避免 VPN 接管 DNS 时 NoAd 仍重定向端口 53 或继续注入 Hosts 导致的连接冲突。
- 在“规则 → 排除应用”中选择的应用，会解析为各用户下的 UID，并在 DNS 重定向链顶部插入 `-m owner --uid-owner <uid>` 的 `RETURN` 规则；排除生效时全局 Hosts 暂停，DNS 过滤对其他应用继续生效，而被排除应用同时绕过 Hosts 与 DNS。包名到 UID 的解析会尝试 `/data/system/packages.list`、运行进程和应用数据目录；若排除项无法解析到 UID，或系统不支持 owner match，则暂停透明过滤以避免排除应用断网。

### 启动阶段

| 阶段 | 文件 | 动作 |
| --- | --- | --- |
| Magisk 安装 | `customize.sh` → `scripts/init-data.sh` → `scripts/install-apk.sh` | 复制后端，初始化默认配置/规则，合并内置国内放行清单，构建初始 hosts，清理旧版本证书，并尝试通过 `pm install -r` 安装/更新内置设置应用。 |
| post-fs-data | `post-fs-data.sh` → `scripts/init-data.sh` → `scripts/mounts.sh boot` | 初始化尚未完成的数据；bind mount hosts，保证 zygote 启动前生效。首次从旧版本升级时会移除旧 CA 信任与私钥。 |
| late_start service | `service.sh` → `scripts/init-data.sh` → `scripts/install-apk.sh` → `noad daemon` | 启动后台服务；每次异常退出最多等待 3 秒后重启，并先清理遗留防火墙链；同时重试安装/更新内置设置应用。 |
| 守护进程运行期 | `noad daemon` | 应用 iptables 链、监听配置/规则变化、自检、自动更新、24h 清理、将 hosts 同步到 zygote 命名空间。 |

### Hosts 过滤

- 活动规则位于 `/data/adb/noad/hosts`，由 `noad hosts build` 合并 **基础规则 + 当前启用拦截规则集的缓存 + 自定义规则**，再按后缀剔除 **白名单与放行规则集** 后去重生成。每个规则集在 `source-cache/` 中有独立缓存（拦截与放行分别命名空间）；删除或停用一个规则集后，会立即用剩余规则集缓存重建 Hosts，同时更新放行列表。
- 通过 bind mount 生效，不修改系统分区；关闭 Hosts 时挂载干净的最小 hosts（`127.0.0.1 localhost` / `::1 localhost`）。
- 由于活动 `hosts` 同时是 bind mount 的源文件，Linux 不允许用 `rename` 原子覆盖（会返回 `EBUSY`）。后端会先尝试原子替换，遇到 `EBUSY` 时保留 inode 原地覆写，使已挂载到 `/system/etc/hosts` 的视图立即看到新规则。
- 采用 `0.0.0.0 domain` 与 `127.0.0.1 localhost` 格式，兼容 Android 解析器以及沿用 hosts 的应用。
- Hosts 文件是“域名级”规则；子域名不会自动跟随，但 DNS 过滤使用**后缀匹配**，会拦截子域名。

### DNS 过滤

- NoAd 的 DNS 过滤使用 **AdGuard dnsproxy**（DNS 服务端、监听与请求处理，Apache-2.0）和 **AdGuard URL Filter**（规则匹配，GPL-3.0-only），源码由 `backend/vendor/` 提供；上游传输仍复用 **AdBlock Pro 的 upstream 客户端**（`backend/abp/upstream/`），以保留 NoAd 的 `SO_MARK`、并发/轮询与响应缓存。NoAd 把当前启用的域名转换为 URL Filter 的 `||domain^` 规则，把白名单/放行规则转换为 `@@||domain^` 规则，保持后缀匹配与白名单优先。
- 命中规则时按原 IP 拦截模式回答：A 返回 `0.0.0.0`，AAAA 返回 `::`；HTTPS/SVCB（类型 65/64）等类型返回空的 NOERROR，避免返回上游的 HTTPS/ECH 参数。未命中则通过带 fwmark 的上游客户端转发，支持多上游轮询与响应缓存；`noad-selftest.invalid` 由内置自检规则直接拦截，不计入用户统计和命中日志。
- 默认上游：`223.5.5.5`、`119.29.29.29`、`1.1.1.1`、`8.8.8.8`；可在 App 的“规则 → DNS 上游”中修改（最多 8 个）。上游套接字带有 NoAd fwmark，避免被自己的端口 53 重定向捕获；上游配置保存后守护进程会热重载并重新自检，不可达时安全暂停 DNS 重定向。
- 该功能在端口 53 上接管系统解析器以及自行发送 DNS 的应用；使用 **Private DNS (DoT)** 或应用内 **DoH** 的解析不会被端口 53 重定向捕获。启用 VPN / 加速器兼容时，检测到 VPN 运行会完整暂停 NoAd；排除应用生效时，被排除 UID 同时绕过全局 Hosts 与 DNS。

### 广告缓存清理

- 默认每 **24 小时**清理一次；`cleanup_interval_hours` 默认 24。
- 扫描路径：
  - `/data/user/<user>/<pkg>/cache`
  - `/data/user_de/<user>/<pkg>/cache`
  - `/data/media/<user>/Android/data/<pkg>/cache`
- 只在上述 cache 目录中向下最多 6 层查找名称符合广告 SDK 特征的目录/文件；命中目录时清空其内容并保留目录本身（避免应用因缓存目录消失而异常），命中文件则删除。
- 名称识别既做分隔符/驼峰分词（`ad`、`ads`、`advert`、`admob`、`adcache`、`adsdk` 等），也匹配已知 SDK 特征子串（`applovin`、`unityads`、`vungle`、`chartboost`、`mopub`、`inmobi`、`adcolony`、`ironsource`、`supersonic`、`tapjoy`、`mintegral`、`fyber`、`startapp`、`pangle`、`bytedance` 等）。因此不会误删 `downloads`、`shadow`、`header` 等普通词。
- 内置跳过 `android`、SystemUI、电话、设置、蓝牙、NFC、权限控制器、providers、`com.noad.app` 等关键包；可在 `cleanup-skip.txt` 增加包名匹配（支持 `*`）。
- 只删除缓存，不删除应用数据库、shared_prefs 或 `/data/data` 下的业务文件；广告 SDK 把数据存在 `files/`/`databases/` 的情况不在此功能范围内。

---

## App 使用

- **顶部应用栏**：显示 NoAd 与刷新按钮；刷新会重新读取后台状态。
- **底部导航**：分为 `防护`、`规则`、`日志`、`更多` 四个一级入口。`日志` 是独立页面并保留同样的底栏；在日志页切换到其他入口会回到主界面。主界面会保留各页滚动位置，再次点击当前页会回到顶部，返回键会先回到 `防护` 页。
- **保护状态卡**：总开关、Hosts/规则数量、当前启用的防护项和运行状态。
- **防护**：
  - 顶部显示保护状态卡与运行警告。
  - `Hosts 规则`：开关；规则管理、订阅和立即更新移到 `规则` 页。
  - `DNS 过滤`：开关；运行中显示“AdGuard 核心”，排除应用移到 `规则` 页。
  - `VPN / 加速器兼容`：开关；仅在存在实际 UP 的 VPN 接口时完整暂停 NoAd（Hosts 干净 + DNS 与重定向关闭），退出后自动恢复；普通数据接口、内核回退隧道、裸 `tun`、预配置项和未连接服务不会触发暂停；无 VPN 时显示“未检测到 VPN / 加速器”。
  - `广告缓存清理`：开关与 `立即清理广告缓存`。
  - 总开关关闭后，系统 hosts 切回干净版本，iptables 重定向全部撤销，定时清理暂停；配置会保留。
- **规则**：
  - `Hosts 规则管理`：编辑自定义 Hosts 与域名白名单；从 v1.4.0 升级时，内置 `allowlist-cn.txt` 中尚未存在的国内常用非广告域名会一次性合并进来，之后可以自行增删。
  - `规则集订阅`：管理拦截/放行规则集与镜像；订阅页按“拦截规则 / 放行规则”分组，并分别提供导入入口和“立即更新全部规则”。推荐规则集不再显示在订阅页，而是在“导入”页底部的折叠菜单中。
   - `立即更新 Hosts 规则`：从 `sources.txt` 下载并合并规则。
   - `排除应用`：选择要放行的应用；启用后全局 Hosts 暂停、DNS 过滤对其他应用继续，所选应用绕过。
   - `DNS 上游`：编辑最多 8 个普通 DNS 地址（IPv4/IPv6，可带端口），可测试、恢复推荐值并保存。
  - `域名 AI 解析`：进入独立页面，配置 AI 模型 API 并解析域名；解析结果可手动加入拦截或放行规则。
- **日志**：
  - 独立底部入口，进入后仅保留“规则”“清理”“应用”三个标签页。
  - 规则页显示规则命中/未命中明细；日志中识别到的域名会高亮，点击后填入顶部共用域名输入框，可直接快捷添加放行规则（白名单）、拦截规则（自定义 Hosts），或点击“AI 解析域名”打开 AI 解析页。
  - 应用页汇总 App 日志及守护进程/启动、Hosts 规则、挂载、APK 安装、初始化等模块日志。
  - 规则与清理页最多显示 2000 行；应用页 App 日志最多 1000 行、每类模块日志最多 400 行。搜索框会实时筛选当前日志并显示匹配行数，点击“清除”可恢复完整内容；点击右上角“刷新”重新读取，卡片右上角“复制”可复制当前筛选结果。
- **更多**：
   - `今日统计`：DNS 查询、DNS 拦截与累计清理释放的缓存。
   - `通知栏统计`：授权通知权限后直接开关；通知栏常驻显示今日/累计 DNS 拦截、Hosts 域名数与防护状态。
   - `外观`：选择主题取色方式（自动、壁纸取色、六种固定配色）；切换后当前页面立即重建并应用。
   - `数据 → 备份与恢复`：通过系统文件选择器导出或导入配置、规则、订阅与排除应用；导入前先预览并确认。
   - **关于**：显示模块版本；`检查更新` 优先读取发布资产 `update.json`（无该资产时回退到 `/releases/latest` 重定向，不调用 GitHub API）。发现新版本后显示当前版本、最新版本、更新包和可滚动的更新说明；点击“下载更新包”只会保存更新包到 `Download/NoAd`，不会自动安装。
- 从规则相关页面返回后会自动刷新状态。
- 支持深色模式（跟随系统）；默认自动取色，Android 12+ 使用系统莫奈色，旧版本从壁纸取色；在“更多 → 外观”可改用六种固定预设配色。

### 域名 AI 解析

- 从 `规则` 页点击“域名 AI 解析”，或在日志页点击日志中的域名（自动填入顶部输入框）后点击“AI 解析域名”进入。
- 支持填写并保存：
  - **API 地址**：必须是 HTTPS，填写完整的 `/chat/completions` 地址（兼容 OpenAI Chat Completions，例如 OpenAI、DeepSeek 等）；
  - **模型名称**：例如 `gpt-4o-mini`、`deepseek-chat`；
  - **API Key**：以 `Authorization: Bearer` 发送，不需要认证的接口可以留空。
- 页面会把域名提交给该 API，并请求返回 `suggestion`（block/allow/unknown）、`confidence`、`category` 与 `reason` 的 JSON；解析结果只作为建议，**不会自动修改规则**。
- 结果卡片提供“加入拦截规则”和“加入放行规则”按钮；添加前仍会执行与日志页快捷添加相同的重复/白名单覆盖检查。
- **隐私**：API Key 仅保存在 App 私有 SharedPreferences（应用数据目录内，不写入 `/data/adb/noad` 和日志）；只有用户点击解析时才把域名与提示内容发送到用户配置的 API。API 服务商的数据处理和计费由用户与其约定，请勿向不可信的服务提交敏感域名。
- 仅支持 `https://` API；HTTP 明文地址会被拒绝，以避免 API Key 明文传输。

### 外观与取色

- “更多 → 外观”提供 8 种选择：**自动取色**（Android 12+ 使用系统莫奈色，旧版本回退为壁纸取色）、**壁纸取色**，以及 HyperOS 蓝、薄荷、紫、橙、粉、石墨灰六种固定配色。
- 壁纸取色在 Android 8.1+ 使用系统的 `WallpaperColors`，Android 8.0 退化为壁纸采样；取色仅使用已公开的系统/壁纸颜色接口，不申请额外权限，取不到颜色时回退到内置预设。
- 应用采用 HyperOS Miuix 风格：浮动胶囊底栏、24dp 圆角卡片、胶囊按钮/操作表、主题驱动的 Material 开关与对话框；浅色/深色跟随系统。
- 切换取色方式后当前页面会立即重建以应用新配色，页面临时状态（例如当前标签或滚动位置）会重置。

### DNS 上游

- 在“规则 → DNS 上游”中维护 1–8 个普通 DNS 服务器地址：IPv4 或 IPv6 字面量，可选 `:端口`，默认 `223.5.5.5`、`119.29.29.29`、`1.1.1.1`、`8.8.8.8`。
- 可点击“测试”逐个探测上游连通性，也可“恢复推荐值”。保存后守护进程会热重载并重新构建 DNS 核心、重新自检。
- 不支持域名形式的服务器地址、DoH/DoT、代理 URL 或非标准上游协议；这些功能请使用系统 Private DNS 或应用内 DoH。

### 通知栏常驻统计

- 默认关闭。在“更多 → 通知栏统计”中必须先授予通知权限，再打开开关；如果系统应用级通知被关闭，App 会引导到系统通知设置。
- 开启后运行前台服务，并以低优先级常驻通知（通知 ID `1301`，通知渠道 `noad_statistics`）显示当前防护状态、今日与累计 DNS 拦截数以及 Hosts 域名数量。
- 仅在屏幕点亮时约每 15 秒刷新；屏幕关闭时暂停刷新，读取失败时按 30 秒至 5 分钟的退避重试。关闭开关会立即停止服务并移除通知；开机或应用更新后，仅在仍开启且仍有权限时自动恢复。
- 通知只读取 App 当前状态快照，不增加 root 接口，也不记录逐域名的流量或拦截统计。

### 备份与恢复

- 在“更多 → 数据 → 备份与恢复”中通过系统文件选择器完成操作：
  - **备份**：将 `config.conf` 中受支持的配置、自定义 Hosts、域名白名单、规则集订阅和排除应用列表导出为未加密的 UTF-8 JSON（上限 16 MiB）。
  - **恢复**：先校验备份并显示配置摘要，确认后覆盖当前配置、规则、订阅与排除应用，再重建 Hosts 并通知守护进程热重载。
- 导入会严格校验 JSON 格式、字段、域名、规则集订阅和排除应用包名；写入后若 Hosts 重建失败会回滚到导入前状态。若回滚本身失败，会保留详细错误信息并提示手动修复。
- 备份不包含 App 私有数据：AI API 地址/模型/API Key、通知开关、应用日志、统计与清理记录、缓存、系统 Hosts 挂载产物和后端二进制。

### 规则编辑器语法

Hosts 规则管理页是唯一规则编辑入口（从底部 `规则` 页进入）：

| 文件 | 格式 | 示例 |
| --- | --- | --- |
| 自定义 Hosts | hosts 行、裸域名或 ABP `\|\|domain^` | `0.0.0.0 ads.example.com`、`ads.example.com` |
| 域名白名单 | 每行一个域名，支持 `*.`、`@@\|\|domain^` | `example.com`（同时放行所有子域名） |

- 以 `#` 或 `!` 开头的行是注释；`rules install` 会校验每一行并返回中文行号错误，不会默默保存半份规则。
- 白名单优先于所有拦截规则，作用于 Hosts 与 DNS 过滤。
- 当前版本不提供 HTTPS 过滤、URL 路径规则、解密绕过或基于响应内容的过滤。

---

## 文件与配置

### 运行时目录 `/data/adb/noad/`

| 路径 | 说明 |
| --- | --- |
| `config.conf` | 主配置（0600）。App 会写其中一部分键。 |
| `hosts` / `hosts.base` / `hosts.remote` | 活动规则、内置基础规则（来自 `module/config/hosts.base`）、当前启用规则集的合并快照。 |
| `source-cache/` | 每个规则集独立缓存（以镜像 URL 集合的 SHA-256 命名）；停用规则集保留缓存但不参与活动 Hosts。 |
| `state/source-cache.ready` | 按规则集缓存模式标记；迁移旧版聚合 `hosts.remote` 后写入。 |
| `hosts.clean` | 关闭 Hosts 时使用的干净 hosts。 |
| `custom-hosts.txt` | 自定义 Hosts 规则（App 中编辑）。 |
| `allowlist.txt` | 手动维护的域名白名单；v1.4.0 升级时会一次性合并 `module/config/allowlist-cn.txt` 中的国内常用非广告域名，已存在的条目不会重复。 |
| `allowlist.generated.txt` | 由启用的放行规则集自动生成的放行列表（0600）；供 DNS 规则及 Hosts 构建使用。 |
| `subscriptions.json` | 规则集订阅配置（0600）：`{"subscriptions":[{"name","urls","enabled","category"}]}`；`category` 为 `block`（拦截规则）或 `allow`（放行规则），旧数据缺省为 `block`；不存在时从旧 `sources.txt` / `sources-allow.txt` 自动迁移。 |
| `app-exclude.json` | 排除应用列表（0600）：`{"packages":["com.example.app", ...]}`；守护进程据此解析 UID 并插入防火墙绕过规则。 |
| `sources.txt` / `sources-allow.txt` | 由启用的拦截规则集 / 放行规则集生成的运行时规则源列表；每个规则集一行注释（名称）和一行 URL（镜像用 `\|` 分隔）。 |
| `cleanup-skip.txt` | 清理时额外跳过的包名（支持 `*`）。 |
| `scripts/` | 运行时使用的 `mounts.sh`、`init-data.sh`、`noad-ctl.sh` 副本。 |
| `state/` | `runtime.json`、`hosts.json`、`stats.json`、`cleanup.json`、`version` 等状态，以及锁文件。旧版升级会清理 `mitm-auto-bypass.json`。 |
| `run/daemon.pid` / `run/daemon.lock` | 守护进程 PID / 单实例文件锁。 |
| `log/` | 模块日志：`daemon.log`、`mount.log`、`init.log`、`hosts.log`、`hosts-build.log`、`clean.log`、`apk-install.log`、`rule-matches.log`（DNS 规则命中与未命中明细，2 MiB 后轮换为 `rule-matches.log.old`）。App “运行日志”的“规则”“清理”页分别读取 `rule-matches.log`、`clean.log`，“应用”页汇总其他模块日志与 App 私有目录 `files/logs/app.log`。 |

### 配置键（`config.conf`）

| 键 | 默认 | 说明 |
| --- | --- | --- |
| `enabled` | `1` | 总开关。`0` 时 hosts 切回干净文件并撤销全部重定向（配置保留）。 |
| `hosts_enabled` | `1` | Hosts 规则开关。 |
| `dns_enabled` | `1` | DNS 过滤开关。 |
| `vpn_compat` | `1` | VPN / 加速器兼容；启用时仅在存在实际 UP 的 VPN 接口且连通性明确报告活动 VPN 网络时完整暂停 NoAd（Hosts 干净、关闭本地 DNS 并撤销重定向），退出 VPN 后自动恢复；普通数据接口、`tunl0` 等回退隧道、裸 `tun`、仅安装应用或存在未连接的 `VpnService` 不触发暂停。 |
| `cleanup_enabled` | `1` | 定时清理开关。 |
| `cleanup_interval_hours` | `24` | 清理间隔，1–720 小时；App 不暴露此高级项，可手动修改。 |
| `hosts_auto_update` | `1` | 是否自动更新 Hosts。 |
| `hosts_update_interval_hours` | `168` | 自动更新间隔，1–8760 小时。 |
| `dns_upstreams` | `223.5.5.5 119.29.29.29 1.1.1.1 8.8.8.8` | 空格分隔的普通 DNS 服务器地址列表（IPv4/IPv6 字面量，可带 `:端口`，最多 8 个）；不支持域名地址、DoH 或 DoT。 |

直接编辑后，可执行下列命令让守护进程立即重读（需要 root）：

```sh
export NOAD_DATA_DIR=/data/adb/noad NOAD_MODULE_DIR=/data/adb/modules/noad
sh /data/adb/modules/noad/scripts/noad-ctl.sh apply
```

### 规则集订阅与 `sources.txt` / `sources-allow.txt`

- 订阅配置由 App 的“规则集订阅”页面管理，保存在 `subscriptions.json`。每个规则集包含名称、一个或多个 URL、启用开关与分类 `category`（`block` 拦截规则 / `allow` 放行规则）；最多 64 个规则集，每个规则集最多 16 个地址。
- 订阅页分为“拦截规则”和“放行规则”两组，每组各有独立的“导入”入口，可分别新增规则集；规则集编辑页提供“放行规则（白名单）”开关。放行规则按域名后缀生效，高于拦截规则，对 Hosts 与 DNS 过滤均生效。
- 推荐规则集只保存第三方列表的订阅 URL，不内置规则内容；列表由第三方维护。推荐列表位于“导入”页底部的折叠菜单（默认收起），点击“使用”会填充名称、订阅地址与规则类型，之后保存。拦截规则提供 AdAway、1Hosts Lite、StevenBlack Unified、HaGeZi Light / Normal / Pro；放行规则提供 HaGeZi Allowlist Referral 与 HaGeZi Allowlist URL Shortener。若某个上游地址或镜像失效，可在规则集编辑页自行修改。
- 保存订阅后，后台会分别生成 `sources.txt`（启用的拦截规则）与 `sources-allow.txt`（启用的放行规则）：每个规则集写入一行注释（名称）和一行 URL（镜像用 `|` 分隔）。App 内的“立即更新全部规则”或 CLI 的 `update-hosts` 会按这两份列表下载；下载放行规则时写入 `allowlist.generated.txt`，并在重建 Hosts 时按后缀从拦截结果中剔除。
- 兼容旧配置：如果 `subscriptions.json` 尚不存在，`subscriptions get` 和 App 页面会把现有 `sources.txt` 的每个源组迁移为“拦截规则”订阅项（名称自动推断为 AdAway、1Hosts Lite 或主机名），并从 `sources-allow.txt` 迁移“放行规则”项。首次保存后写入 `subscriptions.json`。
- 停用的规则集保留在 `subscriptions.json` 中，但不会写入对应的 `sources*.txt`，也不参与下一次更新。
- 同一规则集的镜像按顺序尝试，全部失败才算该源失败；更新失败会保留该规则集自己的旧缓存，其他成功规则集照常更新。
- 活动 Hosts 只包含当前**启用拦截规则集**的缓存，并剔除**手动白名单 + 放行规则集**命中的域名。删除或停用规则集会立即重建 Hosts 与放行列表；已停用规则集的缓存保留，重新启用可从本地缓存恢复。
- 从 v1.0.8 及更早版本升级时，旧的 `hosts.remote` 是一个无法按规则集区分的聚合缓存。升级后首次删除或停用规则集时，后台会在 60 秒预算内刷新剩余启用的规则集以建立独立缓存（需要网络）；旧聚合缓存随后停用。若剩余规则集也全部下载失败，无法归属的旧远程规则会一并移除，下一次成功更新再重新下载。
- 新增规则集后不会自动下载；更换地址在按规则集缓存模式下也不会自动下载。请点击“立即更新全部规则”下载新内容；首次迁移旧版聚合缓存时，后台会按当前启用列表刷新一次（见上）。
- 内置初始规则是 1Hosts Lite 与 AdAway 在构建时的快照；首次运行时不会减少或覆盖基础规则。默认拦截源顺序为 AdAway → 1Hosts Lite（jsDelivr 优先，GitHub raw 回退），来自模块自带的初始 `sources.txt`。
- 注意：`sources.txt` 与 `sources-allow.txt` 现在由订阅配置生成。手动修改会在下一次订阅保存时被覆盖；请使用 App 或 `subscriptions-set` 管理订阅。

### 小工具

| 命令 | 作用 |
| --- | --- |
| `sh .../noad-ctl.sh status` | 输出 App 使用的完整状态 JSON。 |
| `sh .../noad-ctl.sh set <key> <value>` | 修改一个配置项并通知守护进程热重载。 |
| `sh .../noad-ctl.sh update-hosts` | 立即联网更新规则。 |
| `sh .../noad-ctl.sh clean-now` | 立即清理广告缓存。 |
| `sh .../noad-ctl.sh rules-get` | 以 JSON 返回 Hosts 规则与白名单内容。 |
| `sh .../noad-ctl.sh subscriptions-get` | 以 JSON 返回规则集订阅列表。 |
| `sh .../noad-ctl.sh subscriptions-set <file>` | 保存规则集订阅、生成 `sources.txt` / `sources-allow.txt`，并在删除/停用后立即按规则集缓存重建 Hosts 与放行列表（必要时迁移旧版聚合缓存）。 |
| `sh .../noad-ctl.sh logs-get <file>` | 返回指定日志文件末尾 2000 行（只接受 `log/` 下的 `.log` / `.log.old` 普通文件）。 |
| `sh .../noad-ctl.sh logs-bundle` | 以 JSON 返回“应用”页汇总展示的模块日志片段。 |
| `sh .../noad-ctl.sh backup-export <file>` | 将当前配置、自定义规则、规则集订阅与排除应用导出为备份 JSON。 |
| `sh .../noad-ctl.sh backup-preview <file>` | 校验备份文件并返回内容摘要，不修改当前配置。 |
| `sh .../noad-ctl.sh backup-import <file>` | 导入备份并重建 Hosts；成功后通知守护进程热重载，失败时回滚。 |
| 在 Magisk 模块页点“操作” | 执行 `action.sh`，立即清理缓存并输出摘要。 |

日志示例：

```sh
tail -n 80 /data/adb/noad/log/daemon.log
tail -n 40 /data/adb/noad/log/hosts.log
cat /data/adb/noad/state/runtime.json
```

---

## 构建

### 依赖

- Go 1.27.4+（后端内嵌 AdGuard dnsproxy + URL Filter 核心与 AdBlock Pro 上游传输组件，依赖通过 `backend/vendor/` 提供，`CGO_ENABLED=0` 交叉编译）
- JDK 17+（`javac` / `jar` / `keytool`）
- Android SDK：一个 platform 的 `android.jar` 与 build-tools（`aapt2`、`zipalign`、`lib/d8.jar`、`lib/apksigner.jar`）
- `python3` + Pillow（重新生成图标时使用）
- `zip`、`unzip`、`curl`（可选）

### 命令

```sh
# 完整的后端 + APK + Magisk ZIP
tools/build_all.sh

# 只重新构建 APK / 后端 / 模块
tools/build_apk.sh
tools/build_backend.sh
tools/package_module.sh

# 运行后端自动化测试
cd backend && go test ./...
# 包含一次真实规则源下载测试
cd backend && NOAD_NET_TEST=1 go test -run TestFetchHostsNetwork -v .

# 生成 App 更新清单（发布时上传为 update.json）
tools/make_update_manifest.py --tag v1.5.1 --notes release-notes-v1.5.1.md --dist dist

# 离线重算内置 hosts 基础表（使用 assets/ 中的快照）
tools/rebuild_base_hosts.sh
```

- 默认从 `ANDROID_SDK_ROOT`/`ANDROID_HOME` 或 `~/Android/Sdk` 查找 `platforms/android-*/android.jar` 与最新的 `build-tools`。也可用环境变量覆盖：`ANDROID_JAR`、`BUILD_TOOLS`、`AAPT2`、`ZIPALIGN`、`D8_JAR`、`APKSIGNER_JAR`。
- **签名密钥不随仓库分发。** 构建签名 APK 时，通过环境变量 `KEYSTORE` / `KS_PASS` / `KEY_ALIAS` / `KEY_PASS` 提供密钥，或复制 `tools/keystore.properties.example` 为 `tools/keystore.properties` 并填写本地密钥信息（该文件已被 `.gitignore` 排除）。要维持已有安装的升级兼容性，后续版本必须使用与旧版本相同的签名证书；请自行安全保管密钥。
- App 的版本检查优先读取发布资产 `update.json`，不会请求 `api.github.com`；发布新版本时需使用 `tools/make_update_manifest.py` 生成该文件并上传到对应 GitHub Release，同时上传 `SHA256SUMS-<tag>.txt` 供旧版本回退校验。
- 构建脚本面向 Linux/macOS 主机。如果 Android build-tools 只有 x86_64 二进制而主机是 ARM64，可用 `qemu-x86_64-static` 包装 `aapt2` 和 `zipalign`，并通过环境变量传给 `build_apk.sh`；普通 x86_64 主机可直接使用 SDK 的 build-tools。
- App 使用纯平台 API（无 AndroidX、无 Gradle），以 `aapt2 + javac + d8 + apksigner` 直接构建；HyperOS Miuix 风格由项目内自绘组件实现（浮动胶囊底栏、Material 开关、对话框、底部操作表、卡片与行动区），不引入 Material Components 库。
- APK 版本号/版本名从 `module/module.prop` 读取（当前 `151` / `1.5.1`；这是 app 的 `versionCode`，与模块的 `versionCode` 相同以便对齐）。模块版本为 `1.5.1`。

### 目录结构

```text
.
├── app/                  Android 设置应用源码与图标资源（无 AndroidX）
│   ├── src/com/noad/app/
│   ├── res/
│   └── AndroidManifest.xml
├── backend/              Go 后端（hosts/DNS/防火墙/清理/守护进程）
│   ├── abp/              保留的 AdBlock Pro 上游组件（upstream/bootstrap/socketmark）
│   └── vendor/           Go 依赖（dnsproxy、urlfilter、miekg/dns 等）
├── module/               Magisk / KernelSU 模块源文件（最终会打成 ZIP）
│   ├── config/           默认配置、规则源、基础 hosts
│   ├── scripts/          init-data.sh、mounts.sh、noad-ctl.sh、abi.sh
│   ├── bin/<abi>/noad    交叉编译后端
│   └── system/priv-app/NoAd/NoAd.apk
├── assets/               原始图标与规则源快照（用于重新生成）
├── docs/                 图标预览
├── licenses/             第三方许可证全文（规则源、AdGuard、AdBlock Pro、Go、Material Icons）
├── tools/                构建/资源/基础表重建脚本
├── dist/                 构建产物（ZIP / APK）
├── CONTRIBUTING.md       贡献指南
├── SECURITY.md           安全政策与漏洞报告
├── THIRD_PARTY_NOTICES.md 第三方声明
├── module.prop 等        Magisk / KernelSU 模块入口与生命周期脚本
├── README.md
└── LICENSE
```

---

## 测试与验证状态

- 后端自动化测试（`go test ./...`）覆盖：域名解析/规则严格校验/白名单优先级、hosts 离线构建、hosts 被 bind mount 占用时的原地更新回退、hosts 失败日志、日志尾部读取/路径校验与日志汇总、规则集订阅迁移/校验/保存、规则集分类（拦截/放行）、规则集独立缓存及删除/停用后的即时重建、缓存清理安全边界、VPN 仅活动接口/连通性证据判定、普通数据接口（`ccmni*`/`v4-*` 等）与 `tun`/`tunl0` 回退隧道误判回归、VPN 所属包与 UID 识别、VPN 完整暂停与排除应用策略、排除应用包名校验、UID 解析后备、防火墙清理链/删除规则失败上报、广告缓存识别与真实临时目录清理、AdGuard（dnsproxy + URL Filter）核心规则加载/后缀与放行优先级、DNS 服务端拦截（IP 模式）/上游转发/CNAME 链与 NAT64 探测、DNS 上游地址规范化/配置保存/多上游探测、备份导出/严格校验/恢复回滚、规则命中日志。
- 真实规则源下载测试（`NOAD_NET_TEST=1`）覆盖了 AdAway 拉取与合并；生产默认源中的 1Hosts jsDelivr/GitHub 镜像逻辑与其一致。
- v1.5.1 已通过后端三架构交叉编译、Go 自动化测试（含 VPN 检测回归）、App 的 `aapt2`/`javac`/`d8` 构建；签名 APK 已通过 `apksigner verify`（v2/v3，原签名证书）与 `aapt2 dump badging`（`151` / `1.5.1`）检查；v1.5.0 引入的 AdGuard dnsproxy + URL Filter 核心 DNS 集成测试（规则优先级、selftest、CNAME 链、NAT64 探测、AAAA/HTTPS 拦截响应与规则日志）继续通过；`allowlist-cn.txt` 的一次性合并已用 busybox ash 脚本模拟（自定义条目保留、重复执行幂等）。模块打包阶段会归一化文本换行并校验，防止 Windows 工作区产生的 CRLF 脚本进入发布包；发布包内所有 `.sh` 脚本已用 `sh -n` 检查。签名密钥不随仓库分发。
- 模块 ZIP 已通过完整性检查。
- **尚未完成**：由于交付环境没有 root 运行时，未在本机或真机上执行“刷入 ZIP → 自动安装 APK → 重启 → 桌面 App 启动”的端到端验证，也未在真机上验证 App 内更新包下载与保存、运行日志三页汇总与快捷添加规则、日志域名高亮/点击填入、订阅页网络流程、拦截/放行分类导入与放行规则网络流程、VPN / 加速器完整暂停与恢复、排除应用暂停 Hosts 行为、卸载后的 DNS 端口与防火墙链清理、HyperOS Miuix 外观、莫奈/壁纸取色、通知栏常驻统计与权限/开机恢复、DNS 上游测试与热重载、备份/恢复的文件选择器与回滚流程，以及 hosts 挂载失败后的卸载重试逻辑；域名 AI 解析未使用真实 API Key 做在线调用验证。v1.5.0 的 AdGuard DNS 核心切换也未在真机上进行长时间流量压测、断网恢复与重启稳定性验证；v1.5.1 的 VPN 误判修正仍需在报告问题的设备上确认。zygote 命名空间传播与不同 OEM 的 iptables/mount 行为是本项目最需要在真机上确认的部分。建议先在可恢复的测试设备上刷入，并保留 root 管理器的模块禁用/卸载能力。

---

## 已知限制

- 安装脚本已针对 **KernelSU** 的 `0644` 解压流程调整，同时保留 **Magisk** 支持；内置 APK 由安装脚本在刷入/开机时通过 `pm install -r` 安装/更新，若要让 `system/priv-app` 中的内置 App 直接以系统应用挂载，可安装 metamodule（例如 meta-overlayfs）。尚未在 KernelSU/APatch 的多种设备上完成运行期端到端验证。
- DNS 过滤只处理端口 53：Private DNS（DoT 853）、应用内 DoH、非标准 DNS 端口可绕过它。启用 VPN / 加速器兼容且检测到 VPN 运行时，NoAd 会完整暂停（Hosts 干净、本地 DNS 关闭、重定向撤销），直到 VPN 退出。
- **排除应用**生效时会暂停全局 Hosts，所选应用同时绕过 DNS 透明过滤；其他应用仅继续接受 DNS 过滤。排除依赖 `xt_owner`（owner match）与可识别的包名/UID 映射；UID 解析依次尝试 `packages.list`、`/proc` 数据和应用数据目录属主，仍无法解析或系统不支持 owner match 时会暂停透明过滤以保留连通性。
- **不提供 HTTPS 过滤**：HTTPS 解密、证书、URL 路径规则、解密绕过和响应正文改写均不再提供；当前只有 Hosts 与 DNS 域名级拦截。
- 域名 AI 解析依赖用户自己配置的 OpenAI Chat Completions 兼容 HTTPS API；不内置服务商与模型，不支持 HTTP API、自定义请求头或非兼容接口。解析结果仅为基于域名特征的启发式判断，不会自动修改规则；API 调用会把域名与提示发送给第三方服务。
- 清理功能依赖目录/文件名的启发式匹配，可能漏掉用随机名/首字母缩写且不在特征表里的 SDK 缓存，也可能删除名为 `ads` 的普通缓存目录（仅限 `cache` 内）。可通过 `cleanup-skip.txt` 排除整包。不清理 `files/`、`databases/`、`shared_prefs/`。
- 只过滤本机（OUTPUT）流量，不对热点/网络共享的其它设备做透明代理。
- 设备若缺少 `iptables`/`ip6tables`、`xt_mark`、`SO_MARK` 权限或相关内核能力，DNS 重定向会被自动停用并在 App 中提示；Hosts 与清理仍可用。IPv6 netfilter 不可用时会退化为只过滤 IPv4；IPv6 DNS 监听不可用时不会安装 IPv6 重定向。VPN 检测依赖实际 UP 的 VPN 接口；普通数据接口、内核回退隧道、裸 `tun`、仅 `VpnTransportInfo`/接口名或预配置项都不会触发完整暂停；无法识别 VPN 时不会触发完整暂停。
- 通知栏常驻统计仅在屏幕点亮时刷新，屏幕关闭时保留最后一次内容，因此可能滞后；它不记录逐域名统计，也不保证在系统强制停止前台服务后持续更新。
- 备份文件未加密，包含网络设置、规则和排除应用列表；请自行妥善保管。备份不包含 AI 配置/API Key、通知开关、日志与统计；恢复不会自动在另一台设备上重新应用 App 私有设置。
- 动态取色依赖系统或壁纸颜色接口；在缺少对应接口/OEM 实现不兼容时会回退到内置预设，固定配色不随系统壁纸或莫奈色变化。
- 204,528 条基础规则会在守护进程中解析为内存结构（约几十 MB 量级），极低内存设备可能在加载时被系统回收；此时服务循环会重启后端，必要时可精简 `hosts.base` 或改用更小的规则源。
- 页面布局为固定竖屏；横屏/折叠屏大屏未专门适配。
- App 内版本更新优先访问发布资产 `update.json`（旧版本没有该资产时回退到 `/releases/latest` 重定向），不调用 GitHub API；仍需要仓库公开且设备能访问 GitHub Releases。网络不可用时仍可手动下载 ZIP 刷入。更新包只保存到 `Download/NoAd`；App 不会自动安装，需由用户在 KernelSU/Magisk 中手动刷入并重启。
- 规则集订阅的实际下载由 root 后端执行；同一规则集的多个镜像按配置顺序尝试，失败时保留该规则集已有缓存。放行规则以域名后缀匹配，对 Hosts 与 DNS 检查均优先于拦截规则。旧版聚合缓存首次迁移需要联网刷新剩余启用的规则集（最多 60 秒）；如果网络不可用，首次删除/停用会同时移除无法归属的旧远程规则，之后需手动更新恢复其余规则集。


---

## 更新日志

- **v1.5.1**（2026-12-26）：修复未连接 VPN 时仍判定为 VPN/加速器活动并显示“已避让 VPN”的问题。VPN 活跃现在要求存在实际 UP 的 VPN 接口；`dumpsys connectivity` 仅在出现 VPN 包名或 `Transports: ... VPN` 时才算活动 VPN 证据，单独的接口名、`VpnTransportInfo`、`vpn_management` 预配置项和未连接的 `VpnService` 记录只作为元数据。排除 `tunl0`、`ip_vti0`、`ip6_vti0` 等内核回退隧道、裸 `tun` 以及 `ccmni*`/`pdp*`/`clat*`/`v4-*`/`v6-*` 等普通数据接口；新增相应回归测试。
- **v1.5.0**（2026-12-26）：将 DNS 拦截核心从 AdBlock Pro `abp-dns` 切换为 AdGuard `dnsproxy`（DNS 服务端/监听/请求处理，Apache-2.0）与 `urlfilter`（规则匹配，GPL-3.0-only；dnsproxy v0.87.1 / urlfilter v0.23.4），保留原 AdBlock Pro upstream 组件以维持 `SO_MARK`、多上游与响应缓存。保留原有行为：Hosts 域名的 `||domain^` 拦截与 `@@||domain^` 放行及白名单优先、A/AAAA 返回 `0.0.0.0`/`::`、HTTPS/SVCB 等类型空 NOERROR、CNAME 链拦截、`ipv4only.arpa` NAT64 探测绕过过滤、`noad-selftest.invalid` 不计入统计/日志、IPv6 监听不可用时自动回退 IPv4、规则命中日志与统计。Go 最低版本提升到 1.27.4，更新 vendor 与第三方许可声明；行为与配置格式不变。
- **v1.4.0**（2026-12-26）：修复未启用 VPN 时仍显示“VPN 避让”的问题。VPN 检测现在只把实际活动的 VPN 接口、或 `dumpsys connectivity` 中活动的 VPN 网络 / `VpnTransportInfo` 证据视为运行中；`vpn_management` 中的预配置条目、仅安装的 VPN 应用和未连接的 `VpnService` 服务记录只用于补充包名等元数据，不再触发暂停。无 VPN 时首页显示“未检测到 VPN / 加速器”，检测到 VPN 但暂停尚未生效时显示“检测到 VPN / 加速器 · 等待暂停生效”。新增内置国内常用非广告域名放行清单（`module/config/allowlist-cn.txt`，129 条显式域名），首次升级到 v1.4.0 时在初始化阶段一次性合并到 `allowlist.txt`；保留用户已有条目、不重复追加，之后可在 App“规则 → Hosts 规则管理”中编辑。清单覆盖运营商一键登录、微信 / QQ / 支付、支付宝 / 淘宝、京东、美团 / 大众点评 / 拼多多、百度 / 贴吧 / 高德 / 银联 / 12306、字节跳动必要功能、推送通道及 B 站 / 微博 / 知乎 / 快手 API 等常用功能域名；不放行会连带广告的 IP、账户、广告平台、统计 SDK 域名（如 `dig.bdurl.net`、`tnc0-*`、`mon.*`），也不整域放行 `qq.com`、`12306.cn`、`95516.com` 等包含广告子域的根域。
- **v1.3.1**（2026-12-25）：修复在部分 iptables-legacy 设备上，防火墙清理把本来就不存在的 NoAd 跳转目标误判为错误、导致首页显示“部分防护异常”的问题。清理现在会识别 `Couldn't find target` 等缺失规则提示，继续正常应用防护，并补充旧版 iptables 错误文案的回归测试。
- **v1.3.0**（2026-12-25）：VPN / 加速器兼容改为检测到 VPN 运行时完整暂停 NoAd（Hosts 干净、DNS 与重定向关闭），退出后自动恢复；排除应用生效时暂停全局 Hosts，并在 UID 无法解析或缺少 owner match 时暂停透明过滤；卸载流程增加卸载标记、服务循环终止、守护进程等待/强杀、防火墙链与 5353 监听验证，清理失败时保留数据。App 重构为 HyperOS Miuix 风格，新增莫奈/壁纸/预设动态取色（ThemeManager，Android 12+ 莫奈、8.1+ 壁纸取色、8.0 采样回退）及“更多 → 外观”选择；新增通知栏常驻统计（通知权限、前台服务、低优先级通知、屏幕亮时约 15 秒刷新、开关关闭即移除与开机恢复）；新增 DNS 上游设置页（最多 8 个普通 IPv4/IPv6 地址，测试/恢复推荐值，保存后热重载）；新增备份与恢复（系统文件选择器、未加密 JSON、摘要确认、Hosts 重建失败回滚，不包含 AI 配置/API Key/日志/统计/缓存）。
- **v1.2.1**（2026-12-20）：日志页中识别到的域名现会高亮并可点击；点击后自动填入顶部共用的域名输入框，可直接用于“AI 解析域名”或快捷添加放行/拦截规则。顶部域名输入框、AI 解析入口与放行/拦截按钮在“规则”“清理”“应用”三个日志标签页均会显示。
- **v1.2.0**（2026-12-19）：订阅页不再显示推荐规则集，改为在导入规则集页面底部的折叠菜单中查看并填充；新增“推荐使用”表单填充流程和最多 64 个规则集检查。底栏新增独立“日志”入口（`防护 / 规则 / 日志 / 更多`），日志页保留自身底栏并可切回其他主页面；移除“更多”页的重复日志入口。新增“域名 AI 解析”：支持输入并保存 OpenAI Chat Completions 兼容的 AI API 地址、模型名称与 API Key，解析域名风险并可将结果加入拦截/放行规则；API Key 仅保存在 App 私有存储，AI 状态不写入模块配置。规则页和日志页均提供 AI 解析入口。
- **v1.1.2**（2026-12-19）：修复 v1.1.1 模块包中所有 `.sh` 脚本被错误打包为 CRLF（Windows 换行）导致 SukiSU/Magisk 刷入时 `customize.sh` 语法错误的问题。发布包中的模块脚本、配置与文档现统一为 LF；打包脚本新增换行归一化与 CRLF 校验，并添加 `.gitattributes` 固定文本文件使用 LF。功能与 v1.1.1 相同，版本号提升到 1.1.2（versionCode 123）。
- **v1.1.1**（2026-12-19）：移除 HTTPS 过滤（含 TLS SNI、HTTP 本地代理、相关配置/统计/界面入口）；仅保留 Hosts 与 DNS 过滤。DNS 过滤改用 AdBlock Pro `abp-dns` 核心（规则引擎、DNS 服务端、上游客户端与缓存）。App 重构为 Material 3 底部导航（`防护 / 规则 / 更多`）：首页只保留状态卡与防护开关，规则管理/订阅/排除应用集中到“规则”页，统计、运行日志、关于与更新集中到“更多”页；保留各页滚动位置和返回键回首页行为。
- **v1.0.20**（2026-12-18）：运行日志页精简为“规则 / 清理 / 应用”三个标签页，原“命中”更名为“规则”；后台守护进程、Hosts 规则、挂载、APK 安装、初始化等日志全部汇总显示在“应用”页，并新增规则页快捷添加放行规则（白名单）与拦截规则（自定义 Hosts）功能。
- **v1.0.19**（2026-12-18）：删除需要证书的 HTTPS 解密功能。App 移除 HTTPS 模式选择、HTTPS URL 规则/解密绕过编辑、CA 导出与 CA 状态；HTTPS 过滤固定为关闭/SNI 域名拦截，后台拒绝 `https_mode=mitm` 并在读取旧配置时回退为 `sni`。停止生成、挂载和导出 CA，移除旧 URL 规则与绕过列表的默认文件和使用路径；升级时清理旧 CA 私钥、系统挂载、用户证书库中的 NoAd 中间 CA、自动回退状态及 URL/绕过文件。保留了 Hosts、DNS、HTTPS SNI 域名拦截、排除应用、VPN 兼容、规则集订阅、缓存清理与日志功能，App 同步移除对应的规则编辑与统计项。
- **v1.0.18**（2026-12-17）：App 配色改为黑白灰色系，浅色/深色主题及全部组件、对话框、开关与图标均采用中性灰阶，并修正开关勾选标记的对比度。外部规则集订阅新增“拦截规则 / 放行规则”分类与编辑页类型开关，订阅页按分类分组并支持分别导入；`subscriptions.json` 增加 `category`（旧数据默认 `block`），分别生成 `sources.txt` / `sources-allow.txt` 与按类别隔离的规则集缓存。放行规则通过 `allowlist.generated.txt` 同时作用于 Hosts（按后缀剔除）及 DNS/HTTPS/URL 规则判定；新增 HaGeZi Allowlist Referral 与 URL Shortener 两个放行规则集预设，并补充分类、放行优先与 URL 规则放行测试。
- **v1.0.17**（2026-12-17）：借鉴 AdGuard 的证书与兼容策略。CA 改为 Root CA（RSA 2048，`pathLen=1`）+ Intermediate CA（ECDSA P-256，5 年）两级结构，叶子证书改由中间 CA 签发；Root CA 仍合并到系统信任库，Intermediate CA 自动写入每个 Android 用户的 `/data/misc/user/<id>/cacerts-added/`，以兼容 Chrome/Chromium 等应用的用户证书链，并在卸载时清理。TLS 解密现在把 TLS 1.2/1.3 版本范围、ECDSA 密码套件与 ALPN 跟随客户端，不兼容时自动直连。证书拒绝后的自动回退由 10 分钟延长为 24 小时，并持久化到 `state/mitm-auto-bypass.json`（跨重启保留）。App 的 CA 状态显示系统根 CA 与用户证书库状态；旧版 `pathLen=0` 根 CA 会在升级时自动轮换。
- **v1.0.16**（2026-12-16）：新增规则命中/未命中日志系统。DNS 查询、HTTPS/SNI 判定、HTTP/HTTPS 请求会记录每条规则的命中结果或未命中状态：Hosts 拦截与白名单（含白名单优先）、URL 规则、HTTPS 绕过规则、自动绕过，以及最终动作（拦截/放行/解密/直连）；写入独立日志 `/data/adb/noad/log/rule-matches.log`（2 MiB 轮换）。App 的“运行日志”新增“命中”页，可搜索、刷新与复制明细；补充匹配规则与日志格式/轮换测试。
- **v1.0.15**（2026-12-16）：运行日志及后端生成的其他日志改为跟随 Android 系统时区显示：优先读取系统属性 `persist.sys.timezone`，读取失败时使用 `TZ`，最后回退到北京时间；内置 Go `time/tzdata`，修复日志时间显示为 UTC 的问题。
- **v1.0.14**（2026-12-16）：HTTPS 解密模式新增酷安信息流推广过滤：对 `api.coolapk.com` 的 `feed/detail`、`feed/replyList`、`main/dataList`、`main/indexV*`、`main/init`、`page/dataList` JSON 响应移除推广卡片、推广回复、精选配件、热搜和指定活动项；上游请求强制未压缩响应，其他请求保持原样，补充单元测试与文档。
- **v1.0.13**（2026-12-16）：运行日志页新增搜索框（实时筛选、匹配行数、清除）并将单页/后端读取上限从 300 行提升到 2000 行；解密绕过默认加入哔哩哔哩 / PiliPlus 相关域名，升级时对已有配置一次性补齐缺失项，修复开启“解密过滤”后哔哩哔哩 / PiliPlus 仍无法联网的问题；文档补充酷安应用内信息流广告需响应体改写的限制。 
- **v1.0.12**（2026-12-16）：HTTPS 解密重写为全量 MITM，原生支持 HTTP/2 与 HTTP/1.1：下游 ALPN 同时协商 `h2` 与 `http/1.1`，上游传输启用 HTTP/2，无 ALPN 的客户端按 HTTP/1.1 处理；不再限制“命中 URL 规则 + HTTP/1.1”。白名单、解密绕过、ECH、排除应用、VPN/加速器兼容与证书拒绝后的 10 分钟自动直连回退保持不变；补充全量 MITM 选择、HTTP/2 解密与 ALPN 解析测试。
- **v1.0.11**（2026-12-16）：App 重构为 Material 3 风格：固定顶部应用栏、保护状态卡、Material 3 开关/对话框/底部操作表、分组保护卡片与内嵌操作；把 Hosts 更新、规则集订阅、规则管理、缓存立即清理、CA 导出与状态移入对应防护选项，并将维护区收敛为排除应用与运行日志。排除应用列表改为已开启排除的应用按名称排在未开启应用上方；排除应用保存/切换后立即重新排序。排除 UID 解析新增应用数据目录属主后备，未解析到 UID 时显示提示；整合 v1.0.10 的 HTTPS 解密范围限制，修复第三方哔哩哔哩客户端（如 PiliPlus）在解密过滤下可能无法联网的问题。
- **v1.0.10**（2026-12-16）：修复启用“解密过滤”后大量应用无法联网的问题：TLS 解密现在只对命中 HTTPS URL 规则且提供 HTTP/1.1 ALPN 的连接生效，其他 HTTPS 连接自动直连；解密握手被客户端拒绝（证书固定、自定义信任、CA 未生效等）时，对应域名自动透明转发 10 分钟，让应用重试恢复。App 的 HTTPS 模式说明同步更新。
- **v1.0.9**（2026-12-16）：规则集订阅改为按规则集独立缓存。删除或停用规则集时，后台会立即按剩余启用规则集的本地缓存重建 Hosts 并通知守护进程热重载，对应域名不再保留在挂载规则中；停用规则集的缓存会保留以供重新启用。首次从旧版聚合缓存迁移时，删除/停用操作会在最多 60 秒内刷新剩余启用规则集以建立独立缓存；若网络不可用，旧聚合缓存也会停用，避免残留已删除规则集。新增/更换订阅地址后仍需点击“立即更新 Hosts 规则”下载新规则。补充规则集缓存、删除/停用即时生效、迁移与失败回退的测试。
- **v1.0.8**（2026-12-16）：修复 hosts 文件已被 bind mount 使用时，更新规则调用 `rename` 覆盖 `/data/adb/noad/hosts` 返回 `device or resource busy` 的问题；现在会保留 inode 原地更新并记录日志。App 维护页新增“运行日志”，可查看后台、规则、挂载、安装、清理、初始化与应用日志；新增 App 操作日志与 Android logcat 输出。移除 App 下载更新包后自动调用 KernelSU / Magisk 安装的行为，更新包改为保存到 `Download/NoAd` 并提示用户手动刷入。更新文档与测试。
- **v1.0.7**（2026-12-16）：新增刷入/开机自动安装与更新内置 APK（`install-apk.sh`，版本比较、包管理器签名校验、安装日志和开机重试）；Hosts/CA 挂载失败时尝试卸载旧 mount 后重试并记录具体错误；修复启用 VPN / 加速器兼容时按接口放行导致 DNS 重定向自检失败的问题，改为只按 VPN/加速器所属应用的 UID 放行。
- **v1.0.6**（2026-12-15）：后台守护进程增加单实例文件锁；重复启动的实例会立即退出且不再清理当前实例的防火墙链，修复升级或重复拉起服务时多个守护进程同时占用 `127.0.0.1:5353` 与 `127.0.0.1:18443` 导致的“bind: address already in use”；PID 文件只会由所属进程删除。
- **v1.0.5**（2026-12-15）：更新提示改为仅显示当前版本、最新版本、安装包和可滚动的更新说明，新增独立“下载”按钮；外部规则集订阅页新增常用规则集（AdAway、1Hosts Lite、StevenBlack Unified、HaGeZi Light / Normal / Pro）及一键添加入口。
- **v1.0.4**（2026-12-15）：新增“排除应用”：可在维护页选择不经过 NoAd DNS/HTTPS 透明过滤的应用；后台按包名解析 UID，在防火墙链提前放行；Hosts 仍为系统级规则。新增读取已安装应用列表所需的 `QUERY_ALL_PACKAGES` 权限与排除应用选择页。
- **v1.0.3**（2026-12-15）：App 内更新改为优先读取发布资产 `update.json`（不调用 GitHub API，缺少时回退到 `/releases/latest` 重定向）；新增 VPN / 加速器兼容开关，自动避让 VPN 接口及其所属 UID 的 DNS/HTTPS 重定向，无法识别所属 UID 时暂停透明过滤并保留 Hosts；补充更新清单生成与发布说明。
- **v1.0.2**（2026-12-15）：新增外部规则集订阅（App 内添加/编辑/启停，多镜像地址，自动生成 `sources.txt`，旧 `sources.txt` 自动迁移）；新增 App 内 GitHub Releases 更新检查与完整模块安装（KernelSU/Magisk，SHA-256 校验）；修正防护区开关不对齐的问题；App 申请版本更新所需的 `INTERNET` 权限。仓库不再分发签名密钥，构建签名包时需自行提供密钥。
- **v1.0.1**（2026-12-15）：修复 KernelSU 安装时因模块文件被设为 `0644` 导致安装脚本误报“没有可用的 NoAd 后端”并中止的问题；统一 ABI 识别与映射，新增 `module/scripts/abi.sh`；重新构建 APK 与三架构后端；补充 KernelSU 安装说明。
- **v1.0.0**：首个发布版本。

---

## 参与贡献

欢迎提交 Issue 和 Pull Request。开始前请阅读 [CONTRIBUTING.md](CONTRIBUTING.md) 与
[SECURITY.md](SECURITY.md)；安全漏洞请通过 GitHub 私密漏洞报告提交，不要公开发布利用细节。

- 后端测试：`cd backend && go test ./...`
- 后端真实源网络测试：`cd backend && NOAD_NET_TEST=1 go test -run TestFetchHostsNetwork -v .`
- 交叉编译后端：`tools/build_backend.sh`
- 提交前建议运行 `go test ./...`、`gofmt -l backend`、`go vet ./...` 与模块脚本语法检查。
- 提交贡献即表示同意以项目的 MIT 许可证发布（`backend/abp/` 下保留的 AdBlock Pro 上游组件与 `backend/vendor/github.com/AdguardTeam/urlfilter` 遵循 GPL-3.0-only）；请勿提交签名密钥与设备凭据。

## 许可证与致谢

- NoAd 原始代码、文档和项目自有图标：MIT（见 [LICENSE](LICENSE)）。
- 第三方规则、界面图标、Go 运行时等完整声明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)；许可证全文位于 [`licenses/`](licenses/)。
- DNS 过滤核心：[AdGuard dnsproxy](https://github.com/AdguardTeam/dnsproxy)（Apache-2.0）与 [AdGuard URL Filter](https://github.com/AdguardTeam/urlfilter)（GPL-3.0-only）；许可证全文见 `licenses/LICENSE-dnsproxy.txt` 与 `licenses/LICENSE-urlfilter.txt`。
- 上游传输复用 [AdBlock Pro](https://github.com/Ccmra404/AdBlock-Pro) 的 `core/abp-dns` upstream/bootstrap/socketmark 组件（GPL-3.0-only）；源码位于 `backend/abp/`，许可证全文见 `licenses/LICENSE-AdBlock-Pro.txt`。由于同时包含 GPL-3.0-only 的 URL Filter 与 AdBlock Pro 上游组件，包含这些组件的分发包整体按 GPL-3.0-only 提供。
- 基础规则来源：
  - [1Hosts (Lite)](https://github.com/badmojr/1Hosts) — Mozilla Public License 2.0；许可证全文见 `licenses/LICENSE-1Hosts.txt`。
  - [AdAway default blocklist](https://adaway.org/hosts.txt) — Creative Commons Attribution 3.0；许可证全文见 `licenses/LICENSE-AdAway.txt`。
  - [StevenBlack/hosts](https://github.com/StevenBlack/hosts) — MIT（常用规则集预设）。
  - [HaGeZi DNS blocklists](https://github.com/hagezi/dns-blocklists) — GPL-3.0（常用规则集预设）。
- 规则在运行时从规则集订阅生成的 `sources.txt` / `sources-allow.txt` 中配置的地址下载；`assets/` 保留了构建时使用的快照。若再分发本模块，请保留上述署名与许可证。
- 图标原图由项目所有者提供，随项目以 MIT 许可证发布；裁剪、去白底透明化后用于 Android 自适应/传统启动图标与文档预览（见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)）。
