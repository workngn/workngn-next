import Cocoa
import UniformTypeIdentifiers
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
    private var repliedToQuit = false
    private var personalClosed = false
    private var teamWindows: [UUID: TeamWindow] = [:]
    private var checkout: Checkout?
    private var restored: Checkout?
    private let pickCheckout: BackupPicker
    private let pickSource: HandoffBridge.Picker?
    private let codexLocations: [URL]
    private var nextLaunch: Launch?
    private var owner: Owner?
    private var prompting = false
    private var savingBackup = false
    private var returnToAgents = false
    enum Launch {
        case offline
        case connect(CodexSession)
        case signIn(CodexSession)

        var session: CodexSession? {
            switch self {
            case .offline: return nil
            case .connect(let session), .signIn(let session): return session
            }
        }
    }

    private let home: URL

    private let openBrowser: (URL) -> Bool

    typealias BackupPicker = (NSWindow, @escaping (URL?) -> Void) -> Void
    private let pickBackupFolder: BackupPicker

    private let pickBackupFile: BackupPicker

    init(home: URL, pickBackupFolder: BackupPicker? = nil, pickBackupFile: BackupPicker? = nil,
         pickCheckout: BackupPicker? = nil, pickSource: HandoffBridge.Picker? = nil,
         codexLocations: [URL]? = nil,
         openBrowser: @escaping (URL) -> Bool) {
        self.codexLocations = codexLocations ?? CodexExecutable.locations(home: home)
        self.pickSource = pickSource
        self.pickCheckout = pickCheckout ?? { window, done in
            let panel = NSOpenPanel()
            panel.canChooseDirectories = true
            panel.canChooseFiles = false
            panel.resolvesAliases = false
            panel.prompt = "Review Folder"
            panel.message = "Choose the root folder of a local Git checkout you trust."
            panel.beginSheetModal(for: window) { response in
                done(response == .OK ? panel.url : nil)
            }
        }
        self.pickBackupFile = pickBackupFile ?? { window, done in
            let panel = NSOpenPanel()
            panel.allowedContentTypes = [.json]
            panel.resolvesAliases = false
            panel.canChooseDirectories = false
            panel.allowsMultipleSelection = false
            panel.prompt = "Check Backup"
            panel.message = "Choose a private, local Workngn JSON backup. This Mac checks it offline and shows only counts. Nothing is imported or replaced."
            panel.beginSheetModal(for: window) { response in
                done(response == .OK ? panel.url : nil)
            }
        }
        self.pickBackupFolder = pickBackupFolder ?? { window, done in
            let panel = NSOpenPanel()
            panel.canChooseDirectories = true
            panel.canChooseFiles = false
            panel.canCreateDirectories = true
            panel.prompt = "Save Backup"
            panel.message = "Choose a private folder outside Workngn. The backup is unencrypted."
            panel.beginSheetModal(for: window) { response in
                done(response == .OK ? panel.url : nil)
            }
        }
        self.home = home
        self.openBrowser = openBrowser
        super.init()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        installMenu()
        window.title = "Workngn Next"
        window.delegate = self
        window.minSize = NSSize(width: 480, height: 420)
        window.isReleasedWhenClosed = false
        window.center()
        start()
        if NSApp.activationPolicy() == .regular {
            window.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
        }
    }

    private func installMenu() {
        let menu = NSMenu()
        let app = NSMenu()
        menu.addItem(withTitle: "Workngn Next", action: nil, keyEquivalent: "").submenu = app
        let settings = app.addItem(withTitle: "Codex…", action: #selector(setup), keyEquivalent: ",")
        settings.target = self
        app.addItem(withTitle: "Hide Workngn Next", action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")
        app.addItem(withTitle: "Quit Workngn Next", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        let file = NSMenu(title: "File")
        menu.addItem(withTitle: "File", action: nil, keyEquivalent: "").submenu = file
        file.addItem(withTitle: "Open Workspace in Browser…", action: #selector(openInBrowser), keyEquivalent: "B").target = self
        file.addItem(withTitle: "Back Up Workspace…", action: #selector(backUpWorkspace), keyEquivalent: "").target = self
        file.addItem(withTitle: "Check Workspace Backup…", action: #selector(checkWorkspaceBackup), keyEquivalent: "").target = self
        file.addItem(withTitle: "Restore Workspace Copy…", action: #selector(restoreWorkspace), keyEquivalent: "").target = self
        file.addItem(withTitle: "Open Restored Copy…", action: #selector(openRestored), keyEquivalent: "").target = self
        file.addItem(.separator())
        file.addItem(withTitle: "Local Team Workspace…", action: #selector(teamGuide), keyEquivalent: "").target = self
        file.addItem(withTitle: "Open Git Checkout…", action: #selector(openCheckout), keyEquivalent: "o").target = self
        file.addItem(withTitle: "Show Personal Workspace", action: #selector(showPersonal), keyEquivalent: "").target = self
        file.addItem(withTitle: "Close Window", action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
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

    private func message(_ text: String, retry: Bool = true, cancel: Bool = false) {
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
        if cancel {
            stack.addArrangedSubview(NSButton(title: "Cancel and reopen offline", target: self, action: #selector(start)))
        }
        stack.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(stack)
        NSLayoutConstraint.activate([stack.centerXAnchor.constraint(equalTo: view.centerXAnchor),
                                     stack.centerYAnchor.constraint(equalTo: view.centerYAnchor),
                                     label.widthAnchor.constraint(equalToConstant: 370)])
        window.contentView = view
    }

    private func startupScreen(_ state: PersonalStartup) {
        let view = NSView(frame: window.contentView!.bounds)
        func label(_ text: String, size: CGFloat, weight: NSFont.Weight = .regular) -> NSTextField {
            let field = NSTextField(wrappingLabelWithString: text)
            field.translatesAutoresizingMaskIntoConstraints = false
            field.alignment = .center
            field.font = .systemFont(ofSize: size, weight: weight)
            field.textColor = weight == .regular ? .secondaryLabelColor : .labelColor
            field.widthAnchor.constraint(equalToConstant: 396).isActive = true
            return field
        }
        let stack = NSStackView(views: [label(state.title, size: 22, weight: .semibold),
                                        label(state.detail, size: 14)])
        stack.orientation = .vertical
        stack.alignment = .centerX
        stack.spacing = 14
        stack.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(stack)
        NSLayoutConstraint.activate([stack.centerXAnchor.constraint(equalTo: view.centerXAnchor),
                                     stack.centerYAnchor.constraint(equalTo: view.centerYAnchor)])
        if case .opening = state {
            let progress = NSProgressIndicator()
            progress.style = .spinning
            progress.sizeToFit()
            progress.startAnimation(nil)
            stack.addArrangedSubview(progress)
            window.contentView = view
            return
        }
        if state.offersCopies {
            let divider = NSBox()
            divider.translatesAutoresizingMaskIntoConstraints = false
            divider.boxType = .separator
            divider.widthAnchor.constraint(equalToConstant: 360).isActive = true
            stack.addArrangedSubview(divider)
            stack.addArrangedSubview(label("You can also work in a separate offline folder. These options leave your original workspace in place.", size: 13))
            let restore = NSButton(title: "Restore Backup…", target: self, action: #selector(restoreWorkspace))
            let existing = NSButton(title: "Open Restored Copy…", target: self, action: #selector(openRestored))
            stack.addArrangedSubview(NSStackView(views: [restore, existing]))
            stack.addArrangedSubview(NSButton(title: "Create Empty Workspace…", target: self, action: #selector(createEmpty)))
        }
        let retry = NSButton(title: "Try Again", target: self, action: #selector(start))
        retry.keyEquivalent = "\r"
        retry.controlSize = .large
        stack.addArrangedSubview(retry)
        window.contentView = view
        window.makeFirstResponder(retry)
    }

    @objc private func start() {
        guard !prompting, !personalClosed, window.attachedSheet == nil else { return }
        launch(.offline)
    }

    func launch(_ mode: Launch) {
        guard !quitting else { return }
        if mode.session == nil {
            startupScreen(.opening)
        } else {
            message("Connecting the dedicated Codex profile…", retry: false, cancel: true)
        }
        if child?.isRunning == true {
            nextLaunch = mode
            stop()
            return
        }
        nextLaunch = nil
        stop()
        let process = Process()
        process.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn")
        let data = home.appendingPathComponent("Library/Application Support/workngn-next/personal")
        process.arguments = ["-desktop", "-listen", "127.0.0.1:0", "-data", data.path]
        if let session = mode.session {
            let profile = home.appendingPathComponent("Library/Application Support/workngn-next/mac-codex")
            process.arguments! += ["-codex-bin", session.executable.path, "-codex-home", profile.path] + session.arguments
            if case .signIn = mode { process.arguments!.append("-codex-login") }
        }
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
            startupScreen(.missingHelper)
            return
        }
        child = process
        input = control
        if mode.session != nil {
            do {
                owner = try Owner(process: process, input: control.fileHandleForWriting)
            } catch {
                stop()
                message("Could not open a private connection. Try again to reopen offline.")
                return
            }
        }
        DispatchQueue.global().async {
            let line = launchLine(output.fileHandleForReading)
            DispatchQueue.main.async { self.open(process, mode: mode, line: line) }
        }
        let timeout: Double
        if case .signIn = mode { timeout = 330 } else { timeout = 30 }
        DispatchQueue.main.asyncAfter(deadline: .now() + timeout) { [weak self] in
            guard let self, self.child === process, self.origin == nil, self.input != nil, !self.quitting else { return }
            self.stop()
            self.startupScreen(.timeout)
        }
    }

    private func open(_ process: Process, mode: Launch, line: String?) {
        guard child === process, input != nil, !quitting else { return }
        let state = PersonalStartup(line: line, running: process.isRunning)
        guard case .ready(let origin) = state else {
            stop()
            if line == "profile-busy" {
                message("The Workngn Codex profile is in use. Close the other connection. Try again to reopen offline.")
                return
            }
            if case .connect(let binary) = mode, line == "login-required" {
                confirmSignIn(binary)
                return
            }
            if mode.session != nil && line != "busy" {
                message("Codex could not connect. Check the CLI version and profile. Try again to reopen offline.")
                return
            }
            startupScreen(state)
            return
        }
        self.origin = origin
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        configuration.preferences.javaScriptCanOpenWindowsAutomatically = false
        let controller = configuration.userContentController
        controller.addScriptMessageHandler(self, contentWorld: .page, name: "workngnCopyTicket")
        controller.addScriptMessageHandler(self, contentWorld: .page, name: "workngnGuide")
        controller.addScriptMessageHandler(self, contentWorld: .page, name: "workngnTeam")
        controller.addScriptMessageHandler(self, contentWorld: .page, name: "workngnSetup")
        if owner != nil {
            controller.addScriptMessageHandler(self, contentWorld: .page, name: "workngnOwner")
        }
        let web = WKWebView(frame: window.contentView!.bounds, configuration: configuration)
        web.navigationDelegate = self
        window.contentView = web
        let url = returnToAgents ? URL(string: "#agents", relativeTo: origin.url)!.absoluteURL : origin.url
        web.load(URLRequest(url: url))
    }

    private func stop() {
        origin = nil
        owner?.invalidate()
        owner = nil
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
            finishQuit()
        } else if let nextLaunch {
            launch(nextLaunch)
        } else if origin != nil {
            stop()
            startupScreen(.stopped)
        }
        // During startup the launch pipe reports a locked data folder or EOF.
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        teamWindows.isEmpty && personalClosed && checkout?.closing != false && restored?.closing != false
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        for team in Array(teamWindows.values) { team.window.close() }
        guard savingBackup || child?.isRunning == true || checkout != nil || restored != nil else { return .terminateNow }
        quitting = true
        if let checkout, !checkout.closing { checkout.window.close() }
        if let restored, !restored.closing { restored.window.close() }
        stop()
        finishQuit()
        return .terminateLater
    }

    private func finishQuit() {
        // Wait for all independent helpers, even if their exit events race.
        DispatchQueue.main.async {
            guard self.quitting, !self.repliedToQuit, !self.savingBackup, self.checkout == nil, self.restored == nil,
                  self.child?.isRunning != true else { return }
            self.repliedToQuit = true
            NSApp.reply(toApplicationShouldTerminate: true)
        }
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
        startupScreen(.loadFailed)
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

extension App: NSMenuItemValidation {
    private var browserDestination: URL? {
        guard !quitting, !prompting, input != nil, child?.isRunning == true,
              let web = window.contentView as? WKWebView else { return nil }
        return origin?.browserURL(for: web.url)
    }

    func validateMenuItem(_ item: NSMenuItem) -> Bool {
        if item.action == #selector(showPersonal) { return !quitting }
        if item.action == #selector(openCheckout) {
            return !quitting && !prompting && checkout?.closing != true && window.attachedSheet == nil
        }
        if item.action == #selector(openRestored), let restored { return !quitting && !restored.closing }
        if teamWindows.values.contains(where: { $0.window.isKeyWindow }) { return false }
        if personalClosed || checkout?.window.isKeyWindow == true || restored?.window.isKeyWindow == true { return false }
        if item.action == #selector(restoreWorkspace) || item.action == #selector(openRestored) {
            return !quitting && !prompting && restored == nil && window.attachedSheet == nil
        }
        if item.action == #selector(setup) { return browserDestination != nil && window.attachedSheet == nil }
        if item.action == #selector(checkWorkspaceBackup) {
            return !quitting && !prompting && window.attachedSheet == nil
        }
        if item.action == #selector(teamGuide) || item.action == #selector(openInBrowser) || item.action == #selector(backUpWorkspace) {
            return window.attachedSheet == nil && browserDestination != nil
        }
        return true
    }

    @objc private func restoreWorkspace() { recoverWorkspace(.backup) }

    @objc private func openRestored() {
        if let restored { restored.show(); return }
        recoverWorkspace(.existing)
    }

    @objc private func createEmpty() { recoverWorkspace(.empty) }

    private enum RecoveryAction { case backup, existing, empty }

    private func recoverWorkspace(_ action: RecoveryAction) {
        guard !quitting, !prompting, !personalClosed, window.attachedSheet == nil else { return }
        if let restored {
            let notice = NSAlert()
            notice.messageText = "A separate workspace is already open"
            notice.informativeText = "Finish your work and close the Restored Copy window before creating another workspace."
            notice.addButton(withTitle: "Show Copy")
            notice.addButton(withTitle: "Cancel")
            notice.beginSheetModal(for: window) { [weak restored] choice in
                if choice == .alertFirstButtonReturn { restored?.show() }
            }
            return
        }
        let existing = action == .existing
        let empty = action == .empty
        prompting = true
        Task { [self] in
            defer { prompting = false }
            let plan: RecoverySource
            var selectedFolder: URL?
            if empty {
                plan = .empty
            } else {
                let source = NSOpenPanel()
                source.resolvesAliases = false
                source.canChooseDirectories = existing
                source.canChooseFiles = !existing
                if !existing { source.allowedContentTypes = [.json] }
                source.prompt = existing ? "Check Copy" : "Choose Backup"
                source.message = existing
                    ? "Choose a private Workngn-Restored folder you trust. Its contents will be checked offline."
                    : "Choose a private local Workngn JSON backup you trust. Your original workspace stays in place."
                guard await source.beginSheetModal(for: window) == .OK, let selection = source.url,
                      !quitting, !personalClosed else { return }
                plan = existing ? .existing : .backup(selection)
                if existing { selectedFolder = selection }
            }
            let folder: URL
            if let selectedFolder {
                folder = selectedFolder
            } else {
                let destination = NSOpenPanel()
                destination.resolvesAliases = false
                destination.canChooseFiles = false
                destination.canChooseDirectories = true
                destination.canCreateDirectories = true
                destination.prompt = empty ? "Create Empty Workspace" : "Restore Copy"
                destination.message = empty
                    ? "Choose a private local folder outside Workngn, Git and synced folders. This creates an empty, unencrypted Workngn-Restored folder. Your original workspace stays the default."
                    : "Choose a private local folder outside Workngn, Git and synced folders. Restore Copy creates a new unencrypted subfolder with all saved personal workspace data, including unshared answers. Nothing is replaced."
                guard await destination.beginSheetModal(for: window) == .OK, let parent = destination.url,
                      !quitting, !personalClosed else { return }
                folder = parent.appendingPathComponent(WorkspaceBackup.copyPrefix + UUID().uuidString)
            }

            savingBackup = true
            let home = self.home
            let result = await Task.detached(priority: .userInitiated) {
                Result { try plan.prepare(home: home, folder: folder) }
            }.value
            savingBackup = false
            if quitting { finishQuit(); return }
            guard !personalClosed else { return }
            let alert = NSAlert()
            switch result {
            case .success(let reviewed):
                let counts = reviewed.counts
                alert.messageText = empty ? "Created an empty workspace" : (existing ? "Open the checked copy?" : "Restored a separate copy")
                alert.informativeText = "Messages including replies: \(counts.messages)\nTickets: \(counts.tickets)\nAcceptance decisions: \(counts.decisions)\n\n\(folder.path)\n\nOpen Copy uses a separate offline window. Edits stay in this folder. Your personal workspace and sign-in stay separate."
                if empty {
                    alert.informativeText = "Open Copy starts a separate offline workspace. Edits stay in this folder. To return later, choose File → Open Restored Copy and select this folder.\n\n\(folder.path)"
                }
                alert.addButton(withTitle: existing ? "Cancel" : "Done")
                alert.addButton(withTitle: "Open Copy")
                guard await alert.beginSheetModal(for: window) == .alertSecondButtonReturn,
                      !quitting, !personalClosed, restored == nil else { return }
                // A folder can move, disappear or be replaced while the
                // confirmation is visible. Never start on a missing copy.
                let confirmed = await Task.detached(priority: .userInitiated) {
                    try? WorkspaceBackup.verifyCopy(home: home, folder: folder)
                }.value
                guard !quitting, !personalClosed else { return }
                guard confirmed == reviewed else {
                    let changed = NSAlert()
                    changed.messageText = "Couldn’t confirm the restored folder"
                    changed.informativeText = "The copy is missing, changed or unavailable. Check the folder and choose Open Restored Copy again."
                    _ = await changed.beginSheetModal(for: window)
                    return
                }
                let copy = Checkout { [weak self] in
                    self?.restored = nil
                    self?.finishQuit()
                }
                restored = copy
                copy.startRestored(home: home, folder: folder)
            case .failure(let error):
                if empty {
                    alert.messageText = "Couldn’t create the empty workspace"
                    alert.informativeText = "Check available space and choose a private local folder you own outside Workngn. No existing files were replaced."
                    _ = await alert.beginSheetModal(for: window)
                    return
                }
                alert.messageText = existing ? "Couldn’t open this copy" : "Couldn’t restore the backup"
                switch error {
                case WorkspaceBackup.Failure.busy:
                    alert.informativeText = "The file changed or contains a running task. Choose a complete backup."
                case WorkspaceBackup.Failure.destination, WorkspaceBackup.Failure.exists:
                    alert.informativeText = "Choose private local storage outside Workngn without symbolic links. No existing files were replaced."
                default:
                    alert.informativeText = existing
                        ? "Choose the original private Workngn-Restored folder with its personal.json file."
                        : "Choose a fully downloaded, owner-only Workngn JSON backup up to 128 MiB. Use Check Workspace Backup to verify it."
                }
                _ = await alert.beginSheetModal(for: window)
            }
        }
    }

    @objc private func checkWorkspaceBackup() {
        guard !quitting, !prompting, window.attachedSheet == nil else { return }
        pickBackupFile(window) { file in
            guard let file, !self.quitting, !self.prompting else { return }
            self.prompting = true
            let home = self.home
            Task {
                let result = await Task.detached(priority: .userInitiated) {
                    Result { try WorkspaceBackup.check(home: home, file: file) }
                }.value
                self.prompting = false
                guard !self.quitting else { return }
                let alert = NSAlert()
                switch result {
                case .success(let counts):
                    alert.messageText = "Backup passed the offline check"
                    alert.informativeText = "Messages including replies: \(counts.messages)\nTickets: \(counts.tickets)\nAcceptance decisions: \(counts.decisions)\n\nNothing was imported. Keep the unencrypted file private."
                case .failure(WorkspaceBackup.Failure.busy):
                    alert.messageText = "Backup is incomplete"
                    alert.informativeText = "The file changed during the check or contains a running task. Save a fresh backup after all tasks finish."
                case .failure:
                    alert.messageText = "Couldn’t verify this backup"
                    alert.informativeText = "Choose a private local Workngn backup up to 128 MiB outside the app’s data folder. Use the original JSON file without links. Damaged or incompatible files can’t be checked."
                }
                _ = await alert.beginSheetModal(for: self.window)
            }
        }
    }

    @objc private func backUpWorkspace() {
        guard window.attachedSheet == nil, let process = child, let destination = browserDestination else { return }
        let alert = NSAlert()
        alert.messageText = "Back up this personal workspace?"
        alert.informativeText = "The new JSON file is unencrypted. Anyone with the file can read saved conversations, tickets, agent instructions and results, including unshared answers. Unsent drafts stay in this window. Account profiles and Git data are excluded."
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: "Choose Folder…")
        alert.beginSheetModal(for: window) { choice in
            guard choice == .alertSecondButtonReturn, self.child === process,
                  self.browserDestination == destination else { return }
            self.pickBackupFolder(self.window) { folder in
                guard let folder, self.child === process, self.browserDestination == destination else { return }
                let stamp = ISO8601DateFormatter().string(from: Date()).replacingOccurrences(of: ":", with: "-")
                let name = "Workngn-" + stamp + "-" + UUID().uuidString.prefix(8) + ".json"
                self.exportBackup(to: folder.appendingPathComponent(name))
            }
        }
    }

    private func exportBackup(to file: URL) {
        savingBackup = true
        prompting = true
        let home = self.home
        Task {
            let failure = await Task.detached(priority: .userInitiated) { () -> WorkspaceBackup.Failure? in
                do {
                    try WorkspaceBackup.save(home: home, to: file)
                    return nil
                } catch let error as WorkspaceBackup.Failure {
                    return error
                } catch {
                    return .destination
                }
            }.value
            savingBackup = false
            prompting = false
            if quitting {
                finishQuit()
                return
            }
            let alert = NSAlert()
            alert.messageText = "Couldn’t save the backup."
            switch failure {
            case .empty: alert.informativeText = "Save a project first, then try again."
            case .busy: alert.informativeText = "Wait for active tasks and edits to finish, then try again."
            case .invalidSource: alert.informativeText = "Workngn could not verify the saved workspace. Check the data folder and file size."
            case .exists: alert.informativeText = "That name is already in use. No file was replaced. Try again for a new name."
            case .destination: alert.informativeText = "Choose a writable private folder outside Workngn, without symbolic links."
            case nil:
                alert.messageText = "Backup saved"
                alert.informativeText = "Keep this unencrypted file private.\n\n" + file.lastPathComponent
            }
            _ = await alert.beginSheetModal(for: window)
        }
    }

    @objc private func teamGuide() {
        guard window.attachedSheet == nil, browserDestination != nil, let web = window.contentView as? WKWebView else { return }
        web.evaluateJavaScript("window.workngnTeamGuide?.()")
    }

    @objc private func openInBrowser() {
        guard window.attachedSheet == nil, let destination = browserDestination, let process = child else { return }
        let alert = NSAlert()
        alert.messageText = "Open this workspace in your default browser?"
        alert.informativeText = "Both windows share saved work. Unsent drafts stay here. The browser can’t use the Mac app’s Codex connection. Quitting Workngn Next stops the local server."
        alert.addButton(withTitle: "Open in Browser")
        alert.addButton(withTitle: "Cancel")
        alert.beginSheetModal(for: window) { choice in
            guard choice == .alertFirstButtonReturn, self.child === process,
                  self.browserDestination == destination else { return }
            if !self.openBrowser(destination) {
                let problem = NSAlert()
                problem.messageText = "Couldn’t open your default browser."
                problem.informativeText = "Check the default browser in System Settings and try again."
                problem.beginSheetModal(for: self.window)
            }
        }
    }
}

extension App: WKScriptMessageHandlerWithReply {
    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping (Any?, String?) -> Void) {
        let source = message.frameInfo.securityOrigin
        guard let web = message.webView, web === window.contentView, let origin,
              child?.isRunning == true, origin.permits(web.url), message.frameInfo.isMainFrame,
              source.protocol == "http", source.host == "127.0.0.1", source.port == origin.url.port else {
            replyHandler(nil, "This workspace is no longer available.")
            return
        }
        // The personal WebView is ephemeral. Remember only whether to show the guide.
        if message.name == "workngnGuide", let action = message.body as? String,
           ["read", "hide", "show"].contains(action) {
            let key = "firstStepsHidden"
            if action != "read" { UserDefaults.standard.set(action == "hide", forKey: key) }
            replyHandler(UserDefaults.standard.bool(forKey: key), nil)
            return
        }
        if message.name == "workngnCopyTicket", let copy = TicketCopy(message.body) {
            guard !prompting, !quitting, window.attachedSheet == nil,
                  let checkout, let target = checkout.importTarget, let activeURL = web.url,
                  activeURL.fragment?.split(separator: "/").prefix(2) == ["item", Substring(copy.id)] else {
                replyHandler("unavailable", nil)
                return
            }
            prompting = true
            Task { [self] in
                defer { prompting = false }
                let current = {
                    !self.quitting && !self.personalClosed && self.child?.isRunning == true &&
                    web === self.window.contentView && web.url == activeURL &&
                    self.checkout === checkout && checkout.importTarget?.owner === target.owner
                }
                do {
                    let result = try await copy.run(from: origin, into: target, current: current) { projects in
                        await copy.choose(in: window, path: target.path, projects: projects)
                    }
                    guard current() else { throw TicketCopy.Failure.changed }
                    if let result {
                        let status = NSAlert()
                        status.messageText = result
                        status.addButton(withTitle: "OK")
                        _ = await status.beginSheetModal(for: window)
                    }
                    replyHandler("finished", nil)
                } catch {
                    replyHandler("check", nil)
                }
            }
            return
        }
        if message.name == "workngnTeam", message.body as? [String: String] == ["action": "open"] {
            guard !prompting, !quitting, window.attachedSheet == nil else { replyHandler(false, nil); return }
            prompting = true
            Task { [self] in
                defer { prompting = false }
                guard let address = await TeamAddress.choose(window), !quitting, !personalClosed,
                      web === window.contentView, origin.permits(web.url), child?.isRunning == true else {
                    replyHandler(false, nil)
                    return
                }
                let id = UUID()
                let team = TeamWindow { [weak self] in self?.teamWindows[id] = nil }
                teamWindows[id] = team
                team.start(address)
                replyHandler(true, nil)
            }
            return
        }
        if message.name == "workngnSetup", message.body as? [String: String] == ["action": "open"] {
            replyHandler(!prompting, nil)
            setup()
            return
        }
        guard message.name == "workngnOwner", let owner, let operation = OwnerRequest(message.body) else {
            replyHandler(nil, "Unsupported workspace request.")
            return
        }
        Task {
            do {
                let result = try await owner.perform(operation, at: origin)
                guard owner === self.owner, web === window.contentView, origin.permits(web.url) else {
                    replyHandler(nil, "The workspace changed.")
                    return
                }
                replyHandler(result, nil)
            } catch {
                replyHandler(nil, "Could not confirm the local request. Check the workspace before retrying.")
            }
        }
    }

    @objc private func setup() {
        guard !prompting, window.attachedSheet == nil, let web = window.contentView as? WKWebView,
              child?.isRunning == true, origin?.permits(web.url) == true else { return }
        if checkout?.usesCodex == true {
            let notice = NSAlert()
            notice.messageText = "Codex is connected to Git review"
            notice.informativeText = "Close the Git review window before using the Workngn profile here."
            notice.beginSheetModal(for: window)
            return
        }
        prompting = true
        web.evaluateJavaScript("window.workngnHasDrafts?.()") { result, _ in
            guard self.window.contentView === web else { self.prompting = false; return }
            self.offerSetup(web, drafts: result as? Bool ?? true)
        }
    }

    private func offerSetup(_ web: WKWebView, drafts: Bool) {
        let warning = (drafts ? "You may have unsaved work. " : "")
            + "Switching reloads the workspace, discards drafts and stops active runs. Usage already sent may count."
        Task {
            defer { prompting = false }
            let mode: Launch
            if owner != nil {
                let alert = NSAlert()
                alert.messageText = "Disconnect Codex?"
                alert.informativeText = "Reopen offline. The dedicated sign-in stays on this Mac.\n\n" + warning
                alert.addButton(withTitle: "Cancel")
                alert.addButton(withTitle: "Disconnect")
                guard await alert.beginSheetModal(for: window) == .alertSecondButtonReturn else { return }
                mode = .offline
            } else {
                guard let binary = await trustCLI(repo: nil, warning: warning) else { return }
                mode = .connect(binary)
            }
            guard window.contentView === web, !quitting else { return }
            returnToAgents = web.url?.fragment == "agents"
            launch(mode)
        }
    }

    private func confirmSignIn(_ binary: CodexSession) {
        message("Your dedicated profile needs ChatGPT sign-in.", retry: false)
        let alert = NSAlert()
        alert.messageText = "Sign in with ChatGPT?"
        alert.informativeText = "Open your browser for this Mac’s Workngn profile. No task will run."
        alert.addButton(withTitle: "Reopen offline")
        alert.addButton(withTitle: "Sign in with ChatGPT")
        alert.beginSheetModal(for: window) { choice in
            self.launch(choice == .alertSecondButtonReturn ? .signIn(binary) : .offline)
        }
    }
}

extension App: NSWindowDelegate {
    func windowWillClose(_ notification: Notification) {
        personalClosed = true
        nextLaunch = nil
        returnToAgents = false
        stop()
        message("Workspace closed.", retry: false)
    }

    @objc private func showPersonal() {
        guard !quitting else { return }
        if NSApp.activationPolicy() == .regular { window.makeKeyAndOrderFront(nil) }
        if personalClosed {
            personalClosed = false
            start()
        }
    }

    @objc private func openCheckout() {
        guard !quitting, !prompting, window.attachedSheet == nil else { return }
        if let checkout { checkout.show(); return }
        if personalClosed { showPersonal() }
        pickCheckout(window) { [self] selection in
            guard let selection, selection.isFileURL, (selection.host ?? "").isEmpty,
                  !self.quitting, !self.personalClosed, self.checkout == nil else { return }
            // Foundation can shorten /private/var to /var. Display exactly
            // the POSIX path used to scope the helper's per-checkout history.
            let alert = NSAlert()
            guard let resolved = realpath(selection.path, nil) else {
                alert.messageText = "Choose an accessible Git checkout."
                alert.beginSheetModal(for: self.window)
                return
            }
            defer { free(resolved) }
            guard let path = String(validatingUTF8: resolved), path.hasPrefix("/"), !path.unicodeScalars.contains(where: {
                CharacterSet.controlCharacters.contains($0) || CharacterSet.newlines.contains($0)
            }) else {
                alert.messageText = "Choose a local checkout with a readable path."
                alert.beginSheetModal(for: self.window)
                return
            }
            let repo = URL(fileURLWithPath: path, isDirectory: true)
            alert.messageText = "Open this trusted Git checkout?"
            alert.informativeText = repo.path + "\n\nGit review opens separately with this checkout’s saved history. Offline jobs commit a ticket brief to a new local branch. Your working files stay in place. Acceptance never merges or pushes. Codex is off unless you choose to connect below."
            let jobs = NSPopUpButton(frame: NSRect(x: 0, y: 0, width: 320, height: 28))
            jobs.addItems(withTitles: ["1 offline job at a time", "2 offline jobs at a time"])
            jobs.setAccessibilityLabel("Maximum offline jobs")
            let connect = NSButton(checkboxWithTitle: "Connect Codex for this checkout", target: nil, action: nil)
            connect.state = .off
            connect.isEnabled = self.owner == nil
            let hint = NSTextField(wrappingLabelWithString: connect.isEnabled
                ? "Use the existing Workngn sign-in. Each request needs separate approval."
                : "Disconnect Codex in your personal workspace to use it here.")
            hint.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
            hint.textColor = .secondaryLabelColor
            hint.widthAnchor.constraint(equalToConstant: 320).isActive = true
            let options = NSStackView(views: [jobs, connect, hint])
            options.orientation = .vertical
            options.alignment = .leading
            options.frame.size = NSSize(width: 320, height: 92)
            alert.accessoryView = options
            alert.addButton(withTitle: "Cancel")
            alert.addButton(withTitle: "Open Checkout")
            alert.beginSheetModal(for: self.window) { choice in
                guard choice == .alertSecondButtonReturn, !self.quitting, !self.personalClosed,
                      self.checkout == nil else { return }
                let useCodex = connect.isEnabled && connect.state == .on
                self.prompting = true
                Task {
                    defer { self.prompting = false }
                    let binary = useCodex ? await self.trustCLI(repo: repo) : nil
                    guard !self.quitting, !self.personalClosed, self.checkout == nil,
                          !useCodex || (binary != nil && self.owner == nil) else { return }
                    let review = Checkout { [weak self] in
                        self?.checkout = nil
                        self?.finishQuit()
                    }
                    self.checkout = review
                    review.start(home: self.home, repo: repo, picker: self.pickSource,
                                 jobs: jobs.indexOfSelectedItem == 1 ? 2 : 1, codex: binary)
                }
            }
        }
    }

    private func trustCLI(repo: URL?, warning: String = "") async -> CodexSession? {
        let explanation = repo == nil
            ? "After you confirm trust, Workngn checks the dedicated ChatGPT profile. Each task needs separate approval.\n\n" + warning
            : "Git review uses only an existing Workngn sign-in. Set it up in your personal workspace first."
        guard owner == nil, let candidate = await chooseCodex(in: window, candidates: codexLocations, explanation: explanation),
              !quitting, !personalClosed else { return nil }

        let profile = home.appendingPathComponent("Library/Application Support/workngn-next/mac-codex")
        let alert = NSAlert()
        let checkout = repo.map { "Checkout\n" + $0.path + "\n\n" } ?? ""
        let effects = repo == nil ? warning : "Close Git review to disconnect."
        alert.messageText = repo == nil ? "Trust this Codex executable?" : "Trust this CLI for Git review?"
        alert.informativeText = checkout + "Executable\n" + candidate.url.path + "\n\nWorkngn profile\n" + profile.path
            + "\n\nThis program runs with your Mac permissions and can access the dedicated profile. Connecting checks ChatGPT sign-in. No ticket is sent now. Each run requires approval and may incur charges. " + effects
        alert.addButton(withTitle: "Cancel")
        let limit = SessionLimit(alert.addButton(withTitle: "Trust and Connect"))
        alert.accessoryView = limit.view
        guard await alert.beginSheetModal(for: window) == .alertSecondButtonReturn,
              let maximum = limit.value else { return nil }
        guard candidate.unchanged else {
            await invalidCodex(in: window)
            return nil
        }
        return CodexSession(candidate.url, limit: maximum)
    }
}
