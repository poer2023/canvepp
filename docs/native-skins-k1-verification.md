# K-1 工作面皮肤验收

## 界面验收合同

基线为 `3c0d937`。在独立资料库中对照现有扁平工作面。验收覆盖画布与网格、全部画布、全部图片、全部便签的工作面和设置正文，保留圆角、关窗及页面操作。设置「通用 → 外观」可按名称和实时静帧预览选择工作面和便签默认皮肤，键盘可操作，重启保留选择、动态开关和强度。单张便签底面的使用由 K-2 接入。

在 1000 × 680 和 1440 × 900 pt 的原生窗口中查验明暗主题。皮肤仅用于底面，卡片、列表行、输入框、弹层和工具栏沿用扁平实色。最大强度下抽样两种主题的亮暗极值，正文对比度至少 4.5:1，次要文字与图标至少 3:1。静态皮肤空闲不请求绘制，动态皮肤使用平台时钟，关闭动态或系统减少动态效果后固定为静帧。

## 实现与 K-2 接口

- `skin.All()` 包括扁平和八种 Kage 皮肤。用 `skin.Lookup(id)` 获取 `Skin{ID, Name, Animated, Program}`。空 ID 是扁平。未知 ID 回退扁平并返回 `false`。
- `desktop.DefaultNoteSkin()`、`SkinIntensity()`、`SkinMotionEnabled()` 提供内存快照。单张便签可以用缺省值表示继承，用显式空 ID 表示扁平。持久化键为 `native_meta.skin_preferences`。新资料库的工作面和便签均为扁平，动态开关开启，默认强度为适中（0.72）。轻微为 0.40，明显为 1.00。写入失败保留上一次生效值。
- 用原便签配色组装 `skin.Params{Base, Ink, Dark, Intensity, Seed}`，再取 `Uniforms()`。同一便签在各宿主中传相同的稳定种子。静态帧为 `Time=0`。各 RGB 通道限制在底色 ±0.095 以内。
- 桌面便签和详情可将 `ui.Shader(c, program, uniforms, animate)` 作为底面容器，或在既有盒子每次声明时调用 `element.ShaderBackground(program, uniforms, animate)`，扁平时传 nil。传入真实底色做回退。动画条件用 `selected.Animated && a.SkinMotionEnabled()`。封装自动遵从系统减少动态效果，并随元素卸载停止平台时钟。
- 画布的 `Painter.Shader(rect, program.Paint(uniforms))` 服从当前圆角裁剪、变换及绘制顺序。可以复用已准备的 `ShaderPaint`。带皮肤的画布网格只绘制点。纸张等图案以局部坐标绘制，纹理着色不进入正文、图标、图片或弹层。
- K-2 接入单张覆盖时，需在全局外观成功写入后刷新已打开便签窗口。画布建议先验证可重复使用的栅格缓存，macOS 上每个 `DrawShader` 矩形回放包含同步 Metal 回读。下表记录每帧的数量级。

## 原生截图和对比度

| 窗口 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [画布](../artifacts/native-skins-k1/macos-1000x680-light-canvas.png) · [外观](../artifacts/native-skins-k1/macos-1000x680-light-appearance.png) · [选择器](../artifacts/native-skins-k1/macos-1000x680-light-settings.png) | [画布](../artifacts/native-skins-k1/macos-1000x680-dark-canvas.png) · [外观](../artifacts/native-skins-k1/macos-1000x680-dark-appearance.png) · [选择器](../artifacts/native-skins-k1/macos-1000x680-dark-settings.png) |
| 1440 × 900 | [画布](../artifacts/native-skins-k1/macos-1440x900-light-canvas.png) · [全部画布](../artifacts/native-skins-k1/macos-1440x900-light-canvases.png) · [全部图片](../artifacts/native-skins-k1/macos-1440x900-light-pictures.png) · [全部便签](../artifacts/native-skins-k1/macos-1440x900-light-notes.png) · [设置](../artifacts/native-skins-k1/macos-1440x900-light-settings.png) | [画布](../artifacts/native-skins-k1/macos-1440x900-dark-canvas.png) · [全部画布](../artifacts/native-skins-k1/macos-1440x900-dark-canvases.png) · [全部图片](../artifacts/native-skins-k1/macos-1440x900-dark-pictures.png) · [全部便签](../artifacts/native-skins-k1/macos-1440x900-dark-notes.png) · [设置](../artifacts/native-skins-k1/macos-1440x900-dark-settings.png) |
| 八款静帧 | [浅色采样](../artifacts/native-skins-k1/macos-1000x680-light-samples.png) | [深色采样](../artifacts/native-skins-k1/macos-1000x680-dark-samples.png) |

