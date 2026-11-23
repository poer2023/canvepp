---
name: canvepp
description: Open the installed Canvepp desktop app and locate a saved image canvas.
---

# Canvepp 图像画布

用户要打开 Canvepp 时，启动或显示已安装的桌面应用。在 macOS 可用 `open -b app.canvepp.native`。在 Windows 从开始菜单打开「Canvepp」。使用桌面自动化确认应用窗口，再从「全部画布」或搜索打开用户指定的画布。

验收时可用应用的 `--data-dir` 参数启动独立资料库。测试数据可在「设置 → 数据」导入。

生图由用户在画布里提交。使用应用的生成状态和历史核对结果。历史中状态不明的任务应先检查原运行，避免重复提交。
