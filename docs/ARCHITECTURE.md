# NoAd 架构说明

## 数据流

```text
NoAd App
  └─ su → /data/adb/noad/scripts/noad-ctl.sh
       └─ /data/adb/noad/bin/noad
            ├─ Hosts 构建与缓存
            ├─ AdGuard URL Filter 规则引擎
            ├─ DNS 上游客户端与响应缓存
            ├─ iptables DNS 重定向
            ├─ VPN / 应用排除检测
            └─ 统计、日志与定时清理
```

## 运行目录

- `/data/adb/modules/noad/`：只读模块文件、三个架构后端和设置应用。
- `/data/adb/noad/`：用户配置、规则缓存、Hosts、状态、日志和统计。
- `/data/adb/noad/state/`：运行状态、锁、规则元数据和清理状态。
- `/data/adb/noad/log/`：模块日志；不得包含 API Key。

## 安全原则

1. 规则更新失败时保留上一份有效规则。
2. 发现外部或多层 Hosts 挂载时不强制卸载。
3. 配置和状态使用临时文件原子写入，并对配置保存加锁。
4. DNS 规则判定缓存不存储 IP，不改变 DNS TTL；规则引擎重载时缓存失效。
5. 设置应用只通过固定控制脚本访问 Root 能力。
