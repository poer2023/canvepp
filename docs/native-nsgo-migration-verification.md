# Canvepp 0.6.13 NSGo 迁移验收

2026-11-23。macOS arm64 与 Windows x64（.22）均已安装 0.6.13。桌面源码位于 `native/`，使用 Go 1.27.3 与 NSGo 0.2.0。应用沿用 `app.canvepp.native`、原安装位置、原资料目录和 `canvepp://` 入口。React 与 MyGo 源码已归档。

## 正式安装与资料

| 验证项 | Mac | Windows .22 |
| --- | --- | --- |
| 已安装版本 | 0.6.13，实际启动及应用标识通过 | 0.6.13，安装登记与交互会话中的运行版本一致 |
| 资料库 | 8 张画布，20 份原始素材文件 | 8 张画布，35 份原始素材文件 |
| 数据比对 | 画布、素材、历史、回收站及模型配置的指纹一致 | 同项指纹一致，安装二进制与实机候选二进制指纹一致 |
| 回滚 | 已验证 0.6.11 应用包和资料备份 | 已验证 0.6.11 程序与资料备份，导出原安装登记 |
| Go 回归 | 79 项通过，`-race` 和 `go vet` 通过 | 79 项通过，含系统凭据跨进程保存、读取和清理 |
| Codex | 正式包连到已登录订阅，生图能力可用 | 同样通过 |

[Mac 资料比对](../artifacts/canvepp-0.6.13-nsgo/mac/library-final.json) · [Windows 安装记录](../artifacts/canvepp-0.6.13-nsgo/windows/installed.json) · [Windows 启动记录](../artifacts/canvepp-0.6.13-nsgo/windows/installed-running.json)

## 实机验证

- Mac 用 1000 × 680 pt 的隔离窗口检查空画布和设置，用正式资料库确认 1440 × 900 pt 启动。通用、数据和快捷键页面可切换，深色模式正常。宽度变化的回归会检查侧栏展开和收起经过中间帧。[Mac 空画布](../artifacts/canvepp-0.6.13-nsgo/mac/home.png) · [深色设置](../artifacts/canvepp-0.6.13-nsgo/mac/settings-data-dark.png)
- Windows 点击关闭按钮隐藏主窗口，左击托盘图标在同一进程恢复，右击选择退出后进程结束。实机测试同时覆盖了图标处于系统溢出区的情况。[托盘记录](../artifacts/canvepp-0.6.13-nsgo/windows/final-tray.json)
- Windows 在记事本、Chrome 网页输入框和地址栏完成三击空格验证。双击保留原窗口，三击把焦点交给助手输入框，Esc 收起。Steam 安装路径模拟窗口保留焦点，助手保持隐藏。[记事本](../artifacts/canvepp-0.6.13-nsgo/windows/final-hotkey.json) · [Chrome](../artifacts/canvepp-0.6.13-nsgo/windows/final-hotkey-browser.json) · [游戏路径模拟](../artifacts/canvepp-0.6.13-nsgo/windows/game-exclusion.json)
- Windows 从资源管理器拖入一张图片，资料库写入一条图片记录及对应原图。空格预览保持 320 × 180 px 的测试图片原尺寸。文稿内容高度约为工作区的四分之三，PDF、Word 和长文本均可滚动，实机看到 PDF 第 2 页和 Word 第 3 页。四种预览都能用 Esc 关闭。[拖放](../artifacts/canvepp-0.6.13-nsgo/windows/final-drag.json) · [预览记录](../artifacts/canvepp-0.6.13-nsgo/windows/final-quicklook.json) · [PDF 第 2 页](../artifacts/canvepp-0.6.13-nsgo/windows/02-canvepp-qa-after.png) · [Word 第 3 页](../artifacts/canvepp-0.6.13-nsgo/windows/03-canvepp-qa-after.png)
- Windows 已运行实例接收生成通知链接，返回对应图片所在画布。第二个进程完成转交后退出。[通知链接记录](../artifacts/canvepp-0.6.13-nsgo/windows/warm-link.json)
- Mac 在隔离画布提交一次真实订阅生图。实际运行模型为 GPT-6.2 Sol，推理强度为中等，服务端返回临时会话。两个等待帧有方格变化。结果写入唯一的原占位节点，关闭应用实例后 SQLite 仍保持同一节点和结果。[等待帧一](../artifacts/canvepp-0.6.13-nsgo/mac/generation-wait-a.png) · [等待帧二](../artifacts/canvepp-0.6.13-nsgo/mac/generation-wait-b.png) · [实机结果](../artifacts/canvepp-0.6.13-nsgo/mac/live-generation-after-close.json)

回归用例还覆盖选中已有图生成独立节点与连线、并行和串行调度、取消和保存恢复、模型持久化、旧库导入、备份、历史与回收站。Pinterest、Eagle 与 Adobe 的外部交互以接口和桥接用例覆盖，真实生图为此次记录的一次订阅请求。

[验收范围](native-nsgo-migration-acceptance.md) · [桌面构建说明](../native/README.md)
