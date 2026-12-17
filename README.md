# NoAd

![NoAd 应用图标](docs/icon.png)

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Android 8.0+](https://img.shields.io/badge/Android-8.0%2B-3DDC84?logo=android&logoColor=white)](https://github.com/waltzofthetornado/NoAd)
[![Magisk / KernelSU](https://img.shields.io/badge/Magisk-KernelSU-00A98F)](https://github.com/waltzofthetornado/NoAd)

**NoAd** 是一个 Magisk / KernelSU 模块：在系统层组合 **Hosts 规则、DNS 过滤、HTTPS 域名/解密过滤**，可按应用排除 DNS/HTTPS 透明过滤，并每 24 小时清理一次应用缓存里的广告 SDK 数据。刷入时和开机后，模块会自动安装/更新名为 **NoAd** 的 Material 3 风格、黑白灰配色设置应用，无需手动安装；重启后它也会作为系统应用出现。

> 版本 1.0.18 · Android 8.0+ (API 26) · Magisk / KernelSU · `arm64-v8a` / `armeabi-v7a` / `x86_64`

---

## 功能一览

| 功能 | 说明 |
| --- | --- |
| Hosts 规则 | 内置 **204,528** 条广告/追踪域名（1Hosts Lite + AdAway 快照），以系统级 bind mount 覆盖 `/system/etc/hosts`，可随时开关。 |
| 规则集订阅 | 在 App 内添加、编辑、启停外部规则集，分为**拦截规则**与**放行规则**两类，可在订阅页分别导入；每个规则集支持多个 HTTP/HTTPS 镜像地址。订阅页提供常用规则集：拦截规则（AdAway、1Hosts Lite、StevenBlack Unified、HaGeZi Light / Normal / Pro）与放行规则（HaGeZi Allowlist Referral / URL Shortener）一键添加。每个规则集独立缓存，删除或停用后会立即重建生效规则。保存后按类别生成 `sources.txt` / `sources-allow.txt`，并可在订阅页立即更新规则。首次升级时从已有 `sources.txt` 自动迁移（旧订阅默认归为拦截规则）。 |
| 远程规则更新 | 按规则集从 `sources.txt`（拦截）与 `sources-allow.txt`（放行）下载并更新各自的缓存；同一规则集内按顺序尝试镜像，远程失败时保留该规则集自己的旧缓存。活跃 Hosts 只合并当前启用拦截规则集的缓存，并从活跃 Hosts 中按后缀剔除放行规则命中的域名；放行规则同时写入供 DNS/HTTPS/URL 判断使用的放行列表。默认每周自动更新一次，也可在 App 内立即更新。 |
| DNS 过滤 | iptables 将本机 UDP/TCP 53 重定向到 `127.0.0.1:5353` 的内置 DNS 过滤器，命中规则返回 `NXDOMAIN`。支持白名单、自定义上游、IPv4/IPv6。 |
| VPN / 加速器兼容 | 自动检测 VPN 或加速器接口及其所属应用，按**所属应用 UID** 绕开 DNS/HTTPS 透明重定向（不再按整个 VPN 接口放行，避免误放行其他应用）；无法确定所属 UID 时暂停透明过滤并保留 Hosts 过滤。默认开启。 |
| 排除应用 | 在 App 的“维护 → 排除应用”中选择要放行的应用；后台将包名解析为 UID，并在 DNS/HTTPS 透明过滤链中提前放行。已开启排除的应用会按名称排在列表顶部。Hosts 仍为系统级规则，无法按应用排除。 |
| HTTPS 过滤 | 三种模式：`关闭` / `域名拦截`（只读 SNI，不解密）/ `解密过滤`（对本机可识别的 HTTPS 连接用本机根 CA 与中间 CA 终止 TLS，TLS 版本/密码套件/ALPN 跟随客户端，原生支持 HTTP/2 与 HTTP/1.1；白名单、解密绕过、ECH、非 HTTP ALPN 与自动回退的连接保持直连）。 |
| HTTPS URL 规则 | 解密模式下按“域名/路径通配符”拦截，例如 `youtube.com/pagead/*`、`example.com/ads/*`。 |
| 应用内推广过滤 | 在 `解密过滤` 模式下对 `api.coolapk.com` 的酷安信息流 API 响应做字段级过滤：移除信息流/回复列表中的推广卡片、推广回复、精选配件、热搜和指定活动卡片；不匹配的响应保持原样，非解密模式不生效。 |
| 解密绕过 | 使用证书固定（pinning）的域名、支付、账号服务可加入绕过列表，直接透明转发，不做 TLS 解密；仍会经过 SNI 域名拦截。首次证书拒绝后该域名自动回退 24 小时并持久化（跨重启保留）。预置项还包含哔哩哔哩 / PiliPlus 客户端相关域名。 |
| 广告缓存清理 | 每 24 小时扫描 `/data/user`、`/data/user_de`、`/data/media/*/Android/data` 中的 App `cache` 目录，只删除名称符合广告 SDK 特征的子目录/文件，不碰应用数据、数据库与普通缓存。 |
| 定时可靠性 | 上次清理时间写入 `state/cleanup.json`；即使频繁重启，也不会出现“每次开机都清一次”，离线或错过后会在下一次守护进程检查时补做。 |
| 故障安全 | 应用重定向前后用带 fwmark 的 DNS 请求自检；重定向后再用保留测试域名 `noad-selftest.invalid` 验证本地 DNS 链路。自检失败（离线、路由策略不兼容、防火墙链被清除等）会主动撤掉重定向；守护进程每 30 秒重试，并每 60 秒做一次运行期巡检。后台守护进程使用单实例锁，重复启动的实例会直接退出，不会争抢 `5353`/`18443` 本地端口或清理当前实例已生效的重定向。 |
| 设置 App | Material 3 风格、黑白灰配色：顶部应用栏、状态卡、分组卡片、Material 开关与对话框、底部操作表；Hosts / HTTPS / 缓存清理的规则与维护操作直接放在对应防护卡片内。支持浅色/深色模式、三个 HTTPS 模式、Hosts 与 HTTPS 分屏规则编辑、拦截/放行分类规则集订阅、排除应用、统计、CA 导出与运行日志。App 仅申请版本更新所需的 `INTERNET` 权限和读取已安装应用列表所需的 `QUERY_ALL_PACKAGES` 权限；所有系统操作通过 `su` 调用固定控制脚本。 |
| 运行日志 | 维护页提供“运行日志”，可查看后台守护进程、Hosts 规则、规则命中与未命中、挂载、应用安装、清理、初始化与 App 操作日志（最多 2000 行），支持关键字搜索、清除、刷新与复制；复制的是当前筛选后的内容。新增“命中”页，逐条记录每一次 DNS / HTTPS / HTTP 规则判定：Hosts、白名单、URL 规则、HTTPS 绕过与自动绕过的命中规则或未命中结果，以及最终动作（拦截 / 放行 / 解密 / 直连）。命中日志写入 `/data/adb/noad/log/rule-matches.log`，单文件达到 2 MiB 后自动轮换为 `.old`；日志会包含访问的域名和路径，请勿随意公开分享。后端日志时间跟随 Android 系统时区显示（取不到系统时区时回退为北京时间）。App 自己的检查更新、下载、配置修改等操作也会写入应用日志。 |
| App 内更新 | 在 App 的“关于”中检查 GitHub Releases 最新版本：优先读取发布资产 `update.json`（不调用会限流的 GitHub API），缺失时回退到 `/releases/latest` 重定向；发现新版本时显示当前版本、最新版本、更新包和可滚动的更新说明。点击“下载更新包”校验 SHA-256 后保存到 `/sdcard/Download/NoAd/NoAd-<tag>.zip`；**不会自动安装**，请在 Magisk / KernelSU 中手动刷入并重启。 |
| 自动安装设置 | 安装脚本与开机服务调用 `scripts/install-apk.sh`，通过 Android 包管理器 `pm install -r` 自动安装/更新内置 APK；已安装版本的 `versionCode` 不低于模块版本时跳过。日志写入 `/data/adb/noad/log/apk-install.log`，失败时由开机服务重试。 |

---

## 安装

1. 下载发布包 `NoAd-v1.0.18.zip`（本仓库 Releases，或自行执行构建脚本生成）。
2. 在 **Magisk / KernelSU 管理器 → 模块 → 从本地安装**，选择该 zip。
3. 安装完成后 **重启设备**。刷入脚本会尝试通过 `pm install -r` 立即安装/更新内置 NoAd 设置应用；若刷入环境无法使用 `pm`，开机的 `service.sh` 会自动重试，日志在 `/data/adb/noad/log/apk-install.log`。
4. 桌面会出现 **NoAd** 图标；第一次打开需要在 root 管理器弹窗中授予 Root 权限。
5. 打开后查看顶部状态卡片，确认“保护已开启”。如果 DNS/HTTPS 的自检因开机时网络尚未就绪而暂未通过，等网络连接后数秒到 30 秒会自动恢复；也可点击右上角刷新。

> 模块不修改真实 `/system` 分区；移除模块并重启即可恢复原状。
>
> KernelSU 解压模块文件时会统一使用 `0644` 权限，模块的安装脚本会先设置后端执行权限再检查。内置 APK 会由自动安装脚本通过包管理器安装；若要让 `system/priv-app/NoAd/NoAd.apk` 以系统应用形式直接挂载，可安装提供 system 挂载的 metamodule（如 meta-overlayfs）。自动安装失败时，开机服务会再次尝试。

### 更新与卸载

- **更新**：在 Magisk / KernelSU 中直接刷入新版本 zip，重启即可。刷入脚本和开机服务会自动安装/更新内置 APK（`pm install -r`，已是最新版本时跳过；安装日志见 `/data/adb/noad/log/apk-install.log`）。`/data/adb/noad/` 下的配置、规则、缓存清理记录、日志会保留；新版本的内置基础规则会在升级时合并（`custom-hosts.txt` 等用户规则不会被覆盖）。升级到 v1.0.17 时，旧版 `pathLen=0` 的 Root CA 会自动轮换为可签发中间 CA 的新根证书，因此 NoAd CA 指纹会变化。升级到 v1.0.18 时，旧订阅默认按“拦截规则”处理；如需放行规则，请新建“放行规则”分类并点击更新。更新后请务必重启：旧版本的守护进程不会在安装过程中自动停止，未重启时可能继续占用 `5353`/`18443` 端口。
- **App 内更新**：打开 NoAd → “关于” → “检查更新”。发现新版本后会弹出更新窗口，显示当前版本、最新版本、更新包和可滚动的更新说明；点击“下载更新包”后校验并下载完整模块 ZIP，保存到 `/sdcard/Download/NoAd/NoAd-<tag>.zip`。**App 不会自动安装更新包**，请手动在 Magisk / KernelSU 中刷入该 ZIP 并重启。版本信息优先来自发布资产 `update.json`，不调用 GitHub API；若旧版本发布没有 `update.json`，会回退到 `/releases/latest` 重定向并按下发版本名推导资产地址。需要仓库可公开访问 GitHub Releases。
- **卸载**：在 Magisk / KernelSU 中移除 NoAd 模块并重启。`uninstall.sh` 会停止守护进程、撤销防火墙链、卸载 hosts/CA 挂载、清理用户证书库中的 NoAd 中间 CA，并删除 `/data/adb/noad`（其中包含 CA 私钥）。系统应用与系统级 CA 会在重启后消失。
- 如果只想临时停用，关闭 App 顶部的总开关，或在 Magisk / KernelSU 中禁用模块后重启；禁用模块不会删除数据。禁用模块后已写入 `/data/misc/user/*/cacerts-added/` 的 NoAd 中间 CA 不会被自动清除，只有卸载模块才会清理。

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
│  iptables nat: NOAD_OUT        iptables filter: NOAD_FILTER            │
│  ├─ DNS  UDP/TCP 53 → :5353    └─  HTTPS 开启时拒绝 UDP/443 (QUIC)     │
│  ├─ HTTP TCP 80   → :18080                                            │
│  └─ HTTPS TCP 443 → :18443                                            │
│                                                                       │
│  DNS 过滤器 :5353  ──上游──▶ 223.5.5.5 / 119.29.29.29 / 1.1.1.1 ...   │
│  HTTPS 代理 :18443 ──SNI 域名拦截 / 可选 TLS 解密 + URL 规则──▶ 原站点  │
│  HTTP 过滤  :18080 ── URL 规则 ──▶ 原站点                              │
│                                                                       │
│  定时器：Hosts 自动更新、24h 广告缓存清理                              │
└───────────────────────────────────────────────────────────────────────┘
```

- 只有标记为 `0x04000000` 的 NoAd 自身出站 DNS/HTTP(S) 套接字绕过重定向；这是高位的非网络选择 fwmark，不改变 Android 的默认网络选择。重定向前后与运行期都有自检，见上文。
- 启用 HTTPS 过滤时，UDP 443（QUIC）会被拒绝，促使客户端回退到 TCP/TLS。这只在 HTTPS 过滤开启时生效。
- DNS/HTTPS 只监听 `127.0.0.1`/`::1`，不向局域网暴露。
- 启用 VPN / 加速器兼容时，守护进程会识别常见 VPN 接口（`tun`、`ppp`、`wg`、`ipsec` 等）及其所属应用的 UID，并在 iptables 链顶部插入 `-m owner --uid-owner <uid>` 的 `RETURN` 规则，使 VPN/加速器应用自身的流量绕过 DNS/HTTPS 重定向与 QUIC 拒绝；其他应用的流量仍按规则过滤。无法解析所属 UID，或系统不支持 owner match 时，透明过滤会暂停（Hosts 过滤继续），状态显示在 App 中。
- 在 App 的“维护 → 排除应用”中选择的应用，会解析为各用户下的 UID，并在 iptables nat/filter 链顶部插入 `-m owner --uid-owner <uid>` 的 `RETURN` 规则，使这些应用绕过 DNS/HTTPS 重定向与 QUIC 拒绝。包名到 UID 的解析会同时尝试 `/data/system/packages.list`、运行进程和应用数据目录（`/data/user/<user>/<pkg>`、`/data/user_de/<user>/<pkg>`）的属主，降低新版 Android 上单一来源不可用导致排除失效的风险。Hosts 是系统级挂载，无法按应用排除；有排除项但系统不支持 owner match 时，透明过滤会暂停以保留这些应用的连通性。

### 启动阶段

| 阶段 | 文件 | 动作 |
| --- | --- | --- |
| Magisk 安装 | `customize.sh` → `scripts/init-data.sh` → `scripts/install-apk.sh` | 复制后端，初始化默认配置/规则，生成 Root CA（RSA 2048，10 年，`pathLen=1`）与 Intermediate CA（ECDSA P-256，5 年），构建初始 hosts，并尝试通过 `pm install -r` 安装/更新内置设置应用。 |
| post-fs-data | `post-fs-data.sh` → `scripts/init-data.sh` → `scripts/mounts.sh boot` | 初始化尚未完成的数据；bind mount hosts 与合并后的系统 CA 存储（`/apex/com.android.conscrypt/cacerts` 以及 `/system/etc/security/cacerts`），并把 Intermediate CA 写入每个 Android 用户的 `/data/misc/user/<id>/cacerts-added/`，保证 zygote 启动前生效。 |
| late_start service | `service.sh` → `scripts/init-data.sh` → `scripts/install-apk.sh` → `noad daemon` | 启动后台服务；每次异常退出最多等待 3 秒后重启，并先清理遗留防火墙链；同时重试安装/更新内置设置应用。 |
| 守护进程运行期 | `noad daemon` | 应用 iptables 链、监听配置/规则变化、自检、自动更新、24h 清理、将 hosts/CA 同步到 zygote 命名空间（Android 14+ 私有 APEX 挂载兼容）。 |

### Hosts 过滤

- 活动规则位于 `/data/adb/noad/hosts`，由 `noad hosts build` 合并 **基础规则 + 当前启用拦截规则集的缓存 + 自定义规则**，再按后缀剔除 **白名单与放行规则集** 后去重生成。每个规则集在 `source-cache/` 中有独立缓存（拦截与放行分别命名空间）；删除或停用一个规则集后，会立即用剩余规则集缓存重建 Hosts，同时更新放行列表。
- 通过 bind mount 生效，不修改系统分区；关闭 Hosts 时挂载干净的最小 hosts（`127.0.0.1 localhost` / `::1 localhost`）。
- 由于活动 `hosts` 同时是 bind mount 的源文件，Linux 不允许用 `rename` 原子覆盖（会返回 `EBUSY`）。后端会先尝试原子替换，遇到 `EBUSY` 时保留 inode 原地覆写，使已挂载到 `/system/etc/hosts` 的视图立即看到新规则。
- 采用 `0.0.0.0 domain` 与 `127.0.0.1 localhost` 格式，兼容 Android 解析器以及沿用 hosts 的应用。
- Hosts 文件是“域名级”规则；子域名不会自动跟随，但 DNS 过滤与 HTTPS SNI 过滤使用**后缀匹配**，会拦截子域名。

### DNS 过滤

- 规则匹配顺序：**先白名单，后拦截**；匹配域名本身及其父级后缀。
- 命中时返回 `NXDOMAIN`（所有查询类型）；未命中则把原始查询（含 EDNS）转发给配置的上游，支持 UDP 与 TCP 回退。
- 默认上游：`223.5.5.5`、`119.29.29.29`、`1.1.1.1`、`8.8.8.8`。
- 该功能在端口 53 上接管系统解析器以及自行发送 DNS 的应用；使用 **Private DNS (DoT)** 或应用内 **DoH** 的解析不会被端口 53 重定向捕获，但其后建立的 HTTPS 连接仍可能被 SNI 层做域名拦截。启用 VPN / 加速器兼容后，识别到的 VPN/加速器应用自身的流量会绕过透明 DNS/HTTPS 过滤；其他应用经 VPN 转发时仍会命中 NoAd 的 DNS/HTTPS 规则。无法识别 VPN 所属 UID 时，透明过滤会暂停以避免连接冲突。

### HTTPS / HTTP 过滤

| 模式 | 行为 | 证书 |
| --- | --- | --- |
| `off` | 不重定向 HTTP/HTTPS。 | 不需要 |
| `sni`（默认） | 读取 ClientHello 的 SNI，命中域名规则则直接断开；其它连接原样透明转发，不解密。 | 不需要 |
| `mitm` | 命中以下任一条件时不终止 TLS，直接透明转发：白名单命中、解密绕过命中、带 ECH、无 SNI/SNI 非合法域名、客户端 ALPN 非空且不含 `h2`/`http/1.1`、TLS 版本或密码套件与 NoAd 叶子证书不兼容、或该域名处于客户端证书拒绝后的自动回退期（24 小时并持久化）。其余连接由 NoAd Intermediate CA（由 Root CA 签发）即时签发每个域名的叶子证书（ECDSA P-256，14 天），TLS 版本/密码套件/ALPN 跟随客户端，原生支持 HTTP/2 与 HTTP/1.1（无 ALPN 按 HTTP/1.1 处理）转发请求，并应用 Host 域名规则与 URL 规则。 | 需要系统根 CA；Chromium 等应用另需用户证书库中间 CA |

- `sni` 模式的域名拦截与 `mitm` 模式的域名检查共用同一份 hosts/allowlist 规则；白名单优先。
- `mitm` 模式可额外检查 `url-rules.txt`。规则命中的请求返回 `403 Blocked by NoAd`。
- `mitm` 对所有可识别的 HTTPS 连接生效；TLS 版本（TLS 1.2/1.3）、密码套件与 ALPN 跟随客户端，支持 HTTP/2 与 HTTP/1.1；`url-rules.txt` 仍用于路径级拦截。客户端 ALPN 非空且不含 HTTP/2/HTTP/1.1 时会自动透明转发；无 ALPN 的客户端按 HTTP/1.1 处理。
- 如果客户端在解密握手时拒绝 NoAd 签发的证书（例如证书固定、自定义信任库或 CA 尚未被该应用看到），该域名会自动改为透明转发 24 小时并写入 `state/mitm-auto-bypass.json`，重启后仍生效；这样被固定的应用通常无需手动加入绕过列表，最多首次连接会失败一次。
- `https-bypass.txt` 只在 `mitm` 模式生效；如某个使用证书固定的应用在首次自动回退后仍无法恢复，可把其域名加入该列表或切回 `sni`。
- CA：安装时生成 Root CA（`data/certs/ca.crt`，RSA 2048，10 年）与 Intermediate CA（`data/certs/ca-intermediate.crt`，ECDSA P-256，5 年，由 Root CA 签发），叶子证书由 Intermediate CA 即时签发。Root CA 会**始终**合并到系统信任库，Intermediate CA 会写入每个 Android 用户的 `/data/misc/user/<id>/cacerts-added/`（用于 Chrome/Chromium 等用户证书链），即使用户当前只用 `sni` 模式也如此，以便随时切换 `mitm`。Root/Intermediate 私钥均仅 root 可读（`0600`）。卸载模块会清理系统挂载与用户证书库中的中间 CA；禁用模块时用户证书库中的中间 CA 会保留到卸载。
- 旧版本 NoAd 的 Root CA 限制了 `pathLen=0`，无法签发中间 CA；升级到 v1.0.17 时会自动轮换为新的 Root CA 与 Intermediate CA，CA 指纹会变化，系统/用户证书库信任仍由模块自动维护。
- 自动兼容 Android 14+ 的 Conscrypt APEX 证书路径，并在运行时把新的 hosts/CA 挂载传播到 zygote 的 mount namespace，使新孵化的应用进程能看到更新。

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
- **保护状态卡**：总开关、Hosts/规则数量、当前启用的防护项和运行状态。
- **防护**（每个防护卡片直接包含相关操作，不再集中放在“维护”）：
  - `Hosts 规则`：开关；卡片内提供 `Hosts 规则管理`（自定义 Hosts 与白名单）、`规则集订阅`、`立即更新 Hosts 规则`。订阅页内按“拦截规则 / 放行规则”分组，并分别提供“立即更新全部规则”。
  - `DNS 过滤`：开关。
  - `HTTPS 过滤`：开关；卡片内提供 `HTTPS 模式`（关闭 / 域名拦截 / 解密过滤）、`HTTPS 规则与解密绕过`、`导出 CA 证书` 与 `NoAd CA 信任状态`（系统根 CA 与用户证书库中间 CA）。解密会终止所有可识别的 HTTPS 连接，TLS 参数跟随客户端，并同时支持 HTTP/2 与 HTTP/1.1。
  - `VPN / 加速器兼容`：开关；检测到 VPN/加速器时按所属应用 UID 避让它自己的流量，其他应用继续受 DNS/HTTPS 过滤。
  - `广告缓存清理`：开关与 `立即清理广告缓存`。
  - 总开关关闭后，系统 hosts 切回干净版本，iptables 重定向全部撤销，定时清理暂停；配置会保留。
- **维护**：
  - `排除应用`：选择不经过 NoAd DNS/HTTPS 透明过滤的应用（Hosts 仍生效）；已开启排除的应用按名称排在顶部，未开启的应用按名称排在下方；支持按应用名称或包名搜索。
  - `运行日志`：查看最多 2000 行日志，包含后台守护进程、Hosts 规则更新、规则命中与未命中、挂载、应用安装、缓存清理、初始化与应用操作日志；新增的“命中”页显示逐条规则判定明细。搜索框会实时筛选当前日志并显示匹配行数，点击“清除”可恢复完整内容；点击右上角“刷新”重新读取，卡片右上角“复制”可复制当前筛选结果。App 自己的日志位于应用私有目录 `files/logs/app.log`。
- **今日统计**：DNS 拦截、HTTPS 拦截（含 SNI 和 URL 拦截）、HTTP 拦截（仅大于 0 时显示）、解密检查连接数、累计清理字节数。
- 从 Hosts 规则页或 HTTPS 规则页返回后会自动刷新状态。
- **关于**：显示模块版本；`检查更新` 优先读取发布资产 `update.json`（无该资产时回退到 `/releases/latest` 重定向，不调用 GitHub API）。发现新版本后显示当前版本、最新版本、更新包和可滚动的更新说明；点击“下载更新包”只会保存更新包到 `Download/NoAd`，不会自动安装。
- 支持深色模式（跟随系统）；整个 App 使用黑白灰配色，所有对话框、开关、卡片和底部操作表沿用 Material 3 组件样式。

### 规则编辑器语法

Hosts 规则页与 HTTPS 规则页共用以下规则格式（分别从对应防护卡片进入）：

### 规则编辑器语法

| 文件 | 格式 | 示例 |
| --- | --- | --- |
| 自定义 Hosts | hosts 行、裸域名或 ABP `\|\|domain^` | `0.0.0.0 ads.example.com`、`ads.example.com` |
| 域名白名单 | 每行一个域名，支持 `*.`、`@@\|\|domain^` | `example.com`（同时放行所有子域名） |
| HTTPS URL 规则 | `域名/路径模式`，`*` 匹配任意字符（含 `/`）；域名单独出现表示整域拦截；ABP 末尾 `^` 会转成路径前缀通配 | `example.com/ads/*`、`youtube.com/api/stats/ads*`、`\|\|example.com/ads^` |
| 解密绕过 | 每行一个域名（支持 `*.`/`@@\|\|` 写法）；仅对 `mitm` 生效 | `accounts.google.com` |

- 以 `#` 或 `!` 开头的行是注释；`rules install` 会校验每一行并返回中文行号错误，不会默默保存半份规则。
- 白名单优先于所有拦截规则。白名单中的域名也不会进入 URL 规则检查。
- URL 规则匹配的是请求路径（转义后的 path）加 `?query`，大小写敏感；主机名不区分大小写且按后缀匹配。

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
| `allowlist.txt` | 手动维护的域名白名单。 |
| `allowlist.generated.txt` | 由启用的放行规则集自动生成的放行列表（0600）；供 DNS/HTTPS/URL 规则判断及 Hosts 构建使用。 |
| `url-rules.txt` | HTTPS URL 规则。 |
| `https-bypass.txt` | HTTPS 解密绕过列表。 |
| `subscriptions.json` | 规则集订阅配置（0600）：`{"subscriptions":[{"name","urls","enabled","category"}]}`；`category` 为 `block`（拦截规则）或 `allow`（放行规则），旧数据缺省为 `block`；不存在时从旧 `sources.txt` / `sources-allow.txt` 自动迁移。 |
| `app-exclude.json` | 排除应用列表（0600）：`{"packages":["com.example.app", ...]}`；守护进程据此解析 UID 并插入防火墙绕过规则。 |
| `sources.txt` / `sources-allow.txt` | 由启用的拦截规则集 / 放行规则集生成的运行时规则源列表；每个规则集一行注释（名称）和一行 URL（镜像用 `\|` 分隔）。 |
| `cleanup-skip.txt` | 清理时额外跳过的包名（支持 `*`）。 |
| `certs/ca.crt`、`ca.key`、`ca.hash`、`ca-intermediate.crt`、`ca-intermediate.key`、`ca-intermediate.hash` | Root CA 与 Intermediate CA；私钥均 0600；hash 文件是 Android CA 存储使用的旧式 subject hash。Root 通过系统挂载生效，Intermediate 同时复制到每个用户的 `/data/misc/user/<id>/cacerts-added/`。 |
| `scripts/` | 运行时使用的 `mounts.sh`、`init-data.sh`、`noad-ctl.sh` 副本。 |
| `state/` | `runtime.json`、`hosts.json`、`stats.json`、`cleanup.json`、`mitm-auto-bypass.json`、`version` 等状态，以及锁文件。 |
| `run/daemon.pid` / `run/daemon.lock` | 守护进程 PID / 单实例文件锁。 |
| `log/` | 后端日志：`daemon.log`、`mount.log`、`init.log`、`hosts.log`、`clean.log`、`ca-init.log`、`install.log`、`apk-install.log`、`rule-matches.log`（规则命中与未命中明细，2 MiB 后轮换为 `rule-matches.log.old`）。App 自动更新/下载/配置等操作另写入应用私有目录 `files/logs/app.log`，可在 App “运行日志”的“应用”页查看。 |

### 配置键（`config.conf`）

| 键 | 默认 | 说明 |
| --- | --- | --- |
| `enabled` | `1` | 总开关。`0` 时 hosts 切回干净文件并撤销全部重定向（CA 与配置保留）。 |
| `hosts_enabled` | `1` | Hosts 规则开关。 |
| `dns_enabled` | `1` | DNS 过滤开关。 |
| `https_mode` | `sni` | `off` / `sni` / `mitm`。 |
| `vpn_compat` | `1` | VPN / 加速器兼容；按 VPN/加速器所属应用 UID 避让其自身流量，其他应用继续过滤；无法确定所属 UID 时暂停透明 DNS/HTTPS 过滤（Hosts 仍生效）。 |
| `cleanup_enabled` | `1` | 定时清理开关。 |
| `cleanup_interval_hours` | `24` | 清理间隔，1–720 小时；App 不暴露此高级项，可手动修改。 |
| `hosts_auto_update` | `1` | 是否自动更新 Hosts。 |
| `hosts_update_interval_hours` | `168` | 自动更新间隔，1–8760 小时。 |
| `dns_upstreams` | `223.5.5.5 119.29.29.29 1.1.1.1 8.8.8.8` | 空格分隔的 IP 列表，可带 `:端口`（最多 8 个）；不支持 IPv6 字面量以外的域名。 |

直接编辑后，可执行下列命令让守护进程立即重读（需要 root）：

```sh
export NOAD_DATA_DIR=/data/adb/noad NOAD_MODULE_DIR=/data/adb/modules/noad
sh /data/adb/modules/noad/scripts/noad-ctl.sh apply
```

### 规则集订阅与 `sources.txt` / `sources-allow.txt`

- 订阅配置由 App 的“规则集订阅”页面管理，保存在 `subscriptions.json`。每个规则集包含名称、一个或多个 URL、启用开关与分类 `category`（`block` 拦截规则 / `allow` 放行规则）；最多 64 个规则集，每个规则集最多 16 个地址。
- 订阅页分为“拦截规则”和“放行规则”两组，每组各有独立的“导入”入口，可分别新增规则集；规则集编辑页提供“放行规则（白名单）”开关。放行规则按域名后缀生效，高于拦截规则，对 Hosts、DNS、HTTPS SNI、URL 规则与 HTTPS 绕过均生效。
- “常用规则集”只保存第三方列表的订阅 URL，不内置规则内容；列表由第三方维护。拦截规则提供 AdAway、1Hosts Lite、StevenBlack Unified、HaGeZi Light / Normal / Pro；放行规则提供 HaGeZi Allowlist Referral 与 HaGeZi Allowlist URL Shortener。若某个上游地址或镜像失效，可在规则集编辑页自行修改。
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
| `sh .../noad-ctl.sh rules-get` | 以 JSON 返回四份规则文件内容。 |
| `sh .../noad-ctl.sh subscriptions-get` | 以 JSON 返回规则集订阅列表。 |
| `sh .../noad-ctl.sh subscriptions-set <file>` | 保存规则集订阅、生成 `sources.txt` / `sources-allow.txt`，并在删除/停用后立即按规则集缓存重建 Hosts 与放行列表（必要时迁移旧版聚合缓存）。 |
| `sh .../noad-ctl.sh logs-get <file>` | 返回指定日志文件末尾 2000 行（只接受 `log/` 下的 `.log` / `.log.old` 普通文件）。 |
| `sh .../noad-ctl.sh export-ca` | 导出 CA 到 `Download/NoAd-CA.crt`。 |
| 在 Magisk 模块页点“操作” | 执行 `action.sh`，立即清理缓存并输出摘要。 |

日志示例：

```sh
tail -n 80 /data/adb/noad/log/daemon.log
tail -n 40 /data/adb/noad/log/hosts.log
cat /data/adb/noad/state/runtime.json
```

---

## HTTPS 解密过滤：注意事项（请先读完再开启）

这是本模块中风险最高的功能，默认关闭（默认 `sni`）。现在解密会针对所有可识别的 HTTPS 连接生效（白名单、解密绕过、ECH、非 HTTP ALPN 与自动回退除外），并同时支持 HTTP/2 与 HTTP/1.1；开启前仍请理解：

1. **证书固定（Certificate Pinning）**：部分银行、支付、社交、Google/Apple 服务会在应用内校验服务器证书链，不信任任何用户/系统安装的第三方 CA。首次握手被客户端拒绝后，该域名会自动透明转发 24 小时并持久化（跨重启保留），让应用的下一次重试恢复。`https-bypass.txt` 预置了一组高风险的账号/支付/通讯域名，以及哔哩哔哩客户端相关域名；仍建议按需添加固定证书的域名。
2. **HTTP/2 支持**：解密模式向下游同时协商 HTTP/2 与 HTTP/1.1，并使用 Go 标准库的 HTTP/2 服务端与上游传输，不再只支持 HTTP/1.1。无 ALPN 的客户端按 HTTP/1.1 处理。
3. **QUIC/HTTP3**：HTTPS 过滤开启期间会拒绝 UDP 443，让浏览器和应用回退到 TCP。这是为了让 TLS 检查真正生效，但可能使某些强依赖 QUIC 的服务延迟增加。
4. **ECH**：ClientHello 带 Encrypted ClientHello 扩展时会直接透明转发，不做解密。
5. **TLS 1.3 early data、自定义 CA 校验、双向 TLS（mTLS）**：未做特殊适配；可能失败。证书固定会在握手失败后自动回退，但仍可能影响首次连接。
6. **CA 信任范围**：安装本模块后，NoAd Root CA 在系统范围内被信任，同时 NoAd Intermediate CA 会写入每个 Android 用户的 `/data/misc/user/<id>/cacerts-added/`（直到卸载模块清理），即使只使用 `sni` 模式也一样。没有 root 权限的第三方应用拿不到 CA 私钥（`/data/adb/noad/certs/ca.key`、`ca-intermediate.key` 均为 0600、由 root 的 `adb_data_file`/Magisk 目录保护）；但请自行评估威胁模型。禁用模块不会自动清理用户证书库中的中间 CA。
7. **App 的“解密检查”计数**：统计的是完成 TLS 终止的连接数，不代表每个请求都被修改或成功过滤；失败握手不计入。
8. **系统/安全应用**：连接 `accounts.google.com`、`android.clients.google.com`、`play.googleapis.com` 等已默认绕过；不要为了方便把所有域名都加入绕过列表，否则解密模式只剩 SNI 域名拦截的效果。

如果开启后仍遇到应用无法联网：先在 App 中切回“域名拦截”，或把对应域名加入“解密绕过”；确认不需要解密后再关闭开关。也可以查看 `/data/adb/noad/log/daemon.log` 中的“HTTPS 解密握手失败，暂时绕过该域名”记录来判断是哪个域名触发了回退。

第三方哔哩哔哩客户端（如 PiliPlus）：排除应用会按 UID 绕过 DNS/HTTPS 透明过滤；v1.0.10 起解密握手失败会自动回退为直连，v1.0.11 补充了从应用数据目录属主解析 UID 的后备路径，并在未能解析 UID 时在 App 中提示，v1.0.12 起解密模式原生支持 HTTP/2 并对可识别的 HTTPS 连接全量生效。v1.0.13 起默认绕过 `bilibili.com`、`biliapi.com`、`biliapi.net`、`bilivideo.com`、`bilivideo.cn`、`hdslb.com`、`bilibili.tv`、`bilibili.cn`，并在升级时向已有 `https-bypass.txt` 一次性追加缺失项（之后仍可在“规则管理”中删除）。v1.0.17 起证书拒绝后的自动回退延长到 24 小时并持久化，TLS 参数跟随客户端，并新增用户证书库中间 CA。若排除或绕过后仍无法联网，请查看 App 的运行日志，并确认自定义 Hosts 规则是否拦截了该应用需要的 API/CDN 域名。

---

## 构建

### 依赖

- Go 1.22+（后端仅使用 Go 标准库，`CGO_ENABLED=0` 交叉编译）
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
tools/make_update_manifest.py --tag v1.0.18 --notes release-notes-v1.0.18.md --dist dist

# 离线重算内置 hosts 基础表（使用 assets/ 中的快照）
tools/rebuild_base_hosts.sh
```

- 默认从 `ANDROID_SDK_ROOT`/`ANDROID_HOME` 或 `~/Android/Sdk` 查找 `platforms/android-*/android.jar` 与最新的 `build-tools`。也可用环境变量覆盖：`ANDROID_JAR`、`BUILD_TOOLS`、`AAPT2`、`ZIPALIGN`、`D8_JAR`、`APKSIGNER_JAR`。
- **签名密钥不随仓库分发。** 构建签名 APK 时，通过环境变量 `KEYSTORE` / `KS_PASS` / `KEY_ALIAS` / `KEY_PASS` 提供密钥，或复制 `tools/keystore.properties.example` 为 `tools/keystore.properties` 并填写本地密钥信息（该文件已被 `.gitignore` 排除）。要维持已有安装的升级兼容性，后续版本必须使用与旧版本相同的签名证书；请自行安全保管密钥。
- App 的版本检查优先读取发布资产 `update.json`，不会请求 `api.github.com`；发布新版本时需使用 `tools/make_update_manifest.py` 生成该文件并上传到对应 GitHub Release，同时上传 `SHA256SUMS-<tag>.txt` 供旧版本回退校验。
- 构建脚本面向 Linux/macOS 主机。如果 Android build-tools 只有 x86_64 二进制而主机是 ARM64，可用 `qemu-x86_64-static` 包装 `aapt2` 和 `zipalign`，并通过环境变量传给 `build_apk.sh`；普通 x86_64 主机可直接使用 SDK 的 build-tools。
- App 使用纯平台 API（无 AndroidX、无 Gradle），以 `aapt2 + javac + d8 + apksigner` 直接构建；Material 3 风格由项目内自绘组件实现（顶部应用栏、Material 开关、对话框、底部操作表、卡片与行动区），不引入 Material Components 库。
- APK 版本号/版本名从 `module/module.prop` 读取（当前 `118` / `1.0.18`；这是 app 的 `versionCode`，与模块的 `versionCode` 相同以便对齐）。模块版本为 `1.0.18`。

### 目录结构

```text
.
├── app/                  Android 设置应用源码与图标资源（无 AndroidX）
│   ├── src/com/noad/app/
│   ├── res/
│   └── AndroidManifest.xml
├── backend/              Go 后端（hosts/DNS/HTTPS/防火墙/清理/守护进程）
├── module/               Magisk / KernelSU 模块源文件（最终会打成 ZIP）
│   ├── config/           默认配置、规则源、基础 hosts、URL/绕过规则
│   ├── scripts/          init-data.sh、mounts.sh、noad-ctl.sh、abi.sh
│   ├── bin/<abi>/noad    交叉编译后端
│   └── system/priv-app/NoAd/NoAd.apk
├── assets/               原始图标与规则源快照（用于重新生成）
├── docs/                 图标预览
├── licenses/             第三方许可证全文（规则源、Go、Material Icons、Apache）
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

- 后端自动化测试（`go test ./...`）覆盖：域名解析/规则严格校验/白名单优先级、URL 通配规则与 URL 规则域名范围、规则命中明细（Hosts/白名单/URL 规则）、规则判定日志格式与 2 MiB 轮换、DNS 命中/转发日志且跳过自检、HTTP/HTTPS/SNI 判定日志、hosts 离线构建、hosts 被 bind mount 占用时的原地更新回退、hosts 失败日志、日志尾部读取/路径校验、规则集订阅迁移/校验/保存、规则集分类（拦截/放行）、分类源文件与独立缓存、放行规则后缀生效及 URL 规则放行优先、规则集独立缓存及删除/停用后的即时重建、旧版聚合缓存迁移、缓存清理安全边界、远端失败时保留规则集缓存、VPN 接口/所属包与 UID 识别、VPN 绕过规则顺序、排除应用包名校验、应用数据目录 UID 解析、防火墙绕过规则、广告缓存识别与真实临时目录清理、DNS 服务器拦截与转发、TLS ClientHello/ALPN/版本/密码套件解析、HTTPS `sni` 透传、全量 `mitm` 解密与 URL 拦截（含 HTTP/2 与无 ALPN 客户端）、客户端拒绝证书后自动回退、HTTP 明文 URL 过滤、旧版 CA 轮换与中间证书链、用户证书库检测、TLS 参数跟随、自动回退持久化。
- 真实规则源下载测试（`NOAD_NET_TEST=1`）覆盖了 AdAway 拉取与合并；生产默认源中的 1Hosts jsDelivr/GitHub 镜像逻辑与其一致。
- APK 已通过 `apksigner verify`（v2/v3）与 `aapt2 dump badging` 检查。
- 模块 ZIP 已通过 `unzip -t` 完整性检查。
- **尚未完成**：由于交付环境没有 root 运行时，未在本机或真机上执行“刷入 ZIP → 自动安装 APK → 重启 → 系统 CA 信任 → 桌面 App 启动”的端到端验证，也未在真机上验证 App 内更新包下载与保存、运行日志读取、订阅页网络流程、拦截/放行分类导入与放行规则网络流程、VPN / 加速器共存、排除应用页面、Android 用户证书库（`/data/misc/user/<id>/cacerts-added/`）的写入/清理，以及 hosts 挂载失败后的卸载重试逻辑。Android 14+ 的 APEX 证书挂载、用户证书库兼容性、zygote 命名空间传播与不同 OEM 的 iptables/mount 行为是本项目最需要在真机上确认的部分。建议先在可恢复的测试设备上刷入，并保留 root 管理器的模块禁用/卸载能力。

---

## 已知限制

- 安装脚本已针对 **KernelSU** 的 `0644` 解压流程调整，同时保留 **Magisk** 支持；内置 APK 由安装脚本在刷入/开机时通过 `pm install -r` 安装/更新，若要让 `system/priv-app` 中的内置 App 直接以系统应用挂载，可安装 metamodule（例如 meta-overlayfs）。尚未在 KernelSU/APatch 的多种设备上完成运行期端到端验证。
- DNS 过滤只处理端口 53：Private DNS（DoT 853）、应用内 DoH、非标准 DNS 端口可绕过它；启用 VPN 兼容时，VPN 的 DNS 流量会被主动避让。HTTPS SNI 过滤仍能对 TCP 443 连接做域名拦截，但 DoH 解析本身不会被端口 53 规则捕获。
- **排除应用**只绕过 NoAd 的 DNS 与 HTTP/HTTPS 透明过滤，无法绕过系统级 Hosts 挂载；被排除的应用仍会按 Hosts 规则解析或拦截域名。排除依赖 `xt_owner`（owner match）与可识别的包名/UID 映射；UID 解析依次尝试 `packages.list`、`/proc` 数据和应用数据目录属主，仍无法解析时会在 App 中提示。有排除项且系统不支持 owner match 时会暂停透明过滤以保留连通性。
- 解密模式会对所有可识别的 HTTPS 连接生效，并原生支持 HTTP/2 与 HTTP/1.1；TLS 参数跟随客户端，白名单、解密绕过、ECH、非 HTTP ALPN 与自动回退的连接直连。被解密域名遇到证书固定/拒绝证书时会自动回退 24 小时并持久化，但首次连接仍可能失败；mTLS 与自定义 CA 校验未做特殊适配。默认的 `sni` 模式无此问题（只做域名级 SNI 过滤）。
- 清理功能依赖目录/文件名的启发式匹配，可能漏掉用随机名/首字母缩写且不在特征表里的 SDK 缓存，也可能删除名为 `ads` 的普通缓存目录（仅限 `cache` 内）。可通过 `cleanup-skip.txt` 排除整包。不清理 `files/`、`databases/`、`shared_prefs/`。
- 只过滤本机（OUTPUT）流量，不对热点/网络共享的其它设备做透明代理。
- 设备若缺少 `iptables`/`ip6tables`、`xt_mark`、`SO_MARK` 权限或相关内核能力，DNS/HTTPS 重定向会被自动停用并在 App 中提示；Hosts 与清理仍可用。IPv6 netfilter 不可用时会退化为只过滤 IPv4。VPN 兼容依赖可识别的接口名、`dumpsys`/`packages.list` 权限和 `xt_owner`（owner match）；无法确定 VPN 所属 UID 或缺少 owner match 时，启用 VPN 期间会暂停透明过滤。
- 204,528 条基础规则会在守护进程中解析为内存结构（约几十 MB 量级），极低内存设备可能在加载时被系统回收；此时服务循环会重启后端，必要时可精简 `hosts.base` 或改用更小的规则源。
- 页面布局为固定竖屏；横屏/折叠屏大屏未专门适配。
- 本机 CA 被系统信任时，所有应用都会信任它；启用模块即表示你接受这一安全权衡。
- App 内版本更新优先访问发布资产 `update.json`（旧版本没有该资产时回退到 `/releases/latest` 重定向），不调用 GitHub API；仍需要仓库公开且设备能访问 GitHub Releases。网络不可用时仍可手动下载 ZIP 刷入。更新包只保存到 `Download/NoAd`；App 不会自动安装，需由用户在 KernelSU/Magisk 中手动刷入并重启。
- 规则集订阅的实际下载由 root 后端执行；同一规则集的多个镜像按配置顺序尝试，失败时保留该规则集已有缓存。放行规则以域名后缀匹配，对 Hosts、DNS、HTTPS SNI 与 URL 规则检查均优先于拦截规则。旧版聚合缓存首次迁移需要联网刷新剩余启用的规则集（最多 60 秒）；如果网络不可用，首次删除/停用会同时移除无法归属的旧远程规则，之后需手动更新恢复其余规则集。
- 酷安信息流推广内容由 `api.coolapk.com` 的 JSON 正文返回，Hosts / URL 规则无法在不破坏正文的情况下去除；本版本在解密模式下内置了酷安接口的字段级过滤。其他应用的信息流推广若同样由自身 API 返回，仍需要单独适配响应改写，不能通过通用 URL 规则自动移除。

---

## 更新日志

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
- 提交贡献即表示同意以项目的 MIT 许可证发布；请勿提交签名密钥与设备凭据。

## 许可证与致谢

- NoAd 原始代码、文档和项目自有图标：MIT（见 [LICENSE](LICENSE)）。
- 第三方规则、界面图标、Go 运行时等完整声明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)；许可证全文位于 [`licenses/`](licenses/)。
- 基础规则来源：
  - [1Hosts (Lite)](https://github.com/badmojr/1Hosts) — Mozilla Public License 2.0；许可证全文见 `licenses/LICENSE-1Hosts.txt`。
  - [AdAway default blocklist](https://adaway.org/hosts.txt) — Creative Commons Attribution 3.0；许可证全文见 `licenses/LICENSE-AdAway.txt`。
  - [StevenBlack/hosts](https://github.com/StevenBlack/hosts) — MIT（常用规则集预设）。
  - [HaGeZi DNS blocklists](https://github.com/hagezi/dns-blocklists) — GPL-3.0（常用规则集预设）。
- 规则在运行时从规则集订阅生成的 `sources.txt` / `sources-allow.txt` 中配置的地址下载；`assets/` 保留了构建时使用的快照。若再分发本模块，请保留上述署名与许可证。
- 图标原图由项目所有者提供，随项目以 MIT 许可证发布；裁剪、去白底透明化后用于 Android 自适应/传统启动图标与文档预览（见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)）。
