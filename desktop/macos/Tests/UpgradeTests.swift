import Darwin
import Foundation

private typealias Object = [String: Any]
private typealias Positions = [String: String]

// A byte comparison alone misses replacing the snapshot with identical data.
private struct Snapshot {
    let file: URL
    let bytes: Data
    private let info: stat

    init(_ file: URL) throws {
        var s = stat()
        precondition(lstat(file.path, &s) == 0 && s.st_mode & S_IFMT == S_IFREG)
        precondition(s.st_mode & 0o777 == 0o600 && s.st_uid == geteuid() && s.st_nlink == 1)
        self.file = file
        bytes = try Data(contentsOf: file)
        info = s
    }

    func unchanged(line: UInt = #line) throws {
        let current = try Snapshot(file)
        precondition(bytes == current.bytes && info.st_ino == current.info.st_ino &&
                     info.st_mtimespec.tv_sec == current.info.st_mtimespec.tv_sec &&
                     info.st_mtimespec.tv_nsec == current.info.st_mtimespec.tv_nsec,
                     "Workspace changed at line \(line)")
    }
}

@main
struct UpgradeTests {
    static func main() async throws {
        // Bound the wait for the helper's launch line and shutdown on EOF.
        alarm(60)
        let args = CommandLine.arguments
        let helper = URL(fileURLWithPath: args[1])
        let home = URL(fileURLWithPath: args[2])
        precondition(ProcessInfo.processInfo.environment["HOME"] == home.path)
        let personal = home.appendingPathComponent("Library/Application Support/workngn-next/personal")
        let original = personal.appendingPathComponent("personal.json")
        try FileManager.default.createDirectory(at: personal, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        // Synthetic goal saved by 4abccd7, before channels had read positions.
        let bytes = try Data(contentsOf: URL(fileURLWithPath: args[3]))
        let legacy = try JSONSerialization.jsonObject(with: bytes) as! Object
        precondition(legacy["readThrough"] == nil)
        try bytes.write(to: original, options: .withoutOverwriting)
        precondition(chmod(original.path, 0o600) == 0)

        func verified(_ folder: URL) throws -> WorkspaceBackup.Copy {
            try WorkspaceBackup.verifyCopy(home: home, folder: folder, helper: helper)
        }

        func backup(_ name: String, messages: Int) throws -> (URL, Snapshot) {
            let source = try Snapshot(original)
            let file = home.appendingPathComponent(name + ".json")
            let folder = home.appendingPathComponent(WorkspaceBackup.copyPrefix + UUID().uuidString)
            try WorkspaceBackup.save(home: home, to: file, helper: helper)
            let saved = try Snapshot(file)
            let counts = try WorkspaceBackup.check(home: home, file: file, helper: helper)
            precondition(counts == .init(messages: messages, tickets: 3, decisions: 2))
            let start = DispatchTime.now()
            let copy = try WorkspaceBackup.restore(home: home, file: file, to: folder, helper: helper)
            let reopened = try verified(folder)
            let restored = try Snapshot(folder.appendingPathComponent("personal.json"))
            precondition(copy == reopened && copy.counts == counts)
            precondition(source.bytes == saved.bytes && saved.bytes == restored.bytes)
            try source.unchanged()
            let elapsed = DispatchTime.now().uptimeNanoseconds - start.uptimeNanoseconds
            print("Restored and verified \(name) in \(elapsed / 1_000_000) ms (\(counts.messages) messages, \(counts.tickets) tickets, \(counts.decisions) decisions)")
            return (folder, saved)
        }

        func reject(_ source: Snapshot, positions: Positions) throws {
            var damaged = try JSONSerialization.jsonObject(with: source.bytes) as! Object
            damaged["readThrough"] = positions
            let file = home.appendingPathComponent(UUID().uuidString + ".json")
            let folder = home.appendingPathComponent(WorkspaceBackup.copyPrefix + UUID().uuidString)
            try JSONSerialization.data(withJSONObject: damaged).write(to: file, options: .withoutOverwriting)
            precondition(chmod(file.path, 0o600) == 0)
            do {
                _ = try WorkspaceBackup.check(home: home, file: file, helper: helper)
                preconditionFailure("Accepted invalid read positions")
            } catch WorkspaceBackup.Failure.invalidSource {}
            do {
                _ = try WorkspaceBackup.restore(home: home, file: file, to: folder, helper: helper)
                preconditionFailure("Restored invalid read positions")
            } catch WorkspaceBackup.Failure.invalidSource {}
            precondition(!FileManager.default.fileExists(atPath: folder.path))
        }

        let checklist = (legacy["checklists"] as! [Object])[0]
        let previous = legacy["messages"] as! [Object]
        var goalRevision: String?
        func verify(_ state: Object, file: URL, positions: Positions, messages: Int) throws {
            let codex = state["codex"] as! Object
            precondition(state["reviewAvailable"] as? Bool == false && codex["desktop"] as? Bool == true)
            precondition(codex["enabled"] as? Bool == false && codex["unlocked"] == nil)
            precondition(state["readThrough"] as? Positions == positions, "Wrong channel read positions")
            let revision = (state["planRevisions"] as! [String: String])["WNG-1"]!
            if goalRevision == nil { goalRevision = revision }
            precondition(!revision.isEmpty && revision == goalRevision, "Changed goal revision")
            // The offline helper can show the decision, but its private text stays on disk.
            precondition(state["taskResults"] as? [[String: String]] == [
                ["id": "venue-review", "itemID": "WNG-3", "status": "accepted"]
            ])

            let posts = state["messages"] as! [Object]
            precondition(posts.count == messages)
            precondition((Array(posts.prefix(previous.count)) as NSArray).isEqual(previous))
            var expected = legacy
            if messages > previous.count {
                let additions = [("C-1", "M-1", checklist["text"] as! String),
                                 ("C-1", "M-1", "Room reserved"), ("C-3", "", "Meet at the station")]
                for i in previous.count..<messages {
                    let (channel, parent, body) = additions[i - previous.count]
                    precondition(posts[i]["id"] as? String == "M-\(i + 1)" && posts[i]["body"] as? String == body)
                    precondition(posts[i]["channelID"] as? String == channel && posts[i]["parentID"] as? String == parent)
                }
                var shared = checklist
                shared["replyID"] = "M-4"
                expected["checklists"] = [shared]
                expected["messages"] = posts
                expected["readThrough"] = positions
            }
            let saved = try JSONSerialization.jsonObject(with: Data(contentsOf: file)) as! Object
            precondition((expected as NSDictionary).isEqual(saved), "Unexpected changes to personal.json")
            for field in ["projects", "channels", "plans", "items", "agents", "ticketActivity", "checklists"] {
                precondition((expected[field] as! NSObject).isEqual(state[field]), "Lost \(field)")
            }
        }

        let config = URLSessionConfiguration.ephemeral
        config.connectionProxyDictionary = [:]
        config.timeoutIntervalForResource = 10
        let session = URLSession(configuration: config, delegate: LocalOnly(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }
        var sessions = Set<String>()
        typealias Post = (String, Object, Positions, Int) async throws -> Void

        func open(_ folder: URL, positions: Positions, messages: Int,
                  edit: ((Post) async throws -> Void)? = nil) async throws {
            let snapshot = try Snapshot(folder.appendingPathComponent("personal.json"))
            let process = Process()
            process.executableURL = helper
            process.arguments = ["-desktop", "-listen", "127.0.0.1:0", "-data", folder.path]
            process.environment = ["HOME": home.path, "PATH": "/usr/bin:/bin"]
            process.currentDirectoryURL = home
            let input = Pipe(), output = Pipe()
            process.standardInput = input
            process.standardOutput = output
            try process.run()
            defer {
                try? input.fileHandleForWriting.close()
                process.waitUntilExit()
                precondition(process.terminationStatus == 0)
            }
            let origin = Origin(launchLine(output.fileHandleForReading)!)!
            var workspaceID = ""
            func request(_ path: String, _ body: Object, _ expected: Positions, _ count: Int) async throws {
                let endpoint = origin.url.appendingPathComponent("api/workspace" + path)
                var request = URLRequest(url: endpoint)
                if !path.isEmpty {
                    request.httpMethod = "POST"
                    request.setValue(workspaceID, forHTTPHeaderField: "X-Workspace-ID")
                    request.setValue("application/json", forHTTPHeaderField: "Content-Type")
                    request.httpBody = try JSONSerialization.data(withJSONObject: body)
                }
                let (data, response) = try await session.data(for: request)
                precondition((response as? HTTPURLResponse)?.statusCode == 200, "Failed \(path)")
                let state = try JSONSerialization.jsonObject(with: data) as! Object
                let id = state["workspaceID"] as! String
                if path.isEmpty {
                    precondition(!id.isEmpty && sessions.insert(id).inserted)
                    workspaceID = id
                }
                precondition(id == workspaceID)
                try verify(state, file: snapshot.file, positions: expected, messages: count)
            }
            try await request("", [:], positions, messages)
            try snapshot.unchanged()
            try await edit?(request)
        }

        let baseline = ["C-1": "M-2", "C-2": "M-3", "C-3": ""]
        let advanced = ["C-1": "M-4", "C-2": "M-3", "C-3": ""]
        let (oldCopy, rollback) = try backup("before-upgrade", messages: 3)
        let old = try Snapshot(oldCopy.appendingPathComponent("personal.json"))
        try await open(oldCopy, positions: baseline, messages: 3)
        try old.unchanged()

        // The first write shares a checklist. Its reply must still be unread.
        try await open(personal, positions: baseline, messages: 3) { post in
            let before = try Snapshot(original)
            try await post("/channels/C-1/read", ["through": "M-2"], baseline, 3)
            try before.unchanged()
            let share: Object = ["action": "share", "approved": true, "resultID": checklist["id"]!]
            try await post("/items/WNG-1/checklist", share, baseline, 4)
            try await post("/channels/C-1/read", ["through": "M-4"], advanced, 4)
            try await post("/messages", ["channelID": "C-1", "parentID": "M-1", "body": "Room reserved"], advanced, 5)
            try await post("/messages", ["channelID": "C-3", "body": "Meet at the station"], advanced, 6)
        }
        let upgraded = try Snapshot(original)
        try await open(personal, positions: advanced, messages: 6)
        let (copy, saved) = try backup("after-upgrade", messages: 6)
        try reject(saved, positions: ["C-1": "M-4", "C-2": "M-3"]) // Missing C-3
        try reject(saved, positions: ["C-1": "M-3", "C-2": "M-3", "C-3": ""]) // Wrong channel

        // A read changes the file identity without changing the summary.
        let selected = try verified(copy)
        let caughtUp = ["C-1": "M-5", "C-2": "M-3", "C-3": ""]
        try await open(copy, positions: advanced, messages: 6) { post in
            try await post("/channels/C-1/read", ["through": "M-5"], caughtUp, 6)
        }
        let edited = try verified(copy)
        precondition(edited != selected && edited.counts == selected.counts)
        try await open(copy, positions: caughtUp, messages: 6)
        let restarted = try verified(copy)
        precondition(restarted == edited)
        try upgraded.unchanged()
        try old.unchanged()
        try saved.unchanged()
        try rollback.unchanged()
        print("Personal upgrade, channel reads, goal history and isolated restart passed")
    }
}
