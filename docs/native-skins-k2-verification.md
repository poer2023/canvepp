# K-2 便签底面皮肤与单张覆盖

基线是 `feature/sticky-notes` 的 `12f4721`。环境为 macOS 27.3 arm64、Go 1.27.3、NSGo 0.4.0，使用项目已有桌面补丁。探针只启动 AppKit 测试宿主。试用进程 PID 54457 在探针前后均在运行。

## 界面验收合同

- 桌面便签和「全部便签」详情的同一容器绘制连续底面。工具条透明，颜色与皮肤弹层保持实色。覆盖有跟随默认、扁平和八款皮肤三类选择，键盘可选，选定后形成一步已提交历史并刷新所有宿主。
- 在 1000 × 680、1440 × 900 的浅深主题窗口中验收。最高强度下对七种底色和八款皮肤采样，正文最低 4.5:1，任务框和图标最低 3:1。动态效果受全局开关和系统减少动态效果设置控制。
- 画布使用离屏着色贴片。静止、平移和缩放下，300 张卡片的 AppKit 回放 p95 均须低于 4 ms，并记录贴片首次生成时间。卡片缩到纯色降级级别时使用纯色。
- K-2 的实施前置条件是扁平工作面上仍可独立渲染离屏着色贴片。

## AppKit 探针

[最小探针](../native/canvas_note_skin_offscreen_test.go) 在 `NewOffscreenImage` 的 64 × 64 pt、2× 离屏录制内仅调用一次 `DrawShader`，外层用 `DrawImageFrom` 绘制。两组都对贴片内部采样 2,704 点。对照组额外在贴片外绘制一个直接的 `DrawShader` 矩形。

| 条件 | 贴片颜色数 | 落在预期色域的实色样本 | 结果 |
| --- | ---: | ---: | --- |
| AppKit 后端冷启动，外层只有贴片图片 | 1 | 0 / 2,704 | 失败 |
| 同一画布额外录制直接 shader 矩形 | 53 | 2,704 / 2,704 | 通过 |

NSGo 0.4.0 的 `core/canvas.go` 在外层 `Drawing.Shaded()` 为真时启用 canvas shader 后端。`core/offscreen.go` 的 `OffscreenImage.record` 记录了嵌套 shader 指令，外层 `DrawImageFrom` 的 `Shaded()` 仍为假。AppKit 回放进入 `internal/platform/apple/canvasshade.go` 时，`shadeCanvas` 尚未设置。增加直接 shader 的对照组能初始化后端，证明贴片记录、采样和回放路径在初始化后能运行。

在暂存 SDK 中加入 `nsgo-0.4.0-offscreen-shader.patch` 后，重新启动一个 AppKit 测试进程，仅运行 `standalone` 子用例。该用例退出 0。补丁前同一独立条件退出 1。Windows x64 补丁 SDK 交叉编译退出 0，生成 PE32+ x86-64 测试程序。

补丁在 `OffscreenImage.record` 的 `pickDrawingScales` 后检测 `Drawing.Shaded()`，有树时启用 canvas shader。它沿用普通画布和窗口外渲染的启用路径，可以提交上游。构建脚本使用现有 `prepare-nsgo.py` 自动发现并以 `git apply` 校验补丁。

## 复现命令

从 `native/` 运行。探针使用专用构建标签，以便显式复现已知失败，并隔离同一进程中其他 shader 测试的初始化。

```sh
k2_stage=$(mktemp -d)
k2_mod=$(python3 scripts/prepare-nsgo.py "$k2_stage/sdk")
CGO_ENABLED=1 GOFLAGS="-modfile=$k2_mod -tags=canvepp_desktop,canvepp_note_skin_probe" \
  go tool nsgo test -target macos -run '^TestNativeNoteSkinOffscreen/standalone$' -json .
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
  GOFLAGS="-modfile=$k2_mod -tags=canvepp_desktop,canvepp_note_skin_probe" \
  go test -c -o "$k2_stage/k2-windows.test.exe" .
```

暂存补丁后运行上述命令。复现补丁前结果时，用未包含 `offscreen-shader` 的 SDK 暂存目录，去掉 `/standalone` 后缀以同时查看直接着色对照组。

## 功能回归

| 合同 | 证据 |
| --- | --- |
| 缺省继承、显式扁平、已知 ID、未知 ID 回退 | `TestNoteSkinResolutionAndHistory` 覆盖四种解析情况及修订比较。画布、详情、桌面窗口的键盘测试均检查实际保存结果及发起处的撤销栈。 |
| 旧资料库和会话、备份与 Markdown | `TestNoteSkinMigrationAndBackup` 两次重开旧库，合并旧库备份，往返会话 JSON 和新库备份，核对 Markdown 与其清单。 |
| 连续底面、透明工具条、实色弹层 | `TestNoteSkinHosts` 检查桌面便签和详情的连续着色层、工具条透明及定位，截取画布、详情与桌面窗口以及三处弹层。用 `12f4721` 的 `notes_library.go` 覆盖现有源码，详情子用例因缺少 shader 节点失败。恢复当前文件后通过。 |
| 动态开关和系统减少动态效果 | `TestNoteSkinHostMotion` 检查静态、动态、关闭动态和减少动态效果四种时钟绑定结果。全局设置写库成功后使已打开窗口重新声明底面。 |
| 贴片复用、密度、接缝和纯色降级 | `TestCanvasNoteSkinCache` 检查初次记录及 LRU 释放，`TestNativeCanvasNoteSkinTiles` 比对镜像接缝两侧像素，核对编辑态与只读底面相同，并采样低缩放的纯色。 |

