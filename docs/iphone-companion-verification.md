# iPhone 与 Windows 画布联调

2026-12-01 · iPhone 0.1.0 · Windows 0.6.13 · [产品需求](iphone-companion-prd.md)

## 已验证的用户流程

| 场景 | 观察到的结果 |
| --- | --- |
| 手机配对并打开画布 | 从 NSGo 手机应用入口接收一次性链接，经真实 TLS 连接临时桌面服务。打开目录中的画布后，参考栏显示桌面当前选中的 A，缩略图由服务按素材版本传回。桌面端到端回归另从真实邀请生成二维码、解码图像，并用解出的链接完成配对。 |
| 桌面或手机选图 | 手机 320 点宽视图中按顺序点选两张图后显示 A、B。双指缩放保持选区。浏览另一张画布时，桌面保留原视口。桌面设置中的配对码可解码，配对链接可键盘复制，撤销设备会终止该设备的事件流。 |
| 说出提示词并生成 | 将“保留瓶身，把背景换成雾蓝色。横版三比二，宽一千五百三十六，生成两张”作为最终转写。提示词保留“保留瓶身，把背景换成雾蓝色”，桌面为录音开始时的参考版本创建两张 1536 × 1024 的结果卡和相应连线。转写中途改选其他图不改变这次引用。 |
| 断线和重启 | 手机按原指令编号查回已受理的两项任务。重开桌面资料库后重试，返回同一批次。两个桌面进程竞争领取同一任务时仅一个成功领取，导入资料库副本不会重放旧任务。 |

联调通过真实的 Go 客户端、HTTPS/WSS、桌面生成队列和临时 SQLite 资料库执行。图像服务用本地测试服务返回图像，语音识别后的流程使用中文转写样本。截图由 macOS 上的原生 NSGo 测试窗口渲染。桌面截图中的二维码为无效测试样例。

[桌面配对设置](../artifacts/iphone-companion/ui/desktop-iphone-pairing.png) · [手机配对](../artifacts/iphone-companion/ui/iphone-pairing.png) · [手机读取桌面选图](../artifacts/iphone-companion/ui/iphone-connected-canvas.png) · [口述草稿与参数](../artifacts/iphone-companion/ui/iphone-prompt.png) · [小屏深色画布](../artifacts/iphone-companion/ui/iphone-companion-workspace-dark.png)

## 构建与回归

- 从 `native/` 运行 `go test -race ./...` 和 `go vet ./...`。桌面端到端回归为 `TestCompanionPhoneToDesktopAndBack`，手机客户端入口回归为 `TestPairingOpensSelectedDesktopImage`。触控、冻结参考和回执恢复用例位于 [phone_test.go](../native/iphone/phone_test.go)。
- Windows 项目打包脚本生成 NSIS 安装包和便携 ZIP。已校验 ZIP 内容及其中主程序的 x86-64 PE 头。[安装包](../artifacts/iphone-companion/windows/CanveppNative-0.6.13-windows-x64-setup.exe) · [便携包](../artifacts/iphone-companion/windows/CanveppNative-0.6.13-windows-x64.zip)
- NSGo 生成 iOS arm64 IPA 和 iOS Simulator arm64 应用。已核对平台、最低系统 iOS 15、包标识、配对链接协议，以及相机、麦克风、语音和局域网权限声明。真机 IPA 尚未签名。[iPhone IPA](../artifacts/iphone-companion/ios/releases/canvepp-0.1.0-ios.ipa) · [模拟器应用](../artifacts/iphone-companion/simulator/Canvepp.app)

## 实机验收

本轮环境没有可运行的 iOS 模拟器或已连接的测试 iPhone。以下操作尚待在已签名的 iPhone 应用与实际 Windows 电脑之间验收。

1. Windows 在「设置 → 通用 → 连接 iPhone」打开开关。在受信任的专用网络放行 Canvepp，手机允许本地网络访问后扫码。验证桌面点图和手机点图均能同步，再将桌面窗口收至托盘。
2. 在手机目录点麦克风沿用电脑选图，或在手机画布按住图片说出上例。用真实麦克风检查最终文本、参数、额度渠道和回到原画布的实际生成结果。
3. 已配对的两台设备均接入同一 Tailscale 私网后，让 iPhone 从 Wi-Fi 切到蜂窝，查回同一批次。验证电脑休眠时保存草稿、电脑恢复后显式提交，以及撤销配对后的访问状态。
