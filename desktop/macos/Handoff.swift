import Cocoa
import WebKit

struct HandoffRequest {
    let workspaceID: String
    let ticketID: String
    let action: String
    let fields: [String: Any]

    static func supported(_ path: String) -> Bool {
        let pattern = #"\A([a-zA-Z][a-zA-Z0-9_-]*/)*[a-zA-Z][a-zA-Z0-9_-]*(\.[a-zA-Z0-9_-]+)*\.(go|js|ts|tsx|css)\z"#
        return path.utf8.count <= 240 && path.range(of: pattern, options: .regularExpression) != nil
    }

    static func validPaths(_ paths: [String]) -> Bool {
        (1...8).contains(paths.count) && Set(paths).count == paths.count && paths.allSatisfy(supported)
    }

    var paths: [String]? {
        if let path = fields["path"] as? String { return [path] }
        return fields["paths"] as? [String]
    }

    static func relative(_ file: URL, to repo: URL) -> String? {
        let prefix = repo.path + "/"
        let path = String(file.path.dropFirst(prefix.count))
        guard file.isFileURL, (file.host ?? "").isEmpty, file.path.hasPrefix(prefix), supported(path) else { return nil }
        return path
    }

    static func summary(item: String, ticket: String) -> String {
        "Project ticket \(item) · Git review \(ticket) accepted locally. No merge or push."
    }