工作区使用目标的两种尺寸。桌面浮窗沿用 K-0 的 240 × 200 和 475 × 300 pt。测试安装各宿主时均使用独立资料库。

| 工作区 | 主题 | 画布 | 全部便签详情 | 桌面便签 |
| --- | --- | --- | --- | --- |
| 1000 × 680 | 浅色 | [底面](../artifacts/native-skins-k2/macos-1000x680-light-canvas.png) · [选择器](../artifacts/native-skins-k2/macos-1000x680-light-canvas-appearance.png) | [底面](../artifacts/native-skins-k2/macos-1000x680-light-library.png) · [选择器](../artifacts/native-skins-k2/macos-1000x680-light-library-appearance.png) | [底面](../artifacts/native-skins-k2/macos-1000x680-light-desktop.png) · [选择器](../artifacts/native-skins-k2/macos-1000x680-light-desktop-appearance.png) |
| 1000 × 680 | 深色 | [底面](../artifacts/native-skins-k2/macos-1000x680-dark-canvas.png) · [选择器](../artifacts/native-skins-k2/macos-1000x680-dark-canvas-appearance.png) | [底面](../artifacts/native-skins-k2/macos-1000x680-dark-library.png) · [选择器](../artifacts/native-skins-k2/macos-1000x680-dark-library-appearance.png) | [底面](../artifacts/native-skins-k2/macos-1000x680-dark-desktop.png) · [选择器](../artifacts/native-skins-k2/macos-1000x680-dark-desktop-appearance.png) |
| 1440 × 900 | 浅色 | [底面](../artifacts/native-skins-k2/macos-1440x900-light-canvas.png) · [选择器](../artifacts/native-skins-k2/macos-1440x900-light-canvas-appearance.png) | [底面](../artifacts/native-skins-k2/macos-1440x900-light-library.png) · [选择器](../artifacts/native-skins-k2/macos-1440x900-light-library-appearance.png) | [底面](../artifacts/native-skins-k2/macos-1440x900-light-desktop.png) · [选择器](../artifacts/native-skins-k2/macos-1440x900-light-desktop-appearance.png) |
| 1440 × 900 | 深色 | [底面](../artifacts/native-skins-k2/macos-1440x900-dark-canvas.png) · [选择器](../artifacts/native-skins-k2/macos-1440x900-dark-canvas-appearance.png) | [底面](../artifacts/native-skins-k2/macos-1440x900-dark-library.png) · [选择器](../artifacts/native-skins-k2/macos-1440x900-dark-library-appearance.png) | [底面](../artifacts/native-skins-k2/macos-1440x900-dark-desktop.png) · [选择器](../artifacts/native-skins-k2/macos-1440x900-dark-desktop-appearance.png) |

`TestNativeNoteSkinContrast` 从 AppKit sRGB 截图采样 112 组底面（七色、两主题、八款皮肤、最高强度）。正文与任务框取同一便签墨色。工具图标覆盖正常、悬停、选中、按下和禁用态，报告各像素对比度的最低值。浅色正文最低 8.46:1，任务框与工具图标中最低 4.19:1。深色分别为 6.70:1、3.91:1。八个皮肤程序沿用 K-1。 [浅色矩阵](../artifacts/native-skins-k2/contrast-light.png) · [深色矩阵](../artifacts/native-skins-k2/contrast-dark.png) · [逐组记录](../artifacts/native-skins-k2/contrast.txt)

## 实现取舍

SQLite 新增 `skin_override`，空字符串继承、`flat` 覆盖为纯色、已知皮肤 ID 直接生效。保留遇到的未知 ID，渲染为纯色。会话 JSON 的 `skinOverride` 在继承时省略。旧库合并在私有副本上迁移。

底面参数使用便签配色和全局强度。桌面窗口与详情保留完整哈希种子，画布使用同一哈希的四个种子桶。贴片边长约 64 pt，按屏幕倍率栅格化，每边最多 256 个实际像素。每种主题、同一强度和像素倍率的八款纹理及七色能够同时保留。64 MiB LRU 按 RGBA 字节统计，淘汰时处置所属子 scope 并释放离屏图像。首帧正在生成时使用原便签底色。定尺寸的完整贴片直接复用，边缘经圆角裁剪和镜像后用像素对齐的图片区域接续。画布动画固定为静帧。

