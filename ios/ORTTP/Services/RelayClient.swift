import Foundation
import SwiftUI
import UIKit
import UniformTypeIdentifiers

enum PastedClipPayload: Transferable {
    case image(Data)
    case text(String)

    static var transferRepresentation: some TransferRepresentation {
        DataRepresentation(importedContentType: .png) { data in
            .image(data)
        }
        DataRepresentation(importedContentType: .jpeg) { data in
            .image(data)
        }
        DataRepresentation(importedContentType: .image) { data in
            .image(data)
        }
        DataRepresentation(importedContentType: .utf8PlainText) { data in
            .text(String(data: data, encoding: .utf8) ?? "")
        }
        DataRepresentation(importedContentType: .plainText) { data in
            .text(String(data: data, encoding: .utf8) ?? "")
        }
    }
}

@MainActor
final class RelayClient: ObservableObject {
    static let defaultServerURL = "http://192.168.1.75:8765"

    @Published var serverURL: String {
        didSet {
            let cleaned = Self.normalizeServerURL(serverURL)
            if cleaned != serverURL {
                serverURL = cleaned
                return
            }
            UserDefaults.standard.set(cleaned, forKey: "orttp_server_url")
        }
    }

    @Published var token: String {
        didSet {
            UserDefaults.standard.set(token, forKey: "orttp_token")
        }
    }

    @Published var deviceName: String {
        didSet {
            UserDefaults.standard.set(deviceName, forKey: "orttp_device_name")
        }
    }

    @Published var items: [ClipItem] = []
    @Published var isConnected: Bool = false
    @Published var isSending: Bool = false
    @Published var toastMessage: String?

    private let session: URLSession
    private let imageCache = NSCache<NSString, UIImage>()
    private var wsTask: URLSessionWebSocketTask?
    private var pingTimer: Timer?
    private var reconnectTask: Task<Void, Never>?
    private var reconnectAttempt: Int = 0
    private var toastTask: Task<Void, Never>?

    init() {
        let savedURL = UserDefaults.standard.string(forKey: "orttp_server_url") ?? Self.defaultServerURL
        self.serverURL = Self.normalizeServerURL(savedURL)
        self.token = UserDefaults.standard.string(forKey: "orttp_token") ?? ""
        self.deviceName = UserDefaults.standard.string(forKey: "orttp_device_name") ?? "iPhone"

        let cfg = URLSessionConfiguration.default
        cfg.timeoutIntervalForRequest = 15
        cfg.timeoutIntervalForResource = 60
        self.session = URLSession(configuration: cfg)
        self.imageCache.countLimit = 120

        connectWS()
        Task { await refresh() }
    }

    static func normalizeServerURL(_ raw: String) -> String {
        var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.isEmpty { s = defaultServerURL }
        if !s.lowercased().hasPrefix("http://") && !s.lowercased().hasPrefix("https://") {
            s = "http://" + s
        }
        while s.hasSuffix("/") {
            s.removeLast()
        }
        return s
    }

    func handleBecameActive() {
        if wsTask == nil || !isConnected {
            connectWS()
        }
        Task { await refresh() }
    }

    func reconnect() {
        reconnectAttempt = 0
        connectWS()
        Task { await refresh() }
    }

    func fullURL(for path: String) -> URL? {
        let base = path.hasPrefix("http") ? path : "\(serverURL)\(path)"
        guard var comps = URLComponents(string: base) else { return nil }
        let trimmedToken = token.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedToken.isEmpty {
            var q = comps.queryItems ?? []
            q.append(URLQueryItem(name: "token", value: trimmedToken))
            comps.queryItems = q
        }
        return comps.url
    }

    private func authorizedRequest(url: URL, method: String = "GET") -> URLRequest {
        var req = URLRequest(url: url)
        req.httpMethod = method
        let trimmedToken = token.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedToken.isEmpty {
            req.setValue(trimmedToken, forHTTPHeaderField: "X-Token")
        }
        return req
    }

    func showToast(_ message: String) {
        toastTask?.cancel()
        withAnimation(.easeInOut(duration: 0.2)) {
            toastMessage = message
        }
        toastTask = Task {
            try? await Task.sleep(nanoseconds: 2_000_000_000)
            if !Task.isCancelled {
                await MainActor.run {
                    withAnimation(.easeInOut(duration: 0.2)) {
                        self.toastMessage = nil
                    }
                }
            }
        }
    }

    func hapticSuccess() {
        let gen = UIImpactFeedbackGenerator(style: .light)
        gen.impactOccurred()
    }

    func refresh() async {
        guard let url = URL(string: "\(serverURL)/api/items?limit=100") else { return }
        do {
            let (data, resp) = try await session.data(for: authorizedRequest(url: url))
            guard let http = resp as? HTTPURLResponse else { return }
            if http.statusCode == 401 {
                showToast("口令错误，请在设置中填写")
                return
            }
            guard (200...299).contains(http.statusCode) else { return }
            let decoded = try JSONDecoder().decode(ItemsResponse.self, from: data)
            self.items = decoded.items
        } catch {
            // 静默处理刷新失败，由连接状态指示器体现
        }
    }

