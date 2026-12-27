import Cocoa
import WebKit

struct TeamAddress: Encodable {
    let address, fingerprint: String

    init?(_ address: String, _ fingerprint: String) {
        let pattern = #"\Ahttps://stage-[a-z2-7]{26}\.localhost:[1-9][0-9]{3,4}/team/\z"#
        guard address.range(of: pattern, options: .regularExpression) != nil,
              let port = URL(string: address)?.port, (1024...65535).contains(port),
              fingerprint.range(of: #"\A[0-9a-f]{64}\z"#, options: .regularExpression) != nil else { return nil }
        self.address = address
        self.fingerprint = fingerprint
    }

    @MainActor
    static func choose(_ window: NSWindow) async -> TeamAddress? {
        let address = NSTextField(string: "")
        let fingerprint = NSTextField(string: "")
        let fields = NSStackView()
        fields.orientation = .vertical
        fields.alignment = .leading
        for (name, field) in [("HTTPS address ending in /team/", address), ("Certificate SHA-256 · 64 characters", fingerprint)] {
            field.setAccessibilityLabel(name)
            field.widthAnchor.constraint(equalToConstant: 370).isActive = true
            fields.addArrangedSubview(NSTextField(labelWithString: name))
            fields.addArrangedSubview(field)
        }
        fields.frame.size = fields.fittingSize
        let alert = NSAlert()
        alert.messageText = "Connect to a local team exercise?"
        alert.informativeText = "Use values printed by your own running Workngn staging server. Each window starts a separate temporary session. The server may keep messages and tickets. Use only invented data."
        alert.accessoryView = fields
        alert.window.initialFirstResponder = address
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: "Connect locally")
        while await alert.beginSheetModal(for: window) == .alertSecondButtonReturn {
            if let value = TeamAddress(address.stringValue, fingerprint.stringValue) { return value }
            alert.informativeText = "Copy this run’s complete stage-….localhost address and only the lowercase fingerprint after Certificate SHA-256. No connection was made."
        }
        return nil
    }
}

