# Canvepp 桌面与移动端

使用 Go 1.27.3 与 NSGo 0.4.0。

## 检查与构建

```sh
./scripts/check.sh          # go vet ./... && go test -race ./...
./scripts/build-macos.sh
./scripts/build-windows.sh
```

- iPhone 端位于 `iphone/`，在安装 Xcode 与 iOS SDK 的 Mac 上使用 `go tool nsgo build -target ios_simulator` 构建。
- 独立资料库测试可用 `--data-dir /path/to/test-library`。
