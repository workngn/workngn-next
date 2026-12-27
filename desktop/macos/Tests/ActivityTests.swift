import Darwin
import Foundation

@main struct ActivityTests {
    typealias Object = [String: Any]

    @MainActor static func main() async throws {
        alarm(60)
        let helper = URL(fileURLWithPath: CommandLine.arguments[1])
        let home = URL(fileURLWithPath: CommandLine.arguments[2])
        precondition(ProcessInfo.processInfo.environment["HOME"] == home.path)
        let profile = home.appendingPathComponent("profile")
        let mode = profile.appendingPathComponent("testcase")
        let called = profile.appendingPathComponent("called")
        let fm = FileManager.default
        let first = "/items/WNG-1/codex"
        var stoppedID = ""

        @MainActor func session(recovering: Bool) async throws {
            let process = Process()
            process.executableURL = helper
            process.currentDirectoryURL = home
            process.environment = ["HOME": home.path, "PATH": "/usr/bin:/bin", "TMPDIR": home.path + "/"]
            process.arguments = ["-desktop", "-listen", "127.0.0.1:0", "-data", home.appendingPathComponent("data").path,
                                 "-codex-bin", home.appendingPathComponent("mock").path, "-codex-home", profile.path,
                                 "-desktop-request-limit", "2"]
            let input = Pipe(), output = Pipe()
            process.standardInput = input
            process.standardOutput = output
            try process.run()
            defer {
                try? input.fileHandleForWriting.close()
                process.waitUntilExit()
                precondition(process.terminationStatus == 0)
            }
            let owner = try Owner(process: process, input: input.fileHandleForWriting)
            defer { owner.invalidate() }
            let origin = Origin(launchLine(output.fileHandleForReading)!)!
            let id = try await owner.verifyWorkspace("", at: origin)

            @MainActor @discardableResult
            func call(_ path: String = "", _ body: Object? = nil, status: Int = 200) async throws -> Object {
                let payload: Any = try body.map { String(decoding: try JSONSerialization.data(withJSONObject: $0), as: UTF8.self) as Any } ?? NSNull()
                let request = OwnerRequest(["path": "/api/workspace" + path, "body": payload, "workspaceID": id])!
                let reply = try await owner.perform(request, at: origin)
                precondition(reply["status"] as? Int == status, "Unexpected response for \(path)")
                return try JSONSerialization.jsonObject(with: Data((reply["body"] as! String).utf8)) as! Object
            }

            if recovering {
                let state = try await call()
                let saved = (state["taskResults"] as! [Object])[0]
                precondition(saved["id"] as? String == stoppedID && saved["status"] as? String == "failed")
                let choices = saved["messageIDs"] as! [String]
                precondition(choices == ["M-1"] && saved["itemID"] as? String == "WNG-1")
                let preview = try await call(first, ["action": "preview", "messageIDs": choices])
                let prompt = preview["prompt"] as! String
                precondition(prompt.contains("Library at noon") && !prompt.contains("Garden at three"))
                precondition(preview["remainingRequests"] as? Int == 2 && !fm.fileExists(atPath: called.path))
                let done = try await call(first, ["action": "approve", "approved": true, "approval": preview["approval"]!])
                let results = done["taskResults"] as! [Object]
                precondition(results.count == 2 && (results[0] as NSDictionary).isEqual(saved))
                precondition(results[1]["status"] as? String == "review" && results[1]["itemID"] as? String == "WNG-1")
                precondition(results[1]["id"] as? String != stoppedID && fm.fileExists(atPath: called.path))
                return
            }

            try await call("/agents", ["name": "Robin", "role": "Editor", "provider": "codex"])
            for (index, body) in ["Library at noon", "Garden at three"].enumerated() {
                let n = index + 1
                try await call("/projects", ["name": "Club \(n)"])
                try await call("/messages", ["channelID": "C-\(n)", "body": body])
                try await call("/items", ["projectID": "P-\(n)", "messageID": "M-\(n)",
                                          "title": "Draft an invitation", "assigneeID": "A-1"])
            }
            let preview = try await call(first, ["action": "preview", "messageIDs": ["M-1"]])
            let run = Task { @MainActor in
                try await call(first, ["action": "approve", "approved": true, "approval": preview["approval"]!])
            }
            // Wait for dispatch, then use the same bridge while approval is still pending.
            for _ in 0..<200 {
                if fm.fileExists(atPath: called.path) { break }
                try await Task.sleep(nanoseconds: 50_000_000)
            }
            precondition(fm.fileExists(atPath: called.path))
            let active = try await call()
            let current = (active["taskResults"] as! [Object])[0]
            precondition(current["status"] as? String == "running")
            stoppedID = current["id"] as! String
            let cancel = ["action": "cancel", "resultID": stoppedID]
            try await call("/items/WNG-2/codex", cancel, status: 409)
            try await call(first, ["action": "cancel", "resultID": "obsolete"], status: 409)
            try await call(first, cancel)
            let stopped = try await run.value
            let results = stopped["taskResults"] as! [Object]
            precondition(results.count == 1 && results[0]["id"] as? String == stoppedID)
            precondition((results[0]["log"] as! String).hasPrefix("Stopped."))
            try await call(first, cancel, status: 409)
        }

        try Data("hang".utf8).write(to: mode)
        try await session(recovering: false)
        try fm.removeItem(at: called)
        try Data("task".utf8).write(to: mode)
        try await session(recovering: true)
        print("Native project agent cancellation and recovery with fresh approval passed")
    }
}
