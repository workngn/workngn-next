import Cocoa
import CryptoKit
import WebKit

// The checkout connection cannot address personal or publication endpoints.
struct GitCodexRequest {
    let workspaceID: String
    let path: String
    let fields: [String: Any]?
    var action: String { path.components(separatedBy: "/").last! }
    var ticket: String { path.components(separatedBy: "/")[3] }

    static func paths(_ fields: [String: Any]) -> [String]? {
        if let path = fields["path"] as? String, fields["paths"] == nil, HandoffRequest.supported(path) {
            return [path]
        }
        guard fields["path"] == nil, let paths = fields["paths"] as? [String],
              (2...4).contains(paths.count), HandoffRequest.validPaths(paths),
              Set(paths.map { $0.lowercased() }).count == paths.count else { return nil }
        return paths
    }

    init?(_ value: Any) {
        guard let message = value as? [String: Any], message.count == 3,
              let id = message["workspaceID"] as? String, id.utf8.count <= 128,
              let path = message["path"] as? String, path.utf8.count <= 100 else { return nil }
        workspaceID = id
        self.path = path
        if path == "/api/state", message["body"] is NSNull {
            fields = nil
            return
        }
        guard !id.isEmpty, let body = message["body"] as? String, body.utf8.count <= 128 * 1024,
              let data = try? JSONSerialization.jsonObject(with: Data(body.utf8)) as? [String: Any] else { return nil }
        fields = data
        switch path {
        case "/api/codex/check", "/api/tickets/select": guard data.isEmpty else { return nil }
        case "/api/tickets":
            guard data.count == 4, data["provider"] as? String == "codex",
                  data["title"] is String, data["description"] is String,
                  Self.paths(data) != nil else { return nil }
        default:
            let record = #"\A/api/tickets/WNG-[1-9][0-9]*/(select|edit|preview|run|cancel|accept|revise|share)\z"#
            guard path.range(of: record, options: .regularExpression) != nil else { return nil }
            switch action {
            case "preview", "select": guard data.isEmpty else { return nil }
            case "edit":
                guard data.count == 1, Self.paths(data) != nil else { return nil }
            case "run":
                guard data.count == 2, let approval = data["approval"] as? String, !approval.isEmpty,
                      let approved = data["approved"] as? NSNumber, CFGetTypeID(approved) == CFBooleanGetTypeID(),
                      approved.boolValue else { return nil }
            case "cancel":
                guard data.count == 1, let run = data["runID"] as? String, !run.isEmpty else { return nil }
            case "accept", "revise", "share":
                if action == "share" {
                    guard data.count == 4, let approved = data["approved"] as? NSNumber,
                          CFGetTypeID(approved) == CFBooleanGetTypeID(), approved.boolValue,
                          HandoffRequest.validSummary(data["summary"], for: ticket) else { return nil }
                } else if action == "revise" {
                    guard data.count == 3, data["feedback"] is String else { return nil }
                } else if data.count != 2 { return nil }
                guard let commit = data["commit"] as? String, let digest = data["patchDigest"] as? String,
                      commit.range(of: #"\A[a-f0-9]{40}([a-f0-9]{24})?\z"#, options: .regularExpression) != nil,
                      digest.range(of: #"\A[a-f0-9]{64}\z"#, options: .regularExpression) != nil else { return nil }
            default: return nil
            }
        }
    }
}

extension GitCodexRequest {
    // Re-read the approved proposal in the owner session before presenting
    // the reply. The server checks the same identifiers again on submission.
    func acceptedDecision(_ response: [String: Any]) -> LinkedDecision? {
        guard action == "share", let fields, response["status"] as? Int == 200,
              let text = response["body"] as? String,
              let state = try? JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any],
              state["workspaceID"] as? String == workspaceID,
              let tickets = state["tickets"] as? [[String: Any]],
              let row = tickets.first(where: { $0["id"] as? String == ticket }),
              row["status"] as? String == "accepted", row["edit"] as? Bool == true,
              let commit = row["commit"] as? String, commit == fields["commit"] as? String,
              let patch = row["patch"] as? String, !patch.isEmpty,
              let review = row["review"] as? [String: Any],
              let raw = try? JSONSerialization.data(withJSONObject: review),
              let decision = try? JSONDecoder().decode(LinkedDecision.self, from: raw),
              !decision.handoff, decision.edit == true, decision.matches(ticket: ticket, fields: fields) else { return nil }
        let digest = SHA256.hash(data: Data(patch.utf8)).map { String(format: "%02x", $0) }.joined()
        return digest == fields["patchDigest"] as? String ? decision : nil
    }
}

// Keep the server's approval in memory only. The page receives an unrelated
// reference which still requires confirmation in a separate native sheet.
struct GitDisclosure {
    let reference = UUID().uuidString
    let approval: String
    let workspaceID: String
    let ticket: String
    let expires: Date
    let summary: String
    let details: String

