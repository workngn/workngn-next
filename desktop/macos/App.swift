import Cocoa
import WebKit

@MainActor
final class App: NSObject, NSApplicationDelegate, WKNavigationDelegate {
    private let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1160, height: 790),
                                  styleMask: [.titled, .closable, .resizable, .miniaturizable],
                                  backing: .buffered, defer: false)
    private var child: Process?
    private var input: Pipe?
    private var origin: Origin?
    private var quitting = false
    private var retryPending = false

    private let home: URL

    init(home: URL) {
        self.home = home
        super.init()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        installMenu()
        window.title = "Workngn Next"
        window.minSize = NSSize(width: 480, height: 420)
        window.isReleasedWhenClosed = false
        window.center()
        if NSApp.activationPolicy() == .regular {
            window.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
        }
        start()
    }

    private func installMenu() {
        let menu = NSMenu()
        let app = NSMenu()
        menu.addItem(withTitle: "Workngn Next", action: nil, keyEquivalent: "").submenu = app
        app.addItem(withTitle: "Hide Workngn Next", action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")
        app.addItem(withTitle: "Quit Workngn Next", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        let edit = NSMenu(title: "Edit")
        menu.addItem(withTitle: "Edit", action: nil, keyEquivalent: "").submenu = edit
        for (title, action, key) in [("Undo", "undo:", "z"), ("Redo", "redo:", "Z"), ("Cut", "cut:", "x"),
                                     ("Copy", "copy:", "c"), ("Paste", "paste:", "v"), ("Select All", "selectAll:", "a")] {
            edit.addItem(withTitle: title, action: Selector(action), keyEquivalent: key)
        }
        let windows = NSMenu(title: "Window")
        menu.addItem(withTitle: "Window", action: nil, keyEquivalent: "").submenu = windows
        windows.addItem(withTitle: "Close", action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
        windows.addItem(withTitle: "Minimize", action: #selector(NSWindow.performMiniaturize(_:)), keyEquivalent: "m")
        NSApp.mainMenu = menu
    }

    private func message(_ text: String, retry: Bool = true) {
        let view = NSView(frame: window.contentView!.bounds)
        let label = NSTextField(wrappingLabelWithString: text)
        label.alignment = .center
        label.font = NSFont.systemFont(ofSize: 16)
        let stack = NSStackView(views: [label])
        stack.orientation = .vertical
        stack.spacing = 18
        if retry {
            stack.addArrangedSubview(NSButton(title: "Try again", target: self, action: #selector(start)))
        }
        stack.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(stack)
        NSLayoutConstraint.activate([stack.centerXAnchor.constraint(equalTo: view.centerXAnchor),
                                     stack.centerYAnchor.constraint(equalTo: view.centerYAnchor),
                                     label.widthAnchor.constraint(equalToConstant: 370)])
        window.contentView = view
    }

    @objc private func start() {
        guard !quitting else { return }
        if child?.isRunning == true {
            retryPending = input == nil
            return
        }
        retryPending = false
        message("Opening your workspace…", retry: false)
        let process = Process()
        process.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn")
        let data = home.appendingPathComponent("Library/Application Support/workngn-next/personal")
        process.arguments = ["-desktop", "-listen", "127.0.0.1:0", "-data", data.path]
        process.environment = ["HOME": home.path, "PATH": "/usr/bin:/bin"]
        process.currentDirectoryURL = Bundle.main.bundleURL
        let control = Pipe()
        let output = Pipe()
        process.standardInput = control
        process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        process.terminationHandler = { [weak self] process in
            DispatchQueue.main.async { self?.exited(process) }
        }
        do {
            try process.run()
        } catch {
            message("The local server could not start. Check that the app bundle is complete.")
            return
        }
        child = process
        input = control
        DispatchQueue.global().async {
            let line = launchLine(output.fileHandleForReading)
            DispatchQueue.main.async { self.open(process, line: line) }
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 15) { [weak self] in
            guard let self, self.child === process, self.origin == nil, self.input != nil, !self.quitting else { return }
            self.stop()
            self.message("The local server took too long to start. Please try again.")
        }
    }

    private func open(_ process: Process, line: String?) {
        guard child === process, input != nil, !quitting else { return }
        guard let origin = Origin(line ?? ""), process.isRunning else {
            stop()
            message(line == "busy"
                ? "This workspace is already open. Close the other Workngn window or local server, then try again."
                : "Workngn could not open your workspace. Check the data folder and try again.")
            return
        }
        self.origin = origin
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.preferences.javaScriptCanOpenWindowsAutomatically = false
        let web = WKWebView(frame: window.contentView!.bounds, configuration: configuration)
        web.navigationDelegate = self
        window.contentView = web
        web.load(URLRequest(url: origin.url))
    }

    private func stop() {
        origin = nil
        input?.fileHandleForWriting.closeFile()
        input = nil
        // Request shutdown by signal too if the child has not responded to EOF.
        guard let child, child.isRunning else { return }
        DispatchQueue.main.asyncAfter(deadline: .now() + 5) {
            if child.isRunning { child.terminate() }
        }
    }

    private func exited(_ process: Process) {
        guard child === process else { return }
        if quitting {
            NSApp.reply(toApplicationShouldTerminate: true)
        } else if retryPending {
            start()
        } else if origin != nil {
            stop()
            message("The local server stopped. Reopen the workspace to see your saved work.")
        }
        // During startup the launch pipe reports a locked data folder or EOF.
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        guard let child, child.isRunning else { return .terminateNow }
        quitting = true
        stop()
        return .terminateLater
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        let permitted = child?.isRunning == true && action.targetFrame?.isMainFrame == true
            && action.request.httpMethod == "GET" && origin?.permits(action.request.url) == true
        decisionHandler(permitted ? .allow : .cancel)
    }

    func webView(_ webView: WKWebView, decidePolicyFor response: WKNavigationResponse,
                 decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void) {
        let permitted = response.isForMainFrame && response.response.mimeType == "text/html"
            && origin?.permits(response.response.url) == true && child?.isRunning == true
        decisionHandler(permitted ? .allow : .cancel)
    }

    private func failed(_ web: WKWebView) {
        guard window.contentView === web, !quitting else { return }
        stop()
        message("Could not load the local workspace. Try opening it again.")
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        failed(webView)
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        failed(webView)
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        if child?.isRunning == true, let origin { webView.load(URLRequest(url: origin.url)) }
    }
}
