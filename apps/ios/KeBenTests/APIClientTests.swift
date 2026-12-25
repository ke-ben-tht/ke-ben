import Foundation
import SwiftUI
import XCTest
@testable import KeBen

private final class MockURLProtocol: URLProtocol, @unchecked Sendable {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var handler: (@Sendable (URLRequest) throws -> (HTTPURLResponse, Data))?
    private let stateLock = NSLock()
    private var isStopped = false

    static func setHandler(_ newHandler: (@Sendable (URLRequest) throws -> (HTTPURLResponse, Data))?) {
        lock.lock()
        defer { lock.unlock() }
        handler = newHandler
    }

    override class func canInit(with request: URLRequest) -> Bool {
        true
    }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest {
        request
    }

    override func startLoading() {
        let activeHandler = Self.lock.withLock { Self.handler }

        guard let activeHandler else {
            client?.urlProtocol(self, didFailWithError: URLError(.unknown))
            return
        }

        let currentRequest = request
        DispatchQueue.global(qos: .userInitiated).async {
            do {
                let (response, data) = try activeHandler(currentRequest)
                if self.stateLock.withLock({ self.isStopped }) {
                    return
                }
                if (300..<400).contains(response.statusCode),
                   let location = response.value(forHTTPHeaderField: "Location"),
                   let redirectURL = URL(string: location, relativeTo: currentRequest.url)?.absoluteURL {
                    var redirectedRequest = currentRequest
                    redirectedRequest.url = redirectURL
                    self.client?.urlProtocol(self, wasRedirectedTo: redirectedRequest, redirectResponse: response)
                    if self.stateLock.withLock({ self.isStopped }) {
                        return
                    }
                }
                self.client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
                self.client?.urlProtocol(self, didLoad: data)
                self.client?.urlProtocolDidFinishLoading(self)
            } catch {
                if !self.stateLock.withLock({ self.isStopped }) {
                    self.client?.urlProtocol(self, didFailWithError: error)
                }
            }
        }
    }

    override func stopLoading() {
        stateLock.withLock { isStopped = true }
    }
}

final class APIClientTests: XCTestCase {
    private var client: APIClient!

    override func setUp() {
        super.setUp()
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [MockURLProtocol.self]
        client = APIClient(configuration: config)
    }

    override func tearDown() {
        MockURLProtocol.setHandler(nil)
        client = nil
        super.tearDown()
    }

    func testAPIErrLocalizedDescriptions() {
        let turnUsedMessage = APIErr.server(409, "chat turn ID already used").errorDescription ?? ""
        XCTAssertTrue(turnUsedMessage.contains("Gửi lại"))

        let interruptedMessage = APIErr.server(409, "chat session interrupted").errorDescription ?? ""
        XCTAssertTrue(interruptedMessage.contains("phiên mới"))

        let disabledMessage = APIErr.server(403, "account disabled").errorDescription ?? ""
        XCTAssertTrue(disabledMessage.contains("tạm khóa"))

        let transitionMessage = APIErr.server(400, "invalid case status transition").errorDescription ?? ""
        XCTAssertTrue(transitionMessage.contains("đã đóng"))

        let aiBusyMessage = APIErr.server(503, "ai companion unavailable").errorDescription ?? ""
        XCTAssertTrue(aiBusyMessage.contains("Trợ lý"))

        let genericBusyMessage = APIErr.server(503, "service temporarily unavailable").errorDescription ?? ""
        XCTAssertFalse(genericBusyMessage.contains("Trợ lý"))
        XCTAssertTrue(genericBusyMessage.contains("Hệ thống"))

        let passcodeLockedMessage = APIErr.rateLimited("rate limited: passcode temporarily locked", retryAfter: 600).errorDescription ?? ""
        XCTAssertTrue(passcodeLockedMessage.contains("10 phút"))
        XCTAssertEqual(
            APIErr.rateLimited("rate limited: passcode temporarily locked", retryAfter: 45).errorDescription,
            "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau 45 giây."
        )
        XCTAssertEqual(
            APIErr.rateLimited("rate limited: passcode temporarily locked", retryAfter: 900).errorDescription,
            "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau 15 phút."
        )
        XCTAssertEqual(
            APIErr.rateLimited("rate limited: passcode temporarily locked", retryAfter: 3600).errorDescription,
            "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau 1 giờ."
        )
        XCTAssertEqual(
            APIErr.rateLimited("rate limited: passcode temporarily locked", retryAfter: nil).errorDescription,
            "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau ít phút."
        )
        XCTAssertEqual(
            APIErr.rateLimited("rate limited: passcode temporarily locked", retryAfter: 0).errorDescription,
            "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau ít phút."
        )

        let fastChatMessage = APIErr.rateLimited("sending too fast", retryAfter: 5).errorDescription ?? ""
        XCTAssertTrue(fastChatMessage.contains("nhắn hơi nhanh"))

        let genericRateLimitMessage = APIErr.rateLimited("too many requests", retryAfter: 8).errorDescription ?? ""
        XCTAssertFalse(genericRateLimitMessage.contains("nhắn hơi nhanh"))
        XCTAssertTrue(genericRateLimitMessage.contains("thao tác quá nhanh"))

        let maxLengthMessage = APIErr.server(400, "invalid input: message must be at most 2000 characters").errorDescription ?? ""
        XCTAssertEqual(maxLengthMessage, "Tin nhắn tối đa 2.000 ký tự.")
    }

    func testCaseDetailDecodesSensitiveUnder18AndAuthHeader() async throws {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer secret-token")
            XCTAssertEqual(req.url?.path, "/api/cases/case_1")

            let payload = """
            {
              "case": {
                "id": "case_1",
                "case_code": "KB-1001",
                "school_id": "sch_1",
                "reporter_anon_code": "HS-01",
                "is_witness": false,
                "category": "sensitive_media",
                "imminent_danger": true,
                "repeated": false,
                "sleep_or_school_fear": false,
                "lane": "red",
                "status": "pending_verification",
                "escalated_to_school": false,
                "flagged_unreliable": false,
                "created_at": "2026-12-04T09:00:00+07:00",
                "updated_at": "2026-12-04T09:00:00+07:00"
              },
              "messages": [],
              "attachments": [
                {
                  "id": "att_1",
                  "case_id": "case_1",
                  "sha256_hash": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
                  "mime_type": "image/jpeg",
                  "metadata_note": "[Cảnh báo]",
                  "sensitive_under_18": true,
                  "created_at": "2026-12-04T09:00:00+07:00"
                }
              ]
            }
            """.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        let detail = try await client.caseDetail(id: "case_1", for: session)
        XCTAssertEqual(detail.caseItem.status, .pendingVerification)
        XCTAssertEqual(detail.caseItem.status.label, "Chờ xác minh")
        XCTAssertEqual(detail.attachments.count, 1)
        XCTAssertTrue(detail.attachments[0].isSensitiveUnder18)
    }

    func testServer409ErrorMappingFromMockResponse() async {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            let body = #"{"error":"chat session interrupted"}"#.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 409, httpVersion: nil, headerFields: nil)!
            return (response, body)
        }

