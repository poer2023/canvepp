# N-6 搜索、助手与生成联动验收

## 验收合同

- 展开侧栏、折叠搜索弹层和「全部画布」沿用现有搜索位置与排序。正文匹配沿用中英文、全拼和首字母规则，结果用便签或文字图标标明定位类型。打开正文结果后选中并显示节点。
- 助手输入条显示一行本次会附带的便签数量。整理菜单和回复区的「存为便签」使用现有扁平图标、可访问名称和悬停／键盘提示。整理菜单在目标画布选中便签时可用。验证普通发送和整理动作中的正文顺序、长度边界与请求数量。
- 右键单选便签的「用作提示词」打开创作面板并填入纯文本。点击生成之前画布保持原状。回复便签插入选区或源便签右侧，无选区时居中，超限时显示截断提示。
- 在 1000 × 680 与 1440 × 900 的主窗口和助手输入条检查明暗主题、搜索定位、焦点、菜单禁用、草稿与回复。资料库使用隔离目录，Codex 使用假程序。

## 实现

- 搜索按节点缓存规范化的纯文本。画布版本变化时，只为正文或节点类型变化的条目重新提取文本。查询先定位首个正文命中节点，再用画布名称补充结果。目录与操作历史共用节点选择和视口定位。
- 普通助手请求使用已提交的便签和文字正文，选中的排前。正文按 Unicode 码点共用 6000 字符预算，超限时先为选中节点分配字数。五个预设只附带选中便签的正文，沿用一次 Codex 请求。当前草稿与附件可留在输入条继续编辑。
- 「用作提示词」以便签纯文本新开创作草稿，草稿跟随当前便签选区。用户点击生成才创建参考图为空的结果节点。生图参数与路由仍取创作面板和现有设置。
- 手动保存按目标画布的当前选区摆放。整理回复按发起时记录的源便签定位，处理期间源便签被移动时用它们的当前位置，全部移除时用请求发起时的位置。回复用纯文本写入，UTF-8 字符边界和转义后 64 KiB 存储限额均受保护。新增便签是一步撤销操作。

## 验证范围

- 中英文和拼音匹配、隐藏 Markdown 标记和链接目标、正文更新、删除、撤销，以及打开后的居中和选区。
- 普通请求的正文导出、选中优先与 6000 字符限制。假 Codex 记录整理动作的实际 RPC，验证仅一个 `turn/start`、发送选中便签的导出正文、回复落在源便签右侧、源节点和未发送草稿保留、新便签写入 SQLite。
- 提示词草稿打开前后节点数不变。生成准备阶段收到正文、创建可撤销的新图像节点，参考图为空。手动存回复覆盖选区边缘、视口中心、字面 Markdown、转义与多字节截断。
- NSGo 测试覆盖折叠与展开侧栏、全部画布、右键命令、助手预设菜单与保存按钮。AppKit 测试宿主在四组窗口与主题中检查真实渲染、搜索输入、菜单和状态文字。

| 窗口尺寸 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [搜索](../artifacts/native-sticky-notes-n6/1000x680-light-search.png) · [创作](../artifacts/native-sticky-notes-n6/1000x680-light-prompt.png) · [助手](../artifacts/native-sticky-notes-n6/1000x680-light-assistant.png) | [搜索](../artifacts/native-sticky-notes-n6/1000x680-dark-search.png) · [创作](../artifacts/native-sticky-notes-n6/1000x680-dark-prompt.png) · [助手](../artifacts/native-sticky-notes-n6/1000x680-dark-assistant.png) |
| 1440 × 900 | [搜索](../artifacts/native-sticky-notes-n6/1440x900-light-search.png) · [创作](../artifacts/native-sticky-notes-n6/1440x900-light-prompt.png) · [助手](../artifacts/native-sticky-notes-n6/1440x900-light-assistant.png) | [搜索](../artifacts/native-sticky-notes-n6/1440x900-dark-search.png) · [创作](../artifacts/native-sticky-notes-n6/1440x900-dark-prompt.png) · [助手](../artifacts/native-sticky-notes-n6/1440x900-dark-assistant.png) |

## 命令与基准

从 `native/` 运行，以下命令均退出 0。验证环境为 Apple M4、Go 1.27.3、NSGo 0.2.0。macOS 生成通过签名检查的 ZIP。Windows 生成 x64 ZIP 和 NSIS 安装包。

| 命令 | 记录 |
| --- | --- |
| `go vet ./...` | [静态检查](../artifacts/native-sticky-notes-n6/vet.txt) |
| `go test -race ./...` | [竞态测试](../artifacts/native-sticky-notes-n6/race.txt) |
| `go test -count=1 -run 'Test(CanvasNoteLink\|NSGoCanvasNoteLink)' .` | [N-6 专项测试](../artifacts/native-sticky-notes-n6/note-link-tests.txt) |
| `go test -run '^$' -bench '^BenchmarkCanvasNoteLinkSearch300$' -benchmem -benchtime=1s -count=3 .` | [搜索基准](../artifacts/native-sticky-notes-n6/benchmark.txt) |
| `go tool nsgo test -target macos -run '^TestNativeCanvasNoteLinkScreenshots$' -screenshots ../artifacts/native-sticky-notes-n6 .` | [AppKit 测试](../artifacts/native-sticky-notes-n6/appkit.txt) |
| `./scripts/build-macos.sh` | [macOS 构建](../artifacts/native-sticky-notes-n6/build-macos.txt) |
| `./scripts/build-windows.sh` | [Windows 构建](../artifacts/native-sticky-notes-n6/build-windows.txt) |

用 300 张约 2 KiB 的便签预热搜索缓存，每轮连续查两次，命中画布末尾的便签。三次测量为 10.24、9.91、10.28 ms/op，每次迭代含两次查询。基准执行时还有其他验证进程运行。

## 未验证

- macOS 安装包中的独立产品窗口、其悬浮助手窗口激活与物理键盘和鼠标交互。渲染与输入证据取自 AppKit 测试宿主。
- macOS 真实拼音、五笔组字及候选窗。测试使用合成搜索输入。
- Windows 安装、产品窗口与菜单、DPI 和微软拼音输入法。
- 真实 Codex 模型回复和付费生图。RPC 使用本地假程序，生图验证止于任务准备。
- 正式资料库一致性。此次验证仅使用测试内存和临时 SQLite 资料库，合入后的核对由主控安排。

## 合并注意项

- `canvas.go` 右键的「用作提示词」位于命中节点分支，保持与 N-5 便签菜单和 W-1 的悬浮窗入口共存。创作面板显示条件同时要识别图片与便签提示词草稿。
- `app.go` 的 `changed` 同时负责便签编辑清理、搜索结果失效和保存。与 W-1 合并时保留这些入口。右键取正文沿用 `canvasNoteForPaint` 读取待提交的画布内编辑。若 W-1 调整便签编辑宿主，需核对该读取入口。
- `model.go` 为每个编辑器保留搜索缓存，`operation_view.go` 将操作历史和搜索的焦点行为共用。保持现有的 `Editor.addNamed(..., false)` 选区语义。
