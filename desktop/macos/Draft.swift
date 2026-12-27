import Foundation
import CryptoKit
import Security

struct DraftRequest {
    let workspaceID, ticketID, commit: String

    init?(_ value: Any) {
        guard let fields = value as? [String: String], fields.count == 3,
              let workspace = fields["workspaceID"], !workspace.isEmpty, workspace.utf8.count <= 128,
              let ticket = fields["ticketID"], ticket.range(of: #"\AWNG-[1-9][0-9]{0,18}\z"#, options: .regularExpression) != nil,
              let sha = fields["commit"], sha.range(of: #"\A[a-f0-9]{40}\z"#, options: .regularExpression) != nil else { return nil }
        workspaceID = workspace
        ticketID = ticket
        commit = sha
    }

    func matches(_ url: URL?, _ origin: Origin) -> Bool {
        url?.absoluteString == origin.url.absoluteString + "#" + ticketID
    }
}

struct DraftDestination {
    let repository, base: String

    init?(_ repository: String, _ base: String) {
        guard repository.range(of: #"\A[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}\z"#, options: .regularExpression) != nil,
              !repository.lowercased().hasSuffix(".git"), !repository.hasSuffix("/."), !repository.hasSuffix("/.."),
              base.range(of: #"\A[A-Za-z0-9_][A-Za-z0-9._/-]{0,199}\z"#, options: .regularExpression) != nil,
              !base.contains(".."), !base.contains("//"), !base.contains("/."), !base.hasSuffix("/"),
              !base.hasSuffix("."), !base.hasSuffix(".lock") else { return nil }
        self.repository = repository
        self.base = base
    }

    func arguments(home: URL, repo: URL, request: DraftRequest, gh: URL, profile: URL) -> [String] {
        let digest = SHA256.hash(data: Data(repo.path.utf8)).map { String(format: "%02x", $0) }.joined()
        let data = home.appendingPathComponent("Library/Application Support/workngn-next/" + digest)
        return ["preview", "-while-open", "-repo", repo.path, "-data", data.path,
                "-ticket", request.ticketID, "-commit", request.commit, "-repository", repository,
                "-base", base, "-git", "/usr/bin/git", "-gh", gh.path, "-gh-config", profile.path]
    }
}

// Resolve the package manager link once. Never search PATH, the checkout or a user-supplied folder.
struct DraftFile: Equatable {
    let url: URL
    private let device: dev_t
    private let inode: ino_t
    private let modified, nanos: Int

    static func allowed(_ path: String, prefix: String) -> Bool {
        ["/opt/homebrew", "/usr/local"].contains(prefix) && path.hasPrefix(prefix + "/Cellar/gh/") &&
        path.range(of: #"/Cellar/gh/2\.[0-9]+\.[0-9]+(_[0-9]+)?/bin/gh\z"#, options: .regularExpression)?.lowerBound == path.index(path.startIndex, offsetBy: prefix.count)
    }

    static func installed() -> DraftFile? {
        for prefix in ["/opt/homebrew", "/usr/local"] {
            guard let raw = realpath(prefix + "/bin/gh", nil) else { continue }
            defer { free(raw) }
            let path = String(cString: raw)
            if allowed(path, prefix: prefix), let binary = DraftFile(URL(fileURLWithPath: path), profile: false) {
                return binary
            }
        }
        return nil
    }

    init?(_ url: URL, profile: Bool) {
        var info = stat()
        guard url.isFileURL, url.path.rangeOfCharacter(from: .controlCharacters) == nil,
              let raw = realpath(url.path, nil) else { return nil }
        defer { free(raw) }
        guard String(cString: raw) == url.path, lstat(url.path, &info) == 0 else { return nil }
        if profile {
            guard info.st_mode & S_IFMT == S_IFDIR, info.st_uid == geteuid(), info.st_mode & 0o077 == 0 else { return nil }
        } else {
            var code: SecStaticCode?
            guard info.st_mode & S_IFMT == S_IFREG, info.st_mode & 0o022 == 0,
                  info.st_uid == 0 || info.st_uid == geteuid(), access(url.path, X_OK) == 0,
                  SecStaticCodeCreateWithPath(url as CFURL, [], &code) == errSecSuccess, let code,
                  SecStaticCodeCheckValidity(code, SecCSFlags(rawValue: kSecCSStrictValidate), nil) == errSecSuccess else { return nil }
        }
        self.url = url
        device = info.st_dev
        inode = info.st_ino
        modified = info.st_mtimespec.tv_sec
        nanos = info.st_mtimespec.tv_nsec
    }
}

@MainActor
final class DraftJob {
    private let process = Process()
    private var stopped = false

    func stop() {
        stopped = true
        guard process.isRunning else { return }
        process.terminate()
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) { [process] in
            if process.isRunning { kill(process.processIdentifier, SIGKILL) }
        }
    }

    func run(_ executable: URL, arguments: [String], timeout: TimeInterval = 130,
             current: () -> Bool = { true }) async -> String? {
        guard !stopped, current() else { return nil }
        let pipe = Pipe()
        process.executableURL = executable
        process.arguments = arguments
        process.environment = ["PATH": "/usr/bin:/bin"]
        process.currentDirectoryURL = Bundle.main.bundleURL
        process.standardInput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        process.standardOutput = pipe
        let fd = pipe.fileHandleForReading.fileDescriptor
        guard fcntl(fd, F_SETFL, O_NONBLOCK) == 0 else { return nil }
        do { try process.run() } catch { return nil }
        defer {
            try? pipe.fileHandleForReading.close()
            if process.isRunning { stop() }
        }
        // Nonblocking reads keep Stop responsive even if a descendant holds stdout.
        let until = ProcessInfo.processInfo.systemUptime + timeout
        var output = Data()
        var buffer = [UInt8](repeating: 0, count: 65536)
        while !stopped && !Task.isCancelled && current() && ProcessInfo.processInfo.systemUptime < until {
            let count = read(fd, &buffer, buffer.count)
            if count > 0 {
                guard output.count + count <= 4 * 1024 * 1024 else { return nil }
                output.append(contentsOf: buffer.prefix(count))
                await Task.yield()
            } else if count == 0 && !process.isRunning {
                guard process.terminationStatus == 0, !output.isEmpty else { return nil }
                return String(data: output, encoding: .utf8)
            } else {
                guard count == 0 || errno == EAGAIN || errno == EINTR else { return nil }
                try? await Task.sleep(nanoseconds: 20_000_000)
            }
        }
        return nil
    }
}

// A status request carries no commit, destination or approval. Only the
// bundled publisher resolves the accepted SHA and private saved result.
struct StatusRequest {
    let workspaceID, ticketID: String

    init?(_ value: Any) {
        guard let fields = value as? [String: String], fields.count == 3, fields["action"] == "status",
              let workspace = fields["workspaceID"], !workspace.isEmpty, workspace.utf8.count <= 128,
              let ticket = fields["ticketID"], ticket.range(of: #"\AWNG-[1-9][0-9]{0,18}\z"#, options: .regularExpression) != nil else { return nil }
        workspaceID = workspace
        ticketID = ticket
    }

    func matches(_ url: URL?, _ origin: Origin) -> Bool {
        url?.absoluteString == origin.url.absoluteString + "#" + ticketID
    }

    func arguments(home: URL, repo: URL) -> [String] {
        let digest = SHA256.hash(data: Data(repo.path.utf8)).map { String(format: "%02x", $0) }.joined()
        let data = home.appendingPathComponent("Library/Application Support/workngn-next/" + digest)
        return ["status", "-while-open", "-repo", repo.path, "-data", data.path, "-ticket", ticketID]
    }
}

struct SavedStatus: Decodable {
    struct Receipt: Decodable {
        struct Counts: Decodable {
            let known: Bool
            let passed, pending, failed, other: Int
        }
        let ticketID, commit, url, repository, base, head, state, updatedAt: String
        let mergeCommit: String?
        let checks: Counts
    }
    let receipt: Receipt
    let snapshot: String

    static func read(_ text: String, for request: StatusRequest) -> SavedStatus? {
        guard let saved = try? JSONDecoder().decode(Self.self, from: Data(text.utf8)) else { return nil }
        let r = saved.receipt
        let prefix = "https://github.com/\(r.repository)/pull/"
        let number = String(r.url.dropFirst(prefix.count))
        guard r.ticketID == request.ticketID, DraftDestination(r.repository, r.base) != nil,
              r.url.hasPrefix(prefix), let n = Int(number), n > 0, String(n) == number,
              r.head == "workngn/\(request.ticketID)-\(r.commit)",
              r.commit.range(of: #"\A[a-f0-9]{40}\z"#, options: .regularExpression) != nil,
              saved.snapshot.range(of: #"\A[a-f0-9]{64}\z"#, options: .regularExpression) != nil,
              ["draft", "open", "closed", "merged"].contains(r.state),
              (r.state == "merged") == (r.mergeCommit != nil),
              r.updatedAt.range(of: #"\A[0-9T:.+Z-]{20,40}\z"#, options: .regularExpression) != nil else { return nil }
        if let merge = r.mergeCommit, merge.range(of: #"\A[a-f0-9]{40}\z"#, options: .regularExpression) == nil { return nil }
        let counts = [r.checks.passed, r.checks.pending, r.checks.failed, r.checks.other]
        guard counts.allSatisfy({ (0...2000).contains($0) }),
              counts.reduce(0, +) <= (r.checks.known ? 2000 : 0) else { return nil }
        return saved
    }

    var summary: String {
        let c = receipt.checks
        let counts = c.known ? "\(c.passed) passed, \(c.pending) pending, \(c.failed) failed, \(c.other) other" : "Checks unavailable"
        let merge = receipt.mergeCommit.map { "\nMerge commit\n" + $0 } ?? ""
        return "\(receipt.url)\nBase branch  \(receipt.base)\n\nAccepted head\n\(receipt.commit)\n\(receipt.head)\n\nSaved \(receipt.updatedAt)\n\(receipt.state.capitalized)\n\(counts)\(merge)"
    }

    func arguments(_ request: StatusRequest, home: URL, repo: URL, gh: URL, profile: URL) -> [String] {
        ["refresh"] + request.arguments(home: home, repo: repo).dropFirst() +
            ["-commit", receipt.commit, "-repository", receipt.repository, "-base", receipt.base,
             "-git", "/usr/bin/git", "-gh", gh.path, "-gh-config", profile.path, "-snapshot", snapshot]
    }
}
