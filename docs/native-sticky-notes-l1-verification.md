# L-1 旧便签工作区导入验证

基线为 `feature/sticky-notes` 的 `935d6b4`。所有应用和命令行验收都使用隔离资料库和合成旧工作区。

## 设置入口验收合同

- 「设置 → 数据 → 备份与恢复」在「导入画布或备份」下方增加「旧便签」行。沿用现有文字按钮、图标、行分隔、悬停和键盘焦点气泡。
- 按「导入便签工作区」打开目录选择器，选择包含 `notes` 的旧工作区。导入期间禁用按钮，取消目录选择后恢复。完成或失败在原行反馈。成功时可在画布列表找到新画布，重复导入可在原行看到跳过数量。
- 在 1000 × 680 和 1440 × 900 检查浅色及深色布局。用合成工作区核对首次导入、重复导入、取消和目录错误。

## 导入约定

- `notes/*.md` 的文件名提供旧便签 ID。导入后保存在节点的 `legacyNoteId` 字段。去重同样覆盖回收站中的画布和便签。只在有新便签时创建画布。
- 新画布名为「导入的便签」。按创建时刻从早到晚排列，每行三列，同一时刻按文件名排序。超过现有画布的 500 节点容量时整批报错。
- 使用旧工作区的标题和颜色。正文保存为 `notedoc` Markdown。块间空行省略，普通段落软换行转为空格。图片语法和本地文件链接从正文移除并分别计数，高亮保留文字。原文或转换结果超过 64 KiB 的便签跳过。损坏的元数据报出对应文件，整批保留为可重试状态。
- 使用已有的 `go.yaml.in/yaml/v3 v3.0.6` 解析 YAML frontmatter，将其改为直接依赖。JSON frontmatter 使用标准库。

## 自动验收

以下命令从 `native/` 运行，环境为 macOS arm64、Go 1.27.3、NSGo 0.2.0。

| 命令 | 结果 |
| --- | --- |
| `go vet ./...` | 通过 |
| `go test -race ./...` | 通过 |
| `go test -run '^(Test(ImportStickyNotes\|ConvertLegacyNoteMarkdown\|StickyNoteImportSettings))' -v .` | 通过。覆盖种子导入、重开去重、回收站、增量导入、同库并发导入、大小边界、损坏源和设置布局 |
| `go test -run '^$' -bench '^BenchmarkConvertLegacyNoteMarkdown$' -benchmem -count=3 .` | 通过。近 64 KiB 的混合正文转换并序列化，三次为 7.18、4.92、6.81 ms/op |
| `./scripts/build-macos.sh` | 通过，生成签名 ZIP |
| `./scripts/build-windows.sh` | 通过，生成 ZIP 和 NSIS 安装包 |

使用旧项目的 `go run ./cmd/stickiesctl seed <临时工作区>` 生成完整合成工作区。单元测试复制其中[两份便签文件](../artifacts/native-sticky-notes-l1/seed/notes/)，逐项核对标题、颜色、正文、来源 ID 和网格。对完整工作区运行以下命令两次，首次导入 2 张便签并跳过 1 个本地文件链接，第二次跳过 2 张已有便签。两次运行前后，合成工作区的 12 个文件 SHA-256 逐一一致。

~~~sh
go run . --import-only --data-dir "$l1_test_library" --import-sticky-notes "$l1_legacy_workspace"
~~~

### AppKit 布局

在 AppKit 后台宿主中打开「数据」，验证导入按钮位置、忙碌标签与计数提示。浅色和深色均检查 1000 × 680 及 1440 × 900，截图使用合成结果。

[1000 × 680 浅色](../artifacts/native-sticky-notes-l1/settings-1000x680-light.png) · [1000 × 680 深色](../artifacts/native-sticky-notes-l1/settings-1000x680-dark.png) · [1440 × 900 浅色](../artifacts/native-sticky-notes-l1/settings-1440x900-light.png) · [1440 × 900 深色](../artifacts/native-sticky-notes-l1/settings-1440x900-dark.png)

~~~sh
l1_stage=$(mktemp -d)
l1_mod=$(python3 scripts/prepare-nsgo.py "$l1_stage")
GOFLAGS="-modfile=$l1_mod -tags=canvepp_desktop" go tool nsgo test -target macos \
  -run '^TestStickyNoteImportSettings$' -screenshots ../artifacts/native-sticky-notes-l1
~~~

### macOS 应用窗口

从构建包启动独立实例，主窗口为 1000 × 680。使用 `agent-desktop` 打开「设置 → 数据」，经系统目录选择器运行首次导入、重复导入、取消和无 `notes` 目录四种路径。首次导入后的画布出现在侧栏，SQLite 内两张便签的标题、颜色和来源 ID 正确。重复导入显示跳过两张，取消恢复按钮，无效目录在原行报错。三种操作均未增加导入画布。[首次导入实机截图](../artifacts/native-sticky-notes-l1/settings-live-import.png)

## 未验证

- 产品窗口中的 1440 × 900 布局与真实深色切换。两种尺寸和主题的设置布局由上方 AppKit 后台宿主覆盖。
- 实体键盘的 Tab 焦点和悬停气泡，以及 macOS 中文输入法组字、候选窗和上屏。
- Windows 实机安装、启动、目录选择与输入法。Windows 安装包已构建。
- 合入后正式资料库数据一致性。此次使用隔离资料库与合成旧工作区。
