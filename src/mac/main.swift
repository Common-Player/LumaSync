import AppKit
import WebKit

private let showDockIconKey = "showDockIcon"

private final class SyncWindow: NSWindow {
    override func miniaturize(_ sender: Any?) {
        // In menu bar mode, avoid leaving a window thumbnail in the Dock.
        if NSApp.activationPolicy() == .accessory { orderOut(sender) }
        else { super.miniaturize(sender) }
    }
}

// Keep the write end open for the entire session. On normal exit or a crash,
// EOF tells the bridge to shut down only the engine it launched.
private final class Service {
    let process = Process()
    let input = Pipe()
    let output = Pipe()

    func start(ready: @escaping (String) -> Void, exited: @escaping () -> Void) throws {
        let helpers = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers")
        let files = FileManager.default
        let home = try files.url(for: .applicationSupportDirectory, in: .userDomainMask,
                                 appropriateFor: nil, create: true)
            .appendingPathComponent("LumaSync/data", isDirectory: true)
        try files.createDirectory(at: home, withIntermediateDirectories: true,
                                  attributes: [.posixPermissions: 0o700])
        let root = files.homeDirectoryForCurrentUser.appendingPathComponent("LumaSync")
        process.executableURL = helpers.appendingPathComponent("bridge")
        process.arguments = [
            "-home", home.path, "-engine", helpers.appendingPathComponent("syncthing").path,
            "-root", root.path, "-platform", "mac"
        ]
        process.standardInput = input
        process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        try process.run()
        let reader = output.fileHandleForReading
        DispatchQueue.global(qos: .userInitiated).async { [process] in
            var buffer = Data()
            var sent = false
            while true {
                // read(upToCount:) may wait for a full buffer on macOS. The
                // bridge writes a single short URL, then keeps stdout open.
                let bytes = reader.availableData
                if bytes.isEmpty { break }
                // Drain later log messages without persisting the launch token.
                guard !sent else { continue }
                buffer.append(bytes)
                if let end = buffer.firstIndex(of: 10) {
                    let line = String(decoding: buffer[..<end], as: UTF8.self)
                        .trimmingCharacters(in: .whitespacesAndNewlines)
                    DispatchQueue.main.async { ready(line) }
                    sent = true
                    buffer.removeAll()
                } else if buffer.count > 8192 {
                    DispatchQueue.main.async { ready("") }
                    sent = true
                }
            }
            if !sent && !buffer.isEmpty {
                let line = String(decoding: buffer, as: UTF8.self)
                DispatchQueue.main.async { ready(line) }
            }
            // Preserve ordering when the service prints ERROR and exits immediately.
            process.waitUntilExit()
            DispatchQueue.main.async(execute: exited)
        }
    }

    func stop() {
        try? input.fileHandleForWriting.close()
        let child = process
        DispatchQueue.main.asyncAfter(deadline: .now() + 15) {
            if child.isRunning { child.terminate() }
        }
    }
}