    init?(_ preview: [String: Any], for request: GitCodexRequest, limit: Int = 0) {
        guard request.action == "preview",
              let ticket = preview["ticketID"] as? String, ticket == request.ticket,
              let approval = preview["approval"] as? String, !approval.isEmpty,
              let account = preview["account"] as? String, !account.isEmpty,
              let plan = preview["plan"] as? String, !plan.isEmpty,
              let model = preview["model"] as? String, !model.isEmpty,
              let version = preview["version"] as? String, !version.isEmpty,
              let instructions = preview["instructions"] as? String, !instructions.isEmpty,
              let base = preview["base"] as? String, !base.isEmpty,
              let timestamp = preview["expiresAt"] as? String,
              let prompt = preview["prompt"] as? String,
              let task = try? JSONSerialization.jsonObject(with: Data(prompt.utf8)) as? [String: Any],
              task["TicketID"] as? String == ticket, let input = task["Base"] as? String, !input.isEmpty,
              let title = task["Title"] as? String, !title.isEmpty,
              let description = task["Description"] as? String else { return nil }
        var files = ""
        let countFields: Int
        if let sources = preview["sources"] as? [[String: String]] {
            guard preview["source"] == nil, (2...4).contains(sources.count),
                  let rows = task["Files"] as? [[String: String]], rows.count == sources.count,
                  GitCodexRequest.paths(["paths": sources.compactMap { $0["path"] }])?.count == sources.count else { return nil }
            countFields = 5
            var bytes = 0
            for (source, row) in zip(sources, rows) {
                guard source.count == 4, row.count == 3, source["base"] == input,
                      let path = source["path"], row["Path"] == path,
                      let blob = source["blob"], !blob.isEmpty, row["Blob"] == blob,
                      let content = source["content"], !content.isEmpty,
                      row["Content"]?.utf8.elementsEqual(content.utf8) == true else { return nil }
                bytes += content.utf8.count
                guard bytes <= 32 * 1024 else { return nil }
                files += "\n\nFile  \(path)\nInput blob  \(blob)\nFull input file\n" + content
            }
        } else {
            guard preview["sources"] == nil, let source = preview["source"] as? [String: String],
                  let path = source["path"], HandoffRequest.supported(path), task["Path"] as? String == path,
                  let content = source["content"], !content.isEmpty,
                  (task["Content"] as? String)?.utf8.elementsEqual(content.utf8) == true,
                  let blob = source["blob"], !blob.isEmpty, task["Blob"] as? String == blob,
                  source["base"] == input else { return nil }
            countFields = 7
            files = "\n\nFile  \(path)\nInput blob  \(blob)\nFull input file\n" + content
        }
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        guard let expires = formatter.date(from: timestamp) ?? ISO8601DateFormatter().date(from: timestamp),
              expires > Date() else { return nil }
        self.expires = expires
        self.approval = approval
        self.ticket = ticket
        workspaceID = request.workspaceID
        var count = ""
        if limit > 0 {
            guard let maximum = preview["requestLimit"] as? NSNumber,
                  CFGetTypeID(maximum) != CFBooleanGetTypeID(), maximum as? Int == limit,
                  let remaining = preview["remainingRequests"] as? NSNumber,
                  CFGetTypeID(remaining) != CFBooleanGetTypeID(), let left = remaining as? Int,
                  (1...limit).contains(left) else { return nil }
            count = "\nSession requests · \(left) of \(limit) remaining"
        } else if preview["requestLimit"] != nil || preview["remainingRequests"] != nil {
            return nil
        }
        summary = "ChatGPT \(plan) · Account \(account)\n\(model) · Codex \(version)" + count
        var text = "Ticket  \(ticket)\n\(title)\n\(description)\n\nOriginal base  \(base)"
        if let revision = task["RevisionOf"] as? String {
            guard !revision.isEmpty, let feedback = task["Feedback"] as? String, !feedback.isEmpty,
                  task.count == countFields + 2 else { return nil }
            text += "\nPrevious proposal  \(revision)\nPrevious commit  \(input)\nFeedback\n\(feedback)"
        } else if input != base || task.count != countFields { return nil }
        details = text + "\n\nInstructions\n" + instructions + files + "\n\nExact prompt\n" + prompt
    }

    func matches(_ request: GitCodexRequest) -> Bool {
        request.action == "run" && request.ticket == ticket && request.workspaceID == workspaceID
            && request.fields?["approval"] as? String == reference && Date() < expires
    }

