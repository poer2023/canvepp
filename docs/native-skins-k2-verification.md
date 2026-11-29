# K-2 便签皮肤前置验证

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

## 基线检查

| 命令 | 结果 |
| --- | --- |
| 普通 SDK 的 `go vet ./...`、`go test -race ./...` | 均退出 0。主包竞态 239.601 秒。 |
| `GOFLAGS="-modfile=$k2_mod -tags=canvepp_desktop"` 下的 `go vet ./...`、`go test -race ./...` | 均退出 0。主包竞态 220.285 秒。 |
| `./scripts/build-macos.sh` | 退出 0，生成 arm64 ZIP，通过 ZIP 完整性检查。 |
| `./scripts/build-windows.sh` | 退出 0，生成 x64 ZIP 和 NSIS 安装器，通过 ZIP 完整性检查。 |

## 未验证

- K-2 三态覆盖的存储、迁移、历史、会话、备份与 Markdown 边界。
- 1000 × 680、1440 × 900 的两种主题产品原生截图，以及连续底面、弹层、焦点、动态刷新和编辑态一致性。
- 七色 × 两主题 × 八款皮肤的对比度，300 卡片的回放 p95、贴片首次耗时、淘汰与接缝。
- 打包窗口的真人操作、macOS 拼音和五笔、跨 Space 和多屏行为。
- Windows 安装后运行、微软拼音、键盘焦点与 DPI 行为。

## 合并注意

探针和本记录可以独立合入。后续若修复 SDK，在没有工作面 shader 或其他直接 canvas shader 初始化的进程中重跑独立组，再恢复 K-2。合并时需要保留 K-0 的透明工具条与 K-1 已有的便签外观设置接口。
