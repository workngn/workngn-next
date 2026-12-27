import Foundation

@main
struct OriginTests {
    static func main() throws {
        let base = "http://127.0.0.1:4321/"
        let launch = Origin(base)!
        for value in ["http://127.0.0.1:0/", "http://127.0.0.1:65536/", "http://127.0.0.1:04321/",
                      "https://127.0.0.1:4321/", "http://localhost:4321/", "http://x@127.0.0.1:4321/",
                      "http://127.0.0.1:4321@other.invalid/", "http://127.0.0.1:4322/not-root",
                      "file:///tmp/index.html", base + "api/state", base + "?x", base + "\n", "busy", ""] {
            precondition(Origin(value) == nil)
            precondition(!launch.permits(URL(string: value)))
            precondition(launch.browserURL(for: URL(string: value)) == nil)
        }
        precondition(launch.permits(URL(string: base)))
        precondition(launch.permits(URL(string: base + "#item/WNG-1")))
        precondition(!launch.permits(URL(string: "http://127.0.0.1:4322/")))
        precondition(launch.browserURL(for: nil) == nil)
        precondition(launch.browserURL(for: URL(string: "http://127.0.0.1:4322/")) == nil)
        for suffix in ["", "#agents", "#connect=untrusted", "#//example.invalid/?query"] {
            precondition(launch.browserURL(for: URL(string: base + suffix))?.absoluteString == base)
        }
        for value in [base + "\n", "busy\n", String(repeating: "x", count: 65) + "\n", base] {
            let pipe = Pipe()
            try pipe.fileHandleForWriting.write(contentsOf: Data(value.utf8))
            try pipe.fileHandleForWriting.close()
            let line = launchLine(pipe.fileHandleForReading)
            precondition(line == (value.hasSuffix("\n") && value.count <= 65 ? String(value.dropLast()) : nil))
        }
        let read: [String: Any] = ["workspaceID": "", "path": "/api/workspace", "body": NSNull()]
        precondition(OwnerRequest(read) != nil)
        var change = ["workspaceID": "sample", "body": "{}"]
        for path in ["/api/codex/check", "/api/workspace/messages", "/api/workspace/agents/A-23",
                     "/api/workspace/items/WNG-1/codex", "/api/workspace/items/WNG-2/checklist",
                     "/api/workspace/items/WNG-3/handoff"] {
            change["path"] = path
            precondition(OwnerRequest(change) != nil)
        }
        for path in ["/api/codex/unlock", "/api/workspace", "/api/workspace/", "/api/workspace?changes",
                     "/api/workspace/items/WNG-1/codex?x", "/api/workspace/agents/A-01", "//example.invalid",
                     "/api/workspace/../codex/login", "/api/workspace/items/WNG-1\n", "file:///tmp/local"] {
            change["path"] = path
            precondition(OwnerRequest(change) == nil)
        }
        change["path"] = "/api/workspace/items"
        change["workspaceID"] = ""
        precondition(OwnerRequest(change) == nil)
        change["workspaceID"] = "sample"
        change["body"] = String(repeating: " ", count: 256 * 1024) + "{}"
        precondition(OwnerRequest(change) == nil)
        func valid(_ input: String, ticket: String = "WNG-1") -> Bool {
            HandoffRequest(["body": input, "workspaceID": "local", "ticketID": ticket]) != nil
        }
        precondition(valid(#"{"action":"select"}"#))
        precondition(valid(#"{"action":"preview","path":"web/index.js"}"#))
        precondition(!valid(#"{"action":"preview","path":"../web/index.js"}"#))
        precondition(!valid(#"{"action":"prepare","approval":"x","approved":1}"#))
        precondition(!valid(#"{"action":"read","path":"/api/state"}"#))
        precondition(!valid(#"{"action":"read"}"#, ticket: "WNG-1/../../codex/check"))
        precondition(!valid(#"{"action":"read"}"#, ticket: "WNG-1\n"))
        precondition(!valid(#"{"action":"run"}"#))
        print("Loopback, launch pipe and owner request tests passed")
    }
}