    @MainActor func confirm(_ window: NSWindow, _ repo: URL) async -> Bool {
        let alert = NSAlert()
        alert.messageText = "Send \(ticket) to OpenAI once?"
        alert.informativeText = summary + "\n\nThis sends every full input file, task and instructions below. Check for secrets first. The run may use your ChatGPT allowance or incur charges. Stopping cannot undo usage. The proposed edit stays on a local Git branch."
        alert.accessoryView = disclosureView("Checkout  " + repo.path + "\n\n" + details)
        alert.addButton(withTitle: "Go Back")
        alert.addButton(withTitle: "Send Once")
        return await alert.beginSheetModal(for: window) == .alertSecondButtonReturn
    }
}

// Only a live owner snapshot can supply the review link and committed base.
// This decision authorizes a local mode change, never a model request.
struct LinkedSwitch {
    let base, item, ticket, details: String
    private struct Snapshot: Decodable {
        struct Project: Decodable { let head: String }
        struct Account: Decodable {
            let enabled, ready, unlocked: Bool
            let requestLimit, remainingRequests: Int?
        }
        struct Review: Decodable {
            let ticketID, itemID, status: String
            let handoff, stale: Bool
            let edit, closed: Bool?
        }
        struct Row: Decodable {
            let id, status: String
            let title, description, provider: String?
            let runID: String?
            let review: Review?
        }
        let workspaceID: String
        let project: Project
        let codex: Account
        let tickets: [Row]
    }

