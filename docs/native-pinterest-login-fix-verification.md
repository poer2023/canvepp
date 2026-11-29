# G-3 Pinterest 网页登录验证

## 验收范围

右侧 Pinterest 网页在原 WebKit 会话中提交邮箱登录、处理 Pinterest 自己的二维码并返回收藏。关闭应用再启动后，同一打包版继续使用持久网页会话。遇到 Google 或 LINE 的浏览器登录入口时，在素材栏原位置提示改用 Pinterest 邮箱或二维码。保留工具栏图标、焦点气泡、普通外链、图片导入及官方 API 授权入口。

对照升级前的 `5e4b2dd` 与任务基线 `bb5d7e4`。自动验证使用隔离资料库及匿名样例。两种窗口尺寸与明暗主题的官方网页检查使用测试账号，资料库路径由新启动的测试实例显式指定。

## 升级对照与根因

- 从 `5e4b2dd` 和 `bb5d7e4` 分别导出干净检出，运行 `./scripts/build-macos.sh`。NSGo 分别为 0.2.0 和 0.4.0。两个 ZIP 的 `CFBundleIdentifier` 都是 `app.canvepp.native`。两提交的 `native/pinterest*` 源码一致。
- 两版 WebKit 样例都在 `didCommitNavigation` 和 `didFinishNavigation` 投递导航事件。登录页脚本打开空弹窗后，两个版本都记录 `popup=1 link=0 blank=1 allowed=0`，接着投递旧 `login` 事件，链接点击标记为 false。读取同一事件的 Go 分支可见，标记为 false 时没有反馈，标记为 true 时会把固定登录地址交给系统浏览器。后者的会话属于那个浏览器，无法给当前 WKWebView 建立 Pinterest 会话。两版均有这条逻辑，已复现的弹窗缺陷在升级前已存在。
- Pinterest 由 Canvepp 直接构造 WKWebView 与 data store。NSGo 挂载该原生视图并转送事件。v0.4.0 更新日志中的 WebView Cookie 管理接口未经过此路径。两版探针使用单独生成的 store UUID，`isPersistent` 均为 true，`httpCookieStore` 均可用。用样例域写入测试值，退出后由另一个进程在同一探针身份中读回，三版均通过。日志只记录布尔值和阶段。
- macOS 27.3 的探针目录形如 `~/Library/WebKit/<探针身份>/WebsiteDataStore/<探针 UUID>`。生产桥接以可执行文件的应用标识选择持久模式，再由 WebKit 以固定 UUID 选择 Pinterest 数据存储。`--data-dir` 不参与这个选择。探针仅打开独立的测试 store。
- 匿名 HTTP 请求访问显式登录 URL 返回 200，保留 `next=%2Fme%2Fpins%2F`。直接访问收藏在本次匿名采样中经过两次重定向并进入 `/login/?next=me`。因此保留显式登录按钮指定的收藏回跳地址，将表单、二维码与登录结果交由 Pinterest 自身处理。 [WebKit 数据存储](https://developer.apple.com/documentation/webkit/wkwebsitedatastore) · [Pinterest 登录帮助](https://help.pinterest.com/en/article/log-in-and-out-of-pinterest)

## 实现

- WKUIDelegate 统一处理新窗口。Google、LINE 与登录入口的空弹窗会留在原素材栏并显示登录方式提示。Pinterest 自身的表单和导航仍由原 WKWebView 处理。Pinterest 登录流程中的本站弹窗可转入当前视图。
- 显式登录以官方收藏地址为回跳目标。重新挂载视图时，在观察到离开登录页后从收藏入口开始。当前视图中的导航与表单请求持续由 WebKit 推进，重新渲染时不会用挂载地址再次请求页面。
- macOS 14 及更新版本沿用固定标识的持久 store。macOS 13 的正式包改用应用默认的持久 WKWebsiteDataStore。预览构建仍使用内存存储。Windows 的 Chrome 素材栏与 Pinterest 官方 API OAuth 路径沿用现有实现。 [WebKit 默认存储](https://developer.apple.com/documentation/webkit/wkwebsitedatastore/default%28%29)

## 验证命令

在 `native/` 执行。

```sh
go vet ./...
go test -race ./...
go test . -run '^TestPinterest(ThirdPartyLoginNavigation|FirstPartyLoginPopup|LoginReturnToSaved)$' \
  -bench '^BenchmarkPinterestLoginNavigation$' -benchmem

stage=$(mktemp -d)
mod=$(python3 scripts/prepare-nsgo.py "$stage/sdk")
GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go test -race ./...
CGO_ENABLED=1 GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go tool nsgo test -target macos \
  -run '^TestPinterest(ThirdPartyLoginNavigation|FirstPartyLoginPopup|LoginReturnToSaved)$' .
./scripts/build-macos.sh
./scripts/build-windows.sh
```

- 普通和补丁模式的 vet、竞态测试均通过。主包竞态测试分别耗时 215.019 秒和 200.391 秒。NSGo macOS 目标定向通过 3 项测试。
- macOS arm64 和 Windows x64 打包脚本均返回 0。macOS 深度签名校验通过，Windows 生成 ZIP 和 NSIS 安装器。
- 单测覆盖 Google、LINE、首页与登录页的脚本空弹窗、本站弹窗、非本站来源、回跳地址与重新挂载。基准为 703.0 ns/op、432 B/op、3 allocs/op（Apple M4）。
- 修复版的 WebKit 样例取消同一个空弹窗，向 Canvepp 投递 `login-blocked`。原素材栏组件的隐藏窗口样例从空弹窗、Google 顶层导航和 LINE 弹窗都收到登录提示状态，并停留在原登录页。样例使用补丁 SDK、独立进程和临时 `--data-dir`。

## 实机检查步骤

1. 用新打包版和全新临时 `--data-dir` 进入画布，打开右侧 Pinterest 素材栏，点击「Pinterest 网页登录」。需要从干净 WebKit 会话开始时，可使用独立 macOS 测试用户。
2. 在 Pinterest 自己的表单里输入邮箱和密码，确认右栏进入已登录页面，并能在收藏中打开已有 Pin。另一次用二维码验证，手机登录 Pinterest、和 Mac 处于同一 Wi‑Fi，扫描右栏二维码并在手机上确认。
3. 收起再展开素材栏。正常退出测试实例后，用同一应用包和临时资料库重新启动。检查账号和收藏仍可浏览。
4. 在退出状态下点击 Google 与 LINE 入口，确认原素材栏可见「请在素材栏使用 Pinterest 邮箱或二维码登录。」再使用表单或二维码。如果该区域没有显示其中一个入口，记录地区和入口情况。
5. 在浅色、深色主题及 1000×680、1440×900 两种尺寸检查提示、焦点、缩窄面板、前后导航和刷新。

## 未验证

- 可见应用窗口中的官方 Pinterest 页面、真实邮箱密码和二维码登录、私人收藏与重启后的官方会话，留待持有账号的人实测。样例验证的是 WebKit 回调及临时 store。
- 实际官方 Google 与 LINE 入口、地区变体、两种尺寸和主题、键盘与鼠标交互、输入法组字及候选窗。
- macOS 13 的持久存储兼容分支。
- Windows 安装和运行，包括 Chrome 嵌入、真实账号、拖放与输入法。此环境只构建 Windows x64。

## 合并注意事项

改动限于 `pinterest_web.go`、`pinterest_native_darwin.go`、`pinterest_native_darwin.m`、`pinterest_web_test.go` 和本记录。两侧的 macOS 桥接与 `pinterest_web.go` 一起合入，以保持 `login-blocked` 事件与素材栏状态同步。与便签任务没有已知重叠文件。
