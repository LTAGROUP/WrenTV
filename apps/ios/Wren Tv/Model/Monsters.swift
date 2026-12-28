import SwiftUI

/// A profile's monster. The drawings are in design/monsters.js, which
/// design/monsters_export.js writes here as shapes, so they stay sharp at any
/// size and their eyes can blink.
struct Monster: Identifiable, Sendable {
    struct Shape: Sendable {
        let path: Path
        let fill: Color?
        let stroke: Color?
        let width: CGFloat
        /// Which of `eyes` it's part of, or -1.
        let eye: Int
    }

    let id: String
    let name: String
    let line: String
    /// Its own ground, as "#RRGGBB".
    let color: String
    let shapes: [Shape]
    let eyes: [CGPoint]

    static let egg = "egg"
    static let all: [Monster] = load()
    private static let byID = Dictionary(uniqueKeysWithValues: all.map { ($0.id, $0) })
    /// Nil for one a newer app has and this doesn't.
    static func named(_ id: String) -> Monster? { byID[id] }

    private static func load() -> [Monster] {
        guard let url = Bundle.main.url(forResource: "Monsters", withExtension: "json"), let data = try? Data(contentsOf: url),
              let list = try? JSONSerialization.jsonObject(with: data) as? [[String: Any]] else { return [] }
        return list.compactMap { m in
            guard let id = m["id"] as? String, let name = m["name"] as? String, let line = m["line"] as? String,
                  let color = m["color"] as? String, let shapes = m["shapes"] as? [[Any]] else { return nil }
            let eyes = (m["eyes"] as? [[Double]] ?? []).map { CGPoint(x: $0[0], y: $0[1]) }
            return Monster(id: id, name: name, line: line, color: color, shapes: shapes.compactMap(shape), eyes: eyes)
        }
    }

    private static func shape(_ s: [Any]) -> Shape? {
        guard s.count == 5, let d = s[0] as? String, let fill = s[1] as? String, let stroke = s[2] as? String,
              let width = s[3] as? Double, let eye = s[4] as? Int else { return nil }
        return Shape(path: path(d), fill: Color(hex: fill), stroke: Color(hex: stroke), width: width, eye: eye)
    }

    /// Reads "M1 2L3 4C…Z", the only commands the export writes.
    private static func path(_ d: String) -> Path {
        var p = Path()
        let scan = Scanner(string: d)
        func point() -> CGPoint { CGPoint(x: scan.scanDouble() ?? 0, y: scan.scanDouble() ?? 0) }
        while let op = scan.scanCharacter() {
            switch op {
            case "M": p.move(to: point())
            case "L": p.addLine(to: point())
            case "C":
                let a = point(), b = point()
                p.addCurve(to: point(), control1: a, control2: b)
            case "Z": p.closeSubpath()
            default: return p
            }
        }
        return p
    }
}

extension Color {
    /// "#RRGGBB", or "#RRGGBBAA" where it's see-through.
    init?(hex: String) {
        guard hex.hasPrefix("#"), let n = UInt64(hex.dropFirst(), radix: 16), hex.count == 7 || hex.count == 9 else { return nil }
        let v = hex.count == 9 ? n : n << 8 | 0xFF
        self.init(.sRGB, red: Double(v >> 24 & 0xFF) / 255, green: Double(v >> 16 & 0xFF) / 255,
                  blue: Double(v >> 8 & 0xFF) / 255, opacity: Double(v & 0xFF) / 255)
    }
}
