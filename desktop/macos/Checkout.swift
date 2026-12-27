import Cocoa
import WebKit

// Secondary windows each own a helper. A restored copy never installs
// checkout bridges or receives an owner key.
@MainActor
final class Checkout: NSObject, NSWindowDelegate, WKNavigationDelegate {
    let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1100, height: 760),
                          styleMask: [.titled, .closable, .resizable, .miniaturizable],
                          backing: .buffered, defer: false)
    private let process = Process()
    private let control = Pipe()
    private let finished: () -> Void
    private var origin: Origin?
    private var privateReview = false
    private var restored = false
    private var draft: DraftBridge?
    private var handoff: HandoffBridge?
    private var codexBridge: GitCodexBridge?
    var importTarget: TicketCopy.Destination? {
        guard !closing, !stopped, !restored, process.isRunning, window.attachedSheet == nil else { return nil }
        return handoff?.importTarget
    }

    var usesCodex: Bool { codexBridge != nil }
    private var stopped = false
    private(set) var closing = false

    init(finished: @escaping () -> Void) {
        self.finished = finished
        super.init()
        window.delegate = self
        window.isReleasedWhenClosed = false
        window.minSize = NSSize(width: 480, height: 420)
        window.center()
    }

    func startRestored(home: URL, folder: URL) {
        restored = true
        window.title = "Restored Copy — " + folder.lastPathComponent
        message("Opening the restored copy offline…")
        process.arguments = ["-desktop", "-listen", "127.0.0.1:0", "-data", folder.path]
        launch(home: home) {}
    }

    func start(home: URL, repo: URL, picker: HandoffBridge.Picker?, jobs: Int, codex: CodexSession?) {
        window.title = "Git Review — " + repo.lastPathComponent
        message("Opening Git review…")
        process.arguments = ["-desktop", "-desktop-handoff", "-listen", "127.0.0.1:0", "-repo", repo.path, "-local-jobs", String(jobs)]
        if let codex {
            let profile = home.appendingPathComponent("Library/Application Support/workngn-next/mac-codex")
            process.arguments! += ["-desktop-git-codex", "-codex-bin", codex.executable.path, "-codex-home", profile.path] + codex.arguments
        }
        launch(home: home) {
            let owner = try Owner(process: process, input: control.fileHandleForWriting, scope: .handoff)
            let bridge = HandoffBridge(owner: owner, window: window, repo: repo, picker: picker)
            handoff = bridge
            draft = DraftBridge(owner: owner, window: window, home: home, repo: repo)
            if let codex {
                let edits = try Owner(process: process, input: control.fileHandleForWriting, scope: .gitCodex)
                codexBridge = GitCodexBridge(owner: edits, window: window, repo: repo, picker: bridge.picker, limit: codex.limit)
            }
        }
    }

    private func launch(home: URL, connect: () throws -> Void) {
        show()
        process.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn")
        process.environment = ["HOME": home.path, "PATH": "/usr/bin:/bin"]
        process.currentDirectoryURL = Bundle.main.bundleURL
        let output = Pipe()
        process.standardInput = control
        let pair = restored ? nil : DraftChannel.pair()
        if let pair { process.standardOutput = pair.1 }
        else { process.standardOutput = output }
        process.standardError = FileHandle.nullDevice
        process.terminationHandler = { [weak self] _ in
            DispatchQueue.main.async {
                guard let self else { return }
                if self.closing { self.finished() }
                else if self.origin != nil { self.fail("Git review stopped. Close this window and reopen the checkout.") }
                // Startup failures are reported through the launch pipe.
            }
        }
        do { try process.run() } catch {
            fail("The local helper could not start. Check the app bundle.")
            return
        }
        try? pair?.1.close()
        do { try connect() } catch {
            fail("Couldn’t open a private connection. Close this window and reopen the checkout.")
            return
        }
        let channel = pair?.0
        DispatchQueue.global().async { [self] in
            let (line, allowed) = channel?.handshake() ?? (launchLine(output.fileHandleForReading), false)
            DispatchQueue.main.async { [weak self] in
                if allowed { self?.draft?.channel = channel }
                self?.open(line)
            }
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 30) { [weak self] in
            guard let self, !self.stopped, self.origin == nil else { return }
            self.fail("Git review took too long to open. Close this window and try again.")
        }
    }

    func show() {
        if !closing && NSApp.activationPolicy() == .regular { window.makeKeyAndOrderFront(nil) }
    }

    private func open(_ line: String?) {
        guard !stopped else { return }
        guard let origin = Origin(line ?? ""), process.isRunning else {
            switch line {
            case "profile-busy": fail("The Workngn Codex profile is in use. Disconnect it elsewhere, then reopen the checkout.")
            case "login-required": fail("Codex needs an existing sign-in. Close Git review and set up Codex in the personal workspace first. Disconnect there before reopening this checkout.")
            case "busy": fail("This checkout is already open. Close the other Workngn server and reopen the checkout.")
            case "invalid-repo": fail("Choose a regular Git checkout with a commit. Close this window and select the project’s root folder.")
            case "git-missing": fail("Git is unavailable. Install the Mac command line tools, then reopen the checkout.")
            default: fail("Couldn’t open Git review. Check the checkout and its saved history, then reopen it.")
            }
            return
        }
        self.origin = origin
        display(origin.url)
    }

    // Never install a native owner handler in the project document. Navigation
    // across this boundary replaces the web view and preserves the exact link.
    private func display(_ url: URL) {
        guard let origin, permits(url) else { return }
        privateReview = origin.permits(url)
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.preferences.javaScriptCanOpenWindowsAutomatically = false
        if privateReview, let draft {
            draft.origin = origin
            configuration.userContentController.addScriptMessageHandler(draft, contentWorld: .page, name: "workngnDraft")
        }
        if privateReview, let handoff {
            handoff.origin = origin
            configuration.userContentController.addScriptMessageHandler(handoff, contentWorld: .page, name: "workngnHandoff")
        }
        if privateReview, let codexBridge {
            codexBridge.origin = origin
            configuration.userContentController.addScriptMessageHandler(codexBridge, contentWorld: .page, name: "workngnGitCodex")
        }
        let web = WKWebView(frame: window.contentView!.bounds, configuration: configuration)
        web.navigationDelegate = self
        window.contentView = web
        web.load(URLRequest(url: url))
    }

    private func message(_ text: String, close: Bool = false) {
        let view = NSView(frame: window.contentView!.bounds)
        let label = NSTextField(wrappingLabelWithString: text)
        label.alignment = .center
        let stack = NSStackView(views: [label])
        stack.orientation = .vertical
        stack.spacing = 16
        if close {
            stack.addArrangedSubview(NSButton(title: "Close", target: window, action: #selector(NSWindow.performClose(_:))))
        }
        stack.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(stack)
        NSLayoutConstraint.activate([stack.centerXAnchor.constraint(equalTo: view.centerXAnchor),
                                     stack.centerYAnchor.constraint(equalTo: view.centerYAnchor),
                                     label.widthAnchor.constraint(equalToConstant: 360)])
        window.contentView = view
    }

    private func fail(_ text: String) {
        guard !stopped else { return }
        stop()
        message(restored ? "Couldn’t open or keep this restored copy running. Close any other copy using this folder and verify the backup before trying again." : text, close: true)
    }

    private func stop() {
        guard !stopped else { return }
        stopped = true
        codexBridge?.invalidate()
        codexBridge = nil
        draft?.cancel()
        draft = nil
        handoff?.invalidate()
        handoff = nil
        origin = nil
        if let web = window.contentView as? WKWebView {
            web.navigationDelegate = nil
            web.stopLoading()
            window.contentView = NSView(frame: web.bounds)
        }
        control.fileHandleForWriting.closeFile()
        guard process.isRunning else { return }
        DispatchQueue.main.asyncAfter(deadline: .now() + 5) { [process] in
            if process.isRunning { process.terminate() }
        }
    }

    func windowWillClose(_ notification: Notification) {
        guard !closing else { return }
        closing = true
        stop()
        if !process.isRunning { finished() }
    }

    private func permits(_ url: URL?) -> Bool {
        guard let origin, process.isRunning, let url else { return false }
        if restored { return origin.permits(url) }
        let project = origin.url.absoluteString + "workspace/"
        return origin.permits(url) || url.absoluteString == project || url.absoluteString.hasPrefix(project + "#")
    }

    func webView(_ web: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard web === window.contentView, action.targetFrame?.isMainFrame == true,
              action.request.httpMethod == "GET", let url = action.request.url, permits(url), let origin else {
            decisionHandler(.cancel)
            return
        }
        if privateReview == origin.permits(url) {
            decisionHandler(.allow)
            return
        }
        web.navigationDelegate = nil
        decisionHandler(.cancel)
        draft?.cancel()
        handoff?.forgetSelection()
        codexBridge?.forgetSelection()
        display(url)
    }

    func webView(_ web: WKWebView, decidePolicyFor response: WKNavigationResponse,
                 decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void) {
        let allowed = web === window.contentView && response.isForMainFrame && response.response.mimeType == "text/html"
            && permits(response.response.url) && privateReview == origin?.permits(response.response.url)
        decisionHandler(allowed ? .allow : .cancel)
    }

    func webView(_ web: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        fail("Couldn’t load Git review. Close this window and try again.")
    }

    func webView(_ web: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        fail("Couldn’t load Git review. Close this window and try again.")
    }

    func webViewWebContentProcessDidTerminate(_ web: WKWebView) {
        fail("Git review stopped. Reopen this checkout to see your saved work.")
    }
}
