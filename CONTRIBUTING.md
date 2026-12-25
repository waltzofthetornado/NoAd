# 参与贡献

感谢你愿意改进 NoAd！提交 Issue 或 Pull Request 前，请先阅读本节和 [SECURITY.md](SECURITY.md)。

## 开始之前

- 先搜索现有 Issue，重复问题请补充到已有 Issue 中。
- 一个 PR 尽量只解决一个问题；行为变更请同时更新测试和文档。
- 不要提交任何签名密钥、API Key、设备凭据、个人身份信息或本机运行日志。
  签名密钥只能放在本地，或通过 CI/构建环境的 Secret 注入。

## 构建与测试

项目包含 Go 后端、纯 Android SDK 构建的 Java 设置 App 与 Magisk / KernelSU 模块脚本；
App 不使用 AndroidX / Gradle。依赖：Go 1.27.4+（后端依赖通过 `backend/vendor/` 提供）、JDK、Android SDK（platform 与 build-tools）、`zip`。

```sh
# Go 单元测试
cd backend && go test ./...

# 包含真实规则源下载的测试（需要网络，默认不运行）
cd backend && NOAD_NET_TEST=1 go test -run TestFetchHostsNetwork -v .

# 构建后端 / APK / 模块 ZIP
tools/build_all.sh

# 仅构建某一部分
tools/build_backend.sh
tools/build_apk.sh
tools/package_module.sh
```

- `tools/build_all.sh` 需要环境变量提供 Android SDK 路径与签名配置，细节见 [README.md](README.md) 的“构建”章节。
- Go 代码提交前请运行 `gofmt`。
- 脚本修改后请至少运行 `sh -n module/*.sh module/scripts/*.sh`。
- 提交前建议运行 `go test ./...`、`gofmt -l backend`、`go vet ./...`，并运行 `tools/build_backend.sh` 确认三架构编译通过。

## 代码约定

- 后端新增行为应补充 Go 测试；涉及规则、缓存、防火墙或 DNS 核心的改动需要覆盖失败与回退路径。
- App 使用平台 API 自绘 Material 3 风格组件，不引入 AndroidX/Gradle；请沿用现有 `Ui`、`MaterialDialog`、`MaterialSwitch` 等组件。
- 修改 `module/module.prop` 的版本号时，同步更新 `backend/util.go` 中的 `Version`。
- 用户可见改动请更新 README 的“功能一览”“App 使用”和“更新日志”。

## 许可证

NoAd 原始代码以 MIT 许可证发布；提交贡献即表示你同意以相同许可证发布你的贡献。
`backend/abp/` 下保留的 AdBlock Pro 上游组件遵循 GPL-3.0-only；DNS 核心使用 AdGuard dnsproxy（Apache-2.0）与 urlfilter（GPL-3.0-only）。第三方规则、图标与 Go 运行时声明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
