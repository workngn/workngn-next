import Foundation

@main
struct TicketCopyTests {
    @MainActor static func main() async throws {
        let args = CommandLine.arguments
        let helper = URL(fileURLWithPath: args[1])
        let home = args[2]
        let repo = home + "/checkout"
        var children: [(Process, Pipe)] = []
        defer {
            for (process, pipe) in children {
                try? pipe.fileHandleForWriting.close()
                process.waitUntilExit()
                precondition(process.terminationStatus == 0)
            }
        }
        @MainActor func start(_ git: Bool) throws -> (Origin, Owner?) {
            let process = Process()
            process.executableURL = helper
            process.environment = ["HOME": home, "PATH": "/usr/bin:/bin"]
            process.currentDirectoryURL = URL(fileURLWithPath: home)
            process.arguments = ["-listen", "127.0.0.1:0", "-desktop"] + (git ? ["-desktop-handoff", "-repo", repo] : [])
            let input = Pipe(), output = Pipe()
            process.standardInput = input
            process.standardOutput = output
            try process.run()
            children.append((process, input))
            let owner = git ? try Owner(process: process, input: input.fileHandleForWriting, scope: .handoff) : nil
            return (Origin(launchLine(output.fileHandleForReading)!)!, owner)
        }
        let (source, _) = try start(false)
        let (target, owner) = try start(true)
        let dest = TicketCopy.Destination(path: repo, origin: target, owner: owner!)
        @MainActor func post(_ origin: Origin, _ path: String, _ fields: [String: String]) async throws {
            let state = try await Owner.snapshot(at: origin)
            let config = URLSessionConfiguration.ephemeral
            config.connectionProxyDictionary = [:]
            let session = URLSession(configuration: config, delegate: LocalOnly(), delegateQueue: nil)
            defer { session.invalidateAndCancel() }
            var request = URLRequest(url: origin.url.appendingPathComponent("api/workspace/" + path))
            request.httpMethod = "POST"
            request.setValue(state.workspaceID, forHTTPHeaderField: "X-Workspace-ID")
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try JSONEncoder().encode(fields)
            let (_, response) = try await session.data(for: request)
            precondition((response as? HTTPURLResponse)?.statusCode == 200)
        }
        try await post(source, "projects", ["name": "Private"])
        try await post(source, "items", ["projectID":"P-1", "title":"Review", "description":"\nExample\n", "assigneeID":"me"])
        let state = try await Owner.snapshot(at: source)
        let request = ["workspaceID":state.workspaceID,"id":"WNG-1","title":"Review","description":"\nExample\n"]
        precondition(TicketCopy(request.merging(["path":repo], uniquingKeysWith: { $1 })) == nil)
        let copy = TicketCopy(request)!
        let empty = try await copy.run(from: source, into: dest, current: { true }) { _ in fatalError() }
        precondition(empty?.contains("Create a project") == true)
        precondition(!TicketCopy.readable("Fake\u{202E}path"))
        precondition(!TicketCopy.readable("Folder\npath"))
        precondition(TicketCopy.readable("Arabic · مشروع"))
        try await post(target, "projects", ["name":"First"])
        try await post(target, "projects", ["name":"Second"])
        let cancel = try await copy.run(from: source, into: dest, current: { true }) { _ in nil }
        precondition(cancel == nil)
        do {
            _ = try await copy.run(from: source, into: dest, current: { true }) { projects in
                try! await post(source, "items/WNG-1", ["title":"Changed"])
                return projects[1]
            }
            fatalError("Copied stale source")
        } catch TicketCopy.Failure.changed {}
        try await post(source, "items/WNG-1", ["title":"Review"])
        var active = true
        do {
            _ = try await copy.run(from: source, into: dest, current: { active }) { projects in
                active = false
                return projects[1]
            }
            fatalError("Copied after checkout closed")
        } catch TicketCopy.Failure.changed {}
        let unchanged = try await Owner.snapshot(at: target)
        precondition(unchanged.items.isEmpty)
        for result in ["Created WNG-1 in Second", "already has an identical ticket"] {
            let receipt = try await copy.run(from: source, into: dest, current: { true }) { $0[1] }
            precondition(receipt?.contains(result) == true)
        }
        let final = try await Owner.snapshot(at: target)
        let original = try await Owner.snapshot(at: source)
        precondition(final.items.count == 1 && final.items[0].title == copy.title && final.items[0].description == copy.description)
        precondition(copy.matches(original) && original.items.count == 1)
        owner?.invalidate()
        print("Personal to checkout copy, cancellation, stale source, closed checkout and duplicate checks passed")
    }
}