- 圆角工作面露出纹理，画布仍显示网格。图库卡片、便签列表行和编辑底色、设置控件与弹层使用实色。自动检查覆盖启用皮肤后未选中便签行的底色。
- 选择器展示当前主题的实时静帧、名称和选中状态。AppKit 用方向键和回车从「极光」切换到「流体」，断言实际写入资料库。普通测试验证重开、缺失字段、未知 ID、损坏配置与写入失败。
- 按皮肤从 AppKit 的 sRGB 截图提取亮度最小值和最大值，取两端最小的对比度。最高强度下，浅色正文最低 13.47:1，次要文字与图标最低 5.09:1。深色正文最低 10.89:1，次要文字与图标最低 5.83:1。使用主题正文色和次要文字色，样本避开边缘圆角。[逐款数值](../artifacts/native-skins-k1/contrast.txt)
- 静态皮肤与动态开关关闭时不挂载时钟。普通测试动态切换系统减少动态效果，断言解除动画绑定。原生测试两秒内比较工作面像素和 Go 视图渲染次数，极光移动时画布与控件保持可用。

## 验证命令

环境为 Apple M4、macOS 27.3、Go 1.27.3、NSGo 0.4.0。以下命令从 `native/` 执行。

```sh
go vet ./...
go test -race ./...
go test . -run '^$' -bench '^BenchmarkPainterShader300$' -benchmem -benchtime=1s -count=3 -cpu=1

k1_stage=$(mktemp -d)
k1_mod=$(python3 scripts/prepare-nsgo.py "$k1_stage/sdk")
GOFLAGS="-modfile=$k1_mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$k1_mod -tags=canvepp_desktop" go test -race ./...
CGO_ENABLED=1 GOFLAGS="-modfile=$k1_mod -tags=canvepp_desktop" go tool nsgo test \
  -target macos -run '^TestNative(WorkspaceSkinScreenshots|SkinContrast|SkinIdleGoRendering|PainterSkinRaster)$' \
  -screenshots ../artifacts/native-skins-k1 .
./scripts/build-macos.sh
./scripts/build-windows.sh
```

先在基线上运行 `TestWorkspaceSkinControl`，断言失败于外观选择器缺失。初次接入后补测 `TestWorkspaceSkinKeepsNoteRowsSolid`，断言失败于未选中行的透明底。两项在最终代码上通过。Windows 打包在原生测试完成编译后启动，避免 Windows 的临时图标资源与 macOS vet 同时访问。

最终代码的普通和补丁模式均通过 `go vet ./...` 与 `go test -race ./...`。主包竞态测试分别为 186.825 秒和 179.877 秒。AppKit 的截图、实际像素对比度、动态渲染和 Painter 路径共四项通过。静态、窗口动画关闭与系统减少动态效果也通过普通测试。macOS arm64 和 Windows x64 构建脚本均成功。macOS 签名、两个 ZIP 完整性通过，已检查 Windows x86-64 应用和 NSIS 安装程序。

## 性能

| 300 个矩形 | Go 指令记录 p95 | AppKit／Metal 回放 p95 |
| --- | ---: | ---: |
| 固定几何 | 0.264 ms | 244.176 ms |
| 缩放 | 0.164 ms | 199.351 ms |
| 平移 | 0.153 ms | 235.814 ms |

