# G-1 全局便签数据模型验证

基线为 `feature/sticky-notes` 的 `bb5d7e4`。环境为 Apple M4、Go 1.27.3 和 NSGo 0.4.0。测试使用独立临时资料库，原生窗口回归的子进程明确传入其专属 `--data-dir`。

## 合同与数据决策

- 画布卡片保留便签 ID、自身位置、尺寸与锁定。便签的正文、标题、颜色和修订号从独立存储读取。卡片绘制和搜索读取最新修订，编辑会话按便签 ID 互斥。
- 画布删除和恢复针对卡片引用。便签回收站隐藏所有引用，恢复便签重新显示。永久删除同时移除活动画布、画布回收站和附件关联，晚到的画布保存会滤除已永久删除的引用。共享图片保留到最后一个便签引用移除。
- 每处保存将正文、标题和颜色的变化记入各自的撤销栈。回放前比对预期内容。画布的历史记录继续定位发生编辑的卡片，桌面便签用顶部拖动区菜单访问已提交历史。
- 迁移以活动卡片为准，同一节点仅在画布回收站出现时使用最近的快照。有草稿时启动恢复其正文。孤立草稿可恢复为独立便签，旧永久删除标记覆盖残留草稿。迁移和会话文件路径处理的取舍见看板问题 #133。
- SQLite 备份保留文件链接路径记录。会话文件仅输出文件链接 ID、名称和其他元数据，另带便签正文和内容寻址的图片副本。图片和文件链接记录随便签保留，以支持正文撤销。复制便签时共享相同内容哈希的文件字节，并给副本重新分配本地文件链接 ID。
- 「快速记录」和旧工作区导入创建独立便签。快速记录的窗口和草稿从首次输入开始持久化。旧工作区导入沿用 Markdown 转换行为，图片和本地文件链接计入跳过数。

## 基线资料库样本

[压缩 SQLite 样本](../native/testdata/global-notes-bb5d7e4.sqlite.gz) 由基线代码在临时目录生成。临时测试依次调用基线的 `openStore`、`Save`、`SaveNoteDraft` 和 `SaveNoteWindow`，创建带标题、颜色、几何和来源 ID 的活动便签、回收站卡片、活动草稿、孤立草稿及打开的置顶窗口。关闭 Store 后压缩实际 SQLite 文件。样本只含合成数据，压缩文件 SHA-256 为 `4663998941973f8c47079df6bf4ffaa06389c8c95e6b0db47532ec8577a62c89`。

`TestGlobalNotesMigrateBaselineAndReopen` 将样本解压至临时目录，核对迁移字段和启动草稿恢复，然后关闭和重复打开，比较修订号、标记时间和行数。`TestGlobalNotesMigrationRollsBackBeforeRetry` 在旧数据库设置触发器以阻断回收站写入，核对失败事务留下旧表，再移除触发器重新迁移。`TestGlobalNotesMergeOldLibraryKeepsSourceUntouched` 验证旧库可合并且原 SQLite 字节一致。

## 界面验收

保留现有便签的画布及桌面窗口尺寸、背景、图标、键盘焦点和正文样式。验证跨入口的正文读回、风险操作对应的数据对象、快速记录的独立保存及导入设置的反馈。AppKit 截图覆盖 1000 × 680 与 1440 × 900 主工作区、220 × 160 与 240 × 200 桌面窗口及浅深两种主题。窗口生命周期测试验证触发工具栏释放后窗口仍存在，并核对重启所用便签 ID 与位置记录。测试卡片 ID 与便签 ID 分别生成。

| 场景 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 画布及 220 × 160 便签 | [画布](../artifacts/native-sticky-notes-g1/macos-1000x680-light-canvas.png) · [便签](../artifacts/native-sticky-notes-g1/macos-220x160-light-note.png) | [画布](../artifacts/native-sticky-notes-g1/macos-1000x680-dark-canvas.png) · [便签](../artifacts/native-sticky-notes-g1/macos-220x160-dark-note.png) |
| 1440 × 900 画布及 240 × 200 便签 | [画布](../artifacts/native-sticky-notes-g1/macos-1440x900-light-canvas.png) · [便签](../artifacts/native-sticky-notes-g1/macos-240x200-light-note.png) | [画布](../artifacts/native-sticky-notes-g1/macos-1440x900-dark-canvas.png) · [便签](../artifacts/native-sticky-notes-g1/macos-240x200-dark-note.png) |
| 快速记录设置 | [1000 × 680](../artifacts/native-sticky-notes-g1/macos-1000x680-light-settings.png) · [1440 × 900](../artifacts/native-sticky-notes-g1/macos-1440x900-light-settings.png) | [1000 × 680](../artifacts/native-sticky-notes-g1/macos-1000x680-dark-settings.png) · [1440 × 900](../artifacts/native-sticky-notes-g1/macos-1440x900-dark-settings.png) |
| 旧工作区导入设置 | [1000 × 680](../artifacts/native-sticky-notes-g1/settings-1000x680-light.png) · [1440 × 900](../artifacts/native-sticky-notes-g1/settings-1440x900-light.png) | [1000 × 680](../artifacts/native-sticky-notes-g1/settings-1000x680-dark.png) · [1440 × 900](../artifacts/native-sticky-notes-g1/settings-1440x900-dark.png) |

