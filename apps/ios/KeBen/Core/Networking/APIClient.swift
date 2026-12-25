import Foundation
import os
#if canImport(UIKit)
import UIKit
#endif

enum APIErr: LocalizedError, Equatable, Sendable {
    case badURL
    case network(URLError.Code)
    case server(Int, String)
    case rateLimited(String, retryAfter: Int?)
    case profanityBlocked(String)
    case decode

    var isNetworkError: Bool {
        if case .network = self { return true }
        return false
    }

    static func isNetworkFailure(_ error: Error) -> Bool {
        if error is URLError { return true }
        if let apiError = error as? APIErr { return apiError.isNetworkError }
        return false
    }

    var isRateLimited: Bool {
        switch self {
        case .rateLimited, .server(429, _): return true
        default: return false
        }
    }

    var retryAfterSeconds: Int? {
        if case .rateLimited(_, let retryAfter) = self {
            return retryAfter
        }
        return nil
    }

    var errorDescription: String? {
        switch self {
        case .badURL:
            return "Địa chỉ máy chủ không hợp lệ."
        case .network(let code):
            switch code {
            case .timedOut:
                return "Máy chủ phản hồi quá chậm. Vui lòng thử lại."
            case .notConnectedToInternet, .dataNotAllowed:
                return "Không có kết nối mạng. Kiểm tra Wi-Fi hoặc dữ liệu di động rồi thử lại."
            case .networkConnectionLost:
                return "Kết nối mạng bị gián đoạn. Vui lòng thử lại."
            default:
                return "Không thể kết nối tới máy chủ. Kiểm tra mạng rồi thử lại."
            }
        case .profanityBlocked:
            return "Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi."
        case .decode:
            return "Phản hồi từ máy chủ không đúng định dạng."
        case .rateLimited(let message, let retryAfter):
            return Self.rateLimitedMessage(for: message, retryAfter: retryAfter)
        case .server(429, let message):
            return Self.rateLimitedMessage(for: message, retryAfter: nil)
        case .server(_, "invalid username or password"):
            return "Tên đăng nhập hoặc mật khẩu không đúng."
        case .server(401, _):
            return "Phiên đăng nhập đã hết hạn."
        case .server(400, let message):
            return Self.validationMessage(for: message)
        case .server(403, let message):
            if message == "account disabled" {
                return "Tài khoản này đã tạm khóa. Hãy liên hệ nhà trường để được hỗ trợ."
            }
            if message.contains("cannot accept own friend request") {
                return "Bạn không thể tự chấp nhận lời mời do mình gửi."
            }
            if message.contains("friendship is not accepted") {
                return "Hai bạn chưa phải bạn bè."
            }
            if message.contains("cannot recall another user's message") {
                return "Bạn chỉ có thể thu hồi tin nhắn do chính mình gửi."
            }
            return "Bạn không có quyền thực hiện thao tác này."
        case .server(404, let message):
            if message.contains("friend not found") {
                return "Không tìm thấy người dùng với mã kết bạn này."
            }
            return "Không tìm thấy dữ liệu yêu cầu."
        case .server(409, "chat turn in progress"):
            return "Lượt trước đang được xử lý. Bạn có thể gửi lại sau giây lát."
        case .server(409, "chat turn ID already used"):
            return "Mã tin nhắn đã được dùng. Bạn có thể bấm Gửi lại."
        case .server(409, "chat session interrupted"):
            return "Phiên đã bị gián đoạn. Bạn có thể bắt đầu phiên mới."
        case .server(409, let message):
            if message.contains("already friends") || message.contains("friendship already accepted") {
                return "Hai bạn đã là bạn bè rồi."
            }
            if message.contains("friend request already pending") {
                return "Lời mời kết bạn đang chờ phản hồi."
            }
            if message.contains("cannot react to recalled message") {
                return "Tin nhắn đã được thu hồi nên không thể thả biểu cảm."
            }
            return message.contains("username")
                ? "Tên đăng nhập này đã được sử dụng. Hãy chọn tên khác."
                : "Dữ liệu bị trùng lặp. Vui lòng thử lại."
        case .server(413, _):
            return "Tệp đính kèm vượt quá dung lượng cho phép (tối đa 5 MB)."
        case .server(503, let message):
            if message.lowercased().contains("ai companion") {
                return "Trợ lý hiện đang bận. Vui lòng thử lại sau ít phút."
            }
            return "Hệ thống hiện đang bận. Vui lòng thử lại sau ít phút."
        case .server:
            return "Đã có lỗi xảy ra từ máy chủ. Vui lòng thử lại."
        }
    }

    private static func rateLimitedMessage(for message: String, retryAfter: Int?) -> String {
        let normalized = message.lowercased()
        if normalized.contains("passcode temporarily locked") {
            guard let retryAfter, retryAfter > 0 else {
                return "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau ít phút."
            }
            if retryAfter < 60 {
                return "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau \(retryAfter) giây."
            }
            if retryAfter >= 3600 && retryAfter % 3600 == 0 {
                return "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau \(retryAfter / 3600) giờ."
            }
            let minutes = Int(ceil(Double(retryAfter) / 60.0))
            return "Nhập sai mã khóa quá nhiều lần. Vui lòng thử lại sau \(minutes) phút."
        }
        if normalized.contains("who5 cooldown") || normalized.contains("who5 analyze cooldown") {
            if let retryAfter, retryAfter > 0 {
                return "Vui lòng đợi \(retryAfter) giây trước khi đánh giá lại."
            }
            return "Vui lòng đợi một lát trước khi đánh giá lại."
        }
        if normalized.contains("duplicate message") {
            return "Bạn vừa gửi nội dung giống hệt. Chờ vài giây rồi gửi lại nhé."
        }
        if normalized.contains("sending too fast") {
            if let retryAfter, retryAfter > 0, retryAfter <= 15 {
                return "Bạn đang nhắn hơi nhanh. Chờ \(retryAfter) giây rồi gửi tiếp nhé."
            }
            return "Bạn đang nhắn hơi nhanh. Chờ vài giây rồi gửi tiếp nhé."
        }
        if let retryAfter, retryAfter > 0, retryAfter <= 15 {
            return "Bạn thao tác quá nhanh. Chờ \(retryAfter) giây rồi thử lại nhé."
        }
        return "Bạn thao tác quá nhiều lần. Vui lòng chờ một chút rồi thử lại."
    }

    private static func validationMessage(for message: String) -> String {
        let normalized = message.lowercased()
        if normalized.contains("reply target unavailable") {
            return "Tin nhắn gốc không còn để trả lời. Bạn có thể sửa và gửi lại."
        }
        if normalized.contains("recall window expired") {
            return "Chỉ có thể thu hồi tin nhắn trong vòng 15 phút sau khi gửi."
        }
        if normalized.contains("invalid characters") {
            return normalized.contains("message body")
                ? "Tin nhắn chứa ký tự không hợp lệ."
                : "Nội dung chứa ký tự không hợp lệ."
        }
        if normalized.contains("invite code") {
            return "Mã mời trường không hợp lệ hoặc đã hết hạn."
        }
        if normalized.contains("invite_code") {
            return "Vui lòng nhập mã mời của trường."
        }
        if normalized.contains("username") {
            return "Tên đăng nhập cần 3–32 ký tự (chữ không dấu, số, . _ -)."
        }
        if normalized.contains("invalid current passcode") {
            return "Mã khóa hiện tại không đúng."
        }
        if normalized.contains("passcode") {
            return "Mã khóa cần đúng 4 chữ số."
        }
        if normalized.contains("password") {
            return "Mật khẩu cần từ 6 ký tự đến tối đa 72 byte UTF-8."
        }
        if normalized.contains("only closed cases can be reopened") {
            return "Chỉ có thể mở lại hồ sơ đã đóng."
        }
        if normalized.contains("only closed cases can be deleted") {
            return "Chỉ có thể xóa hồ sơ đã đóng."
        }
        if normalized.contains("confirm_case_code") {
            return "Mã hồ sơ xác nhận không khớp."
        }
        if normalized.contains("transition") {
            return "Hồ sơ đã đóng nên không thể cập nhật thêm."
        }
        if normalized.contains("quick_report_label") || normalized.contains("ai_nickname") {
            return "Tên tùy chỉnh tối đa 40 ký tự."
        }
        if normalized.contains("cannot add yourself") {
            return "Bạn không thể tự kết bạn với chính mình."
        }
        if normalized.contains("cannot accept own friend request") {
            return "Bạn không thể tự chấp nhận lời mời do mình gửi."
        }
        if normalized.contains("already friends") {
            return "Hai bạn đã là bạn bè rồi."
        }
        if normalized.contains("friend request already pending") {
            return "Lời mời kết bạn đang chờ phản hồi."
        }
        if normalized.contains("friend not found") {
            return "Không tìm thấy người dùng với mã kết bạn này."
        }
        if normalized.contains("friend_code") || normalized.contains("friend code") {
            return "Mã kết bạn không hợp lệ."
        }
        if normalized.contains("maximum friendships") {
            return "Đã đạt giới hạn số lượng bạn bè."
        }
        if normalized.contains("maximum attachments") {
            return "Hồ sơ đã đạt số lượng tệp đính kèm tối đa."
        }
        if normalized.contains("mime_type") || normalized.contains("attachment content type") {
            return "Định dạng tệp không được hỗ trợ."
        }
        if normalized.contains("name") {
            return "Tên hiển thị tối đa 120 ký tự."
        }
        if normalized.contains("invalid json") {
            return "Dữ liệu gửi lên không đúng định dạng."
        }
        if normalized.contains("1 to 2000") || normalized.contains("message must be at most") {
            return "Tin nhắn tối đa 2.000 ký tự."
        }
        if normalized.contains("message body") || normalized.contains("body is required") {
            return "Vui lòng nhập nội dung tin nhắn."
        }
        return "Thông tin gửi lên chưa hợp lệ. Vui lòng kiểm tra lại."
    }
}

private struct ErrorBody: Decodable {
    let error: String?
    let code: String?
}

private struct CaseMessageRequest: Encodable {
    let body: String
}

private struct CloseCaseRequest: Encodable {
    let note: String
}

private struct ReopenCaseRequest: Encodable {
    let note: String
    let imminent_danger: Bool
}

private struct DeleteCaseRequest: Encodable {
    let confirm_case_code: String
}

private struct AttachmentMetadataRequest: Encodable {
    let mime_type: String
    let metadata_note: String
    let sha256_hash: String
    let sensitive_under_18: Bool
}

private struct FriendRequestBody: Encodable {
    let friend_code: String
}

private struct FriendMessageRequest: Encodable {
    let body: String
    let reply_to_message_id: String?
}

private struct FriendReactionRequest: Encodable {
    let emoji: String
}

private struct FriendTypingRequest: Encodable {
    let is_typing: Bool
}

private final class ReusableCodecPool<Codec>: @unchecked Sendable {
    private let lock = NSLock()
    private var available: [Codec] = []
    private let makeCodec: @Sendable () -> Codec
    private let maxCount: Int

