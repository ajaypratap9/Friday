import AVFoundation
import CallKit
import Foundation
import PushKit

/// The host supplies the signed-in Admin or Team session and the real duplex media implementation.
/// Construct on the main queue at launch. Retain for the duration of the signed-in session.
public final class FridayCalls: NSObject, PKPushRegistryDelegate, CXProviderDelegate {
    private let registry = PKPushRegistry(queue: .main)
    private let provider: CXProvider
    private let root: URL
    private let installation: String
    private let bearer: () -> String?
    private let connect: (String, String, AVAudioSession) -> Void
    private let stop: () -> Void
    private var current: (uuid: UUID, id: String)?
    private var ticket: String?
    private var audio: AVAudioSession?
    private var timer: Timer?

    public init(coordinator: URL, installation: String, bearer: @escaping () -> String?,
                connect: @escaping (String, String, AVAudioSession) -> Void,
                stop: @escaping () -> Void) {
        precondition(coordinator.scheme == "https" && coordinator.host != nil)
        self.root = coordinator
        self.installation = installation
        self.bearer = bearer
        self.connect = connect
        self.stop = stop
        let config = CXProviderConfiguration()
        config.supportsVideo = false
        config.maximumCallGroups = 1
        config.maximumCallsPerCallGroup = 1
        config.supportedHandleTypes = [.generic]
        config.includesCallsInRecents = false
        provider = CXProvider(configuration: config)
        super.init()
        provider.setDelegate(self, queue: .main)
        registry.delegate = self
        registry.desiredPushTypes = [.voIP]
    }

    private func request(_ path: String, _ method: String = "POST", _ body: [String: String] = [:],
                         done: @escaping (Int, [String: Any]) -> Void = { _, _ in }) {
        guard let token = bearer(), !token.isEmpty else { done(401, [:]); return }
        var req = URLRequest(url: root.appendingPathComponent("v1/calls/" + path), timeoutInterval: 4)
        req.httpMethod = method
        req.setValue("Bearer " + token, forHTTPHeaderField: "Authorization")
        if method != "GET" {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = try? JSONSerialization.data(withJSONObject: body)
        }
        URLSession.shared.dataTask(with: req) { data, response, _ in
            let object = data.flatMap { try? JSONSerialization.jsonObject(with: $0) } as? [String: Any]
            let status = (response as? HTTPURLResponse)?.statusCode ?? 0
            DispatchQueue.main.async { done(status, object ?? [:]) }
        }.resume()
    }

    public func pushRegistry(_ registry: PKPushRegistry, didUpdate credentials: PKPushCredentials,
                             for type: PKPushType) {
        guard type == .voIP else { return }
        let hex = credentials.token.map { String(format: "%02x", $0) }.joined()
        request("endpoint", "PUT", ["installation": installation, "provider": "apns", "token": hex])
    }

    public func pushRegistry(_ registry: PKPushRegistry, didInvalidatePushTokenFor type: PKPushType) {
        request("endpoint", "DELETE", ["installation": installation])
    }

    public func signOut() {
        request("endpoint", "DELETE", ["installation": installation])
        registry.desiredPushTypes = []
        if let line = current { end(line.uuid, .remoteEnded) }
        provider.invalidate()
    }

    public func pushRegistry(_ registry: PKPushRegistry, didReceiveIncomingPushWith payload: PKPushPayload,
                             for type: PKPushType, completion: @escaping () -> Void) {
        guard type == .voIP else { completion(); return }
        let id = payload.dictionaryPayload["call_id"] as? String ?? ""
        let expiry = (payload.dictionaryPayload["expires_utc"] as? NSNumber)?.doubleValue ?? 0
        let uuid = UUID()
        let update = CXCallUpdate()
        update.remoteHandle = CXHandle(type: .generic, value: "FRIDAY")
        update.supportsHolding = false
        update.supportsGrouping = false
        update.supportsUngrouping = false
        update.supportsDTMF = false
        // Report the real incoming VoIP call immediately, before any network round trip.
        provider.reportNewIncomingCall(with: uuid, update: update) { error in
            DispatchQueue.main.async {
                defer { completion() }
                guard error == nil else { return }
                let remaining = expiry / 1000 - Date().timeIntervalSince1970
                guard self.current == nil, id.range(of: "^CAL-[a-zA-Z0-9-]+$", options: .regularExpression) != nil,
                      remaining > 0, remaining <= 120, self.bearer() != nil else {
                    self.provider.reportCall(with: uuid, endedAt: Date(), reason: .failed)
                    return
                }
                self.current = (uuid, id)
                self.timer = Timer.scheduledTimer(withTimeInterval: remaining, repeats: false) { [weak self] _ in
                    self?.end(uuid, .unanswered)
                }
                self.request(id + "/ringing", "POST", ["installation": self.installation]) { code, _ in
                    guard self.current?.uuid == uuid, self.ticket == nil else { return }
                    if code != 204 { self.end(uuid, .remoteEnded) }
                    else { self.follow(uuid, id) }
                }
            }
        }
    }

    private var answering = false
    private func follow(_ uuid: UUID, _ id: String) {
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) {
            guard self.current?.uuid == uuid, self.ticket == nil, !self.answering else { return }
            self.request("pending", "GET") { code, data in
                guard self.current?.uuid == uuid, self.ticket == nil, !self.answering else { return }
                let pending = data["pending_calls"] as? [[String: Any]] ?? []
                if code == 200 && !pending.contains(where: { $0["call_id"] as? String == id }) {
                    self.end(uuid, .remoteEnded)
                } else { self.follow(uuid, id) }
            }
        }
    }

    public func provider(_ provider: CXProvider, perform action: CXAnswerCallAction) {
        guard let line = current, line.uuid == action.callUUID, !answering else { action.fail(); return }
        answering = true
        request(line.id + "/accept", "POST", ["device_id": installation]) { code, data in
            guard code == 200, let value = data["media_ticket"] as? String, !value.isEmpty,
                  self.current?.uuid == line.uuid, !action.isComplete else {
                if code == 200 { self.request(line.id + "/end") }
                if !action.isComplete { action.fail() }
                self.end(line.uuid, .failed)
                return
            }
            self.timer?.invalidate()
            self.ticket = value
            action.fulfill()
            self.startIfReady()
        }
    }

    private func startIfReady() {
        if let line = current, let audio, let ticket { connect(line.id, ticket, audio) }
    }

    public func provider(_ provider: CXProvider, didActivate audioSession: AVAudioSession) {
        audio = audioSession
        startIfReady()
    }
    public func provider(_ provider: CXProvider, didDeactivate audioSession: AVAudioSession) {
        audio = nil
        stop()
    }
    public func provider(_ provider: CXProvider, perform action: CXEndCallAction) {
        guard let line = current, line.uuid == action.callUUID else { action.fail(); return }
        request(line.id + (ticket == nil ? "/decline" : "/end"))
        clear()
        action.fulfill()
    }
    public func providerDidReset(_ provider: CXProvider) { clear() }
    public func mediaEnded() {
        if let line = current { request(line.id + "/end"); end(line.uuid, .remoteEnded) }
    }
    private func end(_ uuid: UUID, _ reason: CXCallEndedReason) {
        guard current?.uuid == uuid else { return }
        clear()
        provider.reportCall(with: uuid, endedAt: Date(), reason: reason)
    }
    private func clear() {
        timer?.invalidate()
        current = nil
        audio = nil
        ticket = nil
        answering = false
        stop()
    }
}