## 自动验收

以下命令从 `native/` 运行。

~~~sh
go vet ./...
go test -race ./...
go test -run '^$' -bench '^(BenchmarkGlobalNoteProjection300|BenchmarkCanvasNotePaint300|BenchmarkConvertLegacyNoteMarkdown)$' -benchmem -count=1 .

g1_stage=$(mktemp -d)
g1_mod=$(python3 scripts/prepare-nsgo.py "$g1_stage/sdk")
GOFLAGS="-modfile=$g1_mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$g1_mod -tags=canvepp_desktop" go test -race ./...
CGO_ENABLED=1 GOFLAGS="-modfile=$g1_mod -tags=canvepp_desktop" go tool nsgo test -target macos \
  -run '^(TestNative(CanvasNoteEditingKeys|NoteWindowEditingKeys|NoteWindowScreenshots|QuickNoteSettingsScreenshots)|TestStickyNoteImportSettings)$' \
  -screenshots ../artifacts/native-sticky-notes-g1 .
CGO_ENABLED=1 GOFLAGS="-modfile=$g1_mod -tags=canvepp_desktop,canvepp_note_window_test" \
  go test -v -run '^TestNativeNoteWindowSurvivesTriggerDisposal$' .
./scripts/build-macos.sh
./scripts/build-windows.sh
~~~

普通和补丁模式的 vet 与全量竞态测试均通过，最终主包分别耗时 189.691 秒和 185.904 秒。AppKit 测试通过 5 项，单独的 `NSWindow` 生命周期测试通过。隔离宿主的补充操作验证了顶部拖动区菜单的撤销和重做。macOS 构建及深度签名校验通过，Windows ZIP 与 NSIS 安装器均已生成。单元测试覆盖同步显示、编辑互斥、并发修订冲突、条件撤销重做、独立副本、两级回收站、晚到的画布保存、附件校验与去重、备份恢复及公开会话的路径保护。

| 基准 | 耗时 |
| --- | ---: |
| `BenchmarkGlobalNoteProjection300`（30 张独立便签，300 张引用卡片的读取和排版缓存命中） | 46.684 µs/op |
| `BenchmarkCanvasNotePaint300`（现有 300 张便签绘制基准） | 3.692 ms/op，绘制指令 CPU p95 1.594 ms |
| `BenchmarkConvertLegacyNoteMarkdown` | 1.602 ms/op |

## 未验证与合并注意

- 未进行打包产品窗口的真人交互，包括实体键鼠、触控板、跨应用剪贴板与拖放。已运行真实 `NSWindow` 的自动生命周期断言，以及 AppKit 隔离宿主的按键注入。
- 未验证系统输入法，包括 macOS 拼音和五笔及 Windows 微软拼音的组字、候选与上屏撤销。
- 未验证实体全局热键、无输入监控授权、Space、多屏、全屏与 Windows 托盘和多 DPI。Windows 验证范围是构建与安装包产出。
- 未运行真实模型整理动作，未读写正式资料库及试用实例的数据。
- G-2 合入后，G-5 可把正文编辑器的已提交历史快捷键接到 `changeNoteSessionHistory`。G-1 已提供浮窗提交历史菜单。保留 G-2 对富文档与布局的实现，G-5 在 `canvas_note_edit.go`、`note_window_view.go` 接附件交互时沿用当前 `NoteID`。
- G-6 通过 `Store.ListNotes`、`desktop.PlaceNoteOnCanvas`、`desktop.BeginGlobalNoteEdit` 等接口接入。看板合同 #154 列出完整签名。合并时确认新增的窗口、删除和恢复入口走桌面层的刷新方法。

## 改动文件

- `docs/interface-design.md`
- `native/app.go`
- `native/canvas.go`
- `native/canvas_note.go`
- `native/canvas_note_edit.go`
- `native/canvas_note_edit_test.go`
- `native/canvas_note_toolbar.go`
- `native/canvas_note_toolbar_test.go`
- `native/clipboard_note_test.go`
- `native/library_backup.go`
- `native/model.go`
- `native/note.go`
- `native/note_hotkey.go`
- `native/note_hotkey_settings.go`
- `native/note_hotkey_test.go`
- `native/note_import.go`
- `native/note_import_test.go`
- `native/note_link.go`
- `native/note_link_test.go`
- `native/note_store.go`
- `native/note_store_test.go`
- `native/note_test.go`
- `native/note_window.go`
- `native/note_window_appkit_test.go`
- `native/note_window_test.go`
- `native/note_window_view.go`
- `native/notes_attachments.go`
- `native/notes_attachments_test.go`
- `native/notes_backup.go`
- `native/notes_model.go`
- `native/notes_model_test.go`
- `native/notes_purge.go`
- `native/notes_store.go`
- `native/operation_view.go`
- `native/operations.go`
- `native/save_changes.go`
- `native/session_files.go`
- `native/store.go`
- `native/testdata/global-notes-bb5d7e4.sqlite.gz`
- `native/trash.go`
- 本验证记录及上表链接的 16 张 AppKit 截图。
