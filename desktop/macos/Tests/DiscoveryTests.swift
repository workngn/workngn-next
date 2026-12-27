import Cocoa

@main struct DiscoveryTests {
    @MainActor static func main() throws {
        let fm = FileManager.default
        let folder = URL(fileURLWithPath: CommandLine.arguments[1], isDirectory: true)
        try fm.createDirectory(at: folder, withIntermediateDirectories: false)
        let paths = CodexExecutable.locations(home: folder, root: folder)
        precondition(!paths.isEmpty && paths.allSatisfy { $0.path.hasPrefix(folder.path + "/") })
        precondition(CodexExecutable.discover(paths).isEmpty)
        let one = paths[0], two = paths[1]
        let sentinel = folder.appendingPathComponent("unexpected-execution")
        for file in [one, two] {
            try fm.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
            try Data("#!/bin/sh\ntouch '\(sentinel.path)'\n".utf8).write(to: file)
            precondition(chmod(file.path, 0o600) == 0)
        }
        let broken = folder.appendingPathComponent("broken")
        try fm.createSymbolicLink(at: broken, withDestinationURL: folder.appendingPathComponent("absent"))
        precondition(chmod(two.path, 0o777) == 0)
        precondition(CodexExecutable.discover([folder, one, two, broken]).isEmpty)
        precondition(chmod(one.path, 0o700) == 0 && chmod(two.path, 0o755) == 0)
        let alias = folder.appendingPathComponent("alias")
        let link = folder.appendingPathComponent("link")
        try fm.createSymbolicLink(at: alias, withDestinationURL: one)
        try fm.linkItem(at: two, to: link)
        let found = CodexExecutable.discover([alias, one, two, link])
        precondition(found.map { $0.url.path } == [one.path, two.path])
        precondition(!fm.fileExists(atPath: sentinel.path))
        precondition(found[0].unchanged)
        try Data("replaced".utf8).write(to: one, options: .atomic)
        precondition(chmod(one.path, 0o700) == 0)
        precondition(!found[0].unchanged)
        print("Codex installation discovery checks passed")
    }
}