// This window knows neither the personal origin nor any of its handlers.
// Only the bundled local document can send typed requests to its own child.
@MainActor
final class TeamWindow: NSObject, NSWindowDelegate, WKScriptMessageHandlerWithReply, WKNavigationDelegate {
    typealias Reply = (Any?, String?) -> Void
    let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1090, height: 760),
                          styleMask: [.titled, .closable, .resizable, .miniaturizable],
                          backing: .buffered, defer: false)
    private let process = Process()
    private let input = Pipe()
    private let writer = DispatchQueue(label: "workngn.team.requests")
    private let page = Bundle.main.bundleURL.appendingPathComponent("Contents/Resources/Team.html")
    private var pending: [Int: Reply] = [:]
    private var closed = false
    private var ready = false
    private let finished: () -> Void

    init(finished: @escaping () -> Void) {
        self.finished = finished
        super.init()
        window.title = "Local team · Temporary session · Invented data only"
        window.isReleasedWhenClosed = false
        window.minSize = NSSize(width: 400, height: 460)
        window.delegate = self
        window.center()
    }

    func start(_ target: TeamAddress) {
        message("Verifying the local server and certificate…")
        if NSApp.activationPolicy() == .regular { window.makeKeyAndOrderFront(nil) }
        let output = Pipe()
        process.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn-team-bridge")
        process.environment = ["PATH": "/usr/bin:/bin"]
        process.currentDirectoryURL = Bundle.main.bundleURL
        process.standardInput = input
        process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        let fd = input.fileHandleForWriting.fileDescriptor
        guard fcntl(fd, F_SETNOSIGPIPE, 1) == 0 else { failed(); return }
        do {
            try process.run()
            send(try JSONEncoder().encode(target))
        } catch { failed(); return }
        DispatchQueue.global().async { [weak self] in
            Self.read(output.fileHandleForReading) { row in
                DispatchQueue.main.async { [weak self] in self?.receive(row) }
            }
            DispatchQueue.main.async { [weak self] in self?.failed() }
        }
    }

    private nonisolated static func read(_ pipe: FileHandle, consume: (Data) -> Void) {
        var buffer = Data()
        while true {
            let part = pipe.availableData
            if part.isEmpty { return }
            buffer.append(part)
            if buffer.count > 52 * 1024 * 1024 { return }
            if !part.contains(10) { continue }
            while let end = buffer.firstIndex(of: 10) {
                consume(Data(buffer[..<end]))
                buffer.removeSubrange(...end)
            }
        }
    }

    private func send(_ request: Data) {
        let handle = input.fileHandleForWriting
        writer.async { [weak self] in
            do { try handle.write(contentsOf: request + Data([10])) }
            catch { DispatchQueue.main.async { [weak self] in self?.failed() } }
        }
    }

    private struct Response: Decodable { let ID, Status: Int; let Body: String }

    private func receive(_ row: Data) {
        guard !closed else { return }
        guard let reply = try? JSONDecoder().decode(Response.self, from: row) else { failed(); return }
        if !ready {
            guard reply.ID == 0, reply.Status == 200, process.isRunning else { failed(); return }
            ready = true
            let config = WKWebViewConfiguration()
            config.websiteDataStore = .nonPersistent()
            config.preferences.javaScriptCanOpenWindowsAutomatically = false
            config.userContentController.addScriptMessageHandler(self, contentWorld: .page, name: "workngnLocalTeam")
            let web = WKWebView(frame: window.contentView!.bounds, configuration: config)
            web.navigationDelegate = self
            window.contentView = web
            web.loadFileURL(page, allowingReadAccessTo: page)
            return
        }
        guard let callback = pending.removeValue(forKey: reply.ID) else { failed(); return }
        callback(["body": reply.Body, "status": reply.Status], nil)
    }

    private func permits(_ url: URL?) -> Bool {
        guard let url else { return false }
        return !closed && ready && process.isRunning &&
            (url.absoluteString == page.absoluteString || url.absoluteString == page.absoluteString + "#content")
    }

    func webView(_ web: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        decisionHandler(action.targetFrame?.isMainFrame == true && action.request.httpMethod == "GET" &&
            permits(action.request.url) && !action.shouldPerformDownload ? .allow : .cancel)
    }

    func webView(_ web: WKWebView, decidePolicyFor response: WKNavigationResponse,
                 decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void) {
        decisionHandler(response.isForMainFrame && response.response.mimeType == "text/html" &&
            permits(response.response.url) ? .allow : .cancel)
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping Reply) {
        guard message.name == "workngnLocalTeam", message.frameInfo.isMainFrame,
              message.frameInfo.securityOrigin.protocol == "file",
              let web = message.webView, web === window.contentView, permits(web.url),
              let fields = message.body as? [String: Any], let id = fields["id"] as? Int, id > 0,
              let data = try? JSONSerialization.data(withJSONObject: fields), data.count < (1 << 20) else {
            replyHandler(nil, "Team window unavailable.")
            return
        }
        if fields.count == 2, fields["cancel"] as? Bool == true {
            if pending[id] != nil { send(data) }
            replyHandler(true, nil)
            return
        }
        guard fields.count == 4, fields["path"] is String, fields["body"] is String, fields["csrf"] is String,
              pending.count < 16, pending[id] == nil else {
            replyHandler(nil, "Invalid team request.")
            return
        }
        pending[id] = replyHandler
        send(data)
    }

    private func message(_ text: String) {
        let view = NSView(frame: window.contentView!.bounds)
        let label = NSTextField(wrappingLabelWithString: text)
        label.alignment = .center
        label.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(label)
        NSLayoutConstraint.activate([label.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            label.centerYAnchor.constraint(equalTo: view.centerYAnchor), label.widthAnchor.constraint(equalToConstant: 360)])
        window.contentView = view
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { failed() }
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) { failed() }

    private func failed() {
        guard !closed else { return }
        stop()
        message("Couldn’t keep a verified team connection. Close this window, check the running server and use the new address and fingerprint from Terminal.")
    }

    private func stop() {
        guard !closed else { return }
        closed = true
        if let web = window.contentView as? WKWebView {
            web.navigationDelegate = nil
            web.configuration.userContentController.removeScriptMessageHandler(forName: "workngnLocalTeam", contentWorld: .page)
            web.stopLoading()
            window.contentView = NSView(frame: web.bounds)
        }
        if process.isRunning { process.terminate() }
        writer.async { [input] in try? input.fileHandleForWriting.close() }
        for handler in pending.values { handler(nil, "Team window closed.") }
        pending.removeAll()
    }

    func windowWillClose(_ notification: Notification) {
        stop()
        finished()
    }
}
