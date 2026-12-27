import Cocoa
import WebKit

@MainActor
final class DraftBridge: NSObject, WKScriptMessageHandlerWithReply {
    private let owner: Owner
    private weak var window: NSWindow?
    private let home, repo: URL
    private var active: Task<Void, Never>?
    private var job: DraftJob?
    var origin: Origin?
    var channel: DraftChannel?
    private var publishing = false

    init(owner: Owner, window: NSWindow, home: URL, repo: URL) {
        self.owner = owner
        self.window = window
        self.home = home
        self.repo = repo
    }

    func cancel() {
        origin = nil
        active?.cancel()
        job?.stop()
        if publishing { channel?.stop(); channel = nil }
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping (Any?, String?) -> Void) {
        let source = message.frameInfo.securityOrigin
        let status = StatusRequest(message.body)
        let draft = DraftRequest(message.body)
        guard active == nil, let origin, let window, window.attachedSheet == nil,
              let web = message.webView, web === window.contentView,
              message.name == "workngnDraft", message.frameInfo.isMainFrame,
              source.protocol == "http", source.host == "127.0.0.1", source.port == origin.url.port,
              status?.matches(web.url, origin) == true || draft?.matches(web.url, origin) == true else {
            replyHandler(nil, "Reopen the accepted ticket in Git review.")
            return
        }
        active = Task { [self] in
            defer { active = nil }
            if let status { await track(status, window, origin, web) }
            else if let draft { await preview(draft, window, origin, web) }
            // No file, account or destination data is ever returned to the page.
            replyHandler(true, nil)
        }
    }

    private func chooseProfile(_ window: NSWindow) async -> DraftFile? {
        let picker = NSOpenPanel()
        picker.title = "Choose your private GitHub CLI configuration folder"
        picker.message = "Choose an existing signed-in GH_CONFIG_DIR you trust outside the checkout. Only your Mac user should have access. Press ⌘⇧G to enter its location."
        picker.prompt = "Choose folder"
        picker.canChooseDirectories = true
        picker.canChooseFiles = false
        picker.resolvesAliases = false
        picker.canCreateDirectories = false
        guard await picker.beginSheetModal(for: window) == .OK, let url = picker.url else { return nil }
        guard !(url.path + "/").hasPrefix(repo.path + "/"), !(repo.path + "/").hasPrefix(url.path + "/"),
              let profile = DraftFile(url, profile: true) else {
            let alert = NSAlert()
            alert.messageText = "Choose a private folder"
            alert.informativeText = "Use an existing folder outside the checkout owned by you with no group or other access and no symbolic links."
            _ = await alert.beginSheetModal(for: window)
            return nil
        }
        return profile
    }

    private func track(_ request: StatusRequest, _ window: NSWindow, _ origin: Origin, _ web: WKWebView) async {
        func current() -> Bool {
            !Task.isCancelled && self.origin != nil && web === window.contentView && request.matches(web.url, origin)
        }
        func verified() async -> Bool {
            guard current(), (try? await owner.verifyWorkspace(request.workspaceID, at: origin)) == request.workspaceID else { return false }
            return current()
        }
        func notice(_ title: String, _ detail: String) async {
            guard current() else { return }
            let alert = NSAlert()
            alert.messageText = title
            alert.informativeText = detail
            alert.addButton(withTitle: "Close")
            _ = await alert.beginSheetModal(for: window)
        }

        guard await verified() else { return }
        let helper = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn-publish")
        let offline = DraftJob()
        job = offline
        let raw = await offline.run(helper, arguments: request.arguments(home: home, repo: repo), timeout: 22, current: current)
        job = nil
        guard await verified() else { return }
        guard let raw, let saved = SavedStatus.read(raw, for: request) else {
            await notice("No verified GitHub result", "Check that this ticket has a saved pull request and that the original Git history is available. No request was sent.")
            return
        }
        let local = NSAlert()
        local.messageText = "Saved GitHub result · \(request.ticketID)"
        local.informativeText = "This saved snapshot may be out of date. Refresh checks the exact accepted head only. It cannot publish or merge."
        local.accessoryView = disclosureView(saved.summary)
        local.addButton(withTitle: "Done")
        local.addButton(withTitle: "Refresh…")
        guard await local.beginSheetModal(for: window) == .alertSecondButtonReturn, await verified() else { return }
        guard let gh = DraftFile.installed() else {
            await notice("Set up GitHub CLI", "Use a trusted, signed Homebrew installation of GitHub CLI 2 and a private signed-in configuration folder.")
            return
        }
        guard let profile = await chooseProfile(window), current() else { return }
        let confirm = NSAlert()
        confirm.messageText = "Read GitHub for \(request.ticketID)?"
        confirm.informativeText = "GitHub receives the repository, pull request number and commit ID. Only continue if you trust this CLI and profile. This temporary result won’t replace the saved snapshot."
        confirm.accessoryView = disclosureView(saved.summary + "\n\nCheckout\n\(repo.path)\n\nGitHub CLI\n\(gh.url.path)\n\nConfiguration\n\(profile.url.path)")
        confirm.addButton(withTitle: "Cancel")
        confirm.addButton(withTitle: "Read GitHub")
        guard await confirm.beginSheetModal(for: window) == .alertSecondButtonReturn, await verified() else { return }
        guard gh == DraftFile.installed(), profile == DraftFile(profile.url, profile: true) else {
            await notice("Setup changed", "Reopen this ticket and check your CLI and configuration folder.")
            return
        }
        let work = DraftJob()
        let progress = NSAlert()
        progress.messageText = "Checking the accepted head…"
        progress.addButton(withTitle: "Stop")
        job = work
        var dismissed = false
        progress.beginSheetModal(for: window) { response in
            if response == .alertFirstButtonReturn { dismissed = true; work.stop() }
        }
        let args = saved.arguments(request, home: home, repo: repo, gh: gh.url, profile: profile.url)
        let result = await work.run(helper, arguments: args, current: current)
        job = nil
        guard !dismissed, window.attachedSheet === progress.window else { return }
        window.endSheet(progress.window, returnCode: .OK)
        guard await verified() else { return }
        guard let result else {
            await notice("Couldn’t verify the pull request", "Check access and whether its head or your workspace changed. The saved result is unchanged.")
            return
        }
        let fresh = NSAlert()
        fresh.messageText = "GitHub status · \(request.ticketID)"
        fresh.informativeText = "Temporary result. To save a new snapshot, close this checkout and use workngn-publish refresh in Terminal."
        fresh.accessoryView = disclosureView(result)
        fresh.addButton(withTitle: "Done")
        _ = await fresh.beginSheetModal(for: window)
    }

