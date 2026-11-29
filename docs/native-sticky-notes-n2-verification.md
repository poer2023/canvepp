# N-2 画布便签绘制验收

## 验收合同

- 已保存的便签由画布直接绘制。沿用图片卡片的圆角和悬停、选中描边。七种颜色用实底，正文四周留 12 pt。内容超高时裁剪，以底部 1 pt 细线表示还有内容。
- 正文用 `notedoc` 解析和 `noteview` 排版、绘制。正文、内容宽度和样式变化时更新每节点缓存。位置和画布缩放复用 100% 排版。视口外跳过便签，删除节点释放缓存。
- 正文字号投影到屏幕低于 4 px 时只画首行标题和底色，低于 2 px 时只画底色。降级期间跳过正文排版。
- 在 1000 × 680 和 1440 × 900 的 AppKit 渲染窗口检查明暗主题、七色、描边、裁剪和两档降级。正文与底色至少 4.5:1。
- 300 张可见便签预热后，静置、拖动和缩放不触发正文排版。用相同数量的合成便签在隔离资料库测量画布 `paintCPU_p95_ms`，目标不超过 4 ms。

## 绘制与缓存

- `paintCanvas` 先按视口筛选，便签走 `canvas_note.go` 的绘制分支，再经过已有的描边分支。链接沿用下划线辨识，与正文同色。行内代码使用相对于便签底色的实色底。
- 缓存归属 `Editor`。正文更新使对应节点的解析和排版失效，宽度和样式变化只刷新排版。缩放时将 100% 排版投影到屏幕。删除和重建节点索引时释放失效节点的缓存。
- 只向绘制器提交可见行。文本绘制复用各文字片段的基线偏移，减少拖动或缩放时的文字测量和绘制命令分配。
- 后续接入编辑器时可共用 `canvasNoteStyle` 和 `canvasNotePadding`，把内容宽度和原点传给 `notedoc` 与 `noteview`。

## AppKit 渲染

| 逻辑尺寸 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [截图](../artifacts/native-sticky-notes-n2/macos-1000x680-light.png) | [截图](../artifacts/native-sticky-notes-n2/macos-1000x680-dark.png) |
| 1440 × 900 | [截图](../artifacts/native-sticky-notes-n2/macos-1440x900-light.png) | [截图](../artifacts/native-sticky-notes-n2/macos-1440x900-dark.png) |

截图覆盖七种色值、标题、粗体、斜体、代码、删除线、链接、两层列表、复选框、选中与悬停描边，以及短便签的裁剪细线。`TestNotePaletteContrast` 通过，十四组正文与底色均超过 4.5:1。两级降级分别在 Retina 11% 与 5.5% 缩放捕获。 [首行标题](../artifacts/native-sticky-notes-n2/macos-title-only.png) · [仅底色](../artifacts/native-sticky-notes-n2/macos-color-only.png)

## 性能验收

Apple M4、Go 1.27.3、NSGo 0.2.0。测试脚本用临时资料库生成 20 × 15 张 240 × 200 pt 的便签，每张正文 2,161 字节。Canvepp 测试进程窗口为 1440 × 900 pt，画布为 1190 × 866 pt，像素比为 2。适应画布得到约 21.12% 缩放，300 张均进入正文绘制路径。预热后每 17 ms 向画布输入处理器送入一次拖动或缩放事件，各送入 180 次，由应用关闭时的 `--receipt` 记录绘制耗时。 [测试脚本](../artifacts/native-sticky-notes-n2/run-receipt.py)

| 操作 | 绘制样本 | `paintCPU_p95_ms` | 记录 |
| --- | ---: | ---: | --- |
| 拖动单张便签 | 195 | 1.39 | [应用记录](../artifacts/native-sticky-notes-n2/receipt-drag.json) |
| 缩放整张画布 | 192 | 2.09 | [应用记录](../artifacts/native-sticky-notes-n2/receipt-zoom.json) |

无界面基准使用 1100 × 800 pt 视口、2 倍像素比和 300 张默认尺寸的富文本便签。每次迭代用两帧模拟平移缩放与返回原视角。三轮绘制 CPU p95 为 1.69–1.83 ms，每迭代平均 3.71–3.85 ms。 [基准记录](../artifacts/native-sticky-notes-n2/benchmark.txt)

## 验证命令

从 `native/` 运行以下命令。单元测试覆盖缓存命中时的零排版分配、正文／宽度／主题变更、删除／撤销／重建索引、300 张可见节点反复绘制、视口外节点、两档冷缓存降级，以及缓存文字命令与 NSGo 原命令的对齐和基线等价。

```sh
go vet ./...
go test -race ./...
go test . -run '^$' -bench '^BenchmarkCanvasNotePaint300$' -benchmem -benchtime=1s -count=3
go tool nsgo test -target macos -run '^TestNativeCanvasNote(Degradation)?Screenshots$' \
  -screenshots ../artifacts/native-sticky-notes-n2 .
./scripts/build-macos.sh
./scripts/build-windows.sh
python3 ../artifacts/native-sticky-notes-n2/run-receipt.py
```

`go vet ./...` 与 `go test -race ./...` 均退出 0。AppKit 测试通过两项，产出六张截图。macOS arm64 构建和签名校验通过。Windows x64 构建、ZIP 和 NSIS 安装包生成通过。 [竞态测试](../artifacts/native-sticky-notes-n2/race.txt) · [AppKit](../artifacts/native-sticky-notes-n2/appkit.txt) · [macOS 构建](../artifacts/native-sticky-notes-n2/build-macos.txt) · [Windows 构建](../artifacts/native-sticky-notes-n2/build-windows.txt)

## 合并注意项

- `canvas.go` 改动集中在 `paintCanvas` 的便签分支和绘制命令缓冲区。N-3 接入时可在该便签分支处理编辑态的绘制。共享的悬停与选中描边位于分支之后。
- `model.go` 仅在 `Editor` 增加绘制缓存字段，并在删除和重建索引路径清理节点缓存。若其他编号同时修改这些位置，合并时应保留两个缓存清理入口。
- `noteview/paint.go` 的新增绘制选项可选。未传入时仍遍历所有行，并计算相同的文字基线，E-4 的编辑器文件无改动。`recovery_test.go` 将已有 `TestMain` 接到 NSGo 测试框架，RPC 夹具分支保持原有行为。

## 未验证

- macOS 安装包内通过实体鼠标、滚轮、触控板执行手动拖动和缩放。产品窗性能取自测试输入，指标覆盖 CPU 绘制命令构造。
- Windows 上的真实窗口、绘制、交互和输入法。
- macOS 真实输入法、候选窗和实际组字。100% 与 200% 下进出编辑的文字对位随 N-3 集成验证。
- 合入后的正式资料库只读核对由主控安排。本轮使用独立临时资料库。