    static func validSummary(_ value: Any?, for ticket: String) -> Bool {
        guard let text = value as? String,
              let item = text.split(separator: " ").dropFirst(2).first,
              item.range(of: #"\AWNG-[1-9][0-9]*\z"#, options: .regularExpression) != nil else { return false }
        return text == summary(item: String(item), ticket: ticket)
    }

    init?(_ value: Any) {
        guard let message = value as? [String: Any], message.count == 3,
              let id = message["workspaceID"] as? String, !id.isEmpty, id.utf8.count <= 128,
              let ticket = message["ticketID"] as? String, ticket.utf8.count <= 32,
              ticket.range(of: #"\AWNG-[1-9][0-9]*\z"#, options: .regularExpression) != nil,
              let text = message["body"] as? String, text.utf8.count <= 2048,
              let fields = try? JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any],
              let action = fields["action"] as? String else { return nil }
        let consent = fields["approved"] as? NSNumber
        let approved = consent.map { CFGetTypeID($0) == CFBooleanGetTypeID() && $0.boolValue } ?? false
        switch action {
        case "select", "read", "review": guard fields.count == 1 else { return nil }
        case "preview":
            guard fields.count == 2 else { return nil }
            if let path = fields["path"] as? String {
                guard Self.supported(path) else { return nil }
            } else {
                guard let paths = fields["paths"] as? [String], paths.count >= 2, Self.validPaths(paths) else { return nil }
            }
        case "prepare":
            guard fields.count == 3, approved, let approval = fields["approval"] as? String, !approval.isEmpty else { return nil }
        case "accept", "share":
            if action == "share" {
                guard fields.count == 5, Self.validSummary(fields["summary"], for: ticket) else { return nil }
            } else if fields.count != 4 { return nil }
            guard approved, let commit = fields["commit"] as? String,
                  let digest = fields["patchDigest"] as? String,
                  commit.range(of: #"\A[a-f0-9]{40}([a-f0-9]{24})?\z"#, options: .regularExpression) != nil,
                  digest.range(of: #"\A[a-f0-9]{64}\z"#, options: .regularExpression) != nil else { return nil }
        case "cancel": guard fields.count == 2, approved else { return nil }
        default: return nil
        }
        workspaceID = id
        ticketID = ticket
        self.fields = fields
        self.action = action
    }
}

// Pin the order and the full source disclosure from the helper's reply.
struct HandoffFiles {
    let paths: [String]
    let contents: String?

    init?(_ data: [String: Any], preview: Bool) {
        let rows: [[String: Any]]
        if let files = data["files"] as? [[String: Any]] {
            guard data["path"] == nil, files.count >= 2 else { return nil }
            rows = files
        } else {
            guard data["files"] == nil else { return nil }
            rows = [data]
        }
        paths = rows.compactMap { $0["path"] as? String }
        guard paths.count == rows.count, HandoffRequest.validPaths(paths) else { return nil }
        var sections = [String]()
        if preview {
            for (path, row) in zip(paths, rows) {
                guard let text = row["content"] as? String, text.utf8.count <= 32 * 1024 else { return nil }
                sections.append("Committed file  \(path)  (\(text.utf8.count) bytes)\n\(text)")
            }
        }
        contents = preview ? sections.joined(separator: "\n\n") : nil
    }
}

// The Git helper has a single worker. A replacement page may queue a read
// behind the discarded page's read, but never queue a write or a dialog.
@MainActor
final class HandoffActivity {
    private var view: ObjectIdentifier?
    private var reading = false
    private var current: Task<Void, Never>?

    func submit(_ id: ObjectIdentifier, action: String, run: @escaping @MainActor () async -> Void) -> Task<Void, Never>? {
        guard current == nil || (reading && action == "read" && view != id) else { return nil }
        let previous = current
        view = id
        reading = action == "read"
        current = Task {
            await previous?.value
            await run()
            if view == id { current = nil }
        }
        return current
    }
}

// This bridge belongs to one checkout window. The page never chooses a URL,
// header, source location outside the picker, or destination directory.
@MainActor
final class HandoffBridge: NSObject, WKScriptMessageHandlerWithReply {
    typealias Picker = (NSWindow, URL, Bool) async -> [URL]?
    private let owner: Owner
    private let repo: URL
    let picker: Picker
    private weak var window: NSWindow?
    private var selected: (workspace: String, ticket: String, paths: [String])?
    private var files: HandoffFiles?
    private var latest: [String: String] = [:]
    private var review: LinkedDecision?
    private let activity = HandoffActivity()
    var origin: Origin?
    private enum Failure: Error { case unavailable }

    init(owner: Owner, window: NSWindow, repo: URL, picker: Picker?) {
        self.owner = owner
        self.window = window
        self.repo = repo
        self.picker = picker ?? { window, repo, multiple in
            var picked = [URL]()
            repeat {
                let panel = NSOpenPanel()
                panel.directoryURL = repo
                panel.canChooseDirectories = false
                panel.resolvesAliases = false
                panel.allowsMultipleSelection = multiple
                panel.prompt = "Continue"
                let more = NSButton(checkboxWithTitle: "Choose more files in another folder", target: nil, action: nil)
                if multiple {
                    more.sizeToFit()
                    panel.accessoryView = more
                    panel.isAccessoryViewDisclosed = true
                    panel.message = "Choose up to \(8 - picked.count) tracked Go, JavaScript, TypeScript or CSS files. Only committed versions will appear in the preview."
                } else {
                    panel.message = "Choose one tracked Go, JavaScript, TypeScript or CSS file. Only the committed version will appear in the preview."
                }
                guard await panel.beginSheetModal(for: window) == .OK else { return nil }
                picked += panel.urls
                if more.state != .on { break }
            } while picked.count < 8
            return picked
        }
    }

    func forgetSelection() {
        files = nil
        latest = [:]
        review = nil
        selected = nil
    }

    func invalidate() {
        origin = nil
        forgetSelection()
        owner.invalidate()
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping (Any?, String?) -> Void) {
        let source = message.frameInfo.securityOrigin
        guard let origin, let window, window.attachedSheet == nil,
              let web = message.webView, web === window.contentView, origin.permits(web.url),
              message.name == "workngnHandoff", message.frameInfo.isMainFrame,
              source.protocol == "http", source.host == "127.0.0.1", source.port == origin.url.port,
              let request = HandoffRequest(message.body) else {
            replyHandler(nil, "Open the ticket in the Git review window.")
            return
        }
        let operation = activity.submit(ObjectIdentifier(web), action: request.action) { [self] in
            do {
                guard self.origin != nil, web === window.contentView, origin.permits(web.url) else {
                    throw Failure.unavailable
                }
                let result = try await perform(request, window, origin, web)
                guard self.origin != nil, web === window.contentView, origin.permits(web.url) else {
                    throw Failure.unavailable
                }
                replyHandler(result, nil)
            } catch {
                replyHandler(nil, "Couldn’t verify the handoff. Reopen the ticket before trying again.")
            }
        }
        if operation == nil { replyHandler(nil, "Finish the current handoff first.") }
    }

    private func perform(_ request: HandoffRequest, _ window: NSWindow, _ origin: Origin,
                         _ web: WKWebView) async throws -> [String: Any] {
        let cancelled: [String: Any] = ["status": 409, "body": #"{"cancelled":true,"error":"Cancelled."}"#]
        let ticket = request.ticketID
        if request.action == "select" {
            forgetSelection()
            guard let picked = await picker(window, repo, true) else { return cancelled }
            let paths = picked.compactMap { HandoffRequest.relative($0, to: repo) }
            guard paths.count == picked.count, HandoffRequest.validPaths(paths) else {
                return ["status": 400, "body": #"{"error":"Choose 1 to 8 different supported source files inside this checkout."}"#]
            }
            selected = (request.workspaceID, ticket, paths)
            let values: [String: Any] = paths.count == 1 ? ["path": paths[0]] : ["paths": paths]
            let data = try JSONSerialization.data(withJSONObject: values)
            return ["status": 200, "body": String(decoding: data, as: UTF8.self)]
        }
        if request.action == "preview" {
            guard let pick = selected, pick.workspace == request.workspaceID, pick.ticket == ticket, pick.paths == request.paths else {
                throw Failure.unavailable
            }
            selected = nil
        } else if request.action != "read" {
            guard latest["ticketID"] == ticket, latest["workspaceID"] == request.workspaceID else {
                throw Failure.unavailable
            }
            guard try await confirm(request, window) else { return cancelled }
        }
        guard self.origin != nil, web === window.contentView, origin.permits(web.url) else { throw Failure.unavailable }
        forgetSelection()
        let result = try await owner.perform(request, at: origin)
        guard web === window.contentView, self.origin != nil else { throw Failure.unavailable }
        if result["status"] as? Int == 200 {
            guard let text = result["body"] as? String,
                  let values = try JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any],
                  values["workspaceID"] as? String == request.workspaceID, values["ticketID"] as? String == ticket else {
                throw Failure.unavailable
            }
            let preview = request.action == "preview"
            guard let selection = HandoffFiles(values, preview: preview), !preview || request.paths == selection.paths else {
                throw Failure.unavailable
            }
            files = selection
            latest = values.compactMapValues { $0 as? String }
            if let link = values["review"] as? [String: Any] {
                let raw = try JSONSerialization.data(withJSONObject: link)
                review = try? JSONDecoder().decode(LinkedDecision.self, from: raw)
            }
        }
        return result
    }

    private func confirm(_ request: HandoffRequest, _ window: NSWindow) async throws -> Bool {
        guard let files, let dir = latest["dir"], let base = latest["base"],
              let status = latest["status"] else { throw Failure.unavailable }
        let alert = NSAlert()
        let button: String
        var details = "Checkout  \(repo.path)\nTicket  \(request.ticketID)\nBase  \(base)\nFiles\n\(files.paths.joined(separator: "\n"))\nFolder  \(dir)/files"
        switch request.action {
        case "prepare":
            guard status == "preview", let task = latest["task"], let source = files.contents,
                  let approval = latest["approval"], approval == request.fields["approval"] as? String else {
                throw Failure.unavailable
            }
            alert.messageText = "Prepare a local copy for \(request.ticketID)?"
            alert.informativeText = "Check the full task and each committed file below. The folder is private and unencrypted. No tool is launched. Another tool may send data or incur charges if you use it."
            details += "\n\nTask\n\(task)\n\n\(source)"
            button = "Prepare Copy"
        case "review":
            guard status == "prepared" || status == "review" else { throw Failure.unavailable }
            alert.messageText = "Review the edited copy?"
            alert.informativeText = "Import the change as a local Git commit on a separate branch. Your working files stay in place."
            button = "Review Changes"
        case "accept":
            guard status == "review", let patch = latest["patch"], !patch.isEmpty,
                  let commit = latest["commit"], commit == request.fields["commit"] as? String,
                  let digest = latest["patchDigest"], digest == request.fields["patchDigest"] as? String else {
                throw Failure.unavailable
            }
            alert.messageText = "Accept this exact commit?"
            alert.informativeText = "Review the full diff below. This records a local decision. Nothing is merged or pushed."
            details += "\nCommit  \(commit)\n\n\(patch)"
            button = "Accept Commit"
        case "share":
            guard status == "accepted", let review, review.handoff, review.edit != true,
                  review.matches(ticket: request.ticketID, fields: request.fields),
                  let commit = latest["commit"], commit == request.fields["commit"] as? String,
                  let digest = latest["patchDigest"], digest == request.fields["patchDigest"] as? String else {
                throw Failure.unavailable
            }
            return await review.confirm(window)
        case "cancel":
            alert.messageText = "Cancel this handoff?"
            alert.informativeText = "The ticket keeps the decision. Existing files and Git branches stay on this Mac."
            button = "Cancel Handoff"
        default: throw Failure.unavailable
        }
        alert.accessoryView = disclosureView(details)
        alert.addButton(withTitle: "Go Back")
        alert.addButton(withTitle: button)
        return await alert.beginSheetModal(for: window) == .alertSecondButtonReturn
    }
}

@MainActor
func disclosureView(_ details: String) -> NSScrollView {
    let box = NSScrollView(frame: NSRect(x: 0, y: 0, width: 490, height: 250))
    box.hasVerticalScroller = true
    let text = NSTextView(frame: box.contentView.bounds)
    text.isEditable = false
    text.isRichText = false
    text.font = .monospacedSystemFont(ofSize: 12, weight: .regular)
    text.isVerticallyResizable = true
    text.autoresizingMask = [.width]
    text.textContainer?.widthTracksTextView = true
    text.string = details
    box.documentView = text
    return box
}

// Both kinds of private review share only the fixed acceptance message.
// Source, account, feedback, folder names and the diff stay out of this sheet.
struct LinkedDecision: Decodable {
    let itemID, ticketID, status, channelID, messageID, threadID, summary: String
    let replyID: String?
    let stale, handoff: Bool
    let edit: Bool?

    func matches(ticket: String, fields: [String: Any]) -> Bool {
        !stale && status == "accepted" && ticketID == ticket && replyID == nil
            && !channelID.isEmpty && !threadID.isEmpty && !messageID.isEmpty
            && summary == HandoffRequest.summary(item: itemID, ticket: ticket)
            && summary == fields["summary"] as? String
    }

    @MainActor func confirm(_ window: NSWindow) async -> Bool {
        let alert = NSAlert()
        alert.messageText = "Share the decision in the project thread?"
        alert.informativeText = "Anyone who can open this project can read your reply. Only the message below will be posted. Posting leaves the project ticket’s status unchanged."
        alert.accessoryView = disclosureView("Channel  \(channelID)\nThread  \(threadID)\nOriginal message  \(messageID)\n\n" + summary)
        alert.addButton(withTitle: "Go Back")
        alert.addButton(withTitle: "Share Reply")
        return await alert.beginSheetModal(for: window) == .alertSecondButtonReturn
    }
}