    private func preview(_ request: DraftRequest, _ window: NSWindow, _ origin: Origin, _ web: WKWebView) async {
        func current() -> Bool {
            !Task.isCancelled && self.origin != nil && web === window.contentView && request.matches(web.url, origin)
        }
        func verified() async -> Bool {
            guard current(), (try? await owner.verifyWorkspace(request.workspaceID, at: origin)) == request.workspaceID else { return false }
            return current()
        }
        func notice(_ title: String, _ detail: String) async {
            guard current() else { return }
            let alert = NSAlert()
            alert.messageText = title
            alert.informativeText = detail
            alert.addButton(withTitle: "Close")
            _ = await alert.beginSheetModal(for: window)
        }
        guard await verified() else {
            await notice("Reopen the checkout", "The workspace changed or is unavailable.")
            return
        }
        guard let gh = DraftFile.installed() else {
            await notice("Set up GitHub CLI", "Install a trusted, signed GitHub CLI 2 with Homebrew in /opt/homebrew or /usr/local. Sign in separately using a private GitHub CLI configuration folder outside the checkout. You can also use workngn-publish preview -while-open in Terminal.")
            return
        }
        guard let destination = await chooseDestination(window, request.ticketID), current() else { return }
        guard let profile = await chooseProfile(window), current() else { return }
        let url = profile.url
        let alert = NSAlert()
        alert.messageText = "Read GitHub for \(request.ticketID)?"
        alert.informativeText = "Check github.com/\(destination.repository) at \(destination.base) and any matching draft. GitHub may see the ticket number and commit reference. Only continue if you trust this CLI and profile. No code is pushed or draft created."
        alert.accessoryView = disclosureView("Checkout\n\(repo.path)\n\nAccepted commit\n\(request.commit)\n\nGitHub CLI\n\(gh.url.path)\n\nConfiguration\n\(url.path)")
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: "Read GitHub")
        guard await alert.beginSheetModal(for: window) == .alertSecondButtonReturn else { return }
        guard await verified(), gh == DraftFile.installed(), profile == DraftFile(url, profile: true) else {
            await notice("Setup changed", "Reopen the ticket and check your GitHub CLI installation and profile.")
            return
        }

        let progress = NSAlert()
        progress.messageText = "Checking \(destination.repository)…"
        progress.informativeText = "Verifying the saved decision, base branch and draft."
        progress.addButton(withTitle: "Stop")
        let work = DraftJob()
        job = work
        var dismissed = false
        progress.beginSheetModal(for: window) { response in
            if response == .alertFirstButtonReturn {
                dismissed = true
                work.stop()
            }
        }
        let helper = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/workngn-publish")
        let args = destination.arguments(home: home, repo: repo, request: request, gh: gh.url, profile: url)
        let output = await work.run(helper, arguments: args, current: current)
        job = nil
        guard !dismissed, window.attachedSheet === progress.window else { return }
        window.endSheet(progress.window, returnCode: .OK)
        guard await verified(), let output else {
            await notice("Couldn’t verify this draft", "Check the GitHub sign-in, repository access and base branch. Reopen the accepted ticket and retry while the workspace is idle. No changes were published.")
            return
        }
        let review = NSAlert()
        review.messageText = "Draft preview · \(request.ticketID)"
        let guidance = output.hasPrefix("Read-only coordinated Codex preview.")
            ? "Read-only snapshot. Publishing coordinated edits is disabled."
            : "Read-only snapshot. Publishing still requires a separate review in Terminal."
        review.informativeText = "github.com/\(destination.repository) → \(destination.base)\n\(guidance)"
        review.accessoryView = disclosureView(output)
        review.addButton(withTitle: "Done")
        let channel = self.channel
        var eligible = false
        if let channel {
            eligible = await owner.beginDraft(request, destination: destination, gh: gh.url,
                                              profile: url, channel: channel, inspect: true)?.Eligible == true
        }
        guard current() else { return }
        guard let channel, eligible else {
            _ = await review.beginSheetModal(for: window)
            return
        }
        review.informativeText = "github.com/\(destination.repository) → \(destination.base)\nReview again to open a draft. Git ticket changes pause during the final check."
        review.addButton(withTitle: "Review for publication…")
        guard await review.beginSheetModal(for: window) == .alertSecondButtonReturn,
              await verified(), gh == DraftFile.installed(), profile == DraftFile(url, profile: true) else { return }

