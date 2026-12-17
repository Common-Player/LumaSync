# 从源码构建 · Building from source

轻同步 0.3.1 为试用版。三个平台的安装包都从 macOS 构建。此版本尚未完成安装和运行测试。

LumaSync 0.3.1 is a preview. Build all three installers on macOS. Installation and runtime behavior for this version have not been tested.

## 准备环境 · Prerequisites

| 工具 / Tool | 用途 / Purpose |
| --- | --- |
| Apple Command Line Tools, Swift 5.10+, macOS SDK | macOS 13+ 通用应用与 DMG / Universal app and disk image |
| Go with toolchain downloads enabled | 编译桥接服务与引擎，脚本指定 Go 1.26.12 / The scripts request Go 1.26.12 |
| Python 3, pip, Bash, curl, unzip, zip | 下载依赖、生成许可文件并打包 / Fetch dependencies and package the apps |
| JDK 21, OpenSSL | 编译和签名 APK / Build and sign the APK |
| LLVM `llvm-windres`, NSIS 3 `makensis` | Windows 资源与安装程序 / Windows resources and installer |

在仓库根目录执行。首次构建需要联网，并预留数 GB 空间。运行前请阅读 [Android SDK 许可条款](https://developer.android.com/studio/terms)。

Run from the repository root. The first build downloads dependencies and requires several GB of disk space. Review the [Android SDK terms](https://developer.android.com/studio/terms) first.

```sh
bash src/build-all.sh
```

脚本下载固定版本的 Syncthing、Android SDK 35、Build Tools 35.0.1、NDK r27d 和 ZXing 3.5.3。可用 `ANDROID_HOME` 指向已有 SDK，用 `NDK_CC` 指向兼容 Android API 30 的 ARM64 Clang。用 `RC`、`NSIS` 指定 Windows 工具路径。

The build fetches pinned versions of Syncthing, Android SDK 35, Build Tools 35.0.1, NDK r27d and ZXing 3.5.3. Set `ANDROID_HOME` to reuse an SDK or `NDK_CC` to select an Android API 30 ARM64 Clang compiler. Set `RC` and `NSIS` to override Windows tool paths.

| 默认输出 / Output | 签名 / Signing |
| --- | --- |
| `outputs/LumaSync-macOS-Universal.dmg` | 临时签名，未经公证 / Ad hoc, not notarized |
| `outputs/LumaSync-Windows-x64-Setup.exe` | 未签名 / Unsigned |
| `outputs/LumaSync-Android-arm64.apk` | 首次构建生成本地测试密钥 / Locally generated test key |

**请勿提交 `keys/`。** 同一 Android 应用的后续升级需要相同签名。保留自己的密钥和密码。使用不同签名的 APK 无法直接覆盖旧版。

**Keep `keys/` private.** Back up your own signing key and password. An APK signed with a different key cannot update an existing installation in place.

## 项目结构 · Project layout

- [src/bridge](../src/bridge) — Go 服务、配对、重连与共享界面 / Go bridge, pairing, reconnection and shared web UI
- [macOS](../src/mac) · [Windows](../src/windows) · [Android](../src/android) — 原生窗口、系统集成和打包 / Native shells, OS integration and packaging
- [src/test](../src/test) — 本地多实例、中继和界面测试 / Local multi-device, relay and UI tests

## 使用限制 · Limitations

- 传输时须有持有文件的设备和接收端同时在线。中继不提供离线存储。若同一目录也由其他同步程序管理，可能出现冲突。
- 首次配对请在可信渠道核对设备身份。发现服务和中继可能接触设备 ID、网络地址等信息。请勿在公开问题中粘贴配对码、配置文件或未脱敏的日志。
- 0.3.1 会在已配对设备持续离线后尝试备用公共中继。建议两端都升级，保持系统时间准确。网络限制可能让所有线路都不可用。
- Android 需要文件访问权限，扫码另需相机权限。系统节电策略可能中断后台同步。

Both devices must be online for transfers. Relays do not store offline copies. Avoid using another sync tool on the same folder.

Verify peer identities over a trusted channel. Discovery services and relays may see device IDs and network addresses. Keep pairing codes, configuration files and unredacted logs out of public issues.

Version 0.3.1 tries alternate public relays for previously connected devices that stay offline. Update both ends and keep the system clocks accurate. Network restrictions can still prevent a connection.

Android needs file access and requests camera access for QR scanning. Battery restrictions can interrupt background sync.