    init(maxCount: Int = 4, makeCodec: @escaping @Sendable () -> Codec) {
        self.maxCount = maxCount
        self.makeCodec = makeCodec
    }

    func withCodec<Result>(_ body: (Codec) throws -> Result) rethrows -> Result {
        let codec: Codec = lock.withLock {
            available.popLast()
        } ?? makeCodec()
        defer {
            lock.withLock {
                if available.count < maxCount {
                    available.append(codec)
                }
            }
        }
        return try body(codec)
    }
}

final class SharedJSONCodec: Sendable {
    static let shared = SharedJSONCodec()
    static let persistence = SharedJSONCodec()

    @MainActor private static let mainEncoder = JSONEncoder()
    @MainActor private static let mainDecoder = JSONDecoder()

    private let encoderPool: ReusableCodecPool<JSONEncoder>
    private let decoderPool: ReusableCodecPool<JSONDecoder>

    init(
        configureEncoder: (@Sendable (JSONEncoder) -> Void)? = nil,
        configureDecoder: (@Sendable (JSONDecoder) -> Void)? = nil
    ) {
        self.encoderPool = ReusableCodecPool {
            let encoder = JSONEncoder()
            configureEncoder?(encoder)
            return encoder
        }
        self.decoderPool = ReusableCodecPool {
            let decoder = JSONDecoder()
            configureDecoder?(decoder)
            return decoder
        }
    }

    func encode<Value: Encodable & Sendable>(_ value: Value) throws -> Data {
        try encoderPool.withCodec { encoder in
            try encoder.encode(value)
        }
    }

    func decode<Value: Decodable & Sendable>(_ type: Value.Type, from data: Data) throws -> Value {
        try decoderPool.withCodec { decoder in
            try decoder.decode(type, from: data)
        }
    }

    @MainActor
    static func encodeOnMainActor<Value: Encodable>(_ value: Value) throws -> Data {
        try mainEncoder.encode(value)
    }

    @MainActor
    static func decodeOnMainActor<Value: Decodable>(_ type: Value.Type, from data: Data) throws -> Value {
        try mainDecoder.decode(type, from: data)
    }
}

private actor ETagCache {
    private final class Node {
        let key: String
        var etag: String
        var estimatedCostBytes: Int
        var decodedValue: any Sendable
        var prevKey: String?
        var nextKey: String?

        init(key: String, etag: String, estimatedCostBytes: Int, decodedValue: any Sendable) {
            self.key = key
            self.etag = etag
            self.estimatedCostBytes = estimatedCostBytes
            self.decodedValue = decodedValue
        }
    }

    struct LookupSnapshot: Sendable {
        let etag: String?
        let epoch: UInt64
    }

    struct EntrySnapshot: Sendable {
        let etag: String
        let decodedValue: any Sendable
    }

    private var activeToken: String?
    private var revokedTokens: [String] = []
    private var mutationEpoch: UInt64 = 0
    private var resetEpoch: UInt64 = 0
    private var invalidatedPathEpochs: [String: UInt64] = [:]
    private var invalidatedPrefixEpochs: [String: UInt64] = [:]
    private var nodes: [String: Node] = [:]
    private var headKey: String?
    private var tailKey: String?
    private var totalBytes = 0
    private let maxEntries = 64
    private let maxTotalBytes = 6 * 1024 * 1024
    private let maxInvalidationEntries = 128
    private let maxRevokedTokens = 32

    private func recordRevokedToken(_ token: String) {
        if let existingIndex = revokedTokens.firstIndex(of: token) {
            revokedTokens.remove(at: existingIndex)
        }
        revokedTokens.append(token)
        if revokedTokens.count > maxRevokedTokens {
            revokedTokens.removeFirst(revokedTokens.count - maxRevokedTokens)
        }
    }

    private func resetStorage(activeToken: String?) {
        mutationEpoch &+= 1
        resetEpoch = mutationEpoch
        nodes.removeAll()
        headKey = nil
        tailKey = nil
        totalBytes = 0
        invalidatedPathEpochs.removeAll()
        invalidatedPrefixEpochs.removeAll()
        self.activeToken = activeToken
        if let activeToken {
            revokedTokens.removeAll { $0 == activeToken }
        }
    }

    private func isEpochValid(_ expectedEpoch: UInt64, for key: String) -> Bool {
        guard expectedEpoch >= resetEpoch else { return false }
        if let urlPath = URL(string: key)?.path,
           let pathEpoch = invalidatedPathEpochs[urlPath],
           expectedEpoch < pathEpoch {
            return false
        }
        for (substring, prefixEpoch) in invalidatedPrefixEpochs where expectedEpoch < prefixEpoch {
            if key.contains(substring) {
                return false
            }
        }
        return true
    }

    private func pruneInvalidationMapIfNeeded(_ map: inout [String: UInt64]) {
        guard map.count > maxInvalidationEntries else { return }
        let sorted = map.sorted { $0.value < $1.value }
        let removeCount = map.count - (maxInvalidationEntries / 2)
        for index in 0..<removeCount {
            let entry = sorted[index]
            if entry.value > resetEpoch {
                resetEpoch = entry.value
            }
            map.removeValue(forKey: entry.key)
        }
    }

    private func moveToHead(_ node: Node) {
        let key = node.key
        if headKey == key {
            return
        }
        let prev = node.prevKey
        let next = node.nextKey
        if let prev, let prevNode = nodes[prev] {
            prevNode.nextKey = next
        }
        if let next, let nextNode = nodes[next] {
            nextNode.prevKey = prev
        }
        if tailKey == key {
            tailKey = prev
        }
        node.prevKey = nil
        node.nextKey = headKey
        if let currentHead = headKey, let headNode = nodes[currentHead] {
            headNode.prevKey = key
        }
        headKey = key
        if tailKey == nil {
            tailKey = key
        }
    }

    private func insertAtHead(_ node: Node) {
        let key = node.key
        node.prevKey = nil
        node.nextKey = headKey
        if let currentHead = headKey, let headNode = nodes[currentHead] {
            headNode.prevKey = key
        }
        headKey = key
        if tailKey == nil {
            tailKey = key
        }
        nodes[key] = node
        totalBytes += node.estimatedCostBytes
    }

    private func unlinkAndRemove(for key: String) {
        guard let removed = nodes.removeValue(forKey: key) else { return }
        let prev = removed.prevKey
        let next = removed.nextKey
        if let prev, let prevNode = nodes[prev] {
            prevNode.nextKey = next
        } else {
            headKey = next
        }
        if let next, let nextNode = nodes[next] {
            nextNode.prevKey = prev
        } else {
            tailKey = prev
        }
        totalBytes = max(0, totalBytes - removed.estimatedCostBytes)
    }

    func prepareLookup(for key: String, token: String) -> LookupSnapshot? {
        if revokedTokens.contains(token) {
            return nil
        }
        if activeToken == nil {
            activeToken = token
            return LookupSnapshot(etag: nil, epoch: mutationEpoch)
        }
        guard activeToken == token else { return nil }
        guard let node = nodes[key] else {
            return LookupSnapshot(etag: nil, epoch: mutationEpoch)
        }
        moveToHead(node)
        return LookupSnapshot(etag: node.etag, epoch: mutationEpoch)
    }

    func entry(for key: String, token: String, expectedEpoch: UInt64) -> EntrySnapshot? {
        guard activeToken == token,
              isEpochValid(expectedEpoch, for: key),
              let node = nodes[key] else {
            return nil
        }
        moveToHead(node)
        return EntrySnapshot(etag: node.etag, decodedValue: node.decodedValue)
    }

    func updateETag(_ refreshedETag: String, for key: String, token: String, expectedEpoch: UInt64) {
        guard activeToken == token,
              isEpochValid(expectedEpoch, for: key),
              let node = nodes[key] else {
            return
        }
        node.etag = refreshedETag
        moveToHead(node)
    }

    func store(
        etag: String,
        decodedValue: any Sendable,
        costBytes: Int,
        for key: String,
        token: String,
        expectedEpoch: UInt64
    ) {
        guard activeToken == token, isEpochValid(expectedEpoch, for: key) else { return }
        unlinkAndRemove(for: key)
        let normalizedCost = max(0, costBytes)
        guard normalizedCost <= maxTotalBytes else { return }
        while !nodes.isEmpty && (nodes.count >= maxEntries || totalBytes + normalizedCost > maxTotalBytes) {
            guard let oldestKey = tailKey else { break }
            unlinkAndRemove(for: oldestKey)
        }
        let node = Node(
            key: key,
            etag: etag,
            estimatedCostBytes: normalizedCost,
            decodedValue: decodedValue
        )
        insertAtHead(node)
    }

    func clearOnMemoryWarning() {
        mutationEpoch &+= 1
        resetEpoch = mutationEpoch
        nodes.removeAll()
        headKey = nil
        tailKey = nil
        totalBytes = 0
        invalidatedPathEpochs.removeAll()
        invalidatedPrefixEpochs.removeAll()
    }

    func remove(for key: String, token: String, expectedEpoch: UInt64) {
        guard activeToken == token, isEpochValid(expectedEpoch, for: key) else { return }
        unlinkAndRemove(for: key)
    }

    func removeAll(containing substring: String) {
        mutationEpoch &+= 1
        invalidatedPrefixEpochs[substring] = mutationEpoch
        pruneInvalidationMapIfNeeded(&invalidatedPrefixEpochs)
        let matchingKeys = nodes.keys.filter { $0.contains(substring) }
        for key in matchingKeys {
            unlinkAndRemove(for: key)
        }
    }

    func removeMatchingPath(_ path: String) {
        mutationEpoch &+= 1
        invalidatedPathEpochs[path] = mutationEpoch
        pruneInvalidationMapIfNeeded(&invalidatedPathEpochs)
        let matchingKeys = nodes.keys.filter { key in
            guard let urlPath = URL(string: key)?.path else { return false }
            return urlPath == path
        }
        for key in matchingKeys {
            unlinkAndRemove(for: key)
        }
    }

    func clear(matchingToken: String? = nil, activatingToken: String? = nil) {
        if let matchingToken {
            recordRevokedToken(matchingToken)
            if activeToken == matchingToken {
                resetStorage(activeToken: activatingToken)
            } else if let activatingToken {
                resetStorage(activeToken: activatingToken)
            }
            return
        }
        if let activatingToken {
            if let previous = activeToken, previous != activatingToken {
                recordRevokedToken(previous)
            }
            resetStorage(activeToken: activatingToken)
            return
        }
        revokedTokens.removeAll()
        resetStorage(activeToken: nil)
    }
}

