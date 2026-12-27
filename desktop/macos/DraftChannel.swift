import Foundation
import CryptoKit

// This socket is inherited at launch. No request travels through WebKit or
// HTTP. Only the signed workspace can announce the owner protocol.
final class DraftChannel: @unchecked Sendable {
    private let handle: FileHandle

    static func pair() -> (DraftChannel, FileHandle)? {
        var sockets: [Int32] = [-1, -1]
        guard socketpair(AF_UNIX, SOCK_STREAM, 0, &sockets) == 0 else { return nil }
        for fd in sockets {
            var enabled: Int32 = 1
            guard fcntl(fd, F_SETFD, FD_CLOEXEC) == 0,
                  setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &enabled, socklen_t(MemoryLayout.size(ofValue: enabled))) == 0 else {
                sockets.forEach { close($0) }
                return nil
            }
        }
        // Bound both directions even if a helper wedges before responding.
        var timeout = timeval(tv_sec: 140, tv_usec: 0)
        for option in [SO_RCVTIMEO, SO_SNDTIMEO] {
            guard setsockopt(sockets[0], SOL_SOCKET, option, &timeout, socklen_t(MemoryLayout.size(ofValue: timeout))) == 0 else {
                sockets.forEach { close($0) }
                return nil
            }
        }
        return (DraftChannel(FileHandle(fileDescriptor: sockets[0], closeOnDealloc: true)),
                FileHandle(fileDescriptor: sockets[1], closeOnDealloc: true))
    }

    private init(_ handle: FileHandle) { self.handle = handle }

    func handshake() -> (String?, Bool) {
        let line = launchLine(handle)
        return (line, Origin(line ?? "") != nil && launchLine(handle) == "owner")
    }

    func stop() { shutdown(handle.fileDescriptor, SHUT_RDWR) }

    struct Reply: Decodable {
        let Eligible: Bool
        let Challenge, Disclosure, URL: String

        func matches(_ text: String) -> Bool {
            let prefix = "Read-only snapshot. Close the workspace and review again before publishing.\n"
            return !Challenge.isEmpty && URL.isEmpty && !Disclosure.isEmpty && text.utf8.elementsEqual((prefix + Disclosure).utf8)
        }

        func decision(_ approved: Bool) -> [String: Any] {
            let digest = SHA256.hash(data: Data(Disclosure.utf8)).map { String(format: "%02x", $0) }.joined()
            return ["Approved": approved, "Challenge": Challenge, "Digest": digest]
        }

        func address(_ repository: String) -> String? {
            let prefix = "https://github.com/" + repository + "/pull/"
            guard Challenge.isEmpty, Disclosure.isEmpty, URL.hasPrefix(prefix),
                  let number = UInt64(URL.dropFirst(prefix.count)), number > 0,
                  URL == prefix + String(number) else { return nil }
            return URL
        }
    }

    func exchange(_ fields: [String: Any]) async -> Reply? {
        guard var data = try? JSONSerialization.data(withJSONObject: fields), data.count < 32767 else { return nil }
        data.append(10)
        let request = data
        return await withCheckedContinuation { continuation in
            DispatchQueue.global().async { [self] in
                let reply = transact(request)
                if reply == nil { stop() }
                continuation.resume(returning: reply)
            }
        }
    }

    private func transact(_ request: Data) -> Reply? {
        do {
            try handle.write(contentsOf: request)
            var response = Data()
            while response.count <= 16 * 1024 * 1024 {
                var part = [UInt8](repeating: 0, count: 65536)
                let count = Darwin.read(handle.fileDescriptor, &part, part.count)
                if count < 0 && errno == EINTR { continue }
                guard count > 0 else { return nil }
                response.append(contentsOf: part.prefix(count))
                if part[count - 1] == 10 { return try JSONDecoder().decode(Reply.self, from: response) }
            }
        } catch {}
        return nil
    }
}