        publishing = true
        defer { publishing = false }
        func exchange(_ message: String, _ action: () async -> DraftChannel.Reply?) async -> DraftChannel.Reply? {
            let sheet = NSAlert()
            sheet.messageText = message
            sheet.informativeText = "Stopping disconnects publication until you reopen this checkout. Work already sent to GitHub can remain visible."
            sheet.addButton(withTitle: "Stop")
            sheet.beginSheetModal(for: window) { [weak self] response in
                if response == .alertFirstButtonReturn { channel.stop(); self?.channel = nil }
            }
            let result = await action()
            if window.attachedSheet === sheet.window { window.endSheet(sheet.window, returnCode: .OK) }
            return result
        }
        let proposal = await exchange("Rechecking the acceptance and GitHub…") {
            await owner.beginDraft(request, destination: destination, gh: gh.url, profile: url, channel: channel)
        }
        guard let proposal, !proposal.Challenge.isEmpty else {
            await notice("Draft unavailable", "Check the ticket, profile and previous results. Reopen this checkout if the owner connection stopped.")
            return
        }
        let prompt = NSAlert()
        prompt.messageText = "Open one GitHub draft for \(request.ticketID)?"
        prompt.informativeText = "github.com/\(destination.repository) → \(destination.base)\nCommit \(request.commit)\nThis can publish your branch and reuse a matching draft. Review all files and metadata. Approval expires in two minutes."
        prompt.accessoryView = disclosureView(proposal.Disclosure)
        prompt.addButton(withTitle: "Cancel")
        prompt.addButton(withTitle: "Create or reuse draft")
        let exact = proposal.matches(output)
        var approved = false
        if exact, await verified(), await prompt.beginSheetModal(for: window) == .alertSecondButtonReturn,
           await verified(), gh == DraftFile.installed(), profile == DraftFile(url, profile: true) {
            approved = true
        }
        guard current() else { channel.stop(); self.channel = nil; return }
        let result = await exchange(approved ? "Confirming the GitHub draft…" : "Cancelling…") {
            await channel.exchange(proposal.decision(approved))
        }
        if !exact { await notice("The draft changed", "Nothing was approved. Start again with a fresh preview.") }
        guard approved, await verified() else { return }
        if let address = result?.address(destination.repository) {
            await notice("Draft confirmed", address + "\nThe result is saved on this Mac. Nothing was merged.")
        } else {
            await notice("Couldn’t confirm delivery", "Check GitHub before retrying. A branch or draft may already exist. Review the same ticket and destination to retry.")
        }
    }

    private func chooseDestination(_ window: NSWindow, _ ticket: String) async -> DraftDestination? {
        let alert = NSAlert()
        alert.messageText = "Preview a GitHub draft for \(ticket)"
        alert.informativeText = "Enter the destination yourself. Next, choose an existing private GitHub CLI profile. You’ll confirm before contacting GitHub."
        let repository = NSTextField(string: "")
        repository.placeholderString = "owner/repository"
        let base = NSTextField(string: "main")
        let fields = NSStackView()
        fields.orientation = .vertical
        fields.alignment = .leading
        for (name, field) in [("Repository on github.com", repository), ("Base branch", base)] {
            field.setAccessibilityLabel(name)
            field.widthAnchor.constraint(equalToConstant: 340).isActive = true
            fields.addArrangedSubview(NSTextField(labelWithString: name))
            fields.addArrangedSubview(field)
        }
        fields.frame.size = fields.fittingSize
        alert.accessoryView = fields
        alert.window.initialFirstResponder = repository
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: "Choose profile…")
        while !Task.isCancelled && origin != nil {
            guard await alert.beginSheetModal(for: window) == .alertSecondButtonReturn else { break }
            if let value = DraftDestination(repository.stringValue, base.stringValue) { return value }
            alert.informativeText = "Enter owner/repository and a branch such as main. Leave out URLs, spaces and the .git suffix."
        }
        return nil
    }
}