    func checkHealth(urlOverride: String? = nil, tokenOverride: String? = nil) async -> Result<(HealthResponse, Int), Error> {
        let base = Self.normalizeServerURL(urlOverride ?? serverURL)
        guard let url = URL(string: "\(base)/api/health") else {
            return .failure(URLError(.badURL))
        }
        let start = Date()
        do {
            let (data, resp) = try await session.data(for: URLRequest(url: url))
            guard let http = resp as? HTTPURLResponse, (200...299).contains(http.statusCode) else {
                return .failure(URLError(.badServerResponse))
            }
            let health = try JSONDecoder().decode(HealthResponse.self, from: data)
            let ms = Int(Date().timeIntervalSince(start) * 1000)

            if health.authRequired {
                guard let itemsURL = URL(string: "\(base)/api/items?limit=1") else {
                    return .failure(URLError(.badURL))
                }
                var req = URLRequest(url: itemsURL)
                let tok = (tokenOverride ?? token).trimmingCharacters(in: .whitespacesAndNewlines)
                if !tok.isEmpty {
                    req.setValue(tok, forHTTPHeaderField: "X-Token")
                }
                let (_, itemsResp) = try await session.data(for: req)
                if let itemsHTTP = itemsResp as? HTTPURLResponse, itemsHTTP.statusCode == 401 {
                    return .failure(NSError(
                        domain: "ORTTP",
                        code: 401,
                        userInfo: [NSLocalizedDescriptionKey: "已连通，但访问口令错误或未填写"]
                    ))
                }
            }
            return .success((health, ms))
        } catch {
            return .failure(error)
        }
    }

    func sendText(_ text: String) async {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        guard let url = URL(string: "\(serverURL)/api/text") else { return }

        isSending = true
        defer { isSending = false }

        var req = authorizedRequest(url: url, method: "POST")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        let body: [String: String] = [
            "text": text,
            "sender": deviceName.isEmpty ? "iPhone" : deviceName
        ]
        do {
            req.httpBody = try JSONSerialization.data(withJSONObject: body)
            let (data, resp) = try await session.data(for: req)
            guard let http = resp as? HTTPURLResponse, (200...299).contains(http.statusCode) else {
                showToast("发送失败，请检查 N1 连接")
                return
            }
            if let created = try? JSONDecoder().decode(ClipItem.self, from: data) {
                upsertItem(created)
            }
            hapticSuccess()
            showToast("文字已发送")
        } catch {
            showToast("发送失败: \(error.localizedDescription)")
        }
    }

    func sendImage(data: Data, fileName: String = "image.jpg", mimeType: String = "image/jpeg") async {
        guard !data.isEmpty else { return }
        guard let url = URL(string: "\(serverURL)/api/image") else { return }

        isSending = true
        defer { isSending = false }

        let boundary = "Boundary-\(UUID().uuidString)"
        var req = authorizedRequest(url: url, method: "POST")
        req.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")

        var body = Data()
        let senderValue = deviceName.isEmpty ? "iPhone" : deviceName
        body.append("--\(boundary)\r\n".data(using: .utf8)!)
        body.append("Content-Disposition: form-data; name=\"sender\"\r\n\r\n".data(using: .utf8)!)
        body.append("\(senderValue)\r\n".data(using: .utf8)!)

        body.append("--\(boundary)\r\n".data(using: .utf8)!)
        body.append("Content-Disposition: form-data; name=\"file\"; filename=\"\(fileName)\"\r\n".data(using: .utf8)!)
        body.append("Content-Type: \(mimeType)\r\n\r\n".data(using: .utf8)!)
        body.append(data)
        body.append("\r\n--\(boundary)--\r\n".data(using: .utf8)!)

        req.httpBody = body

        do {
            let (respData, resp) = try await session.data(for: req)
            guard let http = resp as? HTTPURLResponse, (200...299).contains(http.statusCode) else {
                showToast("图片发送失败")
                return
            }
            if let created = try? JSONDecoder().decode(ClipItem.self, from: respData) {
                upsertItem(created)
            }
            hapticSuccess()
            showToast("图片已发送")
        } catch {
            showToast("图片发送失败: \(error.localizedDescription)")
        }
    }

    func handlePastedPayloads(_ payloads: [PastedClipPayload]) {
        guard let first = payloads.first else {
            showToast("剪贴板中没有支持的文字或图片")
            return
        }
        Task {
            switch first {
            case .image(let data):
                if data.starts(with: [0x89, 0x50, 0x4E, 0x47]) {
                    await sendImage(data: data, fileName: "paste.png", mimeType: "image/png")
                } else if data.starts(with: [0xFF, 0xD8, 0xFF]) {
                    await sendImage(data: data, fileName: "paste.jpg", mimeType: "image/jpeg")
                } else if let pngData = UIImage(data: data)?.pngData() {
                    await sendImage(data: pngData, fileName: "paste.png", mimeType: "image/png")
                } else {
                    await sendImage(data: data, fileName: "paste.png", mimeType: "image/png")
                }
            case .text(let text):
                let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
                if trimmed.isEmpty {
                    showToast("剪贴板文字为空")
                } else {
                    await sendText(text)
                }
            }
        }
    }

