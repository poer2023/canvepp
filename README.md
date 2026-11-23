# Canvepp

Canvepp 是本地图像画布，支持保存多张画布、编辑图片和文字、管理参考图、查看生成历史以及导出和恢复资料库。桌面应用使用 Go 与 NSGo，源码位于 [native/](native/README.md)。

## 开发

进入 `native/` 运行 `go test ./...`。构建和资料库使用方式见 [桌面开发说明](native/README.md)。

## 旧版资料

已有 React 版资料可以从桌面端的「设置 → 数据 → 导入画布或备份」导入。也可以用 `--import-legacy` 指定旧版资料目录。导入会复制资料，旧目录留作备份。

本次退役前的 React 源码、未提交改动及旧插件配置已归档至 `artifacts/retired-react-f2b1e77-20261123/source/`。

旧 MyGo 桌面源码已归档至 `artifacts/retired-mygo-0.6.12-20261123/native/`。实机结果见[迁移验证记录](docs/native-nsgo-migration-verification.md)。
