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

## 迁移收尾复验

基线提交为 `dc761dd`。收尾构建使用两端各自的隔离资料库验证，Mac 和 Windows 运行的最终候选二进制与对应发行压缩包一致。[构建指纹](../artifacts/canvepp-nsgo-parity/final-packages.sha256)

- Mac 实际输入两行文字，切换页面和重开资料库后内容仍在。拖动文字节点位移为 57 × 34 pt，系统编辑菜单的撤销、重做和文本框内撤销均通过。侧栏折叠前后的画布宽度为 790、982、790 pt。窄窗口搜索保留 Esc 前的过滤条件，清除后恢复结果，三个设置页均可打开。[Mac 输入与设置](../artifacts/canvepp-nsgo-parity/mac/workspace.json) · [Mac 交互与落盘](../artifacts/canvepp-nsgo-parity/mac/menu-physical.json)
- Windows 复验关闭到托盘、同进程恢复、右键退出和资源管理器实拖导入。托盘溢出区的真实点击已通过。最终构建用候选实例自己的 Windows 托盘通知回调确认恢复，随后从实际托盘菜单退出。七种快速预览样本覆盖小图、长图、宽图、PDF、横纵 Word 和长文本。图像等比适配工作区，文稿能滚到后续页，Esc 返回资源管理器。[托盘实机点击](../artifacts/canvepp-nsgo-parity/windows/tray-first.json) · [最终构建托盘回调](../artifacts/canvepp-nsgo-parity/windows/latest-tray-callback.json) · [拖放](../artifacts/canvepp-nsgo-parity/windows/menu-file-drag.json) · [文件预览](../artifacts/canvepp-nsgo-parity/windows/final-geometry.json)
- Windows 三击空格验证覆盖记事本、Chrome 正文和地址栏、资源管理器有选择的列表和地址栏、终端、普通文件对话框，以及 Canvepp 的画布、目录、图库、回收站和设置。确认助手显示、输入区焦点和 Esc 收起。单击和双击保留原行为，长按、修饰键和跨窗连击不触发。游戏排除沿用 Steam 安装路径的模拟窗口结果。[Chrome](../artifacts/canvepp-nsgo-parity/windows/final-hotkey-browser.json) · [资源管理器与负例](../artifacts/canvepp-nsgo-parity/windows/matrix-shell.json) · [终端](../artifacts/canvepp-nsgo-parity/windows/matrix-terminal.json) · [对话框](../artifacts/canvepp-nsgo-parity/windows/matrix-dialog.json) · [图库](../artifacts/canvepp-nsgo-parity/windows/menu-media-hotkey.json)
- Windows 使用实际 Photoshop 和 Illustrator 运行快照桥接。两个 320 × 180 的样本文档各导入两个编辑节点和一张合成参考，图层顺序与来源校验通过。[Adobe 宿主验收](../artifacts/canvepp-nsgo-parity/windows/adobe-live.json)
- Windows 实际挂载 Chrome，公开 Pinterest 图经浏览器拖入并落库，检查原图指纹与画布节点关联。Mac 本轮打开了 Pinterest 网页，访问收藏仍需要登录。[Chrome 挂载](../artifacts/canvepp-nsgo-parity/windows/pinterest-mount.json) · [图片落盘验证](../artifacts/canvepp-nsgo-parity/windows/pinterest-import-verified.json) · [公开样本](https://guide.pinterest.com/diy-and-crafts/how-to-make-a-paper-car/)

自动回归补充了面板关闭、反向过渡、减少动态效果、滚动位置恢复、文字和搜索焦点、时间线、旧操作历史及生成反馈。Mac 93 项、Windows 95 项通过，Mac 竞态检查和 Go 静态检查通过。原占位生图、参考图续作、串并行、模型持久化和临时会话已有回归与基线实机证据。Eagle 验收和 Windows Pinterest 内嵌网页回退按用户确认移出本轮。[Mac 回归](../artifacts/canvepp-nsgo-parity/mac/final-go-test.jsonl) · [Windows 登录会话回归](../artifacts/canvepp-nsgo-parity/windows/menu-go-interactive.json)