    func deleteItem(_ item: ClipItem) async {
        guard let url = URL(string: "\(serverURL)/api/items/\(item.id)") else { return }
        do {
            let (_, resp) = try await session.data(for: authorizedRequest(url: url, method: "DELETE"))
            if let http = resp as? HTTPURLResponse, (200...299).contains(http.statusCode) {
                items.removeAll { $0.id == item.id }
            }
        } catch {
            showToast("删除失败")
        }
    }

    func clearAll() async {
        guard let url = URL(string: "\(serverURL)/api/items") else { return }
        do {
            let (_, resp) = try await session.data(for: authorizedRequest(url: url, method: "DELETE"))
            if let http = resp as? HTTPURLResponse, (200...299).contains(http.statusCode) {
                items.removeAll()
                showToast("已清空记录")
            }
        } catch {
            showToast("清空失败")
        }
    }

    func loadImage(path: String) async -> UIImage? {
        guard let url = fullURL(for: path) else { return nil }
        let key = url.absoluteString as NSString
        if let cached = imageCache.object(forKey: key) {
            return cached
        }
        do {
            let (data, resp) = try await session.data(for: authorizedRequest(url: url))
            guard let http = resp as? HTTPURLResponse, (200...299).contains(http.statusCode) else {
                return nil
            }
            if let img = UIImage(data: data) {
                imageCache.setObject(img, forKey: key)
                return img
            }
        } catch {
            return nil
        }
        return nil
    }

    func copyItem(_ item: ClipItem) async {
        if item.isImage {
            guard let path = item.imageUrl else { return }
            showToast("正在加载原图...")
            if let img = await loadImage(path: path) {
                UIPasteboard.general.image = img
                hapticSuccess()
                showToast("图片已复制到剪贴板")
            } else {
                showToast("原图加载失败")
            }
        } else {
            UIPasteboard.general.string = item.text ?? ""
            hapticSuccess()
            showToast("文字已复制到剪贴板")
        }
    }

    private func upsertItem(_ item: ClipItem) {
        items.removeAll { $0.id == item.id }
        items.insert(item, at: 0)
        if items.count > 100 {
            items = Array(items.prefix(100))
        }
    }

    // MARK: - WebSocket
    private func connectWS() {
        reconnectTask?.cancel()
        pingTimer?.invalidate()
        wsTask?.cancel(with: .goingAway, reason: nil)
        wsTask = nil

        let wsBase = serverURL
            .replacingOccurrences(of: "https://", with: "wss://")
            .replacingOccurrences(of: "http://", with: "ws://")
        guard let url = fullURL(for: "\(wsBase)/ws") else {
            isConnected = false
            return
        }

        let task = session.webSocketTask(with: authorizedRequest(url: url))
        wsTask = task
        task.resume()
        isConnected = true
        reconnectAttempt = 0
        receiveNext(on: task)

        pingTimer = Timer.scheduledTimer(withTimeInterval: 25, repeats: true) { [weak self] _ in
            Task { @MainActor in
                self?.wsTask?.sendPing { error in
                    if error != nil {
                        Task { @MainActor in
                            self?.handleWSDisconnect()
                        }
                    }
                }
            }
        }
    }

    private func receiveNext(on task: URLSessionWebSocketTask) {
        task.receive { [weak self] result in
            Task { @MainActor in
                guard let self = self, self.wsTask === task else { return }
                switch result {
                case .success(let message):
                    if case .string(let text) = message,
                       let data = text.data(using: .utf8),
                       let msg = try? JSONDecoder().decode(WSMessage.self, from: data) {
                        switch msg.type {
                        case "item_created":
                            if let item = msg.item {
                                self.upsertItem(item)
                            }
                        case "item_deleted":
                            if let id = msg.id {
                                self.items.removeAll { $0.id == id }
                            }
                        case "items_cleared":
                            self.items.removeAll()
                        default:
                            break
                        }
                    }
                    self.receiveNext(on: task)
                case .failure:
                    self.handleWSDisconnect()
                }
            }
        }
    }

    private func handleWSDisconnect() {
        isConnected = false
        pingTimer?.invalidate()
        pingTimer = nil
        wsTask?.cancel(with: .goingAway, reason: nil)
        wsTask = nil

        reconnectTask?.cancel()
        let delay = min(10.0, 1.0 * pow(1.5, Double(reconnectAttempt)))
        reconnectAttempt += 1
        reconnectTask = Task {
            try? await Task.sleep(nanoseconds: UInt64(delay * 1_000_000_000))
            if !Task.isCancelled {
                await MainActor.run {
                    self.connectWS()
                }
            }
        }
    }
}
