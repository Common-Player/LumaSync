<p align="center">
  <img src="src/bridge/web/scene.svg" width="230" alt="电脑与手机同步文件 · Sync between a computer and a phone">
</p>
<h1 align="center">轻同步 · LumaSync</h1>
<p align="center">
  <strong>在电脑和手机之间同步你选的文件夹，无需注册。</strong><br>
  Sync the folders you choose across your computers and phone. No account required.
</p>
<p align="center">
  macOS 13+ (Apple Silicon &amp; Intel) · Windows 10/11 (x64) · Android 11+ (ARM64)
</p>
<p align="center">
  <a href="#快速开始">中文</a> · <a href="#quick-start">English</a> · <a href="docs/BUILD.md">构建 / Build</a> · <a href="LICENSE">MIT</a>
</p>

## 快速开始

想在手机上继续编辑电脑里的笔记？轻同步基于 [Syncthing](https://github.com/syncthing/syncthing)，默认不共享任何文件夹。设备优先直连，无法直连时会尝试通过公共中继传输加密数据。

1. **配对**　在一台设备的「我的设备」中复制配对 ID 或展示二维码。另一台点「添加设备」，粘贴 ID 或用安卓扫码，再发送邀请。
2. **确认**　在收到邀请的设备上核对 ID，点一次「确认连接」。
3. **选文件夹**　在「同步概览」点「添加文件夹」，勾选共享设备。接收端选择保存位置后确认接收。

**双向同步会传播删除和覆盖。** 请先用测试文件夹试用，并单独备份重要文件。配对 ID 可能含网络地址，只发给信任的人。

## Quick start

Keep a notes folder in sync between your laptop and phone with [Syncthing](https://github.com/syncthing/syncthing). Nothing is shared by default. Devices try a direct connection first and can use a public relay to forward encrypted traffic.

1. **Pair.** Open My Devices (我的设备) on one device. On the other, choose Add Device (添加设备), paste the pairing ID or scan the QR code on Android, then send the invitation.
2. **Confirm.** Check the sender’s ID and select Confirm Connection (确认连接) once.
3. **Choose a folder.** Select Add Folder (添加文件夹), choose the devices to share with, then accept the invitation and pick a local folder on each receiving device.

**Two-way sync propagates deletions and overwrites.** Start with a test folder and keep a separate backup. Pairing IDs can include network addresses. Share them only with people you trust.

---

**0.3.1 试用版 · Preview**　当前界面为中文，仅发布源码。<br>
The app UI is in Chinese. This preview is distributed as source only.

[构建与使用限制 / Build and limitations](docs/BUILD.md) · [第三方许可 / Third-party notices](THIRD_PARTY_NOTICES.md)