        do {
            _ = try await client.aiTurn(AITurnRequest(session_id: "s1", turn_id: "t1", message: "hi"), for: session)
            XCTFail("Expected APIErr.server")
        } catch let error as APIErr {
            XCTAssertEqual(error, .server(409, "chat session interrupted"))
        } catch {
            XCTFail("Unexpected error type: \(error)")
        }
    }

    func testCloseCaseSendsNoteAndDecodesClosedCase() async throws {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.httpMethod, "POST")
            XCTAssertEqual(req.url?.path, "/api/cases/case_close_1/close")
            XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer secret-token")

            let bodyData = Self.readRequestBody(from: req)
            let decodedBody = try JSONDecoder().decode([String: String].self, from: XCTUnwrap(bodyData))
            XCTAssertEqual(decodedBody["note"], "Mọi việc đã ổn hơn")

            let payload = """
            {
              "id": "case_close_1",
              "case_code": "KB-2048",
              "school_id": "sch_1",
              "reporter_anon_code": "HS-01",
              "is_witness": false,
              "category": "cyberbullying",
              "imminent_danger": false,
              "repeated": false,
              "sleep_or_school_fear": false,
              "lane": "yellow",
              "status": "closed",
              "escalated_to_school": false,
              "flagged_unreliable": false,
              "created_at": "2026-12-04T09:00:00+07:00",
              "updated_at": "2026-12-06T10:30:00+07:00"
            }
            """.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        let closed = try await client.closeCase(id: "case_close_1", note: "Mọi việc đã ổn hơn", for: session)
        XCTAssertEqual(closed.id, "case_close_1")
        XCTAssertEqual(closed.status, .closed)
        XCTAssertEqual(closed.status.label, "Đã đóng")
    }

    func testCloseCaseMapsInvalidTransitionError() async {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            let body = #"{"error":"invalid case status transition"}"#.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 400, httpVersion: nil, headerFields: nil)!
            return (response, body)
        }

        do {
            _ = try await client.closeCase(id: "case_closed", note: "", for: session)
            XCTFail("Expected APIErr.server")
        } catch let error as APIErr {
            XCTAssertEqual(error, .server(400, "invalid case status transition"))
            XCTAssertTrue((error.errorDescription ?? "").contains("đã đóng"))
        } catch {
            XCTFail("Unexpected error type: \(error)")
        }
    }

    func testDeleteCaseSendsConfirmCodeAndMapsErrors() async throws {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.httpMethod, "DELETE")
            XCTAssertEqual(req.url?.path, "/api/cases/case_del_1")
            XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer secret-token")
            XCTAssertEqual(req.value(forHTTPHeaderField: "Content-Type"), "application/json")

            let components = URLComponents(url: try XCTUnwrap(req.url), resolvingAgainstBaseURL: false)
            XCTAssertNil(components?.queryItems)
            let bodyData = try XCTUnwrap(Self.readRequestBody(from: req))
            let decodedBody = try JSONDecoder().decode([String: String].self, from: bodyData)
            XCTAssertEqual(decodedBody["confirm_case_code"], "KB-2048")

            let payload = #"{"status":"deleted","case_id":"case_del_1","case_code":"KB-2048"}"#.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        try await client.deleteCase(id: "case_del_1", confirmCaseCode: " KB-2048 ", for: session)

        MockURLProtocol.setHandler { req in
            let body = #"{"error":"invalid case status transition: only closed cases can be deleted"}"#.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 400, httpVersion: nil, headerFields: nil)!
            return (response, body)
        }

        do {
            try await client.deleteCase(id: "case_open_1", confirmCaseCode: "KB-2048", for: session)
            XCTFail("Expected APIErr.server")
        } catch let error as APIErr {
            XCTAssertEqual(error.errorDescription, "Chỉ có thể xóa hồ sơ đã đóng.")
        }

        MockURLProtocol.setHandler { req in
            let body = #"{"error":"invalid input: confirm_case_code does not match"}"#.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 400, httpVersion: nil, headerFields: nil)!
            return (response, body)
        }

        do {
            try await client.deleteCase(id: "case_del_1", confirmCaseCode: "KB-WRONG", for: session)
            XCTFail("Expected APIErr.server")
        } catch let error as APIErr {
            XCTAssertEqual(error.errorDescription, "Mã hồ sơ xác nhận không khớp.")
        }
    }

    func testRejectsNonLoopbackHTTPHost() async {
        let insecureSession = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://kebenba.example.com"
        )

        MockURLProtocol.setHandler { _ in
            XCTFail("Should never send Bearer token over cleartext non-loopback HTTP")
            throw URLError(.cancelled)
        }

        do {
            _ = try await client.profile(for: insecureSession)
            XCTFail("Expected APIErr.badURL")
        } catch let error as APIErr {
            XCTAssertEqual(error, .badURL)
        } catch {
            XCTFail("Unexpected error: \(error)")
        }
    }

    func testDoesNotFollowHTTPRedirects() async {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "https://kebenba.example.com"
        )

        let lock = NSLock()
        nonisolated(unsafe) var requestCount = 0

        MockURLProtocol.setHandler { req in
            let currentCount = lock.withLock {
                requestCount += 1
                return requestCount
            }
            XCTAssertEqual(currentCount, 1, "Redirect target must not be requested")
            let response = HTTPURLResponse(
                url: req.url!,
                statusCode: 302,
                httpVersion: nil,
                headerFields: ["Location": "https://attacker.example.com/steal"]
            )!
            return (response, Data())
        }

        do {
            _ = try await client.profile(for: session)
            XCTFail("Expected 302 server error without following redirect")
        } catch let error as APIErr {
            XCTAssertEqual(error, .server(302, ""))
        } catch {
            XCTFail("Unexpected error: \(error)")
        }

        let finalCount = lock.withLock { requestCount }
        XCTAssertEqual(finalCount, 1)
    }

    func testRejectsUnsafePathIDs() async {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "https://kebenba.example.com"
        )

        MockURLProtocol.setHandler { _ in
            XCTFail("Unsafe path ID must fail before sending a network request")
            throw URLError(.cancelled)
        }

        for unsafeID in [".", " . ", "../other", "case?admin=1", "case#frag", "case%2f1", "case\n1"] {
            do {
                _ = try await client.caseDetail(id: unsafeID, for: session)
                XCTFail("Expected APIErr.badURL for \(unsafeID)")
            } catch let error as APIErr {
                XCTAssertEqual(error, .badURL)
            } catch {
                XCTFail("Unexpected error for \(unsafeID): \(error)")
            }
        }
    }

    func testUserProfileAndAuthSessionFriendCodeDecodingAndBackwardCompatibility() throws {
        let profileData = """
        {
          "id": "usr_42",
          "username": "minh",
          "name": "Minh An",
          "role": "student",
          "school_id": "sch_1",
          "school_name": "THPT Nguyễn Du",
          "anon_code": "HS-9999",
          "friend_code": "FR-7K8M2P",
          "has_passcode": true
        }
        """.data(using: .utf8)!
        let profile = try JSONDecoder().decode(UserProfile.self, from: profileData)
        XCTAssertEqual(profile.friend_code, "FR-7K8M2P")
        XCTAssertEqual(profile.anon_code, "HS-9999")
        XCTAssertEqual(profile.school_name, "THPT Nguyễn Du")

        let legacySessionData = """
        {
          "userID": "usr_42",
          "username": "minh",
          "name": "Minh An",
          "role": "student",
          "anonCode": "HS-9999",
          "hasPasscode": true,
          "token": "tok_123",
          "serverHost": "http://localhost:8080"
        }
        """.data(using: .utf8)!
        let legacySession = try JSONDecoder().decode(AuthSession.self, from: legacySessionData)
        XCTAssertNil(legacySession.friendCode)
        XCTAssertNil(legacySession.schoolName)
        XCTAssertEqual(legacySession.anonCode, "HS-9999")

        let updatedSession = AuthSession(
            userID: "usr_42",
            username: "minh",
            name: "Minh An",
            schoolID: "sch_1",
            schoolName: "THPT Nguyễn Du",
            anonCode: "HS-9999",
            friendCode: "FR-7K8M2P",
            hasPasscode: true,
            token: "tok_123",
            serverHost: "http://localhost:8080"
        )
        let encoded = try JSONEncoder().encode(updatedSession)
        let decoded = try JSONDecoder().decode(AuthSession.self, from: encoded)
        XCTAssertEqual(decoded.friendCode, "FR-7K8M2P")
        XCTAssertEqual(decoded.schoolName, "THPT Nguyễn Du")
        XCTAssertEqual(decoded, updatedSession)
    }

    func testFriendCodeParserEncodeAndParse() {
        XCTAssertEqual(FriendCodeParser.encodeQRPayload("  fr-7k8m2p \n"), "keben://friend/FR-7K8M2P")
        XCTAssertEqual(FriendCodeParser.parse("keben://friend/fr-7k8m2p"), "FR-7K8M2P")
        XCTAssertEqual(FriendCodeParser.parse("KEBEN://FRIEND/FR-7K8M2P/"), "FR-7K8M2P")
        XCTAssertEqual(FriendCodeParser.parse("  fr-9a2b3c\n"), "FR-9A2B3C")
        XCTAssertEqual(FriendCodeParser.parse("keben://friend/  ab_12/ "), "AB_12")
        XCTAssertNil(FriendCodeParser.parse(""))
        XCTAssertNil(FriendCodeParser.parse("   "))
        XCTAssertNil(FriendCodeParser.parse("A"))
        XCTAssertNil(FriendCodeParser.parse("-AB12"))
        XCTAssertNil(FriendCodeParser.parse("_AB12"))
        XCTAssertNil(FriendCodeParser.parse(String(repeating: "A", count: 33)))
        XCTAssertNil(FriendCodeParser.parse("keben://friend/"))
        XCTAssertNil(FriendCodeParser.parse("https://example.com/friend/FR-7K8M2P"))

        XCTAssertEqual(FriendCodeParser.parseQRPayload("keben://friend/fr-7k8m2p"), "FR-7K8M2P")
        XCTAssertEqual(FriendCodeParser.parseQRPayload("KEBEN://FRIEND/custom_01/"), "CUSTOM_01")
        XCTAssertEqual(FriendCodeParser.parseQRPayload("  fr-ab12 "), "FR-AB12")
        XCTAssertNil(FriendCodeParser.parseQRPayload("FR-AB1"))
        XCTAssertNil(FriendCodeParser.parseQRPayload("FR-AB_12"))
        XCTAssertNil(FriendCodeParser.parseQRPayload("CUSTOM01"))
        XCTAssertNil(FriendCodeParser.parseQRPayload("https://example.com/friend/FR-7K8M2P"))
    }

    func testLookupFriendQueryEncodingAndFriendErrorMapping() async throws {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            friendCode: "FR-111111",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.httpMethod, "GET")
            XCTAssertEqual(req.url?.path, "/api/friends/lookup")
            let components = URLComponents(url: try XCTUnwrap(req.url), resolvingAgainstBaseURL: false)
            XCTAssertEqual(components?.queryItems?.first(where: { $0.name == "code" })?.value, "FR-AB12")
            XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer secret-token")

            let payload = """
            {
              "friend_code": "FR-AB12",
              "display_name": "Lan Anh",
              "relation": "none",
              "friendship_id": null
            }
            """.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        let lookup = try await client.lookupFriend(code: "FR-AB12", for: session)
        XCTAssertEqual(lookup.friend_code, "FR-AB12")
        XCTAssertEqual(lookup.display_name, "Lan Anh")
        XCTAssertEqual(lookup.relation, "none")
        XCTAssertNil(lookup.friendship_id)

        XCTAssertTrue((APIErr.server(400, "cannot add yourself").errorDescription ?? "").contains("chính mình"))
        XCTAssertTrue((APIErr.server(409, "already friends").errorDescription ?? "").contains("bạn bè"))
        XCTAssertTrue((APIErr.server(409, "friend request already pending").errorDescription ?? "").contains("chờ phản hồi"))
        XCTAssertTrue((APIErr.server(400, "cannot accept own friend request").errorDescription ?? "").contains("chấp nhận"))
        XCTAssertTrue((APIErr.server(404, "friend not found").errorDescription ?? "").contains("mã kết bạn"))
        XCTAssertTrue((APIErr.server(409, "friendship already accepted").errorDescription ?? "").contains("bạn bè"))
        XCTAssertTrue((APIErr.server(403, "friendship is not accepted").errorDescription ?? "").contains("chưa phải bạn bè"))
        XCTAssertTrue((APIErr.server(400, "maximum friendships limit reached").errorDescription ?? "").contains("giới hạn"))
        XCTAssertTrue((APIErr.server(400, "message body contains invalid characters").errorDescription ?? "").contains("ký tự không hợp lệ"))
        XCTAssertTrue((APIErr.server(400, "ai_nickname contains invalid characters").errorDescription ?? "").contains("ký tự không hợp lệ"))
        XCTAssertTrue((APIErr.server(400, "name contains invalid characters").errorDescription ?? "").contains("ký tự không hợp lệ"))
        XCTAssertEqual(APIErr.server(400, "message body must be 1 to 2000 characters").errorDescription, "Tin nhắn tối đa 2.000 ký tự.")
        XCTAssertTrue((APIErr.server(400, "body is required").errorDescription ?? "").contains("nhập nội dung"))
        XCTAssertTrue((APIErr.server(400, "invalid json body").errorDescription ?? "").contains("định dạng"))
        XCTAssertTrue((APIErr.server(400, "unsupported mime_type").errorDescription ?? "").contains("Định dạng tệp"))
        XCTAssertEqual(
            APIErr.server(400, "validation error: unsupported attachment content type").errorDescription,
            "Định dạng tệp không được hỗ trợ."
        )
        XCTAssertEqual(
            APIErr.server(400, "validation error: unrecognized attachment content type").errorDescription,
            "Định dạng tệp không được hỗ trợ."
        )
        XCTAssertEqual(
            APIErr.server(400, "validation error: password too long").errorDescription,
            "Mật khẩu cần từ 6 ký tự đến tối đa 72 byte UTF-8."
        )
        XCTAssertEqual(
            APIErr.server(400, "validation error: reply target unavailable").errorDescription,
            "Tin nhắn gốc không còn để trả lời. Bạn có thể sửa và gửi lại."
        )
    }

    func testProfanityBlockedMappingFromCodeStatusAndMessage() async {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )
        let expectedDescription = "Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi."

        MockURLProtocol.setHandler { req in
            let body = #"{"error":"blocked","code":"profanity_blocked"}"#.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 400, httpVersion: nil, headerFields: nil)!
            return (response, body)
        }
        do {
            _ = try await client.sendFriendMessage(friendshipID: "frd_1", body: "test", for: session)
            XCTFail("Expected APIErr.profanityBlocked")
        } catch let error as APIErr {
            XCTAssertEqual(error, .profanityBlocked("blocked"))
            XCTAssertEqual(error.errorDescription, expectedDescription)
        } catch {
            XCTFail("Unexpected error: \(error)")
        }

        MockURLProtocol.setHandler { req in
            let body = #"{"error":"rejected"}"#.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 422, httpVersion: nil, headerFields: nil)!
            return (response, body)
        }
        do {
            _ = try await client.sendFriendMessage(friendshipID: "frd_1", body: "test", for: session)
            XCTFail("Expected APIErr.server for non-profanity 422")
        } catch let error as APIErr {
            XCTAssertEqual(error, .server(422, "rejected"))
        } catch {
            XCTFail("Unexpected error: \(error)")
        }

        MockURLProtocol.setHandler { req in
            let body = #"{"error":"message contains profanity"}"#.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 400, httpVersion: nil, headerFields: nil)!
            return (response, body)
        }
        do {
            _ = try await client.sendFriendMessage(friendshipID: "frd_1", body: "test", for: session)
            XCTFail("Expected APIErr.profanityBlocked for profanity message")
        } catch let error as APIErr {
            XCTAssertEqual(error, .profanityBlocked("message contains profanity"))
        } catch {
            XCTFail("Unexpected error: \(error)")
        }
    }

    func testFriendListETag304ReturnsCachedPayloadAndResetsOnTokenChange() async throws {
        let sessionOne = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "token-one",
            serverHost: "http://localhost:8080"
        )
        let sessionTwo = AuthSession(
            userID: "usr_2",
            username: "hs02",
            name: "HS 02",
            token: "token-two",
            serverHost: "http://localhost:8080"
        )

        let lock = NSLock()
        nonisolated(unsafe) var callCount = 0

        MockURLProtocol.setHandler { req in
            let count = lock.withLock {
                callCount += 1
                return callCount
            }
            if count == 1 {
                XCTAssertNil(req.value(forHTTPHeaderField: "If-None-Match"))
                let payload = """
                {
                  "friends": [
                    {
                      "friendship_id": "frd_1",
                      "friend_code": "FR-1111",
                      "display_name": "Lan Anh",
                      "status": "accepted",
                      "direction": null,
                      "last_message_body": "Chào cậu",
                      "last_message_at": "2026-12-08T01:00:00Z",
                      "created_at": "2026-12-08T00:00:00Z",
                      "updated_at": "2026-12-08T01:00:00Z"
                    }
                  ]
                }
                """.data(using: .utf8)!
                let response = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: nil,
                    headerFields: ["ETag": "\"friends-v1\""]
                )!
                return (response, payload)
            }
            if count == 2 {
                XCTAssertEqual(req.value(forHTTPHeaderField: "If-None-Match"), "\"friends-v1\"")
                let response = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 304,
                    httpVersion: nil,
                    headerFields: ["ETag": "\"friends-v1\""]
                )!
                return (response, Data())
            }
            XCTAssertNil(req.value(forHTTPHeaderField: "If-None-Match"))
            let payload = #"{"friends":[]}"#.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        let first = try await client.listFriends(for: sessionOne)
        XCTAssertEqual(first.count, 1)
        XCTAssertEqual(first[0].friendship_id, "frd_1")

        let second = try await client.listFriends(for: sessionOne)
        XCTAssertEqual(second, first)

        let third = try await client.listFriends(for: sessionTwo)
        XCTAssertTrue(third.isEmpty)
    }

    func testFriendMessagesReactionsTypingAndOptimisticToggle() async throws {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.httpMethod, "GET")
            XCTAssertEqual(req.url?.path, "/api/friends/frd_1/messages")
            let components = URLComponents(url: try XCTUnwrap(req.url), resolvingAgainstBaseURL: false)
            XCTAssertEqual(components?.queryItems?.first(where: { $0.name == "limit" })?.value, "50")
            XCTAssertEqual(components?.queryItems?.first(where: { $0.name == "after_id" })?.value, "m_1")
            XCTAssertEqual(components?.queryItems?.first(where: { $0.name == "before_id" })?.value, "m_9")

            let payload = """
            {
              "friendship": {
                "friendship_id": "frd_1",
                "friend_code": "FR-1111",
                "display_name": "Lan Anh",
                "status": "accepted",
                "created_at": "2026-12-08T00:00:00Z",
                "updated_at": "2026-12-08T01:00:00Z"
              },
              "messages": [
                {
                  "id": "m_2",
                  "friendship_id": "frd_1",
                  "is_mine": false,
                  "sender_name": "Lan Anh",
                  "body": "Không có reactions",
                  "created_at": "2026-12-08T01:00:00Z"
                },
                {
                  "id": "m_3",
                  "friendship_id": "frd_1",
                  "is_mine": true,
                  "sender_name": "HS 01",
                  "body": "Có reactions",
                  "created_at": "2026-12-08T01:01:00Z",
                  "reactions": [
                    {"emoji": "❤️", "count": 2, "reacted_by_me": true}
                  ]
                }
              ],
              "has_more": true
            }
            """.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        let listed = try await client.listFriendMessages(
            friendshipID: "frd_1",
            limit: 50,
            afterID: "m_1",
            beforeID: "m_9",
            for: session
        )
        XCTAssertEqual(listed.has_more, true)
        XCTAssertEqual(listed.messages.count, 2)
        XCTAssertTrue(listed.messages[0].reactions.isEmpty)
        XCTAssertEqual(
            listed.messages[1].reactions,
            [FriendMessageReaction(emoji: "❤️", count: 2, reacted_by_me: true)]
        )

        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.httpMethod, "PUT")
            XCTAssertEqual(req.url?.path, "/api/friends/frd_1/messages/m_3/reaction")
            let bodyData = try XCTUnwrap(Self.readRequestBody(from: req))
            let decoded = try JSONDecoder().decode([String: String].self, from: bodyData)
            XCTAssertEqual(decoded["emoji"], "👍")
            let payload = """
            {
              "friendship_id": "frd_1",
              "message_id": "m_3",
              "my_reaction": "👍",
              "reactions": [
                {"emoji": "👍", "count": 1, "reacted_by_me": true},
                {"emoji": "❤️", "count": 1, "reacted_by_me": false}
              ]
            }
            """.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        let reacted = try await client.toggleFriendMessageReaction(
            friendshipID: "frd_1",
            messageID: "m_3",
            emoji: "👍",
            for: session
        )
        XCTAssertEqual(reacted.my_reaction, "👍")
        XCTAssertEqual(reacted.reactions.count, 2)

        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.httpMethod, "POST")
            XCTAssertEqual(req.url?.path, "/api/friends/frd_1/typing")
            let bodyData = try XCTUnwrap(Self.readRequestBody(from: req))
            let decoded = try JSONDecoder().decode([String: Bool].self, from: bodyData)
            XCTAssertEqual(decoded["is_typing"], true)
            let response = HTTPURLResponse(url: req.url!, statusCode: 204, httpVersion: nil, headerFields: nil)!
            return (response, Data())
        }

        try await client.sendFriendTyping(friendshipID: "frd_1", isTyping: true, for: session)

        let peerHeart = [FriendMessageReaction(emoji: "❤️", count: 1, reacted_by_me: false)]
        let added = FriendReactionPalette.applyingOptimisticToggle(emoji: "👍", to: peerHeart)
        XCTAssertEqual(added.map(\.emoji), ["👍", "❤️"])
        let switched = FriendReactionPalette.applyingOptimisticToggle(emoji: "❤️", to: added)
        XCTAssertEqual(switched, [FriendMessageReaction(emoji: "❤️", count: 2, reacted_by_me: true)])
        let removed = FriendReactionPalette.applyingOptimisticToggle(emoji: "❤️", to: switched)
        XCTAssertEqual(removed, [FriendMessageReaction(emoji: "❤️", count: 1, reacted_by_me: false)])

        let orderedByCount = FriendReactionPalette.ordered([
            FriendMessageReaction(emoji: "👍", count: 1, reacted_by_me: false),
            FriendMessageReaction(emoji: "🙏", count: 3, reacted_by_me: true),
            FriendMessageReaction(emoji: "😂", count: 3, reacted_by_me: false)
        ])
        XCTAssertEqual(orderedByCount.map(\.emoji), ["😂", "🙏", "👍"])
    }

    func testFriendSSEParserHandlesMultiEventUTF8AndKeepalives() {
        var parser = FriendSSEParser()
        let rawStream = """
        : keepalive

        id: 101
        event: friend_typing
        data: {"type":"friend_typing","friendship_id":"frd_1","is_typing":true,"expires_in_ms":4500}

        id: 102
        event: friend_reaction
        data: {"type":"friend_reaction","friendship_id":"frd_1","message_id":"m_9","reactions":[{"emoji":"🙏","count":1,"reacted_by_me":false}]}


        """
        let frames = parser.consume(chunk: Data(rawStream.utf8))
        XCTAssertEqual(frames.count, 2)
        XCTAssertEqual(frames[0].id, "101")
        XCTAssertEqual(frames[0].event.type, "friend_typing")
        XCTAssertEqual(frames[0].event.is_typing, true)
        XCTAssertEqual(frames[0].event.expires_in_ms, 4500)
        XCTAssertEqual(frames[1].id, "102")
        XCTAssertEqual(frames[1].event.type, "friend_reaction")
        XCTAssertEqual(frames[1].event.reactions, [FriendMessageReaction(emoji: "🙏", count: 1, reacted_by_me: false)])
        XCTAssertEqual(parser.lastEventID, "102")
    }

    func testFriendMessageRecallRequestWindowSSEAndErrorMapping() async throws {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        let referenceNow = try XCTUnwrap(ISO8601DateFormatter().date(from: "2026-12-10T03:15:00Z"))
        let withinWindow = FriendMessage(
            id: "m_in",
            friendship_id: "frd_1",
            is_mine: true,
            sender_name: "HS 01",
            body: "Còn trong hạn",
            created_at: "2026-12-10T03:00:01Z"
        )
        let expiredWindow = FriendMessage(
            id: "m_out",
            friendship_id: "frd_1",
            is_mine: true,
            sender_name: "HS 01",
            body: "Hết hạn",
            created_at: "2026-12-10T02:59:59Z"
        )
        let peerRecent = FriendMessage(
            id: "m_peer",
            friendship_id: "frd_1",
            is_mine: false,
            sender_name: "Lan Anh",
            body: "Tin của bạn",
            created_at: "2026-12-10T03:14:00Z"
        )
        XCTAssertTrue(withinWindow.isWithinRecallWindow(relativeTo: referenceNow))
        XCTAssertFalse(expiredWindow.isWithinRecallWindow(relativeTo: referenceNow))
        XCTAssertFalse(peerRecent.isWithinRecallWindow(relativeTo: referenceNow))

        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.httpMethod, "DELETE")
            XCTAssertEqual(req.url?.path, "/api/friends/frd_1/messages/m_in")
            XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer secret-token")
            let payload = """
            {
              "id": "m_in",
              "friendship_id": "frd_1",
              "is_mine": true,
              "sender_name": "HS 01",
              "body": "should be cleared",
              "created_at": "2026-12-10T03:00:01Z",
              "recalled": true,
              "recalled_at": "2026-12-10T03:05:00Z",
              "reactions": [{"emoji": "👍", "count": 1, "reacted_by_me": true}]
            }
            """.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        let recalled = try await client.recallFriendMessage(friendshipID: "frd_1", messageID: "m_in", for: session)
        XCTAssertTrue(recalled.recalled)
        XCTAssertEqual(recalled.body, "")
        XCTAssertEqual(recalled.recalled_at, "2026-12-10T03:05:00Z")
        XCTAssertTrue(recalled.reactions.isEmpty)
        XCTAssertFalse(recalled.isWithinRecallWindow(relativeTo: referenceNow))

        var parser = FriendSSEParser()
        let rawRecallSSE = """
        id: 205
        event: friend_message_recalled
        data: {"type":"friend_message_recalled","friendship_id":"frd_1","message_id":"m_in","message":{"id":"m_in","friendship_id":"frd_1","is_mine":false,"sender_name":"Lan Anh","body":"","created_at":"2026-12-10T03:00:01Z","recalled":true,"recalled_at":"2026-12-10T03:05:00Z"},"is_latest_message":true,"recalled_at":"2026-12-10T03:05:00Z"}


        """
        let recallFrames = parser.consume(chunk: Data(rawRecallSSE.utf8))
        XCTAssertEqual(recallFrames.count, 1)
        XCTAssertEqual(recallFrames[0].event.type, "friend_message_recalled")
        XCTAssertEqual(recallFrames[0].event.message_id, "m_in")
        XCTAssertEqual(recallFrames[0].event.is_latest_message, true)
        XCTAssertEqual(recallFrames[0].event.recalled_at, "2026-12-10T03:05:00Z")
        XCTAssertEqual(recallFrames[0].event.message?.recalled, true)

        XCTAssertEqual(
            APIErr.server(400, "invalid input: recall window expired").errorDescription,
            "Chỉ có thể thu hồi tin nhắn trong vòng 15 phút sau khi gửi."
        )
        XCTAssertEqual(
            APIErr.server(403, "forbidden: cannot recall another user's message").errorDescription,
            "Bạn chỉ có thể thu hồi tin nhắn do chính mình gửi."
        )
        XCTAssertEqual(
            APIErr.server(409, "conflict: cannot react to recalled message").errorDescription,
            "Tin nhắn đã được thu hồi nên không thể thả biểu cảm."
        )
    }

    func testCaseSSEParserHandlesSliceScanningCRLFSplitChunksAndOversizedLines() {
        var parser = CaseSSEParser()
        let firstPart = Data(": ping\r\nid: 7\r\nevent: case_updated\r\ndata: {\"case_id\":\"cas_1\"".utf8)
        let secondPart = Data(",\"school_id\":\"sch_1\"}\r".utf8)
        let thirdPart = Data("\n\nid: 8\revent: case_message\rdata: {\"case_id\":\"cas_2\"}\r".utf8)
        let fourthPart = Data("\rid: 9\ndata: {\"case_id\":\"cas_3\",\"lane\":\"red\"}\n\n".utf8)

        XCTAssertTrue(parser.consume(chunk: firstPart).isEmpty)
        XCTAssertTrue(parser.consume(chunk: secondPart).isEmpty)

        let framesAfterThird = parser.consume(chunk: thirdPart)
        XCTAssertEqual(framesAfterThird.count, 1)
        XCTAssertEqual(framesAfterThird[0].id, "7")
        XCTAssertEqual(framesAfterThird[0].event.type, "case_updated")
        XCTAssertEqual(framesAfterThird[0].event.case_id, "cas_1")

        let framesAfterFourth = parser.consume(chunk: fourthPart)
        XCTAssertEqual(framesAfterFourth.count, 2)
        XCTAssertEqual(framesAfterFourth[0].id, "8")
        XCTAssertEqual(framesAfterFourth[0].event.type, "case_message")
        XCTAssertEqual(framesAfterFourth[0].event.case_id, "cas_2")
        XCTAssertEqual(framesAfterFourth[1].id, "9")
        XCTAssertEqual(framesAfterFourth[1].event.case_id, "cas_3")

        let oversizedLine = Data(("data: " + String(repeating: "a", count: 70_000) + "\n\nid: 10\ndata: {\"case_id\":\"cas_4\"}\n\n").utf8)
        let recovered = parser.consume(chunk: oversizedLine)
        XCTAssertEqual(recovered.count, 1)
        XCTAssertEqual(recovered[0].id, "10")
        XCTAssertEqual(recovered[0].event.case_id, "cas_4")
    }

    func testNetworkErrorMappingAndCancellation() async {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { _ in
            throw URLError(.notConnectedToInternet)
        }

        do {
            _ = try await client.profile(for: session)
            XCTFail("Expected APIErr.network")
        } catch let error as APIErr {
            XCTAssertEqual(error, .network(.notConnectedToInternet))
            XCTAssertTrue(error.isNetworkError)
            XCTAssertTrue(APIErr.isNetworkFailure(error))
            XCTAssertTrue((error.errorDescription ?? "").contains("mạng"))
        } catch {
            XCTFail("Unexpected error: \(error)")
        }

        MockURLProtocol.setHandler { _ in
            throw URLError(.cancelled)
        }

        do {
            _ = try await client.profile(for: session)
            XCTFail("Expected CancellationError")
        } catch is CancellationError {
        } catch {
            XCTFail("Expected CancellationError, got \(error)")
        }
    }

    func testFriendMessageReplyPayloadDecodingAndRequest() async throws {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.httpMethod, "POST")
            XCTAssertEqual(req.url?.path, "/api/friends/frd_1/messages")
            let bodyData = try XCTUnwrap(Self.readRequestBody(from: req))
            let decoded = try JSONDecoder().decode([String: String].self, from: bodyData)
            XCTAssertEqual(decoded["body"], "Mình đồng ý")
            XCTAssertEqual(decoded["reply_to_message_id"], "m_orig")

            let payload = """
            {
              "id": "m_reply",
              "friendship_id": "frd_1",
              "is_mine": true,
              "sender_name": "HS 01",
              "body": "Mình đồng ý",
              "created_at": "2026-12-10T04:00:00Z",
              "reply_to": {
                "message_id": "m_orig",
                "sender_name": "Lan Anh",
                "body": "Chiều học nhóm nhé?"
              }
            }
            """.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 201, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        let sent = try await client.sendFriendMessage(
            friendshipID: "frd_1",
            body: "Mình đồng ý",
            replyToMessageID: "m_orig",
            for: session
        )
        XCTAssertEqual(
            sent.replyTo,
            FriendMessageReply(
                messageID: "m_orig",
                senderName: "Lan Anh",
                body: "Chiều học nhóm nhé?",
                recalled: false
            )
        )

        let recalledReplyJSON = """
        {
          "id": "m_reply_2",
          "friendship_id": "frd_1",
          "is_mine": false,
          "sender_name": "Lan Anh",
          "body": "Ok nhé",
          "created_at": "2026-12-10T04:01:00Z",
          "reply_to": {
            "message_id": "m_orig",
            "sender_name": "HS 01",
            "body": "should be stripped",
            "recalled": true
          }
        }
        """.data(using: .utf8)!
        let decodedRecalledReply = try JSONDecoder().decode(FriendMessage.self, from: recalledReplyJSON)
        XCTAssertEqual(decodedRecalledReply.replyTo?.recalled, true)
        XCTAssertEqual(decodedRecalledReply.replyTo?.body, "")
    }

    func testSSEParsersDiscardRemainingLinesOfOversizedEvents() {
        var friendParser = FriendSSEParser()
        let oversizedFriendStream = Data(
            (
                "id: 1\nevent: friend_typing\ndata: "
                + String(repeating: "x", count: 270_000)
                + "\ndata: {\"type\":\"resync\"}\n\n"
                + "id: 2\ndata: {\"type\":\"resync\"}\n\n"
            ).utf8
        )
        let friendFrames = friendParser.consume(chunk: oversizedFriendStream)
        XCTAssertEqual(friendFrames.count, 1)
        XCTAssertEqual(friendFrames[0].id, "2")
        XCTAssertEqual(friendFrames[0].event.type, "resync")

        var friendMultiLineOverflow = FriendSSEParser()
        let bigLine = "data: " + String(repeating: "a", count: 200_000) + "\n"
        let multiOverflowPayload = Data(
            (
                bigLine + bigLine + bigLine
                + "data: {\"type\":\"resync\"}\n\n"
                + "id: 3\ndata: {\"type\":\"resync\"}\n\n"
            ).utf8
        )
        let multiFrames = friendMultiLineOverflow.consume(chunk: multiOverflowPayload)
        XCTAssertEqual(multiFrames.count, 1)
        XCTAssertEqual(multiFrames[0].id, "3")

        var caseParser = CaseSSEParser()
        let oversizedCaseStream = Data(
            (
                "id: 11\ndata: "
                + String(repeating: "y", count: 70_000)
                + "\ndata: {\"type\":\"case_updated\",\"case_id\":\"cas_poison\"}\n\n"
                + "id: 12\ndata: {\"type\":\"case_updated\",\"case_id\":\"cas_good\"}\n\n"
            ).utf8
        )
        let caseFrames = caseParser.consume(chunk: oversizedCaseStream)
        XCTAssertEqual(caseFrames.count, 1)
        XCTAssertEqual(caseFrames[0].id, "12")
        XCTAssertEqual(caseFrames[0].event.case_id, "cas_good")
    }

    func testSSEStreamValidatesContentTypeAndTerminatesOnForbidden403() async {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            let body = #"{"error":"forbidden"}"#.data(using: .utf8)!
            let response = HTTPURLResponse(
                url: req.url!,
                statusCode: 403,
                httpVersion: nil,
                headerFields: ["Content-Type": "application/json"]
            )!
            return (response, body)
        }

        var forbiddenUpdates: [FriendStreamUpdate] = []
        for await update in client.friendEventStream(for: session) {
            forbiddenUpdates.append(update)
        }
        XCTAssertEqual(forbiddenUpdates, [.disconnected])

        MockURLProtocol.setHandler { req in
            let body = #"{"error":"account disabled"}"#.data(using: .utf8)!
            let response = HTTPURLResponse(
                url: req.url!,
                statusCode: 403,
                httpVersion: nil,
                headerFields: ["Content-Type": "application/json"]
            )!
            return (response, body)
        }

        var disabledUpdates: [FriendStreamUpdate] = []
        for await update in client.friendEventStream(for: session) {
            disabledUpdates.append(update)
        }
        XCTAssertEqual(disabledUpdates, [.unauthorized(.server(403, "account disabled"))])

        MockURLProtocol.setHandler { req in
            let html = Data("<html><body>Captive Portal</body></html>".utf8)
            let response = HTTPURLResponse(
                url: req.url!,
                statusCode: 200,
                httpVersion: nil,
                headerFields: ["Content-Type": "text/html; charset=utf-8"]
            )!
            return (response, html)
        }

        var htmlUpdates: [FriendStreamUpdate] = []
        for await update in client.friendEventStream(for: session) {
            htmlUpdates.append(update)
            break
        }
        XCTAssertEqual(htmlUpdates, [.disconnected])
    }

    func testCoalescedGETCancelsSingleWaiterImmediatelyWithoutBlockingOrCancellingPeer() async throws {
        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )

        let requestStarted = DispatchSemaphore(value: 0)
        let releaseResponse = DispatchSemaphore(value: 0)
        let countLock = NSLock()
        nonisolated(unsafe) var networkCalls = 0

        MockURLProtocol.setHandler { req in
            countLock.withLock { networkCalls += 1 }
            requestStarted.signal()
            _ = releaseResponse.wait(timeout: .now() + 5)
            let payload = #"{"friends":[]}"#.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        let targetClient = try XCTUnwrap(client)
        let waiterOne = Task {
            try await targetClient.listFriends(for: session)
        }
        let waiterTwo = Task {
            try await targetClient.listFriends(for: session)
        }

        XCTAssertEqual(requestStarted.wait(timeout: .now() + 2), .success)
        try await Task.sleep(for: .milliseconds(50))

        waiterOne.cancel()
        do {
            _ = try await waiterOne.value
            XCTFail("Expected waiterOne to cancel immediately")
        } catch is CancellationError {
        }

        releaseResponse.signal()
        let friends = try await waiterTwo.value
        XCTAssertTrue(friends.isEmpty)
        XCTAssertEqual(countLock.withLock { networkCalls }, 1)
    }

    func testStaleInFlightGETDoesNotPoisonETagCacheAfterMutationOrTokenSwitch() async throws {
        let sessionOne = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "token-one",
            serverHost: "http://localhost:8080"
        )
        let sessionTwo = AuthSession(
            userID: "usr_2",
            username: "hs02",
            name: "HS 02",
            token: "token-two",
            serverHost: "http://localhost:8080"
        )

        let firstGetStarted = DispatchSemaphore(value: 0)
        let releaseFirstGet = DispatchSemaphore(value: 0)
        let stateLock = NSLock()
        nonisolated(unsafe) var casesGetCount = 0
        nonisolated(unsafe) var secondGetIfNoneMatch: String?

        let createdCaseJSON = """
        {
          "id": "case_new",
          "case_code": "KB-3001",
          "school_id": "sch_1",
          "reporter_anon_code": "HS-01",
          "is_witness": false,
          "category": "cyberbullying",
          "imminent_danger": false,
          "repeated": false,
          "sleep_or_school_fear": false,
          "lane": "yellow",
          "status": "accepted",
          "escalated_to_school": false,
          "flagged_unreliable": false,
          "created_at": "2026-12-10T09:00:00Z",
          "updated_at": "2026-12-10T09:00:00Z"
        }
        """

        MockURLProtocol.setHandler { req in
            if req.httpMethod == "POST" && req.url?.path == "/api/cases" {
                let response = HTTPURLResponse(url: req.url!, statusCode: 201, httpVersion: nil, headerFields: nil)!
                return (response, Data(createdCaseJSON.utf8))
            }
            if req.httpMethod == "GET" && req.url?.path == "/api/cases" {
                let current = stateLock.withLock {
                    casesGetCount += 1
                    return casesGetCount
                }
                if current == 1 {
                    firstGetStarted.signal()
                    _ = releaseFirstGet.wait(timeout: .now() + 5)
                    let response = HTTPURLResponse(
                        url: req.url!,
                        statusCode: 200,
                        httpVersion: nil,
                        headerFields: ["ETag": "\"cases-stale\""]
                    )!
                    return (response, Data("[]".utf8))
                }
                stateLock.withLock {
                    secondGetIfNoneMatch = req.value(forHTTPHeaderField: "If-None-Match")
                }
                let response = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: nil,
                    headerFields: ["ETag": "\"cases-fresh\""]
                )!
                return (response, Data("[\(createdCaseJSON)]".utf8))
            }
            throw URLError(.badURL)
        }

        let targetClient = try XCTUnwrap(client)
        let staleGetTask = Task {
            try await targetClient.listCases(for: sessionOne)
        }
        XCTAssertEqual(firstGetStarted.wait(timeout: .now() + 2), .success)

        let created = try await targetClient.createCase(
            CreateCaseRequest(category: .cyberbullying, description: "New case"),
            for: sessionOne
        )
        XCTAssertEqual(created.id, "case_new")

        releaseFirstGet.signal()
        let staleItems = try await staleGetTask.value
        XCTAssertTrue(staleItems.isEmpty)

        let freshItems = try await targetClient.listCases(for: sessionOne)
        XCTAssertEqual(freshItems.map(\.id), ["case_new"])
        XCTAssertNil(stateLock.withLock { secondGetIfNoneMatch })

        let blockedFlightStarted = DispatchSemaphore(value: 0)
        let releaseBlockedFlight = DispatchSemaphore(value: 0)
        defer { releaseBlockedFlight.signal() }

        MockURLProtocol.setHandler { req in
            blockedFlightStarted.signal()
            _ = releaseBlockedFlight.wait(timeout: .now() + 5)
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, Data("{\"friends\":[]}".utf8))
        }

        let signOutFlight = Task {
            try await targetClient.listFriends(for: sessionOne)
        }
        XCTAssertEqual(blockedFlightStarted.wait(timeout: .now() + 2), .success)
        try await Task.sleep(for: .milliseconds(30))

        await targetClient.clearETagCache(matchingToken: sessionOne.token)
        do {
            _ = try await signOutFlight.value
            XCTFail("Expected CancellationError when clearing cache for active token")
        } catch is CancellationError {
        }

        nonisolated(unsafe) var observedSessionTwoIfNoneMatch: String?
        nonisolated(unsafe) var sessionTwoCalls = 0
        MockURLProtocol.setHandler { req in
            let authHeader = req.value(forHTTPHeaderField: "Authorization")
            if authHeader == "Bearer token-two" {
                let callIndex = stateLock.withLock {
                    sessionTwoCalls += 1
                    if sessionTwoCalls == 2 {
                        observedSessionTwoIfNoneMatch = req.value(forHTTPHeaderField: "If-None-Match")
                    }
                    return sessionTwoCalls
                }
                if callIndex == 1 {
                    let response = HTTPURLResponse(
                        url: req.url!,
                        statusCode: 200,
                        httpVersion: nil,
                        headerFields: ["ETag": "\"friends-two\""]
                    )!
                    return (response, Data("{\"friends\":[]}".utf8))
                }
                let response = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 304,
                    httpVersion: nil,
                    headerFields: ["ETag": "\"friends-two\""]
                )!
                return (response, Data())
            }
            let response = HTTPURLResponse(
                url: req.url!,
                statusCode: 200,
                httpVersion: nil,
                headerFields: ["ETag": "\"friends-one-stale\""]
            )!
            return (response, Data("{\"friends\":[]}".utf8))
        }

        _ = try await targetClient.listFriends(for: sessionTwo)
        _ = try await targetClient.listFriends(for: sessionOne)
        _ = try await targetClient.listFriends(for: sessionTwo)
        XCTAssertEqual(stateLock.withLock { observedSessionTwoIfNoneMatch }, "\"friends-two\"")
    }

    func testSSEParsersDeferLastEventIDHandleStandaloneCRColonlessFieldsAndShrinkBuffers() {
        var friendParser = FriendSSEParser()
        let firstFrames = friendParser.consume(chunk: Data("id: 50\rdata: {\"type\":\"resync\"}\r\r".utf8))
        XCTAssertEqual(firstFrames.count, 1)
        XCTAssertEqual(firstFrames[0].id, "50")
        XCTAssertEqual(friendParser.lastEventID, "50")

        XCTAssertTrue(friendParser.consume(chunk: Data("id: 51\ndata: {\"type\":\"broken".utf8)).isEmpty)
        XCTAssertEqual(friendParser.lastEventID, "50")
        XCTAssertNil(friendParser.flush())
        XCTAssertEqual(friendParser.lastEventID, "50")

        let oversizedFriend = Data(("id: 52\ndata: " + String(repeating: "z", count: 270_000) + "\n\n").utf8)
        XCTAssertTrue(friendParser.consume(chunk: oversizedFriend).isEmpty)
        XCTAssertEqual(friendParser.lastEventID, "50")

        XCTAssertTrue(friendParser.consume(chunk: Data("id: 53\n\n".utf8)).isEmpty)
        XCTAssertEqual(friendParser.lastEventID, "50")

        let largePayload = "{\"type\":\"friend_typing\",\"friendship_id\":\"frd_1\",\"action\":\""
            + String(repeating: "a", count: 28_000)
            + "\"}"
        let largeFrames = friendParser.consume(chunk: Data("id: 54\r\ndata: \(largePayload)\r".utf8))
        XCTAssertTrue(largeFrames.isEmpty)
        let flushedLarge = friendParser.consume(chunk: Data("\n\r\n".utf8))
        XCTAssertEqual(flushedLarge.count, 1)
        XCTAssertEqual(flushedLarge[0].id, "54")
        XCTAssertEqual(friendParser.lastEventID, "54")
        XCTAssertLessThanOrEqual(friendParser.lineBufferCapacity, 16_384)
        XCTAssertLessThanOrEqual(friendParser.dataBufferCapacity, 16_384)

        var caseParser = CaseSSEParser()
        let validCaseFrames = caseParser.consume(chunk: Data("id: 10\nevent: case_updated\ndata: {\"case_id\":\"cas_1\"}\n\n".utf8))
        XCTAssertEqual(validCaseFrames.count, 1)
        XCTAssertEqual(caseParser.lastEventID, "10")

        XCTAssertTrue(caseParser.consume(chunk: Data("id: 11\ndata: not-json\n\n".utf8)).isEmpty)
        XCTAssertEqual(caseParser.lastEventID, "10")

        let colonlessFrames = caseParser.consume(chunk: Data("event: ignored_type\nevent\ndata: {\"type\":\"case_message\",\"case_id\":\"cas_2\"}\n\n".utf8))
        XCTAssertEqual(colonlessFrames.count, 1)
        XCTAssertEqual(colonlessFrames[0].event.type, "case_message")
        XCTAssertEqual(colonlessFrames[0].event.case_id, "cas_2")
        XCTAssertEqual(colonlessFrames[0].id, "10")
    }

    func testSharedJSONCodecSupportsConcurrentEncodeDecodeWithoutLockContention() async throws {
        struct SamplePayload: Codable, Equatable, Sendable {
            let index: Int
            let message: String
        }

        let customCodec = SharedJSONCodec(
            configureEncoder: { encoder in
                encoder.outputFormatting = [.sortedKeys]
            }
        )
        let sortedData = try customCodec.encode(SamplePayload(index: 1, message: "hello"))
        XCTAssertEqual(String(decoding: sortedData, as: UTF8.self), #"{"index":1,"message":"hello"}"#)

        try await withThrowingTaskGroup(of: SamplePayload.self) { group in
            for itemIndex in 0..<24 {
                group.addTask {
                    let original = SamplePayload(index: itemIndex, message: "payload-\(itemIndex)")
                    let encoded = try SharedJSONCodec.shared.encode(original)
                    return try SharedJSONCodec.shared.decode(SamplePayload.self, from: encoded)
                }
            }
            var decodedIndices: Set<Int> = []
            for try await decoded in group {
                XCTAssertEqual(decoded.message, "payload-\(decoded.index)")
                decodedIndices.insert(decoded.index)
            }
            XCTAssertEqual(decodedIndices.count, 24)
        }
    }

    @MainActor
    func testFriendRealtimeHubRingBufferGapResyncAndBoundedFriendshipStates() {
        let hub = FriendRealtimeHub()
        hub.prepareForStream(userID: "usr_1")

        XCTAssertFalse(hub.isPeerTyping("frd_unseen"))
        XCTAssertEqual(hub.trackedFriendshipStateCount, 0)

        hub.handleIncoming(
            event: FriendSSEEvent(type: "friend_typing", friendship_id: "frd_1", is_typing: true, expires_in_ms: 4000),
            eventID: nil,
            userID: "usr_1"
        )
        XCTAssertTrue(hub.isPeerTyping("frd_1"))
        XCTAssertEqual(hub.trackedFriendshipStateCount, 0)

        hub.handleIncoming(
            event: FriendSSEEvent(type: "friendship_updated", friendship_id: "frd_1", action: "accepted"),
            eventID: "evt_1",
            userID: "usr_1"
        )
        XCTAssertEqual(hub.trackedFriendshipStateCount, 1)

        hub.handleIncoming(
            event: FriendSSEEvent(type: "friendship_updated", friendship_id: "frd_1", action: "removed"),
            eventID: "evt_2",
            userID: "usr_1"
        )
        XCTAssertFalse(hub.isPeerTyping("frd_1"))
        XCTAssertEqual(hub.trackedFriendshipStateCount, 0)

        for index in 1...140 {
            hub.handleIncoming(
                event: FriendSSEEvent(type: "friendship_updated", friendship_id: "frd_active", action: "accepted"),
                eventID: "evt_\(index + 2)",
                userID: "usr_1"
            )
        }
        XCTAssertEqual(hub.eventSequence, 142)
        XCTAssertEqual(hub.earliestSequence, 15)

        let boundaryBatch = hub.events(after: 14)
        XCTAssertEqual(boundaryBatch.count, 128)
        XCTAssertEqual(boundaryBatch.first?.sequence, 15)
        XCTAssertNotEqual(boundaryBatch.first?.event.type, "resync")

        let gapBatch = hub.events(after: 13)
        XCTAssertEqual(gapBatch.first?.event.type, "resync")
        XCTAssertEqual(gapBatch.first?.sequence, hub.eventSequence)
        XCTAssertNil(gapBatch.first?.eventID)

        let filteredGapBatch = hub.events(after: 13, for: "frd_other")
        XCTAssertEqual(filteredGapBatch.count, 1)
        XCTAssertEqual(filteredGapBatch[0].event.type, "resync")
        XCTAssertEqual(filteredGapBatch[0].sequence, hub.eventSequence)
    }

    @MainActor
    func testInvalidateCasesCacheTransparentlyRestartsActiveWaitersWithCap() async throws {
        let suiteName = "keben.appstate.cases.\(UUID().uuidString)"
        let isolatedDefaults = UserDefaults(suiteName: suiteName)!
        let temporaryDirectory = FileManager.default.temporaryDirectory
            .appendingPathComponent("KeBenCasesRestart-\(UUID().uuidString)", isDirectory: true)
        defer {
            isolatedDefaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: temporaryDirectory)
        }

        let session = AuthSession(
            userID: "usr_1",
            username: "hs01",
            name: "HS 01",
            token: "secret-token",
            serverHost: "http://localhost:8080"
        )
        let targetClient = try XCTUnwrap(client)
        let appState = AppState(
            api: targetClient,
            notifications: MessageNotificationCenter(defaults: isolatedDefaults, snapshotDirectoryURL: temporaryDirectory),
            friendRealtime: FriendRealtimeHub(),
            initialSession: session
        )

        let firstAttemptStarted = DispatchSemaphore(value: 0)
        let releaseFirstAttempt = DispatchSemaphore(value: 0)
        let releaseThirdAttempt = DispatchSemaphore(value: 0)
        defer {
            releaseFirstAttempt.signal()
            releaseThirdAttempt.signal()
        }

        let lock = NSLock()
        nonisolated(unsafe) var attemptCount = 0

        let makeCasePayload: @Sendable (String) -> Data = { caseID in
            Data("""
            [
              {
                "id": "\(caseID)",
                "case_code": "KB-5001",
                "school_id": "sch_1",
                "reporter_anon_code": "HS-01",
                "is_witness": false,
                "category": "cyberbullying",
                "imminent_danger": false,
                "repeated": false,
                "sleep_or_school_fear": false,
                "lane": "yellow",
                "status": "accepted",
                "escalated_to_school": false,
                "flagged_unreliable": false,
                "created_at": "2026-12-10T09:00:00Z",
                "updated_at": "2026-12-10T09:00:00Z"
              }
            ]
            """.utf8)
        }

        MockURLProtocol.setHandler { req in
            let currentAttempt = lock.withLock {
                attemptCount += 1
                return attemptCount
            }
            if currentAttempt == 1 {
                firstAttemptStarted.signal()
                _ = releaseFirstAttempt.wait(timeout: .now() + 5)
                let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
                return (response, makeCasePayload("case_v1"))
            }
            if currentAttempt == 2 {
                let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
                return (response, makeCasePayload("case_v2"))
            }
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, makeCasePayload("case_v3"))
        }

        let waiterTask = Task { @MainActor in
            try await appState.fetchCasesCoalesced()
        }
        let firstStarted = await Self.waitForSemaphore(firstAttemptStarted)
        XCTAssertEqual(firstStarted, .success)
        try await Task.sleep(for: .milliseconds(30))

        appState.invalidateCasesCache()
        let restartedItems = try await waiterTask.value
        XCTAssertEqual(restartedItems.map(\.id), ["case_v2"])
        releaseFirstAttempt.signal()

        let floodAttemptStarted = DispatchSemaphore(value: 0)
        let floodSecondStarted = DispatchSemaphore(value: 0)
        let floodThirdStarted = DispatchSemaphore(value: 0)
        let releaseFloodStale = DispatchSemaphore(value: 0)
        defer {
            releaseFloodStale.signal()
            releaseFloodStale.signal()
        }
        lock.withLock { attemptCount = 0 }

        MockURLProtocol.setHandler { req in
            let currentAttempt = lock.withLock {
                attemptCount += 1
                return attemptCount
            }
            if currentAttempt == 1 {
                floodAttemptStarted.signal()
                _ = releaseFloodStale.wait(timeout: .now() + 5)
            } else if currentAttempt == 2 {
                floodSecondStarted.signal()
                _ = releaseFloodStale.wait(timeout: .now() + 5)
            } else if currentAttempt == 3 {
                floodThirdStarted.signal()
                _ = releaseThirdAttempt.wait(timeout: .now() + 5)
            }
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, makeCasePayload("case_flood_\(currentAttempt)"))
        }

        let floodWaiter = Task { @MainActor in
            try await appState.fetchCasesCoalesced()
        }
        let floodFirstReady = await Self.waitForSemaphore(floodAttemptStarted)
        XCTAssertEqual(floodFirstReady, .success)
        try await Task.sleep(for: .milliseconds(30))

        appState.invalidateCasesCache()
        let floodSecondReady = await Self.waitForSemaphore(floodSecondStarted)
        XCTAssertEqual(floodSecondReady, .success)
        try await Task.sleep(for: .milliseconds(20))

        appState.invalidateCasesCache()
        let floodThirdReady = await Self.waitForSemaphore(floodThirdStarted)
        XCTAssertEqual(floodThirdReady, .success)
        try await Task.sleep(for: .milliseconds(20))

        appState.invalidateCasesCache()
        appState.invalidateCasesCache()

        releaseThirdAttempt.signal()
        let floodResult = try await floodWaiter.value
        XCTAssertEqual(floodResult.map(\.id), ["case_flood_3"])
        XCTAssertEqual(lock.withLock { attemptCount }, 3)
        XCTAssertNil(appState.cachedCasesAge())
        releaseFloodStale.signal()
        releaseFloodStale.signal()
    }

    func testStaleTokenAfterSignOutCannotDisableNextSessionETagCacheAnd304FallbackRepopulates() async throws {
        let sessionOne = AuthSession(
            userID: "usr_stale_1",
            username: "hs01",
            name: "HS 01",
            token: "token-stale-one",
            serverHost: "http://localhost:8080"
        )
        let sessionTwo = AuthSession(
            userID: "usr_stale_2",
            username: "hs02",
            name: "HS 02",
            token: "token-fresh-two",
            serverHost: "http://localhost:8080"
        )
        let targetClient = try XCTUnwrap(client)
        let stateLock = NSLock()
        nonisolated(unsafe) var sessionTwoSecondIfNoneMatch: String?
        nonisolated(unsafe) var sessionTwoThirdIfNoneMatch: String?
        nonisolated(unsafe) var sessionTwoRequests = 0

        MockURLProtocol.setHandler { req in
            let authHeader = req.value(forHTTPHeaderField: "Authorization")
            if authHeader == "Bearer token-stale-one" {
                let response = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: nil,
                    headerFields: ["ETag": "\"stale-one\""]
                )!
                return (response, Data("{\"friends\":[]}".utf8))
            }
            let callIndex = stateLock.withLock {
                sessionTwoRequests += 1
                if sessionTwoRequests == 2 {
                    sessionTwoSecondIfNoneMatch = req.value(forHTTPHeaderField: "If-None-Match")
                } else if sessionTwoRequests == 3 {
                    sessionTwoThirdIfNoneMatch = req.value(forHTTPHeaderField: "If-None-Match")
                }
                return sessionTwoRequests
            }
            if callIndex == 1 {
                let response = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: nil,
                    headerFields: ["ETag": "\"two-v1\""]
                )!
                return (response, Data("{\"friends\":[]}".utf8))
            }
            let response = HTTPURLResponse(
                url: req.url!,
                statusCode: 304,
                httpVersion: nil,
                headerFields: ["ETag": "\"two-v1\""]
            )!
            return (response, Data())
        }

        _ = try await targetClient.listFriends(for: sessionOne)
        await targetClient.clearETagCache(matchingToken: sessionOne.token)
        _ = try await targetClient.listFriends(for: sessionOne)
        _ = try await targetClient.listFriends(for: sessionTwo)
        _ = try await targetClient.listFriends(for: sessionTwo)

        XCTAssertEqual(stateLock.withLock { sessionTwoSecondIfNoneMatch }, "\"two-v1\"")

        nonisolated(unsafe) var fallbackPhase = 0
        nonisolated(unsafe) var observedPostFallbackIfNoneMatch: String?
        MockURLProtocol.setHandler { req in
            let current = stateLock.withLock {
                fallbackPhase += 1
                if fallbackPhase == 3 {
                    observedPostFallbackIfNoneMatch = req.value(forHTTPHeaderField: "If-None-Match")
                }
                return fallbackPhase
            }
            if current == 1 {
                let response = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 304,
                    httpVersion: nil,
                    headerFields: nil
                )!
                return (response, Data())
            }
            if current == 2 {
                let response = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: nil,
                    headerFields: ["ETag": "\"cases-recovered\""]
                )!
                return (response, Data("[]".utf8))
            }
            let response = HTTPURLResponse(
                url: req.url!,
                statusCode: 304,
                httpVersion: nil,
                headerFields: ["ETag": "\"cases-recovered\""]
            )!
            return (response, Data())
        }

        _ = try await targetClient.listCases(for: sessionTwo)
        _ = try await targetClient.listCases(for: sessionTwo)
        XCTAssertEqual(stateLock.withLock { observedPostFallbackIfNoneMatch }, "\"cases-recovered\"")
        XCTAssertNil(stateLock.withLock { sessionTwoThirdIfNoneMatch })
    }

    func testUploadCaseAttachmentMultipartStreamsFromFileAndData() async throws {
        let session = AuthSession(
            userID: "usr_upload",
            username: "hs01",
            name: "HS 01",
            token: "tok-upload",
            serverHost: "http://localhost:8080"
        )
        let targetClient = try XCTUnwrap(client)
        let payload = Data("multipart-evidence-bytes-1234567890".utf8)
        let tempFile = FileManager.default.temporaryDirectory
            .appendingPathComponent("test-upload-\(UUID().uuidString).pdf")
        try payload.write(to: tempFile)
        defer { try? FileManager.default.removeItem(at: tempFile) }

        let lock = NSLock()
        nonisolated(unsafe) var capturedBodies: [Data] = []
        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.httpMethod, "POST")
            XCTAssertEqual(req.url?.path, "/api/cases/case_up_1/attachments")
            XCTAssertTrue((req.value(forHTTPHeaderField: "Content-Type") ?? "").hasPrefix("multipart/form-data; boundary="))
            if let body = Self.readRequestBody(from: req) {
                lock.withLock { capturedBodies.append(body) }
            }
            let responseJSON = """
            {
              "id": "att_up_1",
              "case_id": "case_up_1",
              "sha256_hash": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
              "mime_type": "application/pdf",
              "sensitive_under_18": false,
              "created_at": "2026-12-16T09:00:00Z"
            }
            """
            let response = HTTPURLResponse(url: req.url!, statusCode: 201, httpVersion: nil, headerFields: nil)!
            return (response, Data(responseJSON.utf8))
        }

        let uploadedFromFile = try await targetClient.uploadCaseAttachmentMultipart(
            caseID: "case_up_1",
            fileURL: tempFile,
            filename: "pack.pdf",
            mimeType: "application/pdf",
            metadataNote: "Gói bằng chứng",
            sha256Hash: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
            sensitiveUnder18: false,
            for: session
        )
        XCTAssertEqual(uploadedFromFile.id, "att_up_1")

        let uploadedFromData = try await targetClient.uploadCaseAttachmentMultipart(
            caseID: "case_up_1",
            fileData: payload,
            filename: "pack.pdf",
            mimeType: "application/pdf",
            metadataNote: "Gói bằng chứng",
            sha256Hash: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
            sensitiveUnder18: false,
            for: session
        )
        XCTAssertEqual(uploadedFromData.id, "att_up_1")

        let bodies = lock.withLock { capturedBodies }
        XCTAssertEqual(bodies.count, 2)
        for body in bodies {
            let text = String(decoding: body, as: UTF8.self)
            XCTAssertTrue(text.contains("multipart-evidence-bytes-1234567890"))
            XCTAssertTrue(text.contains("filename=\"pack.pdf\""))
        }
    }

    func testWave7FuzzSSEParsersFriendCodeParserAndParabolicDomeScissorBounds() {
        struct SeededPRNG {
            var state: UInt64

            mutating func nextUInt64() -> UInt64 {
                state &+= 0x9E37_79B9_7F4A_7C15
                var value = state
                value = (value ^ (value >> 30)) &* 0xBF58_476D_1CE4_E5B9
                value = (value ^ (value >> 27)) &* 0x94D0_49BB_1331_11EB
                return value ^ (value >> 31)
            }

            mutating func nextInt(_ upperBound: Int) -> Int {
                Int(nextUInt64() % UInt64(max(1, upperBound)))
            }

            mutating func nextFloat(min lower: Float, max upper: Float) -> Float {
                let unit = Float(nextUInt64() & 0x00FF_FFFF) / Float(0x0100_0000)
                return lower + unit * (upper - lower)
            }
        }

        var rng = SeededPRNG(state: 0x5EED_C0DE_2026_0002)

        let canonicalFriendStream = Data(
            "id: 42\nevent: friend_typing\ndata: {\"type\":\"friend_typing\",\"friendship_id\":\"frd_1\",\"is_typing\":true}\n\nid: 43\r\ndata: {\"type\":\"resync\"}\r\n\r\n".utf8
        )
        var byteFriendParser = FriendSSEParser()
        var byteFriendFrames: [FriendSSEFrame] = []
        for byte in canonicalFriendStream {
            if let frame = byteFriendParser.consume(byte: byte) {
                byteFriendFrames.append(frame)
            }
        }
        if let flushed = byteFriendParser.flush() {
            byteFriendFrames.append(flushed)
        }
        var chunkFriendParser = FriendSSEParser()
        var chunkFriendFrames = chunkFriendParser.consume(chunk: canonicalFriendStream)
        if let flushed = chunkFriendParser.flush() {
            chunkFriendFrames.append(flushed)
        }
        XCTAssertEqual(byteFriendFrames.count, 2)
        XCTAssertEqual(byteFriendFrames.count, chunkFriendFrames.count)
        XCTAssertEqual(byteFriendParser.lastEventID, chunkFriendParser.lastEventID)

        let sseAlphabet: [UInt8] = Array("id:event:data:{}\":,[]\\0123456789abcdef\r\n \t\0\u{7F}".utf8) + [0xC0, 0xE2, 0x80, 0xFF]
        for _ in 0..<120 {
            let count = rng.nextInt(512)
            var bytes = [UInt8]()
            bytes.reserveCapacity(count)
            for _ in 0..<count {
                bytes.append(sseAlphabet[rng.nextInt(sseAlphabet.count)])
            }
            let payload = Data(bytes)
            var friendByByte = FriendSSEParser()
            var caseByByte = CaseSSEParser()
            var friendCountByte = 0
            var caseCountByte = 0
            for byte in bytes {
                if friendByByte.consume(byte: byte) != nil { friendCountByte += 1 }
                if caseByByte.consume(byte: byte) != nil { caseCountByte += 1 }
            }
            if friendByByte.flush() != nil { friendCountByte += 1 }
            if caseByByte.flush() != nil { caseCountByte += 1 }

            var friendByChunk = FriendSSEParser()
            var caseByChunk = CaseSSEParser()
            var friendCountChunk = friendByChunk.consume(chunk: payload).count
            var caseCountChunk = 0
            var offset = 0
            while offset < bytes.count {
                let sliceLen = min(bytes.count - offset, rng.nextInt(17) + 1)
                for byte in bytes[offset..<(offset + sliceLen)] {
                    if caseByChunk.consume(byte: byte) != nil { caseCountChunk += 1 }
                }
                offset += sliceLen
            }
            if friendByChunk.flush() != nil { friendCountChunk += 1 }
            if caseByChunk.flush() != nil { caseCountChunk += 1 }

            XCTAssertEqual(friendCountByte, friendCountChunk)
            XCTAssertEqual(caseCountByte, caseCountChunk)
            XCTAssertEqual(friendByByte.lastEventID, friendByChunk.lastEventID)
            XCTAssertEqual(caseByByte.lastEventID, caseByChunk.lastEventID)
        }

        let codeScalars: [UnicodeScalar] = Array("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_/:.? \t\r\n\u{0000}\u{200B}đĐ".unicodeScalars)
        for index in 0..<200 {
            let len = rng.nextInt(48)
            var raw = (index % 3 == 0) ? "keben://friend/" : ((index % 5 == 0) ? "FR-" : "")
            for _ in 0..<len {
                raw.unicodeScalars.append(codeScalars[rng.nextInt(codeScalars.count)])
            }
            if let parsed = FriendCodeParser.parse(raw) {
                XCTAssertGreaterThanOrEqual(parsed.unicodeScalars.count, 2)
                XCTAssertLessThanOrEqual(parsed.unicodeScalars.count, 32)
                XCTAssertEqual(FriendCodeParser.parse(FriendCodeParser.encodeQRPayload(parsed)), parsed)
            }
            if let qrParsed = FriendCodeParser.parseQRPayload(raw) {
                XCTAssertEqual(FriendCodeParser.parse(qrParsed), qrParsed)
            }
        }

        let extremeFloats: [Float] = [-10_000, -1, 0, 0.0005, 0.5, 0.9995, 1, 2, 10_000, .nan, .infinity, -.infinity]
        let viewports: [(Int, Int, CGFloat)] = [
            (1, 1, 1.0),
            (3, 5, 2.0),
            (390, 844, 3.0),
            (1179, 2556, 3.0),
            (2732, 2048, 2.0),
            (4096, 4096, 3.0)
        ]
        for iteration in 0..<250 {
            let (width, height, scale) = viewports[iteration % viewports.count]
            let useExtreme = iteration < 60
            let input = ParabolicDomeInput(
                enabled: true,
                progress: useExtreme ? extremeFloats[rng.nextInt(extremeFloats.count)] : rng.nextFloat(min: -0.2, max: 1.2),
                ringsReveal: useExtreme ? extremeFloats[rng.nextInt(extremeFloats.count)] : rng.nextFloat(min: -0.2, max: 1.2),
                innerGlowIntensity: useExtreme ? extremeFloats[rng.nextInt(extremeFloats.count)] : rng.nextFloat(min: 0, max: 1.5),
                offsetX: useExtreme ? extremeFloats[rng.nextInt(extremeFloats.count)] : rng.nextFloat(min: -600, max: 600),
                offsetY: useExtreme ? extremeFloats[rng.nextInt(extremeFloats.count)] : rng.nextFloat(min: -600, max: 600),
                apexBounce: useExtreme ? extremeFloats[rng.nextInt(extremeFloats.count)] : rng.nextFloat(min: -40, max: 40),
                rippleOffset: useExtreme ? extremeFloats[rng.nextInt(extremeFloats.count)] : rng.nextFloat(min: -40, max: 40),
                waveCenterNorm: useExtreme ? extremeFloats[rng.nextInt(extremeFloats.count)] : rng.nextFloat(min: -2, max: 2)
            )
            let logicalSize = CGSize(width: CGFloat(width) / scale, height: CGFloat(height) / scale)
            let uniforms = ParabolicDomeShaderUniforms(
                logicalSize: logicalSize,
                drawableWidth: width,
                drawableHeight: height,
                scale: scale,
                scheme: (iteration & 1) == 0 ? .light : .dark,
                increasedContrast: (iteration & 2) != 0,
                input: input
            )
            let domeRect = uniforms.conservativeDomeRect(drawableWidth: width, drawableHeight: height)
            XCTAssertGreaterThanOrEqual(domeRect.minX, 0)
            XCTAssertLessThanOrEqual(domeRect.minX, domeRect.maxX)
            XCTAssertLessThanOrEqual(domeRect.maxX, width)
            XCTAssertGreaterThanOrEqual(domeRect.minY, 0)
            XCTAssertLessThanOrEqual(domeRect.minY, domeRect.maxY)
            XCTAssertLessThanOrEqual(domeRect.maxY, height)

            let blurWidth = max(1, (width + 3) / 4)
            let blurHeight = max(1, (height + 3) / 4)
            let blurRects = uniforms.conservativeBlurRects(
                domeRect: domeRect,
                drawableWidth: width,
                drawableHeight: height,
                blurWidth: blurWidth,
                blurHeight: blurHeight
            )
            XCTAssertGreaterThanOrEqual(blurRects.passA.minX, 0)
            XCTAssertLessThanOrEqual(blurRects.passA.minX, blurRects.passA.maxX)
            XCTAssertLessThanOrEqual(blurRects.passA.maxX, blurWidth)
            XCTAssertGreaterThanOrEqual(blurRects.passA.minY, 0)
            XCTAssertLessThanOrEqual(blurRects.passA.minY, blurRects.passA.maxY)
            XCTAssertLessThanOrEqual(blurRects.passA.maxY, blurHeight)
            XCTAssertGreaterThanOrEqual(blurRects.passB.minX, 0)
            XCTAssertLessThanOrEqual(blurRects.passB.minX, blurRects.passB.maxX)
            XCTAssertLessThanOrEqual(blurRects.passB.maxX, blurWidth)
            XCTAssertGreaterThanOrEqual(blurRects.passB.minY, 0)
            XCTAssertLessThanOrEqual(blurRects.passB.minY, blurRects.passB.maxY)
            XCTAssertLessThanOrEqual(blurRects.passB.maxY, blurHeight)
            XCTAssertTrue(blurRects.passA.contains(blurRects.passB))
        }
    }

    func testWHO5CreateDecodesDeltaFieldsAndAnalyzePostsEmptyBody() async throws {
        let session = AuthSession(
            userID: "usr_who5",
            username: "hs05",
            name: "HS 05",
            token: "secret-who5-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            XCTAssertEqual(req.httpMethod, "POST")
            XCTAssertEqual(req.value(forHTTPHeaderField: "Authorization"), "Bearer secret-who5-token")
            if req.url?.path == "/api/assessments/who5" {
                let payload = """
                {
                  "assessment": {
                    "id": "who5_123",
                    "user_id": "usr_who5",
                    "q1": 2,
                    "q2": 3,
                    "q3": 2,
                    "q4": 1,
                    "q5": 3,
                    "total_score": 11,
                    "created_at": "2026-12-19T07:00:00+07:00"
                  },
                  "suggest_counselor": true,
                  "guidance_note": "Bạn nên nghỉ ngơi thêm.",
                  "previous_total_score": 19,
                  "previous_created_at": "2026-12-05T07:00:00+07:00",
                  "score_delta": -8,
                  "deteriorated": true
                }
                """.data(using: .utf8)!
                let response = HTTPURLResponse(url: req.url!, statusCode: 201, httpVersion: nil, headerFields: nil)!
                return (response, payload)
            }
            if req.url?.path == "/api/assessments/who5/who5_123/analyze" {
                let body = Self.readRequestBody(from: req)
                XCTAssertTrue(body == nil || body?.isEmpty == true)
                let payload = """
                {
                  "assessment_id": "who5_123",
                  "source": "ai",
                  "tone": "supportive",
                  "headline": "Mức năng lượng giảm đáng kể so với lần ghi nhận trước",
                  "summary": "Tổng điểm 11/25 giảm 8 điểm so với lần trước. Bạn có thể trò chuyện thêm với trợ lý AI khi sẵn sàng.",
                  "chat_opener": "Gần đây mình thấy tinh thần tụt khá nhiều nên muốn tâm sự thêm chút.",
                  "suggest_counselor": true,
                  "previous_total_score": 19,
                  "previous_created_at": "2026-12-05T07:00:00+07:00",
                  "score_delta": -8
                }
                """.data(using: .utf8)!
                let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
                return (response, payload)
            }
            XCTFail("Unexpected request path: \(req.url?.path ?? "")")
            let response = HTTPURLResponse(url: req.url!, statusCode: 404, httpVersion: nil, headerFields: nil)!
            return (response, Data())
        }

        let created = try await client.createWHO5(
            WHO5Request(q1: 2, q2: 3, q3: 2, q4: 1, q5: 3),
            for: session
        )
        XCTAssertEqual(created.assessment.id, "who5_123")
        XCTAssertEqual(created.previous_total_score, 19)
        XCTAssertEqual(created.score_delta, -8)
        XCTAssertEqual(created.deteriorated, true)

        let analysis = try await client.analyzeWHO5(assessmentID: created.assessment.id, for: session)
        XCTAssertEqual(analysis.assessment_id, "who5_123")
        XCTAssertEqual(analysis.source, "ai")
        XCTAssertEqual(analysis.resolvedTone, .supportive)
        XCTAssertEqual(analysis.score_delta, -8)
        XCTAssertTrue(analysis.suggest_counselor)
    }

    func testWHO5Cooldown429ExposesRetryAfterSecondsAndAITurnSendsWHO5AssessmentID() async throws {
        let session = AuthSession(
            userID: "usr_who5",
            username: "hs05",
            name: "HS 05",
            token: "secret-who5-token",
            serverHost: "http://localhost:8080"
        )

        MockURLProtocol.setHandler { req in
            if req.url?.path == "/api/assessments/who5" {
                let body = #"{"error":"who5 cooldown"}"#.data(using: .utf8)!
                let response = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 429,
                    httpVersion: nil,
                    headerFields: ["Retry-After": "10"]
                )!
                return (response, body)
            }
            let bodyData = try XCTUnwrap(Self.readRequestBody(from: req))
            let json = try JSONDecoder().decode([String: String].self, from: bodyData)
            XCTAssertEqual(json["who5_assessment_id"], "who5_123")
            XCTAssertEqual(json["message"], "Mình muốn nói chuyện thêm.")
            let payload = """
            {
              "session_id": "sess_1",
              "reply": "Mình đang lắng nghe bạn đây.",
              "level": "green",
              "flow": "auto",
              "turn": 1,
              "max_turns": 20,
              "turn_limit_reached": false,
              "suggest_counselor": false,
              "create_red_case": false
            }
            """.data(using: .utf8)!
            let response = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            return (response, payload)
        }

        do {
            _ = try await client.createWHO5(WHO5Request(q1: 3, q2: 3, q3: 3, q4: 3, q5: 3), for: session)
            XCTFail("Expected rate limited error")
        } catch let error as APIErr {
            XCTAssertTrue(error.isRateLimited)
            XCTAssertEqual(error.retryAfterSeconds, 10)
            XCTAssertTrue(error.localizedDescription.contains("10"))
        }

        let turn = try await client.aiTurn(
            AITurnRequest(
                session_id: "sess_1",
                turn_id: "turn_0",
                message: "Mình muốn nói chuyện thêm.",
                flow: "auto",
                ai_nickname: "Bạn đồng hành",
                who5_assessment_id: "who5_123"
            ),
            for: session
        )
        XCTAssertEqual(turn.session_id, "sess_1")
    }

    func testWHO5LocalFallbackBuilderProducesFormalNonDiagnosticCopyWithoutHotlines() {
        let lowAssessment = WHO5Assessment(
            id: "who5_low",
            user_id: "usr_1",
            q1: 1,
            q2: 2,
            q3: 1,
            q4: 1,
            q5: 2,
            total_score: 7,
            created_at: "2026-12-19T07:00:00+07:00"
        )
        let lowResult = WHO5Result(
            assessment: lowAssessment,
            suggest_counselor: true,
            guidance_note: "",
            previous_total_score: 16,
            previous_created_at: "2026-12-05T07:00:00+07:00",
            score_delta: -9,
            deteriorated: true
        )
        let fallback = WHO5LocalFallbackBuilder.build(from: lowResult)
        XCTAssertEqual(fallback.source, "fallback")
        XCTAssertEqual(fallback.resolvedTone, .supportive)
        XCTAssertTrue(fallback.suggest_counselor)
        XCTAssertEqual(fallback.score_delta, -9)
        XCTAssertFalse(fallback.headline.isEmpty)
        XCTAssertFalse(fallback.summary.isEmpty)
        XCTAssertFalse(fallback.chat_opener.isEmpty)
        XCTAssertFalse(fallback.summary.contains("111"))
        XCTAssertFalse(fallback.summary.contains("113"))
        XCTAssertFalse(fallback.headline.contains("111"))
        XCTAssertFalse(fallback.headline.contains("113"))

        let lockedFallback = WHO5LocalFallbackBuilder.build(
            from: lowResult,
            includeHistoricalComparison: false
        )
        XCTAssertNil(lockedFallback.score_delta)
        XCTAssertNil(lockedFallback.previous_total_score)
        XCTAssertNil(lockedFallback.previous_created_at)
        XCTAssertFalse(lockedFallback.headline.contains("lần trước"))
        XCTAssertFalse(lockedFallback.summary.contains("lần trước"))
    }

    private static func waitForSemaphore(
        _ semaphore: DispatchSemaphore,
        timeoutSeconds: TimeInterval = 2
    ) async -> DispatchTimeoutResult {
        await withCheckedContinuation { continuation in
            DispatchQueue.global(qos: .userInitiated).async {
                let result = semaphore.wait(timeout: .now() + timeoutSeconds)
                continuation.resume(returning: result)
            }
        }
    }

    private static func readRequestBody(from request: URLRequest) -> Data? {
        if let body = request.httpBody {
            return body
        }
        guard let stream = request.httpBodyStream else { return nil }
        stream.open()
        defer { stream.close() }
        var collected = Data()
        var buffer = [UInt8](repeating: 0, count: 4096)
        while stream.hasBytesAvailable {
            let bytesRead = stream.read(&buffer, maxLength: buffer.count)
            if bytesRead > 0 {
                collected.append(buffer, count: bytesRead)
            } else {
                break
            }
        }
        return collected
    }
}