    init?(_ request: GitCodexRequest, state: [String: Any], limit: Int) {
        guard request.action == "edit", let paths = GitCodexRequest.paths(request.fields ?? [:]),
              state["status"] as? Int == 200, let text = state["body"] as? String,
              let snapshot = try? JSONDecoder().decode(Snapshot.self, from: Data(text.utf8)),
              snapshot.workspaceID == request.workspaceID,
              snapshot.codex.enabled, snapshot.codex.ready, snapshot.codex.unlocked,
              snapshot.project.head.range(of: #"\A[a-f0-9]{40}([a-f0-9]{24})?\z"#, options: .regularExpression) != nil,
              let row = snapshot.tickets.first(where: { $0.id == request.ticket }),
              row.provider == "demo", row.status == "backlog", row.runID == nil,
              let review = row.review, review.status == row.status, review.ticketID == row.id,
              !review.stale, !review.handoff, review.edit != true, review.closed != true,
              review.itemID.range(of: #"\AWNG-[1-9][0-9]*\z"#, options: .regularExpression) != nil,
              let title = row.title, let description = row.description,
              TicketCopy.readable(title), TicketCopy.readable(description, multiline: true) else { return nil }
        if limit > 0 {
            guard snapshot.codex.requestLimit == limit, let left = snapshot.codex.remainingRequests,
                  (1...limit).contains(left) else { return nil }
        } else if snapshot.codex.requestLimit != nil || snapshot.codex.remainingRequests != nil { return nil }
        base = snapshot.project.head
        item = review.itemID
        ticket = row.id
        details = "Project ticket  \(item)\nGit review  \(ticket)\nBase  \(base)\nSelected paths\n" +
            paths.joined(separator: "\n") + "\n\nTitle\n\(title)\n\nDescription\n\(description)"
    }

    @MainActor func confirm(_ window: NSWindow, repo: URL) async -> Bool {
        guard TicketCopy.readable(repo.path) else { return false }
        let alert = NSAlert()
        alert.messageText = "Reserve Git review \(ticket) for Codex?"
        alert.informativeText = "This permanently replaces the offline brief and manual handoff options for this review. The project ticket stays unchanged. Nothing is sent now. Review the committed file contents and approve separately before sending to OpenAI. Charges may apply."
        alert.accessoryView = disclosureView("Checkout  " + repo.path + "\n" + details)
        alert.addButton(withTitle: "Keep Offline")
        alert.addButton(withTitle: "Switch to Codex")
        return await alert.beginSheetModal(for: window) == .alertSecondButtonReturn
    }
}

@MainActor
final class GitCodexBridge: NSObject, WKScriptMessageHandlerWithReply {
    private let owner: Owner
    private let limit: Int
    private weak var window: NSWindow?
    private let repo: URL
    private let picker: HandoffBridge.Picker
    private var selected: (workspace: String, ticket: String?, paths: [String])?
    private var pending: GitDisclosure?
    private var updating = false
    var origin: Origin?
    private enum Failure: Error { case stale }

    init(owner: Owner, window: NSWindow, repo: URL, picker: @escaping HandoffBridge.Picker, limit: Int) {
        self.limit = limit
        self.owner = owner
        self.window = window
        self.repo = repo
        self.picker = picker
    }

    func forgetSelection() {
        pending = nil
        selected = nil
    }

    func invalidate() {
        forgetSelection()
        origin = nil
        owner.invalidate()
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping (Any?, String?) -> Void) {
        let source = message.frameInfo.securityOrigin
        guard let origin, let window, let web = message.webView, web === window.contentView,
              origin.permits(web.url), message.frameInfo.isMainFrame, source.protocol == "http",
              source.host == "127.0.0.1", source.port == origin.url.port, message.name == "workngnGitCodex",
              let request = GitCodexRequest(message.body) else {
            replyHandler(nil, "Use the Git review window.")
            return
        }
        // A pending run must never block status reads or its targeted stop.
        let exclusive = request.action != "state" && request.action != "cancel"
        if exclusive {
            guard !updating, window.attachedSheet == nil else {
                replyHandler(nil, "Finish the current Git operation first.")
                return
            }
            updating = true
        }
        Task {
            defer { if exclusive { updating = false } }
            do {
                let reply = try await perform(request, window, web, origin)
                guard self.origin != nil, web === window.contentView, origin.permits(web.url) else { throw Failure.stale }
                replyHandler(reply, nil)
            } catch {
                replyHandler(nil, "The checkout or approval changed. Refresh the ticket and preview again.")
            }
        }
    }

    private func perform(_ request: GitCodexRequest, _ window: NSWindow, _ web: WKWebView,
                         _ origin: Origin) async throws -> [String: Any] {
        var fields = request.fields
        switch request.action {
        case "select":
            selected = nil
            guard let files = await picker(window, repo, 4) else {
                return ["status": 409, "body": #"{"cancelled":true,"error":"Cancelled."}"#]
            }
            let paths = files.compactMap { HandoffRequest.relative($0, to: repo) }
            let values: [String: Any] = paths.count == 1 ? ["path": paths[0]] : ["paths": paths]
            guard paths.count == files.count, GitCodexRequest.paths(values) == paths else {
                return ["status": 400, "body": #"{"error":"Choose 1 to 4 different supported source files in this checkout."}"#]
            }
            selected = (request.workspaceID, request.path == "/api/tickets/select" ? nil : request.ticket, paths)
            let data = try JSONSerialization.data(withJSONObject: values)
            return ["status": 200, "body": String(decoding: data, as: UTF8.self)]
        case "tickets", "edit":
            guard let selected, selected.workspace == request.workspaceID,
                  selected.ticket == (request.action == "edit" ? request.ticket : nil),
                  let choices = fields, selected.paths == GitCodexRequest.paths(choices) else { throw Failure.stale }
            self.selected = nil
            if request.action == "edit" {
                guard let probe = GitCodexRequest(["path": "/api/state", "workspaceID": request.workspaceID, "body": NSNull()]),
                      let active = web.url else { throw Failure.stale }
                let state = try await owner.perform(probe, fields: nil, at: origin)
                guard self.origin != nil, web === window.contentView, web.url == active,
                      let decision = LinkedSwitch(request, state: state, limit: limit) else { throw Failure.stale }
                guard await decision.confirm(window, repo: repo) else {
                    return ["status": 409, "body": #"{"cancelled":true,"error":"Kept the offline brief and handoff options. Nothing was sent."}"#]
                }
                guard web.url == active else { throw Failure.stale }
                fields?["itemID"] = decision.item
                fields?["base"] = decision.base
                fields?["approved"] = true
            }
        case "share":
            guard let probe = GitCodexRequest(["path": "/api/state", "workspaceID": request.workspaceID, "body": NSNull()]) else {
                throw Failure.stale
            }
            let state = try await owner.perform(probe, fields: nil, at: origin)
            guard self.origin != nil, web === window.contentView, origin.permits(web.url),
                  let decision = request.acceptedDecision(state) else { throw Failure.stale }
            guard await decision.confirm(window) else {
                return ["status": 409, "body": #"{"cancelled":true,"error":"No reply was posted."}"#]
            }
        case "run":
            guard let disclosure = pending, disclosure.matches(request) else { throw Failure.stale }
            pending = nil
            guard await disclosure.confirm(window, repo) else {
                return ["status": 409, "body": #"{"cancelled":true,"error":"Cancelled before sending. Preview again to run."}"#]
            }
            guard disclosure.matches(request) else { throw Failure.stale }
            fields?["approval"] = disclosure.approval
        case "state", "cancel": break
        default: pending = nil
        }
        guard self.origin != nil, web === window.contentView, origin.permits(web.url) else { throw Failure.stale }
        var reply = try await owner.perform(request, fields: fields, at: origin)
        guard self.origin != nil, web === window.contentView else { throw Failure.stale }
        if request.action == "preview", reply["status"] as? Int == 200 {
            guard let text = reply["body"] as? String,
                  var data = try JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any],
                  let disclosure = GitDisclosure(data, for: request, limit: limit) else { throw Failure.stale }
            data["approval"] = disclosure.reference
            reply["body"] = String(decoding: try JSONSerialization.data(withJSONObject: data), as: UTF8.self)
            pending = disclosure
        }
        return reply
    }
}
