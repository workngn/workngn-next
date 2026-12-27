import Cocoa

// Only this presenter can choose a destination. The personal web view never
// learns the checkout path, project names, helper origin or owner capability.
struct TicketCopy {
    let workspaceID, id, title, description: String
    struct Project: Decodable { let id, name: String }
    struct Destination {
        let path: String
        let origin: Origin
        let owner: Owner
    }
    struct Workspace: Decodable {
        struct Item: Decodable { let id, title, description: String }
        let workspaceID: String
        let reviewAvailable: Bool
        let projects: [Project]
        let items: [Item]
    }
    enum Failure: Error { case changed }

    // Keep formatting controls out of the trusted destination and text review.
    static func readable(_ text: String, multiline: Bool = false) -> Bool {
        !text.unicodeScalars.contains {
            $0.properties.isBidiControl || (!multiline && ($0.value < 32 || $0.value == 127 || $0.value == 0x2028 || $0.value == 0x2029))
        }
    }

    init?(_ value: Any) {
        guard let fields = value as? [String: String], fields.count == 4,
              let source = fields["workspaceID"], !source.isEmpty, source.utf8.count <= 128,
              let id = fields["id"], id.range(of: #"\AWNG-[1-9][0-9]{0,15}\z"#, options: .regularExpression) != nil,
              let title = fields["title"], !title.isEmpty, title.unicodeScalars.count <= 200,
              let description = fields["description"], description.unicodeScalars.count <= 16000 else { return nil }
        self.workspaceID = source
        self.id = id
        self.title = title
        self.description = description
    }

    func matches(_ state: Workspace) -> Bool {
        guard !state.reviewAvailable, state.workspaceID == workspaceID,
              let saved = state.items.first(where: { $0.id == id }) else { return false }
        return title.utf8.elementsEqual(saved.title.utf8) && description.utf8.elementsEqual(saved.description.utf8)
    }

    func payload(for project: Project) throws -> Data {
        try JSONSerialization.data(withJSONObject: [
            "projectID": project.id, "projectName": project.name, "approved": true,
            "title": title, "description": description
        ])
    }

    @MainActor
    func run(from source: Origin, into destination: Destination, current: () -> Bool,
             choose: ([Project]) async -> Project?) async throws -> String? {
        guard current(), matches(try await Owner.snapshot(at: source)) else { throw Failure.changed }
        let target = try await Owner.snapshot(at: destination.origin)
        guard current(), target.reviewAvailable, target.workspaceID != workspaceID else { throw Failure.changed }
        if target.projects.isEmpty { return "Create a project in Git Review → Project workspace first." }
        guard Self.readable(destination.path), Self.readable(title), Self.readable(description, multiline: true) else {
            return "The path, title or description contains formatting characters that prevent a reliable review. Check the text before copying."
        }
        let projects = target.projects.filter { Self.readable($0.name) }
        guard !projects.isEmpty else { return "No project has a readable name. Create a project without formatting controls." }
        guard let project = await choose(projects) else { return nil }
        guard current(), projects.contains(where: { $0.id == project.id && $0.name.utf8.elementsEqual(project.name.utf8) }),
              matches(try await Owner.snapshot(at: source)), current() else { throw Failure.changed }
        let response = try await destination.owner.importTicket(try payload(for: project),
            workspaceID: target.workspaceID, at: destination.origin)
        guard let raw = response["body"] as? String, let status = response["status"] as? Int,
              let values = try JSONSerialization.jsonObject(with: Data(raw.utf8)) as? [String: String] else { throw Failure.changed }
        if status == 409, let existing = values["existingID"] {
            return "This project already has an identical ticket (\(existing)). No copy was created."
        }
        guard status == 200, let id = values["createdID"] else { throw Failure.changed }
        return "Created \(id) in \(project.name). Open Project workspace in Git Review and select the project. No Git work started."
    }

    @MainActor
    func choose(in window: NSWindow, path: String, projects: [Project]) async -> Project? {
        let alert = NSAlert()
        alert.messageText = "Choose a checkout project"
        alert.informativeText = "Select a destination for a copy of personal ticket \(id).\n\nCheckout\n\(path)"
        let picker = NSPopUpButton(frame: NSRect(x: 0, y: 0, width: 420, height: 28))
        picker.setAccessibilityLabel("Checkout project")
        picker.addItem(withTitle: "Choose a project…")
        for project in projects { picker.addItem(withTitle: "\(project.id) · \(project.name)") }
        picker.selectItem(at: 0)
        alert.accessoryView = picker
        alert.addButton(withTitle: "Cancel")
        alert.addButton(withTitle: "Review Copy")
        while await alert.beginSheetModal(for: window) == .alertSecondButtonReturn {
            let index = picker.indexOfSelectedItem - 1
            guard projects.indices.contains(index) else {
                alert.messageText = "Select a project to continue"
                continue
            }
            let project = projects[index]
            let review = NSAlert()
            review.messageText = "Copy \(id) to \(project.id) · \(project.name)?"
            review.informativeText = "Checkout\n\(path)\n\nOnly this title and description will be saved as an unassigned backlog ticket. Other local clients with access to this project can read them. The original stays separate. No Git action or agent run starts."
            review.accessoryView = disclosureView("Title\n\(title)\n\nDescription\n\(description)")
            review.addButton(withTitle: "Cancel")
            review.addButton(withTitle: "Copy Ticket")
            guard await review.beginSheetModal(for: window) == .alertSecondButtonReturn else { return nil }
            return project
        }
        return nil
    }
}

extension Owner {
    // Anonymous loopback read. No cookies, provider capability or redirects.
    static func snapshot(at origin: Origin) async throws -> TicketCopy.Workspace {
        let config = URLSessionConfiguration.ephemeral
        config.urlCache = nil
        config.urlCredentialStorage = nil
        config.httpCookieStorage = nil
        config.connectionProxyDictionary = [:]
        config.timeoutIntervalForResource = 8
        let session = URLSession(configuration: config, delegate: LocalOnly(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }
        let url = origin.url.appendingPathComponent("api/workspace")
        let (data, response) = try await session.data(from: url)
        guard response.url == url, (response as? HTTPURLResponse)?.statusCode == 200 else { throw TicketCopy.Failure.changed }
        return try JSONDecoder().decode(TicketCopy.Workspace.self, from: data)
    }
}
