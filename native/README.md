# Canvepp 桌面端

应用使用 Go 1.27.3 与 NSGo 0.4.0。macOS 和 Windows 共用画布、生成、资料库和设置代码。两端继续使用 `app.canvepp.native`、`CanveppNative` 资料目录和 `canvepp://` 链接。

## iPhone 连接

iPhone 应用也使用 Go + NSGo，入口在 `iphone/`。Windows 打开「设置 → 通用 → 连接 iPhone」，开启连接并生成配对邀请。手机扫码或粘贴邀请后，打开需要的画布。桌面开启时可留在托盘；电脑进入睡眠后，手机需等电脑恢复才能提交指令。

局域网直连使用 TCP 48371。首次使用时允许 iPhone 的本地网络访问，并在 Windows 为 Canvepp 放行信任的专用网络。Bonjour 发现使用 UDP 5353。外出访问时两台设备需能通过同一 Tailscale 私网互访；可使用这台电脑的私网地址。桌面设置中可以撤销已配对的设备。

在具有 Xcode 和 iOS SDK 的 Mac 上，从 `native/iphone` 构建手机端。

```sh
go tool nsgo build -target ios
go tool nsgo build -target ios_simulator
```

真机安装需要用适用的 Apple 签名与描述文件签署。产品行为和验收场景见 [iPhone 画布与语音控制 PRD](../docs/iphone-companion-prd.md)。

## 构建与测试

进入本目录后运行相应命令。macOS arm64 构建需要 Xcode 命令行工具，Windows x64 安装包需要 NSIS。

```sh
go test -race ./...
go vet ./...
./scripts/build-macos.sh
./scripts/build-windows.sh
```

应用包和安装程序位于 `dist/`，内含固定版本的 Codex CLI。构建脚本把固定版本的 SDK 和桌面适配补丁放在临时目录，用于原生拖放、指针和滚轮事件、便签文本输入和热键，以及 Windows 窗口线程调用。Go 模块缓存可供普通测试直接使用。

## 资料

「设置 → 数据」可以导入旧画布或恢复备份。恢复备份时选择新的资料库目录。在测试环境中可以用 `--data-dir` 启动独立资料库，或从命令行导入原 React 资料。

```sh
go run . --import-only --data-dir /path/to/test-library --import-legacy ../.data
```

[验收范围](../docs/native-nsgo-migration-acceptance.md) · [实机验证](../docs/native-nsgo-migration-verification.md)
