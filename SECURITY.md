# 安全政策

## 支持的版本

| 版本 | 支持 |
| --- | --- |
| 1.5.x（最新发布） | ✅ |
| 更早版本 | ❌ |

## 报告漏洞

请不要在公开 Issue 中披露可被利用的漏洞细节、签名密钥或设备凭据。
请使用 GitHub 的私密漏洞报告功能：

- 打开本仓库的 **Security → Report a vulnerability**：
  https://github.com/waltzofthetornado/NoAd/security/advisories/new
- 如无法使用该入口，可在非公开渠道联系维护者，并只提供必要的复现信息。

报告时建议包含：影响的版本与设备/Android 版本、问题描述、复现步骤、影响范围，以及你认为可行的修复方向。
在修复发布前请不要公开 PoC。

## 安全边界

NoAd 会请求系统级 root 权限，才能修改 hosts、配置 iptables/DNS 与系统清理。模块
不再使用证书，也不再执行 HTTPS 解密或 HTTPS 过滤；当前仅保留 Hosts 与 DNS 过滤
（DNS 使用 AdGuard 的 dnsproxy + URL Filter 核心，并复用 AdBlock Pro 上游组件）。升级时会尝试清理旧版本生成的 CA 私钥并
撤销相关系统/用户证书信任。请在可恢复的设备上安装并自行评估 root 模块的风险。

域名 AI 解析功能由用户自行配置 OpenAI Chat Completions 兼容 API。API Key 保存在 NoAd 设置应用的私有 SharedPreferences；只有用户主动点击解析时，域名与提示内容才会发送到该 API。请只使用可信的 API 服务，并了解其计费与数据处理政策。

官方仓库不包含 APK 签名密钥、设备凭据、AI API Key 或桥接 token；本地构建需要提供自己的签名密钥。
