# NoAd 故障排查

## FinaSU / KernelSU 中模块消失

1. 先完整重启一次设备。
2. 检查 `/data/adb/modules/noad/module.prop` 和 `/data/adb/modules_update/noad/module.prop`。
3. 查看 `/data/adb/noad/log/init.log`、`mount.log` 和 `daemon.log`。
4. 不要先删除 `/data/adb/noad`，其中包含用户规则和配置。

## 首页显示 Hosts 挂载异常

这通常表示发现外部或多层 Hosts 挂载。先关闭其他修改 `/system/etc/hosts` 的模块并重启，再在 NoAd → 规则中重新应用 Hosts。

## 应用无法自动升级

v1.6.0 使用 `com.noad.app`。若曾安装过不同签名或预览包，应用迁移可能清除旧应用私有数据，但不会删除 `/data/adb/noad`。API Key、主题和应用私有日志应在升级前备份。

## DNS 过滤异常

- 确认网络已连接。
- 在“规则 → DNS 上游”逐个测试上游。
- 检查是否启用了 Private DNS、应用内 DoH 或 VPN；这些流量可能绕过端口 53。
- 查看 App 的“运行状态与诊断”页面，导出脱敏报告。

## 导出诊断信息

诊断报告只包含模块版本、服务状态、规则数量、DNS/Hosts 错误和统计摘要，不包含 API Key、完整访问日志或订阅认证信息。
