# E-3 便签文本输入通道验证

E-3 提供能嵌入 `nsview` 视图树的原生文本输入元素，以及独立的 `notesink` 示例。示例的正文和事件都保存在进程内存中。接入产品便签时，由编辑器提供光标矩形、应用文档操作，并将同一次 `fromIME=true` 提交作为独立撤销步。

## 输入合同

- `TextSink(c, handle, caret, callbacks)` 用相对父视图的矩形绝对定位输入元素。移动光标时更新矩形，并保持元素键与 `TextSinkHandle` 稳定。零值句柄提供 `Focus()` 和 `Blur()`，元素可以用 `.Label(...)` 提供可访问名称。
- `OnComposition(text)` 报告可见组字，空字符串清除组字。上屏时先清除组字，再发出一次 `OnCommit(text, true)`。普通键入为 `OnCommit(text, false)`。取消只清除组字。
- `OnKey(TextKey)` 报告键名、修饰键与重复标志。沿用 `nsview.Cmd` 表示主修饰键，macOS 为 Command，Windows 为 Control。macOS 上的独立 Control 仍为 `nsview.Ctrl`。新增 `nsview.Alt`。方向键、行首行尾、退格、删除、回车、Tab、Esc 及其组合，在组字结束后交给调用方。普通文字和可生成文字的 Option / AltGr 组合仍进入平台文本通道。
- `OnKey` 返回 true 结束该键的处理。Cmd/Ctrl+V 返回 false 时，通过 `PasteReport` 发出 `OnPaste(text)`。隐藏输入元素没有文档选区，其他未处理的编辑键也不会在其中移动光标、修改正文或切走焦点。示例只演示事件、光标移动、回车换行和退格。

## 原生路径与普通测试

