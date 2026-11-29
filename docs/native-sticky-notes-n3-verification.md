# N-3 画布便签编辑验收

## 验收合同

- 底部文字工具旁的便签图标使用现有 30 pt 命中区、可访问名称和悬停／键盘气泡。图标在视口中心新建，N 优先使用画布指针位置，右键「插入便签」使用菜单落点。三个入口直接编辑，沿用上次便签色，默认 butter。
- 双击已有便签按落点定位光标，单选后按 Enter 也可进入。编辑正文与只读正文共用 12 pt 内边距和样式。100% 和 200% 的可见正文起点偏差不超过 1 pt。靠近边缘时平移画布，正文字号低于 8 屏幕像素时先恢复到 100% 并居中。
- 失焦、Esc 和 Command／Ctrl + Enter 保存。验证第一次输入建立一个「新建」撤销步骤，随后键入只更新后台草稿，提交正文另占一步。未输入即离开时没有节点、草稿或撤销步骤。直接点击只读复选框一步撤销。
- 使用隔离资料库。在 1000 × 680 和 1440 × 900 下用浅色和深色检查，覆盖切换页面、关闭窗口、进程中断后草稿恢复和中文输入法。画布文字的 Esc 同样保存。

## 实现与验证

- 已保存便签的正文变化只触发 500 ms 防抖草稿写入。新便签第一次输入产生一步「新建」，画布保存确认后才允许写草稿。结束编辑时使用最新正文对应的草稿版本提交，画布保存成功才删除该版草稿。已有正文未变时不增加命令。后台提交未完成时收到的画布撤销和重做在提交后执行。
- SQLite 触发器观察到 1000 次合成按键共写入 2 次草稿，更新画布 0 次，撤销栈保持不变。另通过子进程新建便签、等待草稿写入、强制终止进程，再重新打开隔离资料库，恢复了完整的未提交正文。测试覆盖首次画布保存失败后的重开重试、草稿写入失败后重试、切换画布和页面、退出等候、删除时清除草稿。
- AppKit 测试宿主验证便签双模式撤销、Esc、Command + Enter。普通测试验证三个新建入口、空便签退出、落点光标、直接勾选、过小便签居中恢复到 100% 及文字节点 Esc 保存。
- 编辑器与只读绘制使用原字号测量并投影到当前缩放。编辑器入口新增 `EditorOptions.InitialPoint`，使用内容区的 100% 坐标。AppKit 测试比较两种窗口尺寸、两个主题、两档缩放中进入和退出编辑的标题与正文像素边界，要求四边各偏差不超过 1 pt。进入编辑的对照截图中，标题和正文实测位移均为 0 pt。[截图像素对照](../artifacts/native-sticky-notes-n3/alignment.txt)

| 窗口与主题 | 100% | 200% |
| --- | --- | --- |
| 1000 × 680 浅色 | [只读](../artifacts/native-sticky-notes-n3/1000x680-light-100-read.png) · [编辑](../artifacts/native-sticky-notes-n3/1000x680-light-100-edit.png) | [只读](../artifacts/native-sticky-notes-n3/1000x680-light-200-read.png) · [编辑](../artifacts/native-sticky-notes-n3/1000x680-light-200-edit.png) |
| 1000 × 680 深色 | [只读](../artifacts/native-sticky-notes-n3/1000x680-dark-100-read.png) · [编辑](../artifacts/native-sticky-notes-n3/1000x680-dark-100-edit.png) | [只读](../artifacts/native-sticky-notes-n3/1000x680-dark-200-read.png) · [编辑](../artifacts/native-sticky-notes-n3/1000x680-dark-200-edit.png) |
| 1440 × 900 浅色 | [只读](../artifacts/native-sticky-notes-n3/1440x900-light-100-read.png) · [编辑](../artifacts/native-sticky-notes-n3/1440x900-light-100-edit.png) | [只读](../artifacts/native-sticky-notes-n3/1440x900-light-200-read.png) · [编辑](../artifacts/native-sticky-notes-n3/1440x900-light-200-edit.png) |
| 1440 × 900 深色 | [只读](../artifacts/native-sticky-notes-n3/1440x900-dark-100-read.png) · [编辑](../artifacts/native-sticky-notes-n3/1440x900-dark-100-edit.png) | [只读](../artifacts/native-sticky-notes-n3/1440x900-dark-200-read.png) · [编辑](../artifacts/native-sticky-notes-n3/1440x900-dark-200-edit.png) |

从 `native/` 运行以下命令。环境为 Apple M4、Go 1.27.3、NSGo 0.2.0。