private actor InFlightGETCoordinator {
    private final class Flight {
        let key: String
        let generation: UInt64
        var waiters: [UUID: CheckedContinuation<any Sendable, Error>] = [:]
        var task: Task<Void, Never>?

        init(key: String, generation: UInt64) {
            self.key = key
            self.generation = generation
        }
    }

    private var nextGeneration: UInt64 = 0
    private var activeGenerationByKey: [String: UInt64] = [:]
    private var flightsByGeneration: [UInt64: Flight] = [:]

    func execute(
        for key: String,
        operation: @escaping @Sendable () async throws -> any Sendable
    ) async throws -> any Sendable {
        try Task.checkCancellation()
        let generation: UInt64
        if let activeGeneration = activeGenerationByKey[key],
           flightsByGeneration[activeGeneration] != nil {
            generation = activeGeneration
        } else {
            nextGeneration &+= 1
            let createdGeneration = nextGeneration
            let created = Flight(key: key, generation: createdGeneration)
            flightsByGeneration[createdGeneration] = created
            activeGenerationByKey[key] = createdGeneration
            let priority = Task.currentPriority
            created.task = Task<Void, Never>.detached(priority: priority) { [weak self] in
                let outcome: Result<any Sendable, Error>
                do {
                    outcome = .success(try await operation())
                } catch {
                    outcome = .failure(error)
                }
                await self?.completeFlight(generation: createdGeneration, outcome: outcome)
            }
            generation = createdGeneration
        }

        let waiterID = UUID()
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                self.registerWaiter(id: waiterID, generation: generation, continuation: continuation)
            }
        } onCancel: {
            Task {
                await self.cancelWaiter(id: waiterID, generation: generation)
            }
        }
    }

    private func registerWaiter(
        id: UUID,
        generation: UInt64,
        continuation: CheckedContinuation<any Sendable, Error>
    ) {
        guard let flight = flightsByGeneration[generation] else {
            continuation.resume(throwing: CancellationError())
            return
        }
        if Task.isCancelled {
            continuation.resume(throwing: CancellationError())
            if flight.waiters.isEmpty {
                cancelFlight(generation: generation)
            }
            return
        }
        flight.waiters[id] = continuation
    }

    private func cancelWaiter(id: UUID, generation: UInt64) {
        guard let flight = flightsByGeneration[generation],
              let continuation = flight.waiters.removeValue(forKey: id) else {
            return
        }
        continuation.resume(throwing: CancellationError())
        if flight.waiters.isEmpty {
            cancelFlight(generation: generation)
        }
    }

    private func cancelFlight(generation: UInt64) {
        guard let flight = flightsByGeneration.removeValue(forKey: generation) else { return }
        if activeGenerationByKey[flight.key] == generation {
            activeGenerationByKey.removeValue(forKey: flight.key)
        }
        flight.task?.cancel()
        flight.task = nil
        let waiters = flight.waiters
        flight.waiters.removeAll()
        for continuation in waiters.values {
            continuation.resume(throwing: CancellationError())
        }
    }

    private func completeFlight(generation: UInt64, outcome: Result<any Sendable, Error>) {
        guard let flight = flightsByGeneration.removeValue(forKey: generation) else { return }
        if activeGenerationByKey[flight.key] == generation {
            activeGenerationByKey.removeValue(forKey: flight.key)
        }
        flight.task = nil
        let waiters = flight.waiters
        flight.waiters.removeAll()
        for continuation in waiters.values {
            continuation.resume(with: outcome)
        }
    }

    func cancelAll(matchingToken: String? = nil) {
        let tokenPrefix = matchingToken.map { "Bearer \($0)|" }
        let generationsToCancel: [UInt64]
        if let tokenPrefix {
            generationsToCancel = flightsByGeneration.values
                .filter { $0.key.hasPrefix(tokenPrefix) }
                .map(\.generation)
        } else {
            generationsToCancel = Array(flightsByGeneration.keys)
        }
        for generation in generationsToCancel {
            cancelFlight(generation: generation)
        }
        if let tokenPrefix {
            let matchingKeys = activeGenerationByKey.keys.filter { $0.hasPrefix(tokenPrefix) }
            for key in matchingKeys {
                activeGenerationByKey.removeValue(forKey: key)
            }
        } else {
            activeGenerationByKey.removeAll()
        }
    }

    func invalidateAll(containing substring: String) {
        let matching = activeGenerationByKey.keys.filter { $0.contains(substring) }
        for key in matching {
            activeGenerationByKey.removeValue(forKey: key)
        }
    }

    func invalidateMatchingPath(_ path: String) {
        let matching = activeGenerationByKey.keys.filter { key in
            guard let urlPart = key.split(separator: "|", maxSplits: 1).last,
                  let urlPath = URL(string: String(urlPart))?.path else {
                return false
            }
            return urlPath == path
        }
        for key in matching {
            activeGenerationByKey.removeValue(forKey: key)
        }
    }
}

private enum SSEParserConstants {
    static let maxRetainedBufferBytes = 16_384
    static let fieldID: [UInt8] = [0x69, 0x64]
    static let fieldEvent: [UInt8] = [0x65, 0x76, 0x65, 0x6E, 0x74]
    static let fieldData: [UInt8] = [0x64, 0x61, 0x74, 0x61]
}

private struct SSEFrameParser<Event: Sendable>: Sendable {
    private let maxLineBytes: Int
    private let maxEventDataBytes: Int
    private let decodeEvent: @Sendable (Data, String) -> Event?

    private var lineBuffer: [UInt8] = []
    private var currentEventType = ""
    private var currentEventID: String?
    private var dataBuffer = Data()
    private var peakDataBufferBytes = 0
    private var hasDataLine = false
    private var accumulatedDataBytes = 0
    private var oversizedLine = false
    private var discardingOversizedEvent = false
    private var pendingCR = false
    private(set) var lastEventID: String?

    init(
        maxLineBytes: Int,
        maxEventDataBytes: Int,
        lastEventID: String? = nil,
        decodeEvent: @escaping @Sendable (Data, String) -> Event?
    ) {
        self.maxLineBytes = maxLineBytes
        self.maxEventDataBytes = maxEventDataBytes
        self.lastEventID = lastEventID
        self.decodeEvent = decodeEvent
    }

    var lineBufferCapacity: Int { lineBuffer.capacity }
    var dataBufferCapacity: Int { peakDataBufferBytes }

    mutating func consume(byte: UInt8) -> (id: String?, event: Event)? {
        if pendingCR {
            pendingCR = false
            if byte == 0x0A {
                return nil
            }
        }
        if byte == 0x0D || byte == 0x0A {
            if byte == 0x0D {
                pendingCR = true
            }
            if oversizedLine {
                clearLineBuffer()
                oversizedLine = false
                markEventOversized()
                return nil
            }
            let frame = processLineBytes(lineBuffer[...])
            clearLineBuffer()
            return frame
        }
        if !oversizedLine {
            if lineBuffer.count < maxLineBytes {
                lineBuffer.append(byte)
            } else {
                clearLineBuffer()
                oversizedLine = true
            }
        }
        return nil
    }

    mutating func consume(chunk: Data) -> [(id: String?, event: Event)] {
        guard !chunk.isEmpty else { return [] }
        var frames: [(id: String?, event: Event)] = []
        var cursor = chunk.startIndex
        let end = chunk.endIndex

        if pendingCR && cursor < end {
            pendingCR = false
            if chunk[cursor] == 0x0A {
                cursor = chunk.index(after: cursor)
            }
        }

        while cursor < end {
            guard let newlineIndex = chunk[cursor..<end].firstIndex(where: { $0 == 0x0A || $0 == 0x0D }) else {
                let remaining = chunk[cursor..<end]
                if !oversizedLine {
                    if lineBuffer.count + remaining.count <= maxLineBytes {
                        lineBuffer.append(contentsOf: remaining)
                    } else {
                        clearLineBuffer()
                        oversizedLine = true
                    }
                }
                break
            }

            let segment = chunk[cursor..<newlineIndex]
            if oversizedLine {
                clearLineBuffer()
                oversizedLine = false
                markEventOversized()
            } else if lineBuffer.isEmpty {
                if segment.count <= maxLineBytes {
                    if let frame = processLineBytes(segment) {
                        frames.append(frame)
                    }
                } else {
                    markEventOversized()
                }
            } else if lineBuffer.count + segment.count <= maxLineBytes {
                lineBuffer.append(contentsOf: segment)
                let frame = processLineBytes(lineBuffer[...])
                clearLineBuffer()
                if let frame {
                    frames.append(frame)
                }
            } else {
                clearLineBuffer()
                markEventOversized()
            }

            cursor = chunk.index(after: newlineIndex)
            if chunk[newlineIndex] == 0x0D {
                if cursor < end && chunk[cursor] == 0x0A {
                    cursor = chunk.index(after: cursor)
                } else if cursor == end {
                    pendingCR = true
                }
            }
        }
        return frames
    }

    mutating func flush() -> (id: String?, event: Event)? {
        pendingCR = false
        if oversizedLine {
            clearLineBuffer()
            oversizedLine = false
            resetPendingEvent()
            return nil
        }
        if !lineBuffer.isEmpty {
            let frame = processLineBytes(lineBuffer[...])
            clearLineBuffer()
            if let frame {
                return frame
            }
        }
        clearLineBuffer()
        oversizedLine = false
        return dispatchPendingEvent()
    }

    private mutating func processLineBytes<Bytes: RandomAccessCollection>(
        _ line: Bytes
    ) -> (id: String?, event: Event)? where Bytes.Element == UInt8 {
        if line.isEmpty {
            if discardingOversizedEvent {
                resetPendingEvent()
                return nil
            }
            return dispatchPendingEvent()
        }
        if discardingOversizedEvent {
            return nil
        }
        if line[line.startIndex] == 0x3A {
            return nil
        }

        let fieldSlice: Bytes.SubSequence
        let valueSlice: Bytes.SubSequence
        if let colonIndex = line.firstIndex(of: 0x3A) {
            fieldSlice = line[..<colonIndex]
            let afterColon = line.index(after: colonIndex)
            if afterColon < line.endIndex && line[afterColon] == 0x20 {
                valueSlice = line[line.index(after: afterColon)...]
            } else {
                valueSlice = line[afterColon...]
            }
        } else {
            fieldSlice = line[line.startIndex..<line.endIndex]
            valueSlice = line[line.endIndex..<line.endIndex]
        }

        if fieldSlice.elementsEqual(SSEParserConstants.fieldID) {
            if !valueSlice.contains(0x00) {
                currentEventID = String(decoding: valueSlice, as: UTF8.self)
            }
        } else if fieldSlice.elementsEqual(SSEParserConstants.fieldEvent) {
            currentEventType = String(decoding: valueSlice, as: UTF8.self)
        } else if fieldSlice.elementsEqual(SSEParserConstants.fieldData) {
            let extraByte = hasDataLine ? 1 : 0
            if accumulatedDataBytes + extraByte + valueSlice.count <= maxEventDataBytes {
                accumulatedDataBytes += extraByte + valueSlice.count
                if hasDataLine {
                    dataBuffer.append(0x0A)
                } else {
                    hasDataLine = true
                }
                dataBuffer.append(contentsOf: valueSlice)
                if dataBuffer.count > peakDataBufferBytes {
                    peakDataBufferBytes = dataBuffer.count
                }
            } else {
                markEventOversized()
            }
        }
        return nil
    }

