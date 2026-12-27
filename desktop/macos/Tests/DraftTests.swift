import Foundation

@main
struct DraftTests {
    @MainActor
    static func main() async throws {
        let id = "WNG-2"
        let sha = String(repeating: "e", count: 40)
        let fields = ["workspaceID": "workspace", "ticketID": id, "commit": sha]
        let request = DraftRequest(fields)!
        for (key, value) in [("workspaceID", ""), ("ticketID", "WNG-2\n"), ("commit", "123"),
                             ("repository", "other/repo"), ("gh", "/tmp/tool"), ("action", "draft")] {
            var wrong = fields
            wrong[key] = value
            precondition(DraftRequest(wrong) == nil)
        }
        let origin = Origin("http://127.0.0.1:8888/")!
        precondition(request.matches(URL(string: "http://127.0.0.1:8888/#WNG-2"), origin))
        for url in ["http://127.0.0.1:8888/#WNG-3", "http://127.0.0.1:8888/workspace/#WNG-2", "http://127.0.0.1:8889/#WNG-2"] {
            precondition(!request.matches(URL(string: url), origin))
        }
        for bad in ["org/pr.git", "org/..", "org/repo\n", "-opt/repo", "https://github.com/org/repo"] {
            precondition(DraftDestination(bad, "main") == nil)
        }
        for bad in ["a/b..c", "main\n", "-push", ".git", "main:next", "a//b"] {
            precondition(DraftDestination("org/repo", bad) == nil)
        }
        let prefix = "/opt/homebrew"
        precondition(DraftFile.allowed("/opt/homebrew/Cellar/gh/2.70.0_1/bin/gh", prefix: prefix))
        for bad in ["/tmp/gh", "/usr/local/Cellar/gh/2.70.0/bin/gh", "/opt/homebrew/Cellar/gh/2.0.0/bin/gh.sh",
                    "/opt/homebrew/Cellar/gh/../../bin/gh", "/opt/homebrew/Cellar/gh/2.1.1/bin/gh\n"] {
            precondition(!DraftFile.allowed(bad, prefix: prefix))
        }

        let dir = URL(fileURLWithPath: CommandLine.arguments[1])
        let manager = FileManager.default
        try manager.createDirectory(at: dir, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let profile = DraftFile(dir, profile: true)!
        try manager.setAttributes([.posixPermissions: 0o750], ofItemAtPath: dir.path)
        precondition(DraftFile(dir, profile: true) == nil)
        let fake = dir.appendingPathComponent("fixture")
        try "#!/bin/sh\nexit 0\n".write(to: fake, atomically: false, encoding: .utf8)
        try manager.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fake.path)
        precondition(DraftFile(fake, profile: false) == nil)
        let dest = DraftDestination("org/repo", "release/one")!
        let repo = dir.appendingPathComponent("Checkout with spaces")
        let args = dest.arguments(home: dir, repo: repo, request: request, gh: fake, profile: profile.url)
        precondition(args.prefix(4) == ["preview", "-while-open", "-repo", repo.path])
        precondition(args[5].hasPrefix(dir.path + "/Library/Application Support/workngn-next/"))
        precondition(args.suffix(14) == ["-ticket", id, "-commit", sha, "-repository", "org/repo", "-base", "release/one",
                                        "-git", "/usr/bin/git", "-gh", fake.path, "-gh-config", dir.path])

        // Only synthetic output. No installation discovery, live profiles or network.
        let shell = URL(fileURLWithPath: "/bin/sh")
        let result = await DraftJob().run(shell, arguments: ["-c", "printf 'complete preview\\n'"])
        precondition(result == "complete preview\n")
        for command in ["echo partial; exit 1", "exec /usr/bin/head -c 4194305 /dev/zero", "exec /bin/sleep 30"] {
            let value = await DraftJob().run(shell, arguments: ["-c", command], timeout: 1)
            precondition(value == nil)
        }
        let stale = await DraftJob().run(shell, arguments: ["-c", "echo should-not-run"], current: { false })
        precondition(stale == nil)
        let job = DraftJob()
        let began = Date()
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 100_000_000)
            job.stop()
        }
        let pidFile = dir.appendingPathComponent("child")
        let stopped = await job.run(shell, arguments: ["-c", #"printf %s "$$" > "$1"; exec /bin/sleep 30"#,
                                                       "fake", pidFile.path], timeout: 6)
        precondition(stopped == nil && Date().timeIntervalSince(began) < 2)
        let pid = Int32(try String(contentsOf: pidFile, encoding: .utf8))!
        for _ in 0..<100 where kill(pid, 0) == 0 { try await Task.sleep(nanoseconds: 10_000_000) }
        precondition(kill(pid, 0) == -1 && errno == ESRCH)
        print("Read-only draft request, setup, output and cancellation checks passed")
    }
}
