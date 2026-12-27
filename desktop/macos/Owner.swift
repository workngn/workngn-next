import Foundation
import Security

// JavaScript can select a workspace operation, never a URL, header or key.
struct OwnerRequest {
    let path: String
    let body: Data?
    let workspaceID: String

    init?(_ value: Any) {
        guard let fields = value as? [String: Any], fields.count == 3,
              let path = fields["path"] as? String,
              let id = fields["workspaceID"] as? String, id.utf8.count <= 128 else { return nil }
        if path == "/api/workspace", fields["body"] is NSNull {
            body = nil
        } else {
            let fixed = ["/api/codex/check", "/api/workspace/projects", "/api/workspace/channels",
                         "/api/workspace/messages", "/api/workspace/items", "/api/workspace/agents"]
            let record = #"\A/api/workspace/(agents/A-[1-9][0-9]*|items/WNG-[1-9][0-9]*(/(checklist|codex|handoff))?)\z"#
            guard !id.isEmpty, path.utf8.count < 100,
                  fixed.contains(path) || path.range(of: record, options: .regularExpression) != nil,
                  let text = fields["body"] as? String, text.utf8.count <= 256 * 1024,
                  let data = text.data(using: .utf8),
                  (try? JSONSerialization.jsonObject(with: data)) is [String: Any] else { return nil }
            body = data
        }
        self.path = path
        workspaceID = id
    }
}

private final class LocalOnly: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest,
                    completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}

@MainActor
final class Owner {
    private let process: Process
    private let session: URLSession
    private var key: String
    private var workspaceID: String?
    private enum Failure: Error { case unavailable }

    init(process: Process, input: FileHandle) throws {
        var bytes = [UInt8](repeating: 0, count: 32)
        guard SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes) == errSecSuccess,
              fcntl(input.fileDescriptor, F_SETNOSIGPIPE, 1) == 0 else { throw Failure.unavailable }
        key = bytes.map { String(format: "%02x", $0) }.joined()
        try input.write(contentsOf: Data((key + "\n").utf8))
        self.process = process
        let config = URLSessionConfiguration.ephemeral
        config.urlCache = nil
        config.urlCredentialStorage = nil
        config.httpCookieStorage = nil
        config.connectionProxyDictionary = [:]
        config.timeoutIntervalForResource = 135
        session = URLSession(configuration: config, delegate: LocalOnly(), delegateQueue: nil)
    }

    func invalidate() {
        key = ""
        session.invalidateAndCancel()
    }

    func perform(_ operation: OwnerRequest, at origin: Origin) async throws -> [String: Any] {
        guard !key.isEmpty, process.isRunning else { throw Failure.unavailable }
        let root = origin.url.absoluteString
        let probe = URL(string: root + "api/workspace?changes")!
        let (identity, status) = try await session.data(from: probe)
        guard !key.isEmpty, process.isRunning, status.url == probe,
              (status as? HTTPURLResponse)?.statusCode == 200,
              let fields = try JSONSerialization.jsonObject(with: identity) as? [String: Any],
              let id = fields["workspaceID"] as? String, !id.isEmpty,
              workspaceID == nil || workspaceID == id,
              operation.workspaceID.isEmpty || operation.workspaceID == id else { throw Failure.unavailable }
        workspaceID = id

        let url = URL(string: root + operation.path.dropFirst())!
        var request = URLRequest(url: url)
        request.timeoutInterval = 130
        if let body = operation.body {
            request.httpMethod = "POST"
            request.httpBody = body
            request.setValue(String(root.dropLast()), forHTTPHeaderField: "Origin")
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.setValue(id, forHTTPHeaderField: "X-Workspace-ID")
        }
        request.setValue(key, forHTTPHeaderField: "X-Workngn-Owner")
        let (data, response) = try await session.data(for: request)
        guard !key.isEmpty, process.isRunning, let http = response as? HTTPURLResponse,
              http.url == url, http.mimeType == "application/json",
              (200...299).contains(http.statusCode) || (400...599).contains(http.statusCode),
              let text = String(data: data, encoding: .utf8) else { throw Failure.unavailable }
        return ["status": http.statusCode, "body": text,
                "createdID": http.value(forHTTPHeaderField: "X-Created-ID") ?? ""]
    }
}