private final class Delegate: NSObject, NSApplicationDelegate, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler {
    private var window: NSWindow!
    private var status: NSStatusItem!
    private var web: WKWebView!
    private var service: Service?
    private var base: URL?
    private var quitting = false
    private var failed = false
    private var picking = false
    private let progress = NSProgressIndicator()
    private let message = NSTextField(wrappingLabelWithString: "")
    private lazy var retry = NSButton(title: "重新启动", target: self, action: #selector(start))

    func applicationDidFinishLaunching(_ notification: Notification) {
        configureMenus()
        let screen = NSScreen.main?.visibleFrame.size ?? NSSize(width: 1200, height: 860)
        let rect = NSRect(x: 0, y: 0, width: min(1060, screen.width - 48),
                           height: min(760, screen.height - 70))
        window = SyncWindow(contentRect: rect, styleMask: [.titled, .closable, .resizable, .miniaturizable],
                            backing: .buffered, defer: false)
        window.title = "轻同步"
        window.contentMinSize = NSSize(width: 380, height: 500)
        window.tabbingMode = .disallowed
        window.isReleasedWhenClosed = false
        window.titlebarSeparatorStyle = .none
        window.center()

        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.preferences.javaScriptCanOpenWindowsAutomatically = false
        for name in ["pick", "copy"] {
            config.userContentController.add(self, name: name)
        }
        web = WKWebView(frame: rect, configuration: config)
        web.navigationDelegate = self
        web.uiDelegate = self
        web.allowsLinkPreview = false
        web.autoresizingMask = [.width, .height]
        web.isHidden = true
        let content = window.contentView!
        progress.style = .spinning
        progress.controlSize = .regular
        message.font = .systemFont(ofSize: 15, weight: .medium)
        message.alignment = .center
        message.maximumNumberOfLines = 5
        retry.bezelStyle = .rounded
        let stack = NSStackView(views: [progress, message, retry])
        stack.orientation = .vertical
        stack.spacing = 16
        stack.translatesAutoresizingMaskIntoConstraints = false
        content.addSubview(stack)
        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: content.centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: content.centerYAnchor),
            stack.widthAnchor.constraint(lessThanOrEqualTo: content.widthAnchor, constant: -56),
            message.widthAnchor.constraint(lessThanOrEqualToConstant: 480)
        ])
        content.addSubview(web)
        showWindow()
        start()
    }

    private func configureMenus() {
        let bar = NSMenu()
        func menu(_ title: String) -> NSMenu {
            let next = NSMenu(title: title)
            bar.addItem(withTitle: title, action: nil, keyEquivalent: "").submenu = next
            return next
        }
        func item(_ menu: NSMenu, _ title: String, _ action: Selector, _ key: String = "") {
            let entry = menu.addItem(withTitle: title, action: action, keyEquivalent: key)
            if responds(to: action) { entry.target = self }
        }
        let app = menu("轻同步")
        item(app, "关于轻同步", #selector(NSApplication.orderFrontStandardAboutPanel(_:)))
        item(app, "开源许可", #selector(notices))
        app.addItem(.separator())
        item(app, "隐藏轻同步", #selector(NSApplication.hide(_:)), "h")
        item(app, "退出轻同步", #selector(NSApplication.terminate(_:)), "q")
        let edit = menu("编辑")
        item(edit, "撤销", Selector(("undo:")), "z")
        item(edit, "重做", Selector(("redo:")), "Z")
        edit.addItem(.separator())
        item(edit, "剪切", #selector(NSText.cut(_:)), "x")
        item(edit, "复制", #selector(NSText.copy(_:)), "c")
        item(edit, "粘贴", #selector(NSText.paste(_:)), "v")
        item(edit, "全选", #selector(NSText.selectAll(_:)), "a")
        let windows = menu("窗口")
        item(windows, "显示轻同步", #selector(showWindow))
        item(windows, "最小化", #selector(NSWindow.performMiniaturize(_:)), "m")
        item(windows, "关闭窗口", #selector(NSWindow.performClose(_:)), "w")
        NSApp.mainMenu = bar
        NSApp.windowsMenu = windows
        status = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        let icon = NSImage(systemSymbolName: "arrow.triangle.2.circlepath", accessibilityDescription: "轻同步")
        icon?.isTemplate = true
        status.button?.image = icon ?? NSApp.applicationIconImage
        status.button?.toolTip = "轻同步"
        let actions = NSMenu()
        item(actions, "显示轻同步", #selector(showWindow))
        let dockItem = actions.addItem(withTitle: "在 Dock 中显示图标",
                                       action: #selector(toggleDockIcon(_:)), keyEquivalent: "")
        dockItem.target = self
        dockItem.state = NSApp.activationPolicy() == .regular ? .on : .off
        actions.addItem(.separator())
        item(actions, "关于轻同步", #selector(NSApplication.orderFrontStandardAboutPanel(_:)))
        item(actions, "开源许可", #selector(notices))
        actions.addItem(.separator())
        item(actions, "退出轻同步", #selector(NSApplication.terminate(_:)), "q")
        status.menu = actions
    }

    @objc private func toggleDockIcon(_ sender: NSMenuItem) {
        let show = NSApp.activationPolicy() != .regular
        let minimized = window.isMiniaturized
        let visible = window.isVisible && !minimized && !NSApp.isHidden
        guard NSApp.setActivationPolicy(show ? .regular : .accessory) else {
            NSSound.beep()
            return
        }
        UserDefaults.standard.set(show, forKey: showDockIconKey)
        sender.state = show ? .on : .off
        if !show && minimized {
            window.deminiaturize(nil)
            window.orderOut(nil)
        }
        if visible {
            DispatchQueue.main.async { [weak self] in self?.showWindow() }
        }
    }

    @objc private func notices() {
        if let url = Bundle.main.url(forResource: "Notices", withExtension: "txt") {
            NSWorkspace.shared.open(url)
        }
    }

    @objc private func showWindow() {
        if NSApp.isHidden { NSApp.unhide(nil) }
        if window.isMiniaturized { window.deminiaturize(nil) }
        window.makeKeyAndOrderFront(nil)
        if #available(macOS 14, *) { NSApp.activate() }
        else { NSApp.activate(ignoringOtherApps: true) }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        showWindow()
        return true
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        guard let current = service, current.process.isRunning else { return .terminateNow }
        quitting = true
        current.stop()
        return .terminateLater
    }

    @objc private func start() {
        guard service == nil, !quitting else { return }
        failed = false
        message.stringValue = "正在启动轻同步…"
        retry.isHidden = true
        progress.isHidden = false
        progress.startAnimation(nil)
        let next = Service()
        service = next
        do {
            try next.start(ready: { [weak self, weak next] line in
                guard let self, let next, self.service === next, !self.failed, !self.quitting else { return }
                guard let url = URL(string: line), url.scheme == "http", url.host == "127.0.0.1",
                      let port = url.port, (1...65535).contains(port), url.user == nil, url.password == nil,
                      url.query == nil, url.fragment == nil, url.path.count > 8, line.hasSuffix("/") else {
                    let detail = line.hasPrefix("ERROR") ? String(line.dropFirst(5)).trimmingCharacters(in: .whitespaces) : ""
                    self.fail(detail.isEmpty ? "无法连接本机同步服务。" : detail)
                    return
                }
                self.base = url
                self.web.load(URLRequest(url: url))
            }, exited: { [weak self, weak next] in
                guard let self, let next, self.service === next else { return }
                self.service = nil
                if self.quitting {
                    NSApp.reply(toApplicationShouldTerminate: true)
                } else {
                    if !self.failed { self.fail("本机同步服务已停止。请重新启动。") }
                    self.retry.isEnabled = true
                }
            })
            DispatchQueue.main.asyncAfter(deadline: .now() + 60) { [weak self, weak next] in
                guard let self, let next, self.service === next, self.base == nil, !self.failed else { return }
                self.fail("启动时间过长，请检查磁盘空间后重试。")
            }
        } catch {
            service = nil
            fail("无法启动轻同步。\n" + error.localizedDescription)
        }
    }

    private func fail(_ detail: String) {
        guard !failed, !quitting else { return }
        failed = true
        base = nil
        web.isHidden = true
        web.stopLoading()
        service?.stop()
        progress.stopAnimation(nil)
        progress.isHidden = true
        message.stringValue = detail
        retry.isEnabled = service == nil
        retry.isHidden = false
    }

    private func trusted(_ url: URL?) -> Bool {
        guard let base, let url, url.scheme == base.scheme, url.host == base.host, url.port == base.port,
              url.user == nil, url.password == nil else { return false }
        return url.standardized.absoluteString.hasPrefix(base.absoluteString)
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        let allowed = action.targetFrame?.isMainFrame == true && trusted(action.request.url)
        decisionHandler(allowed ? .allow : .cancel)
    }

    func webView(_ webView: WKWebView, decidePolicyFor response: WKNavigationResponse,
                 decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void) {
        guard response.isForMainFrame && trusted(response.response.url) else {
            decisionHandler(.cancel)
            return
        }
        if let http = response.response as? HTTPURLResponse, http.statusCode >= 400 {
            decisionHandler(.cancel)
            fail("无法载入轻同步界面。请重试。")
        } else {
            decisionHandler(.allow)
        }
    }

    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
                 for navigationAction: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? { nil }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        guard trusted(webView.url) else { return }
        progress.stopAnimation(nil)
        webView.isHidden = false
        window.makeFirstResponder(webView)
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        if (error as NSError).code != NSURLErrorCancelled { fail("无法载入本机同步界面。请重试。") }
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        if (error as NSError).code != NSURLErrorCancelled { fail("本机同步界面加载中断。请重试。") }
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        if let base, !quitting { webView.load(URLRequest(url: base)) }
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive request: WKScriptMessage) {
        guard request.webView === web, request.frameInfo.isMainFrame, trusted(web.url),
              let text = request.body as? String else { return }
        if request.name == "copy", text.utf8.count <= 32768 {
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(text, forType: .string)
        }
        guard request.name == "pick", !picking else { return }
        picking = true
        let panel = NSOpenPanel()
        panel.prompt = "选择文件夹"
        panel.canCreateDirectories = true
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.beginSheetModal(for: window) { [weak self, base] result in
            guard let self else { return }
            self.picking = false
            guard self.base == base, self.trusted(self.web.url) else { return }
            let path = result == .OK ? (panel.url?.path ?? "") : ""
            // Use WebKit's value bridge so quotes, newlines and Unicode stay data.
            self.web.callAsyncJavaScript("window.onPicked(path)", arguments: ["path": path],
                                        in: nil, in: .page, completionHandler: nil)
        }
    }
}

private let app = NSApplication.shared
private let delegate = Delegate()
app.setActivationPolicy(UserDefaults.standard.bool(forKey: showDockIconKey) ? .regular : .accessory)
app.delegate = delegate
app.run()