矩形为画布逻辑尺寸 240 × 200 pt，在 1440 × 900 窗口内按 20 列排列。固定和平移用 25% 缩放，缩放用 20%–26%。分别复用 300 份带独立种子的「流体」画笔，保留圆角裁剪。Go 指令记录为单逻辑处理器三次 p95 的中位数。AppKit 每组 30 次回放，交替两组时间 uniforms 使固定几何也实际更新。采用临时 SDK 副本在 `apple.PlayOver` 中包住 `newPlayer(...).run()` 计时，计入 CoreGraphics 和 Metal 同步回读，排除截图编码和窗口系统合成。正式构建使用项目原有补丁。 [Go 基准](../artifacts/native-skins-k1/painter-benchmark.txt) · [原生计时](../artifacts/native-skins-k1/metal-timing.txt)

同一临时副本在 `shaderRender.loop` 记录成功提交的 Metal 帧。正常动画设置下测量连续两秒，纸张提交 0 帧，极光提交 40 帧。两种皮肤各触发 0 次 Go 视图渲染和 0 次 Go 画布绘制。极光前后抽样有 3,569 个像素变化，纸张为 0。 [原生计时](../artifacts/native-skins-k1/metal-timing.txt)

打包版在 1440 × 900 pt 深色画布空闲。每种设置启动独立进程，等待 4 秒，采集三段各约 10 秒的 `proc_pid_rusage` 用户态加内核态 CPU 时间。CPU 占单核墙钟时间的中位数为扁平 0.00043%、纸张 0.00048%、极光 0.06334%。极光三段范围 0.06079%–0.06372%。样本只覆盖应用进程。两次独立窗口捕获得到同一工作面，其中部采样 19,812 点有 11,344 点变化。 [CPU 原始记录](../artifacts/native-skins-k1/packaged-idle-cpu.jsonl) · [打包版扁平](../artifacts/native-skins-k1/macos-packaged-1440x900-dark-flat-1.png) · [极光第一帧](../artifacts/native-skins-k1/macos-packaged-1440x900-dark-aurora-1.png) · [极光第二帧](../artifacts/native-skins-k1/macos-packaged-1440x900-dark-aurora-2.png)

全部运行使用新建的临时 `--data-dir` 或隔离测试夹具。退出后核对试用 PID 54457 仍在运行。

## 未验证

- Windows 运行时的 Direct3D 11 皮肤、键盘和辅助技术。Windows 验证到编译与安装包。
- 真人在 macOS 和 Windows 上用实体键鼠、触控板、VoiceOver／Narrator 及输入法操作；原生测试使用 AppKit 测试驱动。
- 系统设置中手动切换减少动态效果，以及多屏、Space 和不同刷新率。减少动态效果行为由环境注入的回归覆盖。
- 单张便签的皮肤覆盖、画布便签底面、桌面窗口底面和「全部便签」详情底面属于 K-2。

## 合并接点

- `app.go` 在页面边界应用工作面 shader 和控件实底。若页面改名或换根节点，保留 `page.Child(surfaceKey)` 能定位到圆角工作面。设置正文和画布各自在自己的底面安装。
- `canvas.go` 和 `canvas_grid_darwin.go` 配合，仅在启用皮肤时使用透明网格纸面。合并 K-2 时保证工作面、网格、便签底色、便签皮肤与正文的绘制顺序。便签文件、工具条和弹层配色未改动。K-0 的 `noteToolSurface` 继续提供工具条实色底和墨色。
- `internal/nsview/view.go` 增加背景挂载和控件样式。若并行修改子节点、虚拟列表或叠放顺序，复核 shader 位于绘制及交互子元素下方。

## 改动文件

- `native/app.go`、`native/canvas.go`、`native/canvas_grid_darwin.go`、`native/settings.go`、`native/skin_settings.go`。
- `native/internal/nsview/{view.go,shader.go,shader_test.go}`。
- `native/internal/skin/{skin.go,programs.go,skin_test.go}`。
- `native/skin_settings_test.go`、`native/skin_native_test.go`、`docs/interface-design.md`、本记录及 [截图和测量结果](../artifacts/native-skins-k1/)。