    private mutating func dispatchPendingEvent() -> (id: String?, event: Event)? {
        defer { resetPendingEvent() }
        guard !discardingOversizedEvent, hasDataLine else { return nil }
        guard let decoded = decodeEvent(dataBuffer, currentEventType) else {
            return nil
        }
        if let eventID = currentEventID {
            lastEventID = eventID
        }
        return (id: currentEventID ?? lastEventID, event: decoded)
    }

    private mutating func markEventOversized() {
        resetPendingEvent()
        discardingOversizedEvent = true
    }

    private mutating func clearLineBuffer() {
        lineBuffer.removeAll(keepingCapacity: lineBuffer.capacity <= SSEParserConstants.maxRetainedBufferBytes)
    }

    private mutating func clearDataBuffer() {
        if peakDataBufferBytes > SSEParserConstants.maxRetainedBufferBytes {
            dataBuffer = Data()
            peakDataBufferBytes = 0
        } else {
            dataBuffer.removeAll(keepingCapacity: true)
        }
    }

    private mutating func resetPendingEvent() {
        currentEventType = ""
        currentEventID = nil
        clearDataBuffer()
        hasDataLine = false
        accumulatedDataBytes = 0
        discardingOversizedEvent = false
    }
}

struct FriendSSEFrame: Equatable, Sendable {
    let id: String?
    let event: FriendSSEEvent
}

struct FriendSSEParser: Sendable {
    private static let maxLineBytes = 256 * 1024
    private static let maxEventDataBytes = 512 * 1024

    private var frameParser: SSEFrameParser<FriendSSEEvent>

    var lastEventID: String? { frameParser.lastEventID }
    var lineBufferCapacity: Int { frameParser.lineBufferCapacity }
    var dataBufferCapacity: Int { frameParser.dataBufferCapacity }

    init(lastEventID: String? = nil) {
        self.frameParser = SSEFrameParser(
            maxLineBytes: Self.maxLineBytes,
            maxEventDataBytes: Self.maxEventDataBytes,
            lastEventID: lastEventID,
            decodeEvent: { data, eventType in
                guard let decoded = try? SharedJSONCodec.shared.decode(FriendSSEEvent.self, from: data) else {
                    return nil
                }
                if decoded.type.isEmpty && !eventType.isEmpty {
                    return FriendSSEEvent(
                        type: eventType,
                        friendship_id: decoded.friendship_id,
                        action: decoded.action,
                        message: decoded.message,
                        message_id: decoded.message_id,
                        reactions: decoded.reactions,
                        is_latest_message: decoded.is_latest_message,
                        recalled_at: decoded.recalled_at,
                        is_typing: decoded.is_typing,
                        expires_in_ms: decoded.expires_in_ms,
                        friendship: decoded.friendship,
                        created_at: decoded.created_at
                    )
                }
                return decoded
            }
        )
    }

    mutating func consume(byte: UInt8) -> FriendSSEFrame? {
        guard let framed = frameParser.consume(byte: byte) else { return nil }
        return FriendSSEFrame(id: framed.id, event: framed.event)
    }

    mutating func consume(chunk: Data) -> [FriendSSEFrame] {
        frameParser.consume(chunk: chunk).map { FriendSSEFrame(id: $0.id, event: $0.event) }
    }

    fileprivate mutating func consumeUpdates(chunk: Data) -> [(id: String?, update: FriendStreamUpdate)] {
        frameParser.consume(chunk: chunk).map { (id: $0.id, update: .event(id: $0.id, event: $0.event)) }
    }

    mutating func flush() -> FriendSSEFrame? {
        guard let framed = frameParser.flush() else { return nil }
        return FriendSSEFrame(id: framed.id, event: framed.event)
    }
}

enum FriendStreamUpdate: Equatable, Sendable {
    case connected(isReconnect: Bool)
    case disconnected
    case event(id: String?, event: FriendSSEEvent)
    case unauthorized(APIErr)
}

enum CaseStreamUpdate: Equatable, Sendable {
    case connected(isReconnect: Bool)
    case disconnected
    case event(id: String?, event: CaseSSEEvent)
    case unauthorized(APIErr)
}

struct CaseSSEParser: Sendable {
    private static let maxEventDataBytes = 64 * 1024
    private static let maxLineBytes = 64 * 1024

    private var frameParser: SSEFrameParser<CaseSSEEvent>

    var lastEventID: String? { frameParser.lastEventID }
    var lineBufferCapacity: Int { frameParser.lineBufferCapacity }
    var dataBufferCapacity: Int { frameParser.dataBufferCapacity }

    init(lastEventID: String? = nil) {
        self.frameParser = SSEFrameParser(
            maxLineBytes: Self.maxLineBytes,
            maxEventDataBytes: Self.maxEventDataBytes,
            lastEventID: lastEventID,
            decodeEvent: { data, eventType in
                guard let decoded = try? SharedJSONCodec.shared.decode(CaseSSEEvent.self, from: data) else {
                    return nil
                }
                let normalizedEventType = eventType.trimmingCharacters(in: .whitespacesAndNewlines)
                if decoded.type.isEmpty && !normalizedEventType.isEmpty {
                    return CaseSSEEvent(
                        type: normalizedEventType,
                        case_id: decoded.case_id,
                        case_code: decoded.case_code,
                        school_id: decoded.school_id,
                        lane: decoded.lane,
                        sender_role: decoded.sender_role,
                        created_at: decoded.created_at
                    )
                }
                return decoded
            }
        )
    }

    mutating func consume(byte: UInt8) -> (id: String?, event: CaseSSEEvent)? {
        frameParser.consume(byte: byte)
    }

    mutating func consume(chunk: Data) -> [(id: String?, event: CaseSSEEvent)] {
        frameParser.consume(chunk: chunk)
    }

    fileprivate mutating func consumeUpdates(chunk: Data) -> [(id: String?, update: CaseStreamUpdate)] {
        frameParser.consume(chunk: chunk).map { (id: $0.id, update: .event(id: $0.id, event: $0.event)) }
    }

    mutating func flush() -> (id: String?, event: CaseSSEEvent)? {
        frameParser.flush()
    }
}

private enum SSETaskEvent: Sendable {
    case response(HTTPURLResponse)
    case data(Data)
}

private final class FriendSSETaskDelegate: NSObject, URLSessionDataDelegate, @unchecked Sendable {
    private static let maxErrorBufferBytes = 16 * 1024

    private struct State {
        var continuation: AsyncThrowingStream<SSETaskEvent, Error>.Continuation?
        var errorBuffer = Data()
        var statusCode = 200
        var isStreamingBody = false
    }

    private let state = OSAllocatedUnfairLock(initialState: State())

    func attach(continuation: AsyncThrowingStream<SSETaskEvent, Error>.Continuation) {
        state.withLock { $0.continuation = continuation }
    }

    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        completionHandler(nil)
    }

    func urlSession(
        _ session: URLSession,
        dataTask: URLSessionDataTask,
        didReceive response: URLResponse,
        completionHandler: @escaping (URLSession.ResponseDisposition) -> Void
    ) {
        guard let http = response as? HTTPURLResponse else {
            let continuation = state.withLock { current -> AsyncThrowingStream<SSETaskEvent, Error>.Continuation? in
                let captured = current.continuation
                current.continuation = nil
                return captured
            }
            continuation?.finish(throwing: APIErr.decode)
            completionHandler(.cancel)
            return
        }
        let isEventStream = http.statusCode == 200
            && (http.value(forHTTPHeaderField: "Content-Type")?.lowercased().contains("text/event-stream") ?? false)
        let continuation = state.withLock { current -> AsyncThrowingStream<SSETaskEvent, Error>.Continuation? in
            current.statusCode = http.statusCode
            current.isStreamingBody = isEventStream
            return current.continuation
        }
        continuation?.yield(.response(http))
        if !isEventStream && http.statusCode != 401 && http.statusCode != 403 {
            completionHandler(.cancel)
        } else {
            completionHandler(.allow)
        }
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        let result = state.withLock { current -> (AsyncThrowingStream<SSETaskEvent, Error>.Continuation?, Bool) in
            if !current.isStreamingBody {
                let remaining = Self.maxErrorBufferBytes - current.errorBuffer.count
                if remaining > 0 {
                    current.errorBuffer.append(data.prefix(remaining))
                }
                return (nil, current.errorBuffer.count >= Self.maxErrorBufferBytes)
            }
            return (current.continuation, false)
        }
        if let continuation = result.0 {
            if case .dropped = continuation.yield(.data(data)) {
                let overflowed = state.withLock { current -> AsyncThrowingStream<SSETaskEvent, Error>.Continuation? in
                    let captured = current.continuation
                    current.continuation = nil
                    return captured
                }
                overflowed?.finish(throwing: URLError(.resourceUnavailable))
                dataTask.cancel()
            }
        } else if result.1 {
            dataTask.cancel()
        }
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        let finished = state.withLock { current -> (AsyncThrowingStream<SSETaskEvent, Error>.Continuation?, Data, Int) in
            let captured = current.continuation
            current.continuation = nil
            return (captured, current.errorBuffer, current.statusCode)
        }
        if !finished.1.isEmpty && (finished.2 == 401 || finished.2 == 403) {
            finished.0?.yield(.data(finished.1))
        }
        if let error, (error as NSError).code != NSURLErrorCancelled {
            finished.0?.finish(throwing: error)
        } else {
            finished.0?.finish()
        }
    }
}

struct FriendEventStream: Sendable {
    private static let maxBufferedTaskEvents = 256
    private static let maxBufferedUpdates = 256
    private static let maxErrorResponseBytes = 16 * 1024
    private static let streamingDelegate = NoRedirectSessionDelegate()