- macOS 使用专用 `NSTextView`，在 AppKit 菜单与编辑器前分流键事件。组字时由输入上下文处理候选导航与确认键。原生视图在组字期间保留临时 marked text，上屏后清除。AppKit 可替换 marked range，或调用 `unmarkText` 接受当次文本。候选位置查询使用当前光标矩形。没有产生 marked text 的原生插入沿用普通文本事件。 [Apple NSTextInputClient](https://developer.apple.com/documentation/appkit/nstextinputclient)
- Windows 在消息翻译与快捷键处理前分流键事件。组字交给 IME，从 `GCS_RESULTSTR` 报告上屏。候选位置使用当前布局、祖先变换和 DPI 换算。 [Windows WM_IME_COMPOSITION](https://learn.microsoft.com/en-us/windows/win32/intl/wm-ime-composition)
- `prepare-nsgo.py` 暂存补丁，普通 `go test` 继续使用模块缓存。未打补丁时仍可测试普通键入、`PasteReport`、焦点和常见的组字序列。原始组合键及重复位仅由补丁提供。缓存 SDK 的 Enter、Backspace 与平台提供的 Escape 报告缺少完整修饰信息，且原生字段可能处理未拦截的按键。缓存 SDK 的字段值可能同时包含组字，因此对仍等于最后组字文本的值保守地视为未提交。实机运行示例须暂存补丁。

## 自动验证

| 检查 | 结果 |
| --- | --- |
| `go vet ./...` 与 `go test -race ./...`，模块缓存 | 通过。覆盖程序聚焦、移动光标后保留同一元素、普通键入、粘贴、失焦、组字顺序及降级取消。 |
| `go vet ./...` 与 `go test -race ./...`，暂存 SDK 启用 `canvepp_desktop` | 通过。另运行了 NSGo 原有的三项 AppKit 输入框布局测试，全部通过。 |
| AppKit 后台测试宿主 | 通过。覆盖普通字符、同一次多字上屏、取消、组字中的方向键与退格、Esc 与 Enter，以及空闲时规定的快捷键和程序失焦。 |
| 示例 macOS arm64、Windows amd64 编译 | 通过。用暂存 SDK 编译同一个入口。 |
| 产品构建脚本 `./scripts/build-macos.sh`、`./scripts/build-windows.sh` | 通过。生成 macOS 签名 ZIP、Windows ZIP 和 NSIS 安装程序。 |

E-3 规格为事件验证，无独立性能阈值。

### 示例窗口验收合同

左侧工作面显示自绘文字和光标，活动组字贴在光标处并用下划线标记。顶部可以聚焦或移开焦点，右侧浅／深色实色面板滚动显示事件，最近记录在前。输入元素跟随光标但没有可见边框、文字或插入点。验收尺寸为 1000 × 680、1440 × 900，分别验证浅色和深色。AppKit 后台截图中可见组字、光标和事件栏，真实候选窗由下节另行验收。

[1000 × 680 浅色](../artifacts/native-sticky-notes-e3/darwin-1000x680-dark-false.png) · [1000 × 680 深色](../artifacts/native-sticky-notes-e3/darwin-1000x680-dark-true.png) · [1440 × 900 浅色](../artifacts/native-sticky-notes-e3/darwin-1440x900-dark-false.png) · [1440 × 900 深色](../artifacts/native-sticky-notes-e3/darwin-1440x900-dark-true.png)

复现后台 AppKit 测试，在 `native/` 运行。

```sh
e3_stage=$(mktemp -d)
e3_mod=$(python3 scripts/prepare-nsgo.py "$e3_stage")
export GOFLAGS="-modfile=$e3_mod -tags=canvepp_desktop"
go vet ./...
go test -race ./...
(
  cd experiments/notesink
  go tool nsgo test -target macos -run '^TestNative(TextSink|NoteSinkScreenshots)$' \
    -screenshots ../../../artifacts/native-sticky-notes-e3
)
```

## 实机操作

macOS，在 `native/` 运行。

```sh
e3_stage=$(mktemp -d)
e3_mod=$(python3 scripts/prepare-nsgo.py "$e3_stage")
go run "-modfile=$e3_mod" -tags=canvepp_desktop \
  -ldflags '-X github.com/nsgo-dev/nsgo/core.appID=dev.canvepp.notesink' ./experiments/notesink
```

Windows PowerShell，在 `native/` 运行。

```powershell
$e3Stage = Join-Path ([IO.Path]::GetTempPath()) ("canvepp-e3-" + [guid]::NewGuid())
$e3Mod = python scripts/prepare-nsgo.py $e3Stage
go run "-modfile=$e3Mod" -tags=canvepp_desktop -ldflags "-X github.com/nsgo-dev/nsgo/core.appID=dev.canvepp.notesink" ./experiments/notesink
```

两端均可在命令尾加 `--wide` 或 `--dark`。按以下顺序检查。

1. 点击左侧两个相距较远的位置，分别开始组字。macOS 对拼音与五笔各做一遍，Windows 用微软拼音。暂停观察，候选窗应靠近蓝色自绘光标，正文中的组字只出现一份。Windows 在 100% 与 150% 显示缩放下重复。
2. 用方向键选词，用 Backspace 改码，用 Enter 确认或用 Esc 取消。四类组字键均不应出现在「按键」事件中。确认后应先出现 `组字 ""`，再出现一次 `提交 "…" IME=true`。取消后只清组字。再键入相邻普通字符，检查它单独显示 `IME=false`。
3. 组字结束后按方向键、Home、End、Delete、Tab、Esc，以及 Cmd/Ctrl+B、I、Z、Shift+Z、A、C、X、V、Enter。事件栏应各记一次。长按方向键应出现 `重复=true`。从别处复制两行纯文本后按 Cmd/Ctrl+V，应先显示按键、再显示一次完整的粘贴事件。
4. 用「移开焦点」或切到别的窗口验证焦点归属，再点工作面恢复。检查移动窗口、换一处光标、切换尺寸与明暗主题后的显示与候选位置。

仍未验证的实机项为 macOS 拼音与五笔、真实候选窗和显示移动、物理按键重复、系统剪贴板、前台窗口切换，以及 Windows 微软拼音、候选窗 DPI、窗口运行和交互。AppKit 后台测试注入合成键及 marked text，没有启动真实输入法。Windows 已编译，需在 Windows 上执行同一套实机步骤。
