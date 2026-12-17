# 第三方组件 · Third-party notices

轻同步是独立开发的客户端，与 Syncthing 官方项目无隶属关系。[MIT 许可](LICENSE)适用于本仓库的原创代码。第三方组件保留各自的许可和署名。

LumaSync is an independent client, unaffiliated with the Syncthing project. The [MIT license](LICENSE) covers original code in this repository. Third-party components retain their own licenses and notices.

## Syncthing

轻同步使用本机 REST API 与独立运行的 Syncthing v2.2.0 通信。构建脚本下载上游未修改的源码和二进制文件。分发包含引擎的安装包时，请保留许可文件以及对应版本的源码获取方式。

LumaSync communicates with a separate Syncthing v2.2.0 process over its local REST API. The build downloads unmodified upstream source and binaries. Keep the notices and the corresponding source link with any distribution of the engine.

- [Syncthing v2.2.0](https://github.com/syncthing/syncthing/releases/tag/v2.2.0) · Copyright The Syncthing Authors · [MPL 2.0](https://www.mozilla.org/MPL/2.0/)
- [对应源码及依赖 / Corresponding source and vendored dependencies](https://github.com/syncthing/syncthing/releases/download/v2.2.0/syncthing-source-v2.2.0.tar.gz)
- [公共中继目录 / Public relay directory](https://relays.syncthing.net/endpoint) · [随程序分发的候选节点 / Bundled relay candidates](src/bridge/public-relays.txt)

## 界面与平台 · UI and platform components

| 组件 / Component | 用途 / Use | 许可 / License |
| --- | --- | --- |
| [Lucide 0.468.0](https://github.com/lucide-icons/lucide) | [界面图标 / UI icons](src/bridge/web/icons.js) | [ISC and Feather attribution](src/assets/Lucide-LICENSE.txt) |
| [ZXing 3.5.3](https://github.com/zxing/zxing/tree/zxing-3.5.3) | Android QR scanning | [Apache 2.0](src/android/licenses/ZXing-LICENSE.txt) · [Notices](src/android/licenses/ZXing-NOTICE.txt) |
| [Go](https://go.dev/) · [x/sys](https://pkg.go.dev/golang.org/x/sys) | Runtime and OS integration | [Go license](https://go.dev/LICENSE) · [x/sys license](https://github.com/golang/sys/blob/v0.35.0/LICENSE) |
| [go-webview2](https://github.com/wailsapp/go-webview2/tree/v1.0.23) | Windows WebView2 integration | [MIT](https://github.com/wailsapp/go-webview2/blob/v1.0.23/LICENSE) · [Loader ISC](https://github.com/wailsapp/go-webview2/blob/v1.0.23/webviewloader/LICENSE) |
| [go-winloader](https://github.com/jchv/go-winloader) | Windows loader dependency | [ISC](https://github.com/jchv/go-winloader/blob/715c2860da7e/LICENSE.md) |

[通用许可脚本 / Shared notices](src/notices.sh) · [Windows 打包 / Packaging](src/windows/build.sh) · [Android 打包 / Packaging](src/android/build.sh)