    static let defaultSession: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.urlCache = nil
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false
        configuration.httpCookieAcceptPolicy = .never
        configuration.tlsMinimumSupportedProtocolVersion = .TLSv12
        configuration.timeoutIntervalForRequest = 90
        configuration.timeoutIntervalForResource = .infinity
        configuration.waitsForConnectivity = true
        return URLSession(
            configuration: configuration,
            delegate: streamingDelegate,
            delegateQueue: nil
        )
    }()

    private let session: URLSession

    init(session: URLSession = FriendEventStream.defaultSession) {
        self.session = session
    }

    private func openStream(for request: URLRequest) -> AsyncThrowingStream<SSETaskEvent, Error> {
        let activeSession = session
        return AsyncThrowingStream(bufferingPolicy: .bufferingOldest(Self.maxBufferedTaskEvents)) { streamContinuation in
            let delegate = FriendSSETaskDelegate()
            delegate.attach(continuation: streamContinuation)
            let dataTask = activeSession.dataTask(with: request)
            dataTask.delegate = delegate
            streamContinuation.onTermination = { @Sendable _ in
                dataTask.cancel()
            }
            dataTask.resume()
        }
    }

    func updates(
        for auth: AuthSession,
        initialLastEventID: String? = nil
    ) -> AsyncStream<FriendStreamUpdate> {
        runSSEStream(
            for: auth,
            pathComponents: ["api", "friends", "events"],
            initialLastEventID: initialLastEventID,
            makeConnected: { .connected(isReconnect: $0) },
            makeDisconnected: { .disconnected },
            makeUnauthorized: { .unauthorized($0) },
            makeParser: { FriendSSEParser(lastEventID: $0) },
            consumeChunk: { parser, chunk in
                parser.consumeUpdates(chunk: chunk)
            },
            flushParser: { parser in
                guard let trailing = parser.flush() else { return nil }
                return (id: trailing.id, update: .event(id: trailing.id, event: trailing.event))
            },
            readLastID: { $0.lastEventID }
        )
    }

    func caseUpdates(
        for auth: AuthSession,
        initialLastEventID: String? = nil
    ) -> AsyncStream<CaseStreamUpdate> {
        runSSEStream(
            for: auth,
            pathComponents: ["api", "cases", "events"],
            initialLastEventID: initialLastEventID,
            makeConnected: { .connected(isReconnect: $0) },
            makeDisconnected: { .disconnected },
            makeUnauthorized: { .unauthorized($0) },
            makeParser: { CaseSSEParser(lastEventID: $0) },
            consumeChunk: { parser, chunk in
                parser.consumeUpdates(chunk: chunk)
            },
            flushParser: { parser in
                guard let trailing = parser.flush() else { return nil }
                return (id: trailing.id, update: .event(id: trailing.id, event: trailing.event))
            },
            readLastID: { $0.lastEventID }
        )
    }

    private func runSSEStream<Update: Sendable, Parser>(
        for auth: AuthSession,
        pathComponents: [String],
        initialLastEventID: String?,
        makeConnected: @escaping @Sendable (Bool) -> Update,
        makeDisconnected: @escaping @Sendable () -> Update,
        makeUnauthorized: @escaping @Sendable (APIErr) -> Update,
        makeParser: @escaping @Sendable (String?) -> Parser,
        consumeChunk: @escaping @Sendable (inout Parser, Data) -> [(id: String?, update: Update)],
        flushParser: @escaping @Sendable (inout Parser) -> (id: String?, update: Update)?,
        readLastID: @escaping @Sendable (Parser) -> String?
    ) -> AsyncStream<Update> {
        return AsyncStream(bufferingPolicy: .bufferingOldest(Self.maxBufferedUpdates)) { continuation in
            let runner = Task {
                var lastEventID = initialLastEventID
                var attempt = 0
                var hasConnectedOnce = false

                while !Task.isCancelled {
                    do {
                        var req = try APIClient.buildRequest(
                            host: auth.serverHost,
                            pathComponents: pathComponents,
                            method: "GET",
                            auth: auth,
                            timeoutInterval: 90
                        )
                        req.setValue("text/event-stream", forHTTPHeaderField: "Accept")
                        req.setValue("no-cache", forHTTPHeaderField: "Cache-Control")
                        req.setValue("identity", forHTTPHeaderField: "Accept-Encoding")
                        if let lastEventID, !lastEventID.isEmpty {
                            req.setValue(lastEventID, forHTTPHeaderField: "Last-Event-ID")
                        }

                        let taskEvents = openStream(for: req)
                        var iterator = taskEvents.makeAsyncIterator()

                        guard let firstItem = try await iterator.next(),
                              case let .response(http) = firstItem else {
                            throw APIErr.decode
                        }

                        if http.statusCode == 401 || http.statusCode == 403 {
                            var errorData = Data()
                            while let item = try await iterator.next() {
                                if case let .data(chunk) = item {
                                    let remaining = Self.maxErrorResponseBytes - errorData.count
                                    if remaining > 0 {
                                        errorData.append(chunk.prefix(remaining))
                                    }
                                    if errorData.count >= Self.maxErrorResponseBytes {
                                        break
                                    }
                                }
                            }
                            let apiError = APIClient.apiError(from: errorData, response: http)
                            if http.statusCode == 401 || APIClient.isAccountDisabledError(apiError) {
                                continuation.yield(makeUnauthorized(apiError))
                                continuation.finish()
                                return
                            }
                            continuation.yield(makeDisconnected())
                            continuation.finish()
                            return
                        }

                        if http.statusCode == 429 || http.statusCode == 503 {
                            let retryHeader = http.value(forHTTPHeaderField: "Retry-After")
                                .flatMap { Double($0.trimmingCharacters(in: .whitespacesAndNewlines)) }
                                .flatMap { $0.isFinite && $0 > 0 ? $0 : nil }
                            let backoff = Self.backoffDelay(attempt: attempt)
                            let minFloor = http.statusCode == 429 ? 2.0 : 0.5
                            let waitSeconds = min(60.0, max(minFloor, max(backoff, retryHeader ?? 0)))
                            attempt = min(attempt + 1, 6)
                            continuation.yield(makeDisconnected())
                            try? await Task.sleep(for: .seconds(waitSeconds))
                            continue
                        }

                        let contentType = http.value(forHTTPHeaderField: "Content-Type")?.lowercased() ?? ""
                        guard http.statusCode == 200, contentType.contains("text/event-stream") else {
                            let delay = Self.backoffDelay(attempt: attempt)
                            attempt = min(attempt + 1, 6)
                            continuation.yield(makeDisconnected())
                            try? await Task.sleep(for: .seconds(delay))
                            continue
                        }

                        let isReconnect = hasConnectedOnce
                        hasConnectedOnce = true
                        let connectedAt = ContinuousClock.now
                        var receivedAnyEvent = false
                        var droppedDueToBackpressure = false
                        continuation.yield(makeConnected(isReconnect))

                        var parser = makeParser(lastEventID)
                        do {
                            while let item = try await iterator.next() {
                                if Task.isCancelled { break }
                                guard case let .data(chunk) = item else { continue }
                                let frames = consumeChunk(&parser, chunk)
                                for frame in frames {
                                    switch continuation.yield(frame.update) {
                                    case .enqueued:
                                        receivedAnyEvent = true
                                        attempt = 0
                                        if let frameID = frame.id, !frameID.isEmpty {
                                            lastEventID = frameID
                                        }
                                    case .dropped:
                                        droppedDueToBackpressure = true
                                    case .terminated:
                                        droppedDueToBackpressure = true
                                    @unknown default:
                                        droppedDueToBackpressure = true
                                    }
                                    if droppedDueToBackpressure {
                                        break
                                    }
                                }
                                if droppedDueToBackpressure {
                                    break
                                }
                            }
                            if !Task.isCancelled && !droppedDueToBackpressure, let trailing = flushParser(&parser) {
                                if case .enqueued = continuation.yield(trailing.update) {
                                    receivedAnyEvent = true
                                    attempt = 0
                                    if let frameID = trailing.id, !frameID.isEmpty {
                                        lastEventID = frameID
                                    }
                                } else {
                                    droppedDueToBackpressure = true
                                }
                            }
                            if !droppedDueToBackpressure, let parserLastID = readLastID(parser), !parserLastID.isEmpty {
                                lastEventID = parserLastID
                            }
                            if receivedAnyEvent || ContinuousClock.now - connectedAt >= .seconds(15) {
                                attempt = 0
                            }
                        } catch is CancellationError {
                            break
                        } catch {
                            if !droppedDueToBackpressure, let parserLastID = readLastID(parser), !parserLastID.isEmpty {
                                lastEventID = parserLastID
                            }
                            if receivedAnyEvent || ContinuousClock.now - connectedAt >= .seconds(15) {
                                attempt = 0
                            }
                            if Task.isCancelled { break }
                        }
                    } catch is CancellationError {
                        break
                    } catch APIErr.badURL {
                        continuation.yield(makeDisconnected())
                        continuation.finish()
                        return
                    } catch {
                        if Task.isCancelled { break }
                    }

                    if Task.isCancelled { break }
                    continuation.yield(makeDisconnected())
                    let delay = Self.backoffDelay(attempt: attempt)
                    attempt = min(attempt + 1, 6)
                    try? await Task.sleep(for: .seconds(delay))
                }

                continuation.finish()
            }

            continuation.onTermination = { _ in
                runner.cancel()
            }
        }
    }

    static func backoffDelay(attempt: Int) -> TimeInterval {
        let clampedAttempt = max(0, min(attempt, 6))
        let base = min(60.0, pow(2.0, Double(clampedAttempt)))
        let jittered = base * Double.random(in: 0.8...1.2)
        return max(0.5, min(60.0, jittered))
    }
}

private final class NoRedirectSessionDelegate: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
    func urlSession(
        _ session: URLSession,
        task: URLSessionTask,
        willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest,
        completionHandler: @escaping (URLRequest?) -> Void
    ) {
        completionHandler(nil)
    }
}

private final class MemoryWarningObserverBox: @unchecked Sendable {
    private let token: (any NSObjectProtocol)?

    init(handler: @escaping @Sendable () -> Void) {
        #if canImport(UIKit)
        self.token = NotificationCenter.default.addObserver(
            forName: UIApplication.didReceiveMemoryWarningNotification,
            object: nil,
            queue: nil
        ) { _ in
            handler()
        }
        #else
        self.token = nil
        #endif
    }

    deinit {
        if let token {
            NotificationCenter.default.removeObserver(token)
        }
    }
}

final class APIClient: Sendable {
    #if targetEnvironment(simulator)
    static let defaultHost = "http://localhost:8080"
    #else
    static let defaultHost = configuredHTTPSHost("KeBenAPIHost") ?? ""
    static let legacyHost = configuredHTTPSHost("KeBenLegacyAPIHost")

    private static func configuredHTTPSHost(_ key: String) -> String? {
        guard let hostname = Bundle.main.object(forInfoDictionaryKey: key) as? String,
              !hostname.isEmpty else { return nil }
        return "https://\(hostname)"
    }
    #endif

    static let shared = APIClient()

    private static let noRedirectDelegate = NoRedirectSessionDelegate()