```sh
go vet ./...
go test -race ./...
go test -run '^TestCanvasNote' .
go test -run '^$' -bench '^BenchmarkCanvasNotePaint300$' -benchmem -count=3 .
go test ./internal/noteview -run '^$' -bench '^BenchmarkEditorSingleKey$' -benchmem -count=1
./scripts/build-macos.sh
./scripts/build-windows.sh

n3_stage=$(mktemp -d)
n3_mod=$(python3 scripts/prepare-nsgo.py "$n3_stage")
export GOFLAGS="-modfile=$n3_mod -tags=canvepp_desktop"
go tool nsgo test -target macos -run '^TestNativeCanvasNoteEditing(Alignment|Keys)$' \
  -screenshots ../artifacts/native-sticky-notes-n3 .
go tool nsgo test -target macos -run '^TestNativeEditor(Input|Pointer|ZoomCaret)$' ./internal/noteview
```

相邻基准复测中，300 张便签绘制的三次 CPU p95 为 2.218、2.968、2.189 ms。离屏编辑器单键 p95 为 0.437 ms（64 KiB／600 块）和 0.813 ms（8 KiB／单段）。

## 实机复验

使用构建产物验证原生 TextSink 按键和输入法路径。macOS 从 `native/` 运行。测试 1440 × 900 时替换最后一行的窗口尺寸。

```sh
./scripts/build-macos.sh
n3_version=$(sed -n 's/^version: //p' nsgo.yaml)
n3_bundle=$(mktemp -d)
n3_data=$(mktemp -d)
ditto -x -k "dist/CanveppNative-${n3_version}-macos-arm64.zip" "$n3_bundle"
"$n3_bundle/Canvepp Native.app/Contents/MacOS/Canvepp Native" \
  --data-dir "$n3_data" --window-size 1000x680
```

Windows 在 PowerShell 从 `native/` 解压 Windows 构建 ZIP，使用同样隔离的资料库。将压缩包名替换为对应构建版本。

```powershell
$n3Bundle = Join-Path ([IO.Path]::GetTempPath()) ("canvepp-n3-app-" + [guid]::NewGuid())
$n3Data = Join-Path ([IO.Path]::GetTempPath()) ("canvepp-n3-data-" + [guid]::NewGuid())
Expand-Archive "dist/CanveppNative-0.6.13-windows-x64.zip" $n3Bundle
$n3Exe = Get-ChildItem $n3Bundle -Recurse -Filter "Canvepp Native.exe" | Select-Object -First 1
& $n3Exe.FullName --data-dir $n3Data --window-size 1000x680
```

1. 在两种窗口尺寸和明暗主题中分别使用底部图标、N、右键「插入便签」。未输入按 Esc 应没有空卡片。按 Command／Ctrl + N 应仍新建图片。把鼠标放在靠边便签上双击，核对光标落点和画布平移。缩小到正文字号低于 8 屏幕像素后再试。
2. 打开一张便签，输入中文并从外部粘贴两段纯文本。试用 macOS 拼音／五笔或 Windows 微软拼音，检查组字和候选位置。编辑中撤销一次普通键入，重做后按 Esc。再在画布撤销与重做正文，并分别用失焦和 Command／Ctrl + Enter 保存。
3. 输入任务标记 `[] ` 后接任务文本，提交后点复选框，再按一次撤销。选中同一张便签按 Enter 重开。在当前画布编辑后切到另一张画布，再回来检查内容。测试文字工具的 Esc 也能保存。
4. 在便签内输入可辨认内容，等至少 500 ms，让编辑器保持打开。只强制终止这个隔离实例，然后用同一个 `--data-dir` 重开，核对草稿恢复。另试保留焦点关闭窗口及退出，重开后确认最后输入已经保存。

## 未验证项

- macOS 已使用后台 AppKit 测试宿主。正式安装包的前台窗口、物理键盘与真实系统剪贴板、中文输入法和候选窗、前台切换与进程中断操作仍待实机检查。
- Windows 安装包已构建。Windows 实际安装、启动、关闭／托盘退出、中文输入法、系统剪贴板及两档 DPI 的编辑与对位仍待实机检查。
- 仅用隔离资料库执行验证。正式资料库的一致性留待合入后的核对。

## 合并提示

N-4 与 N-3 都接入 `canvasInput` 的按下及移动分支，并在 `paintCanvas` 追加编辑或调整尺寸的绘制状态。合入时让尺寸手柄优先命中，便签正文继续由编辑器接收输入，普通底色区域仍可选中或拖动。N-5 的改色入口应沿用 `canvasNoteColorKey`（`native_meta.last_note_color`）和 `a.notes.color`，复用此处三个新建入口及 `insertCanvasNote`。
