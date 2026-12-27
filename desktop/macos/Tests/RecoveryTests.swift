import Darwin
import Foundation

@main struct RecoveryTests {
    static func main() async throws {
        alarm(60)
        let helper = URL(fileURLWithPath: CommandLine.arguments[1])
        let home = URL(fileURLWithPath: CommandLine.arguments[2])
        precondition(ProcessInfo.processInfo.environment["HOME"] == home.path)
        let fm = FileManager.default
        let original = home.appendingPathComponent("Library/Application Support/workngn-next/personal")
        let file = original.appendingPathComponent("personal.json")
        let config = URLSessionConfiguration.ephemeral
        config.connectionProxyDictionary = [:]
        config.timeoutIntervalForResource = 5
        let session = URLSession(configuration: config, delegate: LocalOnly(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }

        func launch(_ folder: URL, check: (PersonalStartup) async throws -> Void) async throws {
            let child = Process()
            child.executableURL = helper
            child.currentDirectoryURL = home
            child.environment = ["HOME": home.path, "PATH": "/usr/bin:/bin"]
            child.arguments = ["-desktop", "-listen", "127.0.0.1:0", "-data", folder.path]
            let input = Pipe(), output = Pipe()
            child.standardInput = input
            child.standardOutput = output
            try child.run()
            defer {
                try? input.fileHandleForWriting.close()
                child.waitUntilExit()
            }
            let line = launchLine(output.fileHandleForReading)
            try await check(PersonalStartup(line: line, running: child.isRunning))
        }

        func projects(_ state: PersonalStartup, create: Bool = false) async throws -> [String] {
            guard case .ready(let origin) = state else { preconditionFailure("Expected an offline workspace") }
            let url = origin.url.appendingPathComponent("api/workspace")
            let (data, _) = try await session.data(from: url)
            let body = try JSONSerialization.jsonObject(with: data) as! [String: Any]
            let codex = body["codex"] as! [String: Any]
            precondition(codex["enabled"] as? Bool == false && body["reviewAvailable"] as? Bool == false)
            if create {
                var request = URLRequest(url: url.appendingPathComponent("projects"))
                request.httpMethod = "POST"
                request.setValue(body["workspaceID"] as? String, forHTTPHeaderField: "X-Workspace-ID")
                request.setValue("application/json", forHTTPHeaderField: "Content-Type")
                request.httpBody = Data(#"{"name":"New club"}"#.utf8)
                let (_, response) = try await session.data(for: request)
                precondition((response as? HTTPURLResponse)?.statusCode == 200)
            }
            return (body["projects"] as! [[String: String]]).map { $0["name"]! }
        }

        try await launch(original) { state in
            let names = try await projects(state)
            precondition(names.isEmpty)
            try await launch(original) { conflict in
                guard case .busy = conflict else { preconditionFailure("Missing lock notice") }
                precondition(!conflict.offersCopies)
            }
        }
        try await launch(original) { state in
            let names = try await projects(state)
            precondition(names.isEmpty)
        }
        precondition(!fm.fileExists(atPath: file.path))
        let damaged = Data("incomplete".utf8)
        try damaged.write(to: file, options: .withoutOverwriting)
        precondition(chmod(file.path, 0o600) == 0)
        var before = stat(), after = stat()
        precondition(lstat(file.path, &before) == 0)
        try await launch(original) { state in
            guard case .unavailable = state else { preconditionFailure("Wrong recovery advice") }
            precondition(state.offersCopies)
        }

        func destination(_ parent: URL) -> URL {
            parent.appendingPathComponent(WorkspaceBackup.copyPrefix + UUID().uuidString)
        }
        let unsafe = destination(original)
        do {
            _ = try RecoverySource.empty.prepare(home: home, folder: unsafe, helper: helper)
            preconditionFailure("Wrote inside original")
        } catch WorkspaceBackup.Failure.destination {}
        precondition(!fm.fileExists(atPath: unsafe.path))
        let folder = destination(home)
        let empty = try RecoverySource.empty.prepare(home: home, folder: folder, helper: helper)
        precondition(empty.counts == .init(messages: 0, tickets: 0, decisions: 0))
        try await launch(folder) { state in
            let names = try await projects(state, create: true)
            precondition(names.isEmpty)
        }
        do {
            _ = try RecoverySource.empty.prepare(home: home, folder: folder, helper: helper)
            preconditionFailure("Overwrote a copy")
        } catch WorkspaceBackup.Failure.exists {}
        let saved = try RecoverySource.existing.prepare(home: home, folder: folder, helper: helper)
        precondition(saved != empty)
        let restored = destination(home)
        let backup = RecoverySource.backup(folder.appendingPathComponent("personal.json"))
        _ = try backup.prepare(home: home, folder: restored, helper: helper)
        for copy in [folder, restored] {
            try await launch(copy) { state in
                let names = try await projects(state)
                precondition(names == ["New club"])
            }
        }
        let untouched = try Data(contentsOf: file)
        precondition(untouched == damaged && lstat(file.path, &after) == 0 && before.st_ino == after.st_ino &&
                     before.st_mtimespec.tv_sec == after.st_mtimespec.tv_sec &&
                     before.st_mtimespec.tv_nsec == after.st_mtimespec.tv_nsec)
        print("Cold start, busy retry, damaged original, empty workspace and offline restore passed")
    }
}
