# 开发与发布

## 本地构建

需要 Go 1.27.4、JDK 17、Android SDK Platform 34、aapt2、D8、zipalign 和 apksigner。

```bash
./tools/build_all.sh
```

构建脚本会编译 `arm64-v8a`、`armeabi-v7a` 和 `x86_64`，生成模块 ZIP、APK、SHA256 校验文件和 `update.json`。

## 测试

```bash
cd backend && go test ./... && go vet ./...
cd .. && bash tools/test_finasu.sh
```

发布前必须验证：

- 三架构 ELF 类型和后端版本。
- APK 包名、versionCode、签名及模块内 APK 哈希。
- ZIP 完整性和脚本 Shell 语法。
- 更新清单中的每个资产摘要。
- 真机覆盖安装、重启、规则更新和卸载流程。

## 版本策略

- `v1.5.x`：稳定性和后端优化。
- `v1.6.x`：App 诊断和统一体验。
- 正式 Release 发布后不覆盖同一标签；修复必须递增版本号。
- 签名私钥只能放在本地安全目录或 CI Secret，不能进入仓库或聊天记录。
