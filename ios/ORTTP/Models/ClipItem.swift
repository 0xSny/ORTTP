import Foundation

struct ClipItem: Identifiable, Codable, Equatable {
    let id: String
    let kind: String
    let text: String?
    let imageUrl: String?
    let thumbUrl: String?
    let mimeType: String?
    let fileName: String?
    let size: Int64?
    let width: Int?
    let height: Int?
    let sender: String
    let createdAt: String
    let expiresAt: String?

    var isImage: Bool {
        kind == "image"
    }

    var formattedTime: String {
        let isoFrac = ISO8601DateFormatter()
        isoFrac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let isoPlain = ISO8601DateFormatter()
        isoPlain.formatOptions = [.withInternetDateTime]

        guard let date = isoFrac.date(from: createdAt) ?? isoPlain.date(from: createdAt) else {
            return ""
        }
        let f = DateFormatter()
        f.dateFormat = "HH:mm:ss"
        return f.string(from: date)
    }

    var remainingTTLText: String? {
        guard let expiresAt = expiresAt, !expiresAt.isEmpty else { return nil }
        let isoFrac = ISO8601DateFormatter()
        isoFrac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let isoPlain = ISO8601DateFormatter()
        isoPlain.formatOptions = [.withInternetDateTime]
        guard let exp = isoFrac.date(from: expiresAt) ?? isoPlain.date(from: expiresAt) else {
            return nil
        }
        let diff = exp.timeIntervalSinceNow
        if diff <= 0 { return "即将销毁" }
        let mins = Int(ceil(diff / 60.0))
        return "\(mins)分钟后销毁"
    }

    var formattedSize: String {
        guard let size = size, size > 0 else { return "" }
        if size < 1024 { return "\(size) B" }
        if size < 1024 * 1024 {
            return String(format: "%.1f KB", Double(size) / 1024.0)
        }
        return String(format: "%.2f MB", Double(size) / (1024.0 * 1024.0))
    }

    var firstURL: URL? {
        guard let text = text, !text.isEmpty else { return nil }
        let detector = try? NSDataDetector(types: NSTextCheckingResult.CheckingType.link.rawValue)
        let range = NSRange(location: 0, length: (text as NSString).length)
        return detector?.firstMatch(in: text, options: [], range: range)?.url
    }
}

struct ItemsResponse: Codable {
    let items: [ClipItem]
}

struct HealthResponse: Codable {
    let ok: Bool
    let version: String
    let authRequired: Bool
    let itemCount: Int
}

struct WSMessage: Codable {
    let type: String
    let item: ClipItem?
    let id: String?
}
