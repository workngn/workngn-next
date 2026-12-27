import Foundation

@main
struct OriginTests {
    @MainActor static func main() async throws {
        // Git → project → Git replaces the web view while its read can still be in flight.
        let firstView = NSObject(), nextView = NSObject()
        let firstID = ObjectIdentifier(firstView), nextID = ObjectIdentifier(nextView)
        let activity = HandoffActivity()
        var order = [String]()
        let first = activity.submit(firstID, action: "read") {
            await Task.yield()
            order.append("saved")
        }
        precondition(first != nil)
        precondition(activity.submit(firstID, action: "read") {} == nil)
        precondition(activity.submit(nextID, action: "share") {} == nil)
        let next = activity.submit(nextID, action: "read") {
            precondition(activity.submit(nextID, action: "accept") {} == nil)
            order.append("reopened")
        }
        await next?.value
        precondition(order == ["saved", "reopened"])
        let accept = activity.submit(nextID, action: "accept") {}
        precondition(accept != nil)
        precondition(activity.submit(firstID, action: "read") {} == nil)
        await accept?.value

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
        for path in ["/api/codex/check", "/api/workspace/projects/P-3/sprints", "/api/workspace/projects/P-3/views", "/api/workspace/channels/C-2/read", "/api/workspace/messages", "/api/workspace/agents/A-23",
                     "/api/workspace/items/WNG-1/progress", "/api/workspace/items/WNG-1/codex", "/api/workspace/items/WNG-2/checklist",
                     "/api/workspace/items/WNG-3/handoff", "/api/workspace/items/WNG-2/plan"] {
            change["path"] = path
            precondition(OwnerRequest(change) != nil)
        }
        for path in ["/api/codex/unlock", "/api/workspace", "/api/workspace/", "/api/workspace?changes",
                     "/api/workspace/projects/P-0/sprints", "/api/workspace/projects/P-3/sprints?x",
                     "/api/workspace/projects/P-0/views", "/api/workspace/projects/P-2/views?x",
                     "/api/workspace/channels/C-0/read", "/api/workspace/channels/C-1/read?x",
                     "/api/workspace/items/WNG-1/progress?x", "/api/workspace/items/WNG-1/plan/run", "/api/workspace/items/WNG-0/plan",
                     "/api/workspace/items/WNG-1/plan?x", "/api/workspace/items/WNG-1/codex?x", "/api/workspace/agents/A-01", "//example.invalid",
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
        precondition(valid(#"{"action":"preview","paths":["main.go","main_test.go"]}"#))
        precondition(!valid(#"{"action":"preview","paths":["main.go"]}"#))
        precondition(!valid(#"{"action":"preview","paths":["main.go","main.go"]}"#))
        precondition(!valid(#"{"action":"preview","paths":["main.go","../main.go"]}"#))
        precondition(!valid(#"{"action":"preview","path":"main.go","paths":["main.go","a.go"]}"#))
        precondition(!valid(#"{"action":"preview","paths":["a.go","b.go","c.go","d.go","e.go","f.go","g.go","h.go","i.go"]}"#))
        let sourceA = ["path": "web/main.js", "content": "sourceA\n"]
        let sourceB = ["path": "web/main.test.js", "content": "sourceB\n"]
        let selection = HandoffFiles(["files": [sourceB, sourceA]], preview: true)
        precondition(selection?.paths == ["web/main.test.js", "web/main.js"])
        precondition(selection?.contents?.contains("sourceA\n") == true && selection?.contents?.contains("sourceB\n") == true)
        precondition(HandoffFiles(["files": [sourceA, sourceB], "path": "other.go"], preview: true) == nil)
        precondition(HandoffFiles(["files": [sourceA, ["path": "app.js"]]], preview: true) == nil)
        precondition(HandoffFiles(["files": [sourceA, sourceB]], preview: false)?.contents == nil)
        precondition(!valid(#"{"action":"prepare","approval":"x","approved":1}"#))
        precondition(!valid(#"{"action":"read","path":"/api/state"}"#))
        precondition(!valid(#"{"action":"read"}"#, ticket: "WNG-1/../../codex/check"))
        precondition(!valid(#"{"action":"read"}"#, ticket: "WNG-1\n"))
        precondition(!valid(#"{"action":"run"}"#))
        let commit = String(repeating: "a", count: 40)
        let digest = String(repeating: "a", count: 64)
        let summary = "Project ticket WNG-2 · Git review WNG-1 accepted locally. No merge or push."
        let share = #"{"action":"share","approved":true,"commit":"\#(commit)","patchDigest":"\#(digest)","summary":"\#(summary)"}"#
        precondition(valid(share))
        precondition(!valid(share.replacingOccurrences(of: "true", with: "1")))
        precondition(!valid(share.replacingOccurrences(of: digest, with: "bad")))
        precondition(!valid(share.replacingOccurrences(of: summary, with: "")))
        precondition(!valid(share.replacingOccurrences(of: summary, with: "Unrelated private text")))
        precondition(!valid(share, ticket: "WNG-3"))
        func allowed(_ path: String, _ body: Any = NSNull(), id: String = "local") -> Bool {
            GitCodexRequest(["workspaceID": id, "path": path, "body": body]) != nil
        }
        precondition(allowed("/api/state", id: ""))
        precondition(!allowed("/api/state", "{}"))
        precondition(!allowed("/api/codex/check", "{}", id: ""))
        precondition(allowed("/api/codex/check", "{}"))
        precondition(allowed("/api/tickets/select", "{}"))
        precondition(allowed("/api/tickets/WNG-1/select", "{}"))
        precondition(!allowed("/api/tickets/WNG-1/select", #"{"path":"layout.css"}"#))
        precondition(allowed("/api/tickets/WNG-1/edit", #"{"path":"layout.css"}"#))
        precondition(!allowed("/api/tickets/WNG-1/edit", #"{"path":"../layout.css"}"#))
        precondition(!allowed("/api/tickets/WNG-1/edit", #"{"path":"layout.css","run":true}"#))
        precondition(!allowed("/api/tickets/WNG-1/edit", #"{"path":"layout.css","approved":true}"#))
        let switchRequest = GitCodexRequest(["workspaceID": "fixture", "path": "/api/tickets/WNG-1/edit",
                                              "body": #"{"paths":["layout.css","main.go"]}"#])!
        func switchReview(_ changes: [String: Any] = [:], status: String = "backlog", workspace: String = "fixture",
                          left: Int = 2, head: String = String(repeating: "a", count: 40)) -> LinkedSwitch? {
            var review: [String: Any] = ["ticketID": "WNG-1", "itemID": "WNG-9", "status": status,
                                          "stale": false, "handoff": false]
            review.merge(changes) { _, updated in updated }
            let ticket: [String: Any] = ["id": "WNG-1", "status": status, "provider": "demo",
                                          "title": "Layout", "description": "Test wrapping", "review": review]
            let account: [String: Any] = ["enabled": true, "unlocked": true, "ready": true, "requestLimit": 2, "remainingRequests": left]
            let data = try! JSONSerialization.data(withJSONObject: ["tickets": [ticket], "workspaceID": workspace,
                                                                     "project": ["head": head], "codex": account])
            return LinkedSwitch(switchRequest, state: ["status": 200, "body": String(decoding: data, as: UTF8.self)], limit: 2)
        }
        let switching = switchReview()!
        precondition(switching.ticket == "WNG-1" && switching.item == "WNG-9" && switching.base == commit)
        precondition(["layout.css\nmain.go", "Layout", "Test wrapping", "WNG-1", "WNG-9", commit].allSatisfy { switching.details.contains($0) })
        precondition(switchReview(["stale": true]) == nil && switchReview(["closed": true]) == nil)
        precondition(switchReview(["handoff": true]) == nil && switchReview(["edit": true]) == nil)
        precondition(switchReview(["ticketID": "WNG-4"]) == nil && switchReview(["itemID": "private"]) == nil)
        precondition(switchReview(status: "failed") == nil && switchReview(status: "running") == nil)
        precondition(switchReview(workspace: "another") == nil && switchReview(left: 0) == nil && switchReview(head: "bad") == nil)
        let linked = #"{"approved":true,"commit":"\#(commit)","patchDigest":"\#(digest)","summary":"\#(summary)"}"#
        precondition(allowed("/api/tickets/WNG-1/share", linked))
        precondition(!allowed("/api/tickets/WNG-2/share", linked))
        precondition(!allowed("/api/tickets/WNG-1/share", linked.replacingOccurrences(of: "true", with: "1")))
        precondition(!allowed("/api/tickets/WNG-1/share", linked.replacingOccurrences(of: summary, with: "private")))
        let abcDigest = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
        let shareRequest = GitCodexRequest(["workspaceID": "fixture", "path": "/api/tickets/WNG-1/share",
                                            "body": linked.replacingOccurrences(of: digest, with: abcDigest)])!
        func permittedReply(_ changes: [String: Any] = [:], patch: String = "abc", workspace: String = "fixture") -> Bool {
            var review: [String: Any] = ["ticketID": "WNG-1", "itemID": "WNG-2", "channelID": "C-1",
                "threadID": "M-1", "messageID": "M-2", "summary": summary, "status": "accepted",
                "stale": false, "handoff": false, "edit": true]
            review.merge(changes) { _, updated in updated }
            let ticket: [String: Any] = ["id": "WNG-1", "status": "accepted", "edit": true,
                "commit": commit, "patch": patch, "review": review]
            let data = try! JSONSerialization.data(withJSONObject: ["tickets": [ticket], "workspaceID": workspace])
            return shareRequest.acceptedDecision(["status": 200, "body": String(decoding: data, as: UTF8.self)]) != nil
        }
        precondition(permittedReply())
        precondition(!permittedReply(["stale": true]))
        precondition(!permittedReply(["replyID": "M-3"]))
        precondition(!permittedReply(["status": "review"]))
        precondition(!permittedReply(["handoff": true]))
        precondition(!permittedReply(["itemID": "WNG-3"]))
        precondition(!permittedReply(patch: "changed"))
        precondition(!permittedReply(workspace: "other"))
        precondition(allowed("/api/tickets", #"{"provider":"codex","title":"Task","description":"","path":"layout.css"}"#))
        for bad in ["/api/workspace", "/api/codex/unlock", "/api/tickets/WNG-01/preview",
                    "/api/tickets/WNG-1/preview?", "/api/tickets/WNG-1/handoff", "/api/tickets/WNG-1/preview\n"] {
            precondition(!allowed(bad, "{}"))
        }
        precondition(!allowed("/api/tickets/WNG-1/run", #"{"approval":"stub","approved":1}"#))
        precondition(!allowed("/api/tickets/WNG-1/run", #"{"approval":"stub","approved":true,"path":"other.css"}"#))
        precondition(allowed("/api/tickets/WNG-1/cancel", #"{"runID":"active"}"#))
        precondition(!allowed("/api/tickets/WNG-1/cancel", #"{"runID":""}"#))
        precondition(allowed("/api/tickets/WNG-1/preview", "{}"))
        let preview = GitCodexRequest(["workspaceID":"local", "path":"/api/tickets/WNG-1/preview", "body":"{}"])!
        var response: [String: Any] = [
            "ticketID":"WNG-1", "approval":"server-only", "account":"test-account", "plan":"test-plan",
            "model":"fixture", "version":"test-cli", "instructions":"Edit the selected file.", "base":"start",
            "source":["base":"start", "blob":"object", "path":"layout.css", "content":"a {}"],
            "prompt":#"{"TicketID":"WNG-1","Title":"Fix","Description":"","Path":"layout.css","Base":"start","Blob":"object","Content":"a {}"}"#,
            "expiresAt":"2100-01-01T10:00:00.123456789Z"
        ]
        precondition(allowed("/api/tickets", #"{"provider":"codex","title":"Task","description":"","paths":["a.css","b.js"]}"#))
        precondition(allowed("/api/tickets/WNG-1/edit", #"{"paths":["a.css","b.js"]}"#))
        for invalid in [#"{"paths":["a.css"]}"#, #"{"paths":["a.css","A.css"]}"#,
                        #"{"paths":["a.css","../b.js"]}"#, #"{"paths":["a.css","b.js"],"path":"a.css"}"#,
                        #"{"paths":["a.css","b.js","c.ts","d.css","e.go"]}"#] {
            precondition(!allowed("/api/tickets/WNG-1/edit", invalid))
        }
        var batch = response
        let rows = [["base":"start", "blob":"one", "path":"a.css", "content":"a {}"],
                    ["base":"start", "blob":"two", "path":"b.js", "content":"run()"]]
        batch["sources"] = rows
        batch["prompt"] = #"{"TicketID":"WNG-1","Title":"Fix","Description":"","Base":"start","Files":[{"Path":"a.css","Blob":"one","Content":"a {}"},{"Path":"b.js","Blob":"two","Content":"run()"}]}"#
        precondition(GitDisclosure(batch, for: preview) == nil)
        batch["source"] = nil
        let multi = GitDisclosure(batch, for: preview)!
        precondition(multi.details.contains("File  b.js") && multi.details.contains("Full input file\nrun()"))
        for mismatch in [Array(rows.reversed()), [rows[0]], [rows[0],rows[0]],
                         [rows[0], ["base":"start", "blob":"two", "path":"b.js", "content":"another()"]]] {
            batch["sources"] = mismatch
            precondition(GitDisclosure(batch, for: preview) == nil)
        }
        batch["sources"] = rows
        batch["base"] = "earlier"
        precondition(GitDisclosure(batch, for: preview) == nil)
        batch["prompt"] = #"{"TicketID":"WNG-1","Title":"Fix","Description":"","Base":"start","Files":[{"Path":"a.css","Blob":"one","Content":"a {}"},{"Path":"b.js","Blob":"two","Content":"run()"}],"RevisionOf":"WNG-2","Feedback":"Both files"}"#
        precondition(GitDisclosure(batch, for: preview)?.details.contains("Both files") == true)
        precondition(SessionLimit.parse("") == 0)
        precondition(SessionLimit.parse("1") == 1 && SessionLimit.parse("9999") == 9999)
        for invalid in ["0", "01", " 1", "10000", "-1", "+2", "1.5", "1e2", "2\n", "٢"] {
            precondition(SessionLimit.parse(invalid) == nil)
        }
        precondition(GitDisclosure(response, for: preview, limit: 2) == nil)
        response["requestLimit"] = 2
        for invalid in [0, -1, 3, true, 1.5, "2"] as [Any] {
            response["remainingRequests"] = invalid
            precondition(GitDisclosure(response, for: preview, limit: 2) == nil)
        }
        response["remainingRequests"] = 1
        let limited = GitDisclosure(response, for: preview, limit: 2)!
        precondition(limited.summary.contains("1 of 2 remaining"))
        precondition(GitDisclosure(response, for: preview, limit: 3) == nil)
        precondition(GitDisclosure(response, for: preview) == nil)
        response.removeValue(forKey: "requestLimit")
        response.removeValue(forKey: "remainingRequests")
        let disclosure = GitDisclosure(response, for: preview)!
        precondition(disclosure.reference != disclosure.approval)
        precondition(disclosure.details.contains("a {}") && disclosure.summary.contains("test-account"))
        func run(_ reference: String, ticket: String = "WNG-1", workspace: String = "local") -> GitCodexRequest {
            GitCodexRequest(["workspaceID":workspace, "path":"/api/tickets/" + ticket + "/run",
                             "body": #"{"approval":"\#(reference)","approved":true}"#])!
        }
        precondition(disclosure.matches(run(disclosure.reference)))
        precondition(!disclosure.matches(run(disclosure.approval)))
        precondition(!disclosure.matches(run(disclosure.reference, ticket:"WNG-2")))
        precondition(!disclosure.matches(run(disclosure.reference, workspace:"different")))
        response["source"] = ["base":"start", "blob":"object", "path":"layout.css", "content":"different"]
        precondition(GitDisclosure(response, for: preview) == nil)
        response["source"] = ["base":"proposal", "blob":"object", "path":"layout.css", "content":"a {}"]
        response["prompt"] = #"{"TicketID":"WNG-1","Title":"Fix","Description":"","Path":"layout.css","Base":"proposal","Blob":"object","Content":"a {}","RevisionOf":"WNG-3","Feedback":"Try this"}"#
        let revision = GitDisclosure(response, for: preview)!
        precondition(revision.details.contains("Try this") && revision.details.contains("proposal"))
        response["expiresAt"] = "2020-01-01T10:00:00Z"
        precondition(GitDisclosure(response, for: preview) == nil)
        print("Loopback, launch pipe and owner request tests passed")
    }
}