    static let defaultSession: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.urlCache = nil
        configuration.httpCookieStorage = nil
        configuration.httpShouldSetCookies = false
        configuration.httpCookieAcceptPolicy = .never
        configuration.tlsMinimumSupportedProtocolVersion = .TLSv12
        configuration.timeoutIntervalForResource = 120
        return URLSession(
            configuration: configuration,
            delegate: noRedirectDelegate,
            delegateQueue: nil
        )
    }()

    private let session: URLSession
    private let ownsSession: Bool
    private let etagCache: ETagCache
    private let inFlightGETs: InFlightGETCoordinator
    private let eventStream: FriendEventStream
    private let memoryWarningObserver: MemoryWarningObserverBox
    private final class LockedHTTPDateFormatter: @unchecked Sendable {
        private let lock = NSLock()
        private let formatter: DateFormatter = {
            let formatter = DateFormatter()
            formatter.locale = Locale(identifier: "en_US_POSIX")
            formatter.timeZone = TimeZone(secondsFromGMT: 0)
            formatter.dateFormat = "EEE, dd MMM yyyy HH:mm:ss zzz"
            return formatter
        }()

        func parse(_ value: String) -> Date? {
            lock.withLock {
                formatter.date(from: value)
            }
        }
    }

    private let latestServerDateLock = OSAllocatedUnfairLock<Date?>(initialState: nil)
    private static let httpDateFormatter = LockedHTTPDateFormatter()

    var latestServerDate: Date? {
        latestServerDateLock.withLock { $0 }
    }

    private func recordServerDate(from response: HTTPURLResponse) {
        guard (200..<400).contains(response.statusCode),
              let header = response.value(forHTTPHeaderField: "Date")?
                .trimmingCharacters(in: .whitespacesAndNewlines),
              !header.isEmpty,
              let parsed = Self.httpDateFormatter.parse(header) else {
            return
        }
        latestServerDateLock.withLock { current in
            if let existing = current {
                if parsed > existing {
                    current = parsed
                }
            } else {
                current = parsed
            }
        }
    }

    init(
        session: URLSession = APIClient.defaultSession,
        eventStream: FriendEventStream = FriendEventStream()
    ) {
        let cache = ETagCache()
        self.session = session
        self.ownsSession = false
        self.etagCache = cache
        self.inFlightGETs = InFlightGETCoordinator()
        self.eventStream = eventStream
        self.memoryWarningObserver = MemoryWarningObserverBox {
            Task {
                await cache.clearOnMemoryWarning()
            }
        }
    }

    init(configuration: URLSessionConfiguration) {
        let createdSession = URLSession(
            configuration: configuration,
            delegate: Self.noRedirectDelegate,
            delegateQueue: nil
        )
        let cache = ETagCache()
        self.session = createdSession
        self.ownsSession = true
        self.etagCache = cache
        self.inFlightGETs = InFlightGETCoordinator()
        self.eventStream = FriendEventStream(session: createdSession)
        self.memoryWarningObserver = MemoryWarningObserverBox {
            Task {
                await cache.clearOnMemoryWarning()
            }
        }
    }

    deinit {
        if ownsSession {
            session.finishTasksAndInvalidate()
        }
    }

    static func isAccountDisabledError(_ error: APIErr) -> Bool {
        guard case let .server(403, message) = error else { return false }
        return message.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "account disabled"
    }

    func clearETagCache(matchingToken: String? = nil, activatingToken: String? = nil) async {
        await etagCache.clear(matchingToken: matchingToken, activatingToken: activatingToken)
        await inFlightGETs.cancelAll(matchingToken: matchingToken)
    }

    func friendEventStream(
        for auth: AuthSession,
        lastEventID: String? = nil
    ) -> AsyncStream<FriendStreamUpdate> {
        eventStream.updates(for: auth, initialLastEventID: lastEventID)
    }

    func caseEventStream(
        for auth: AuthSession,
        lastEventID: String? = nil
    ) -> AsyncStream<CaseStreamUpdate> {
        eventStream.caseUpdates(for: auth, initialLastEventID: lastEventID)
    }

    func login(username: String, password: String, host: String = APIClient.defaultHost) async throws -> AuthResponse {
        let req = try jsonRequest(
            host: host,
            pathComponents: ["api", "auth", "login"],
            method: "POST",
            body: ["username": username, "password": password]
        )
        do {
            return try await response(for: req)
        } catch APIErr.server(503, _) {
            try await Task.sleep(for: .milliseconds(Int.random(in: 1000...3000)))
            return try await response(for: req)
        }
    }

    func registerStudent(
        inviteCode: String,
        username: String,
        password: String,
        name: String = "",
        host: String = APIClient.defaultHost
    ) async throws -> AuthResponse {
        let payload = RegisterStudentRequest(
            invite_code: inviteCode,
            username: username,
            password: password,
            name: name
        )
        let req = try jsonRequest(
            host: host,
            pathComponents: ["api", "auth", "register-student"],
            method: "POST",
            body: payload
        )
        return try await response(for: req)
    }

    func profile(for auth: AuthSession) async throws -> UserProfile {
        let req = try request(host: auth.serverHost, pathComponents: ["api", "me"], auth: auth)
        return try await conditionalResponse(for: req, auth: auth)
    }

    func logout(for auth: AuthSession) async throws {
        await clearETagCache(matchingToken: auth.token)
        let req = try request(
            host: auth.serverHost,
            pathComponents: ["api", "auth", "logout"],
            method: "POST",
            auth: auth
        )
        _ = try await send(req)
    }

    func updatePreferences(_ prefs: UserPreferences, for auth: AuthSession) async throws -> UserProfile {
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "me", "preferences"],
            method: "PATCH",
            body: prefs,
            auth: auth
        )
        let updated: UserProfile = try await response(for: req)
        await invalidateCachedPath("/api/me")
        return updated
    }

    func setPasscode(
        currentPasscode: String?,
        newPasscode: String,
        for auth: AuthSession
    ) async throws -> UserProfile {
        let payload = SetPasscodeRequest(
            current_passcode: currentPasscode,
            new_passcode: newPasscode
        )
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "me", "passcode"],
            method: "PUT",
            body: payload,
            auth: auth
        )
        let updated: UserProfile = try await response(for: req)
        await invalidateCachedPath("/api/me")
        return updated
    }

    func verifyPasscode(_ passcode: String, for auth: AuthSession) async throws -> Bool {
        let payload = VerifyPasscodeRequest(passcode: passcode)
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "me", "passcode", "verify"],
            method: "POST",
            body: payload,
            auth: auth
        )
        let result: VerifyPasscodeResponse = try await response(for: req)
        return result.valid
    }

    func createCase(_ input: CreateCaseRequest, for auth: AuthSession) async throws -> CaseItem {
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "cases"],
            method: "POST",
            body: input,
            auth: auth
        )
        let created: CaseItem = try await response(for: req)
        await invalidateCachedPath("/api/cases")
        return created
    }

    func listCases(for auth: AuthSession) async throws -> [CaseItem] {
        let req = try request(host: auth.serverHost, pathComponents: ["api", "cases"], auth: auth)
        return try await conditionalResponse(for: req, auth: auth)
    }

    func caseDetail(id: String, for auth: AuthSession) async throws -> CaseDetail {
        let safeID = try validatedPathID(id)
        let req = try request(host: auth.serverHost, pathComponents: ["api", "cases", safeID], auth: auth)
        return try await conditionalResponse(for: req, auth: auth)
    }

    func closeCase(id: String, note: String = "", for auth: AuthSession) async throws -> CaseItem {
        let safeID = try validatedPathID(id)
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "cases", safeID, "close"],
            method: "POST",
            body: CloseCaseRequest(note: note),
            auth: auth
        )
        let closed: CaseItem = try await response(for: req)
        await invalidateCachedPath("/api/cases")
        await invalidateCachedPath("/api/cases/\(safeID)")
        return closed
    }

    func reopenCase(id: String, note: String = "", imminentDanger: Bool = false, for auth: AuthSession) async throws -> CaseDetail {
        let safeID = try validatedPathID(id)
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "cases", safeID, "reopen"],
            method: "POST",
            body: ReopenCaseRequest(note: note, imminent_danger: imminentDanger),
            auth: auth
        )
        let reopened: CaseDetail = try await response(for: req)
        await invalidateCachedPath("/api/cases")
        await invalidateCachedPath("/api/cases/\(safeID)")
        return reopened
    }

    func deleteCase(id: String, confirmCaseCode: String, for auth: AuthSession) async throws {
        let safeID = try validatedPathID(id)
        let trimmedCode = confirmCaseCode.trimmingCharacters(in: .whitespacesAndNewlines)
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "cases", safeID],
            method: "DELETE",
            body: DeleteCaseRequest(confirm_case_code: trimmedCode),
            auth: auth
        )
        _ = try await send(req)
        await invalidateCachedPath("/api/cases")
        await invalidateCachedPath("/api/cases/\(safeID)")
    }

    func sendCaseMessage(caseID: String, body: String, for auth: AuthSession) async throws -> CaseMessage {
        let safeID = try validatedPathID(caseID)
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "cases", safeID, "messages"],
            method: "POST",
            body: CaseMessageRequest(body: body),
            auth: auth
        )
        let sent: CaseMessage = try await response(for: req)
        await invalidateCachedPath("/api/cases")
        await invalidateCachedPath("/api/cases/\(safeID)")
        return sent
    }

    func uploadCaseAttachmentMetadata(
        caseID: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Bool,
        for auth: AuthSession
    ) async throws -> CaseAttachment {
        let safeID = try validatedPathID(caseID)
        let payload = AttachmentMetadataRequest(
            mime_type: mimeType,
            metadata_note: metadataNote,
            sha256_hash: sha256Hash,
            sensitive_under_18: sensitiveUnder18
        )
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "cases", safeID, "attachments"],
            method: "POST",
            body: payload,
            auth: auth
        )
        let uploaded: CaseAttachment = try await response(for: req)
        await invalidateCachedPath("/api/cases")
        await invalidateCachedPath("/api/cases/\(safeID)")
        return uploaded
    }

    func uploadCaseAttachmentMultipart(
        caseID: String,
        fileData: Data,
        filename: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Bool,
        for auth: AuthSession
    ) async throws -> CaseAttachment {
        try await uploadCaseAttachmentMultipart(
            caseID: caseID,
            fileSource: .data(fileData),
            filename: filename,
            mimeType: mimeType,
            metadataNote: metadataNote,
            sha256Hash: sha256Hash,
            sensitiveUnder18: sensitiveUnder18,
            for: auth
        )
    }

    func uploadCaseAttachmentMultipart(
        caseID: String,
        fileURL: URL,
        filename: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Bool,
        for auth: AuthSession
    ) async throws -> CaseAttachment {
        try await uploadCaseAttachmentMultipart(
            caseID: caseID,
            fileSource: .fileURL(fileURL),
            filename: filename,
            mimeType: mimeType,
            metadataNote: metadataNote,
            sha256Hash: sha256Hash,
            sensitiveUnder18: sensitiveUnder18,
            for: auth
        )
    }

    private enum MultipartFileSource: Sendable {
        case data(Data)
        case fileURL(URL)
    }

    private func uploadCaseAttachmentMultipart(
        caseID: String,
        fileSource: MultipartFileSource,
        filename: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Bool,
        for auth: AuthSession
    ) async throws -> CaseAttachment {
        let safeID = try validatedPathID(caseID)
        var req = try request(
            host: auth.serverHost,
            pathComponents: ["api", "cases", safeID, "attachments"],
            method: "POST",
            auth: auth,
            timeoutInterval: 120
        )

        let boundary = "Boundary-\(UUID().uuidString)"
        req.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")
        let stagingTask = Task.detached(priority: .userInitiated) {
            try Self.writeMultipartBodyFile(
                boundary: boundary,
                fileSource: fileSource,
                filename: filename,
                mimeType: mimeType,
                metadataNote: metadataNote,
                sha256Hash: sha256Hash,
                sensitiveUnder18: sensitiveUnder18
            )
        }
        let uploadFileURL = try await withTaskCancellationHandler {
            try await stagingTask.value
        } onCancel: {
            stagingTask.cancel()
        }
        defer {
            Task.detached(priority: .utility) {
                try? FileManager.default.removeItem(at: uploadFileURL)
                EvidenceVaultStore.unregisterActiveTemporaryArtifact(uploadFileURL)
            }
        }
        try Task.checkCancellation()
        let (data, http) = try await performUploadRequest(req, fromFile: uploadFileURL)
        guard (200..<300).contains(http.statusCode) else {
            throw Self.apiError(from: data, response: http)
        }
        guard let uploaded = try? SharedJSONCodec.shared.decode(CaseAttachment.self, from: data) else {
            throw APIErr.decode
        }
        await invalidateCachedPath("/api/cases")
        await invalidateCachedPath("/api/cases/\(safeID)")
        return uploaded
    }

    func createMoodCheckin(_ input: MoodCheckinRequest, for auth: AuthSession) async throws -> MoodCheckinResult {
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "checkins"],
            method: "POST",
            body: input,
            auth: auth
        )
        let created: MoodCheckinResult = try await response(for: req)
        await invalidateCachedPath("/api/checkins")
        return created
    }

    func listMoodCheckins(for auth: AuthSession) async throws -> [MoodCheckin] {
        let req = try request(host: auth.serverHost, pathComponents: ["api", "checkins"], auth: auth)
        let res: MoodCheckinsResponse = try await conditionalResponse(for: req, auth: auth)
        return res.checkins
    }

    func createWHO5(_ input: WHO5Request, for auth: AuthSession) async throws -> WHO5Result {
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "assessments", "who5"],
            method: "POST",
            body: input,
            auth: auth
        )
        let created: WHO5Result = try await response(for: req)
        await invalidateCachedPath("/api/assessments/who5")
        return created
    }

    func listWHO5(for auth: AuthSession) async throws -> [WHO5Assessment] {
        let req = try request(host: auth.serverHost, pathComponents: ["api", "assessments", "who5"], auth: auth)
        let res: WHO5ListResponse = try await conditionalResponse(for: req, auth: auth)
        return res.assessments
    }

    func analyzeWHO5(assessmentID: String, for auth: AuthSession) async throws -> WHO5AnalysisResult {
        let safeID = try validatedPathID(assessmentID)
        let req = try request(
            host: auth.serverHost,
            pathComponents: ["api", "assessments", "who5", safeID, "analyze"],
            method: "POST",
            auth: auth,
            timeoutInterval: 20
        )
        return try await response(for: req)
    }

    func aiTurn(_ input: AITurnRequest, for auth: AuthSession) async throws -> AITurnResponse {
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "ai", "turn"],
            method: "POST",
            body: input,
            auth: auth,
            timeoutInterval: 25
        )
        return try await response(for: req)
    }

    func lookupFriend(code: String, for auth: AuthSession) async throws -> FriendLookupResult {
        let req = try request(
            host: auth.serverHost,
            pathComponents: ["api", "friends", "lookup"],
            queryItems: [URLQueryItem(name: "code", value: code)],
            auth: auth
        )
        return try await response(for: req)
    }

    func listFriends(for auth: AuthSession) async throws -> [FriendEntry] {
        let req = try request(
            host: auth.serverHost,
            pathComponents: ["api", "friends"],
            auth: auth
        )
        let res: FriendsListResponse = try await conditionalResponse(for: req, auth: auth)
        return res.friends
    }

    func sendFriendRequest(friendCode: String, for auth: AuthSession) async throws -> FriendEntry {
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "friends", "requests"],
            method: "POST",
            body: FriendRequestBody(friend_code: friendCode),
            auth: auth
        )
        let entry: FriendEntry = try await response(for: req)
        await invalidateCachedPath("/api/friends")
        return entry
    }

    func acceptFriendRequest(friendshipID: String, for auth: AuthSession) async throws -> FriendEntry {
        let safeID = try validatedPathID(friendshipID)
        let req = try request(
            host: auth.serverHost,
            pathComponents: ["api", "friends", safeID, "accept"],
            method: "POST",
            auth: auth
        )
        let entry: FriendEntry = try await response(for: req)
        await invalidateCachedPath("/api/friends")
        await invalidateCachedPrefix("/api/friends/\(safeID)/messages")
        return entry
    }

    func deleteFriendship(friendshipID: String, for auth: AuthSession) async throws {
        let safeID = try validatedPathID(friendshipID)
        let req = try request(
            host: auth.serverHost,
            pathComponents: ["api", "friends", safeID],
            method: "DELETE",
            auth: auth
        )
        _ = try await send(req)
        await invalidateCachedPath("/api/friends")
        await invalidateCachedPrefix("/api/friends/\(safeID)/messages")
    }

    func listFriendMessages(
        friendshipID: String,
        limit: Int = 100,
        afterID: String? = nil,
        beforeID: String? = nil,
        for auth: AuthSession
    ) async throws -> FriendMessagesResponse {
        let safeID = try validatedPathID(friendshipID)
        let clampedLimit = max(1, min(limit, 200))
        var queryItems = [URLQueryItem(name: "limit", value: String(clampedLimit))]
        if let afterID = afterID?.trimmingCharacters(in: .whitespacesAndNewlines), !afterID.isEmpty {
            queryItems.append(URLQueryItem(name: "after_id", value: afterID))
        }
        if let beforeID = beforeID?.trimmingCharacters(in: .whitespacesAndNewlines), !beforeID.isEmpty {
            queryItems.append(URLQueryItem(name: "before_id", value: beforeID))
        }
        let req = try request(
            host: auth.serverHost,
            pathComponents: ["api", "friends", safeID, "messages"],
            queryItems: queryItems,
            auth: auth
        )
        return try await conditionalResponse(for: req, auth: auth)
    }

    func sendFriendMessage(
        friendshipID: String,
        body: String,
        replyToMessageID: String? = nil,
        for auth: AuthSession
    ) async throws -> FriendMessage {
        let safeID = try validatedPathID(friendshipID)
        let trimmedReplyID = replyToMessageID?.trimmingCharacters(in: .whitespacesAndNewlines)
        let resolvedReplyID = (trimmedReplyID?.isEmpty == false) ? trimmedReplyID : nil
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "friends", safeID, "messages"],
            method: "POST",
            body: FriendMessageRequest(body: body, reply_to_message_id: resolvedReplyID),
            auth: auth
        )
        let sent: FriendMessage = try await response(for: req)
        await invalidateCachedPath("/api/friends")
        await invalidateCachedPrefix("/api/friends/\(safeID)/messages")
        return sent
    }

    func recallFriendMessage(
        friendshipID: String,
        messageID: String,
        for auth: AuthSession
    ) async throws -> FriendMessage {
        let safeFriendshipID = try validatedPathID(friendshipID)
        let safeMessageID = try validatedPathID(messageID)
        let req = try request(
            host: auth.serverHost,
            pathComponents: ["api", "friends", safeFriendshipID, "messages", safeMessageID],
            method: "DELETE",
            auth: auth
        )
        let recalled: FriendMessage = try await response(for: req)
        await invalidateCachedPath("/api/friends")
        await invalidateCachedPrefix("/api/friends/\(safeFriendshipID)/messages")
        return recalled
    }

    func toggleFriendMessageReaction(
        friendshipID: String,
        messageID: String,
        emoji: String,
        for auth: AuthSession
    ) async throws -> FriendMessageReactionResult {
        let safeFriendshipID = try validatedPathID(friendshipID)
        let safeMessageID = try validatedPathID(messageID)
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "friends", safeFriendshipID, "messages", safeMessageID, "reaction"],
            method: "PUT",
            body: FriendReactionRequest(emoji: emoji),
            auth: auth
        )
        let result: FriendMessageReactionResult = try await response(for: req)
        await invalidateCachedPrefix("/api/friends/\(safeFriendshipID)/messages")
        return result
    }

    func sendFriendTyping(
        friendshipID: String,
        isTyping: Bool,
        for auth: AuthSession
    ) async throws {
        let safeID = try validatedPathID(friendshipID)
        let req = try jsonRequest(
            host: auth.serverHost,
            pathComponents: ["api", "friends", safeID, "typing"],
            method: "POST",
            body: FriendTypingRequest(is_typing: isTyping),
            auth: auth,
            timeoutInterval: 5
        )
        _ = try await send(req)
    }

    private func validatedPathID(_ raw: String) throws -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty,
              trimmed != ".",
              !trimmed.contains("/"),
              !trimmed.contains("\\"),
              !trimmed.contains(".."),
              !trimmed.contains("?"),
              !trimmed.contains("#"),
              !trimmed.contains("%"),
              !trimmed.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) else {
            throw APIErr.badURL
        }
        return trimmed
    }

    #if DEBUG || targetEnvironment(simulator)
    private static func isLoopbackHost(_ rawHost: String) -> Bool {
        let normalized = rawHost.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return normalized == "localhost"
            || normalized == "127.0.0.1"
            || normalized == "::1"
            || normalized == "[::1]"
    }
    #endif

    private static func isAllowedScheme(_ scheme: String, hostName: String) -> Bool {
        if scheme == "https" {
            return true
        }
        #if DEBUG || targetEnvironment(simulator)
        return scheme == "http" && isLoopbackHost(hostName)
        #else
        return false
        #endif
    }

    fileprivate static func buildRequest(
        host: String,
        pathComponents: [String],
        queryItems: [URLQueryItem] = [],
        method: String = "GET",
        auth: AuthSession? = nil,
        timeoutInterval: TimeInterval = 15
    ) throws -> URLRequest {
        guard let base = URL(string: host),
              let scheme = base.scheme?.lowercased(),
              let hostName = base.host,
              !hostName.isEmpty,
              Self.isAllowedScheme(scheme, hostName: hostName) else {
            throw APIErr.badURL
        }
        var url = pathComponents.reduce(base) { partial, component in
            partial.appending(path: component, directoryHint: .notDirectory)
        }
        if !queryItems.isEmpty {
            guard var components = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
                throw APIErr.badURL
            }
            components.queryItems = queryItems
            guard let builtURL = components.url else {
                throw APIErr.badURL
            }
            url = builtURL
        }
        var req = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: timeoutInterval)
        req.httpMethod = method
        if let auth {
            req.setValue("Bearer \(auth.token)", forHTTPHeaderField: "Authorization")
        }
        return req
    }

    private func request(
        host: String,
        pathComponents: [String],
        queryItems: [URLQueryItem] = [],
        method: String = "GET",
        auth: AuthSession? = nil,
        timeoutInterval: TimeInterval = 15
    ) throws -> URLRequest {
        try Self.buildRequest(
            host: host,
            pathComponents: pathComponents,
            queryItems: queryItems,
            method: method,
            auth: auth,
            timeoutInterval: timeoutInterval
        )
    }

    private func jsonRequest<Body: Encodable & Sendable>(
        host: String,
        pathComponents: [String],
        method: String,
        body: Body,
        auth: AuthSession? = nil,
        timeoutInterval: TimeInterval = 15
    ) throws -> URLRequest {
        var req = try request(
            host: host,
            pathComponents: pathComponents,
            method: method,
            auth: auth,
            timeoutInterval: timeoutInterval
        )
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try SharedJSONCodec.shared.encode(body)
        return req
    }

    fileprivate static func apiError(from data: Data, response http: HTTPURLResponse) -> APIErr {
        let errorBody = try? SharedJSONCodec.shared.decode(ErrorBody.self, from: data)
        let message = errorBody?.error ?? ""
        let code = errorBody?.code?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
        if code == "profanity_blocked" || message.lowercased().contains("profanity") {
            return .profanityBlocked(message)
        }
        if http.statusCode == 429 {
            let retryAfter = http.value(forHTTPHeaderField: "Retry-After")
                .flatMap { Int($0.trimmingCharacters(in: .whitespacesAndNewlines)) }
            return .rateLimited(message, retryAfter: retryAfter)
        }
        return .server(http.statusCode, message)
    }

    private func performDataRequest(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        do {
            let (data, response) = try await session.data(for: request)
            guard let http = response as? HTTPURLResponse else { throw APIErr.decode }
            recordServerDate(from: http)
            return (data, http)
        } catch let error as URLError {
            if error.code == .cancelled {
                throw CancellationError()
            }
            throw APIErr.network(error.code)
        }
    }

    private func performUploadRequest(
        _ request: URLRequest,
        fromFile fileURL: URL
    ) async throws -> (Data, HTTPURLResponse) {
        do {
            let (data, response) = try await session.upload(for: request, fromFile: fileURL)
            guard let http = response as? HTTPURLResponse else { throw APIErr.decode }
            recordServerDate(from: http)
            return (data, http)
        } catch let error as URLError {
            if error.code == .cancelled {
                throw CancellationError()
            }
            throw APIErr.network(error.code)
        }
    }

    private func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        let (data, http) = try await performDataRequest(request)
        guard (200..<300).contains(http.statusCode) else {
            throw Self.apiError(from: data, response: http)
        }
        return (data, http)
    }

    func invalidateCachedPath(_ path: String) async {
        await etagCache.removeMatchingPath(path)
        await inFlightGETs.invalidateMatchingPath(path)
    }

    private func invalidateCachedPrefix(_ substring: String) async {
        await etagCache.removeAll(containing: substring)
        await inFlightGETs.invalidateAll(containing: substring)
    }

    private func coalescedGET<Value: Sendable>(
        for request: URLRequest,
        operation: @escaping @Sendable () async throws -> Value
    ) async throws -> Value {
        guard request.httpMethod == "GET",
              let urlString = request.url?.absoluteString,
              !urlString.isEmpty else {
            return try await operation()
        }
        let authKey = request.value(forHTTPHeaderField: "Authorization") ?? "anon"
        let coalescingKey = "\(authKey)|\(urlString)"
        let rawValue = try await inFlightGETs.execute(for: coalescingKey) {
            try await operation()
        }
        try Task.checkCancellation()
        guard let typedValue = rawValue as? Value else {
            throw APIErr.decode
        }
        return typedValue
    }

    private func response<Value: Decodable & Sendable>(for request: URLRequest) async throws -> Value {
        try await coalescedGET(for: request) {
            let (data, _) = try await self.send(request)
            guard let value = try? SharedJSONCodec.shared.decode(Value.self, from: data) else { throw APIErr.decode }
            return value
        }
    }

    private func conditionalResponse<Value: Decodable & Sendable>(
        for request: URLRequest,
        auth: AuthSession
    ) async throws -> Value {
        try await coalescedGET(for: request) {
            let cacheKey = request.url?.absoluteString ?? ""
            var activeRequest = request
            let lookupSnapshot: ETagCache.LookupSnapshot?
            if !cacheKey.isEmpty {
                let snapshot = await self.etagCache.prepareLookup(for: cacheKey, token: auth.token)
                lookupSnapshot = snapshot
                if let cachedETag = snapshot?.etag {
                    activeRequest.setValue(cachedETag, forHTTPHeaderField: "If-None-Match")
                }
            } else {
                lookupSnapshot = nil
            }

            let (data, http) = try await self.performDataRequest(activeRequest)

            if http.statusCode == 304 {
                if !cacheKey.isEmpty,
                   let startEpoch = lookupSnapshot?.epoch,
                   let cached = await self.etagCache.entry(
                       for: cacheKey,
                       token: auth.token,
                       expectedEpoch: startEpoch
                   ) {
                    let refreshedETag = http.value(forHTTPHeaderField: "ETag")?
                        .trimmingCharacters(in: .whitespacesAndNewlines)
                    let effectiveETag: String
                    if let refreshedETag, !refreshedETag.isEmpty {
                        effectiveETag = refreshedETag
                    } else {
                        effectiveETag = cached.etag
                    }
                    if effectiveETag != cached.etag {
                        await self.etagCache.updateETag(
                            effectiveETag,
                            for: cacheKey,
                            token: auth.token,
                            expectedEpoch: startEpoch
                        )
                    }
                    if let cachedDecoded = cached.decodedValue as? Value {
                        return cachedDecoded
                    }
                }
                let fallbackSnapshot: ETagCache.LookupSnapshot? = !cacheKey.isEmpty
                    ? await self.etagCache.prepareLookup(for: cacheKey, token: auth.token)
                    : nil
                let (freshData, freshHTTP) = try await self.send(request)
                guard let decoded = try? SharedJSONCodec.shared.decode(Value.self, from: freshData) else {
                    throw APIErr.decode
                }
                if !cacheKey.isEmpty, let fallbackEpoch = fallbackSnapshot?.epoch {
                    if let refreshedETag = freshHTTP.value(forHTTPHeaderField: "ETag")?
                        .trimmingCharacters(in: .whitespacesAndNewlines),
                       !refreshedETag.isEmpty {
                        await self.etagCache.store(
                            etag: refreshedETag,
                            decodedValue: decoded,
                            costBytes: freshData.count,
                            for: cacheKey,
                            token: auth.token,
                            expectedEpoch: fallbackEpoch
                        )
                    } else {
                        await self.etagCache.remove(
                            for: cacheKey,
                            token: auth.token,
                            expectedEpoch: fallbackEpoch
                        )
                    }
                }
                return decoded
            }

            guard (200..<300).contains(http.statusCode) else {
                throw Self.apiError(from: data, response: http)
            }

            guard let decoded = try? SharedJSONCodec.shared.decode(Value.self, from: data) else {
                throw APIErr.decode
            }

            if !cacheKey.isEmpty, let startEpoch = lookupSnapshot?.epoch {
                if let responseETag = http.value(forHTTPHeaderField: "ETag")?
                    .trimmingCharacters(in: .whitespacesAndNewlines),
                   !responseETag.isEmpty {
                    await self.etagCache.store(
                        etag: responseETag,
                        decodedValue: decoded,
                        costBytes: data.count,
                        for: cacheKey,
                        token: auth.token,
                        expectedEpoch: startEpoch
                    )
                } else {
                    await self.etagCache.remove(
                        for: cacheKey,
                        token: auth.token,
                        expectedEpoch: startEpoch
                    )
                }
            }
            return decoded
        }
    }

    private static func writeMultipartBodyFile(
        boundary: String,
        fileSource: MultipartFileSource,
        filename: String,
        mimeType: String,
        metadataNote: String,
        sha256Hash: String,
        sensitiveUnder18: Bool
    ) throws -> URL {
        let manager = FileManager.default
        let stagingURL = manager.temporaryDirectory
            .appendingPathComponent("keben-upload-\(UUID().uuidString).tmp")
        EvidenceVaultStore.registerActiveTemporaryArtifact(stagingURL)
        guard manager.createFile(
            atPath: stagingURL.path,
            contents: nil,
            attributes: [.protectionKey: FileProtectionType.complete]
        ) else {
            EvidenceVaultStore.unregisterActiveTemporaryArtifact(stagingURL)
            throw CocoaError(.fileWriteUnknown)
        }

        do {
            let outputHandle = try FileHandle(forWritingTo: stagingURL)
            var isClosed = false
            defer {
                if !isClosed {
                    try? outputHandle.close()
                }
            }

            var preamble = Data()
            preamble.reserveCapacity(1024)

            func appendField(name: String, value: String) {
                preamble.appendUTF8("--\(boundary)\r\n")
                preamble.appendUTF8("Content-Disposition: form-data; name=\"\(name)\"\r\n\r\n")
                preamble.appendUTF8("\(value)\r\n")
            }

            if !mimeType.isEmpty {
                appendField(name: "mime_type", value: mimeType)
            }
            if !metadataNote.isEmpty {
                appendField(name: "metadata_note", value: metadataNote)
            }
            if !sha256Hash.isEmpty {
                appendField(name: "sha256_hash", value: sha256Hash)
            }
            appendField(name: "sensitive_under_18", value: sensitiveUnder18 ? "true" : "false")

            let safeFilename = sanitizeHeaderValue(filename.isEmpty ? "evidence" : filename)
            let safeMime = sanitizeHeaderValue(mimeType.isEmpty ? "application/octet-stream" : mimeType)
            preamble.appendUTF8("--\(boundary)\r\n")
            preamble.appendUTF8("Content-Disposition: form-data; name=\"file\"; filename=\"\(safeFilename)\"\r\n")
            preamble.appendUTF8("Content-Type: \(safeMime)\r\n\r\n")
            try outputHandle.write(contentsOf: preamble)

            switch fileSource {
            case .data(let fileData):
                try Task.checkCancellation()
                try outputHandle.write(contentsOf: fileData)
            case .fileURL(let sourceURL):
                let sourceHandle = try FileHandle(forReadingFrom: sourceURL)
                defer { try? sourceHandle.close() }
                let chunkSize = 256 * 1024
                while true {
                    try Task.checkCancellation()
                    let chunk = try autoreleasepool { () -> Data? in
                        try sourceHandle.read(upToCount: chunkSize)
                    }
                    guard let chunk, !chunk.isEmpty else { break }
                    try outputHandle.write(contentsOf: chunk)
                }
            }

            try Task.checkCancellation()
            try outputHandle.write(contentsOf: Data("\r\n--\(boundary)--\r\n".utf8))
            try outputHandle.close()
            isClosed = true
            try? manager.setAttributes([.protectionKey: FileProtectionType.complete], ofItemAtPath: stagingURL.path)
            return stagingURL
        } catch {
            try? manager.removeItem(at: stagingURL)
            EvidenceVaultStore.unregisterActiveTemporaryArtifact(stagingURL)
            throw error
        }
    }

    private static func sanitizeHeaderValue(_ raw: String) -> String {
        raw.replacingOccurrences(of: "\r", with: "")
            .replacingOccurrences(of: "\n", with: "")
            .replacingOccurrences(of: "\"", with: "_")
            .replacingOccurrences(of: "\\", with: "_")
    }
}

private extension Data {
    mutating func appendUTF8(_ string: String) {
        append(Data(string.utf8))
    }
}