## 300 张卡片性能

AppKit 使用 1440 × 900 pt、实际 1× 的测试宿主。300 张 240 × 200 pt 便签按 20 列排列，使用七色及固定静帧「流体」。静止和平移使用 25% 缩放，缩放组使用 20%–26%。每组预热后取 40 个完整回放，p95 为最近秩。暂存 SDK 在 `apple.PlayOver` 中只计 `newPlayer(...).run()`，排除截图编码及窗口系统合成。`TestNativeCanvasNoteSkinReplay` 用 `CANVEPP_K2_SURFACE_ONLY=1` 走相同圆角底面绘制并省去正文，便于与 K-1 的 300 个矩形口径对照。

| 300 张卡片 | 静止 p95 | 平移 p95 | 缩放 p95 |
| --- | ---: | ---: | ---: |
| 底面贴片 | 2.124 ms | 1.972 ms | 2.125 ms |
| 带皮肤并含降级标题 | 7.543 ms | 7.401 ms | 7.346 ms |
| 扁平底面并含降级标题 | 9.179 ms | 9.074 ms | 8.750 ms |

底面达到 4 ms 门槛。含标题的整张卡片回放仍超出门槛。扁平对照只将相同夹具的默认皮肤设为扁平，仍使用原生标题绘制。试验过每个标题单独创建离屏图像，回放依然在约 7 ms，最终代码使用原有标题路径。首次完成一张 64 × 64 px 贴片的耗时为 1.557–4.527 ms，各组 28 张首次生成耗时的中位数为 0.337–0.381 ms。计时包含创建位图、shader 回放和生成 CGImage，等待首次 Metal pipeline 编译的尝试另行记录。 [底面原始回放](../artifacts/native-skins-k2/appkit-surface-replay.txt) · [含标题原始回放](../artifacts/native-skins-k2/appkit-content-replay.txt) · [扁平对照](../artifacts/native-skins-k2/appkit-flat-replay.txt)

2× 无窗口模式的 `BenchmarkCanvasNoteSkinPaint300` 三次单核测试得到 Go 绘制指令 p95 为 1.122–1.193 ms。既有 `BenchmarkCanvasNotePaint300` 使用 1100 × 800 的完整画布夹具，p95 为 1.943–2.092 ms。 [Go 基准](../artifacts/native-skins-k2/benchmark.txt)

## 测试与打包

从 `native/` 运行。环境为 Apple M4、macOS 27.3、Go 1.27.3、NSGo 0.4.0。

```sh
go vet ./...
go test -race ./...
GOFLAGS="-modfile=$k2_mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$k2_mod -tags=canvepp_desktop" go test -race ./...
CGO_ENABLED=1 GOFLAGS="-modfile=$k2_mod -tags=canvepp_desktop" go tool nsgo test \
  -target macos -trace \
  -run '^(TestNoteSkinHosts|TestNativeNoteSkinContrast|TestNativeCanvasNoteSkinTiles|TestNativeCanvasNoteToolbarScreenshots)$' \
  -screenshots ../artifacts/native-skins-k2 .
go test . -run '^$' -bench '^(BenchmarkCanvasNoteSkinPaint300|BenchmarkCanvasNotePaint300)$' \
  -benchmem -benchtime=1s -count=3 -cpu=1
./scripts/build-macos.sh
./scripts/build-windows.sh
```

普通、补丁 SDK 的静态检查与竞态均退出 0，主包分别耗时 177.405 秒和 167.839 秒。AppKit 4 项功能检查通过。三轮 300 张回放用例的像素断言均通过，回放耗时见上表。两端构建脚本退出 0，macOS 签名和两端 ZIP 完整性检查通过，Windows NSIS 安装器已生成。试用 PID 54457 在工作结束前依然在运行。 [终端记录](../artifacts/native-skins-k2/checks.txt)

## 未验证

- 打包后的真人窗口操作、实体键鼠与触控板、辅助技术，以及 macOS 拼音和五笔候选窗。
- 真实系统设置切换「减少动态效果」、多屏 DPI 切换、跨 Space 和全屏窗口行为。
- Windows 安装运行、Direct2D 着色与镜像接缝、焦点、DPI 和微软拼音。
- AppKit 高 DPI 的 300 卡片回放。使用测试机的 1× AppKit 回放与独立的 2× Go 指令基准。

## 合并注意

- 与批量或工具条改动合并时，保留 `noteAppearancePanel` 的三个入口、透明工具条及 `noteLibraryBody` 的单一底面与正文偏移。
- 注入独立皮肤设置时，保留 `saveSkinPreferences` 的已打开窗口失效通知及共享便签修订。合并存储改动时保留条件提交、历史冲突检测和旧备份副本规范化。
- SDK 补丁与窗口、打包改动一起集成，保持 `prepare-nsgo.py` 的补丁发现和校验。若更新 SDK，重新运行仅含离屏贴片的冷启动子用例。
