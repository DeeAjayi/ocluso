import SwiftUI

/// The app's colours: violet paper, and the sunrise from the logo for what matters.
enum Theme {
    private static func dynamic(_ light: UInt32, _ dark: UInt32) -> Color {
        Color(nsColor: NSColor(name: nil) { a in
            a.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua ? ns(dark) : ns(light)
        })
    }
    static func ns(_ hex: UInt32) -> NSColor {
        NSColor(srgbRed: CGFloat(hex >> 16 & 0xFF) / 255, green: CGFloat(hex >> 8 & 0xFF) / 255, blue: CGFloat(hex & 0xFF) / 255, alpha: 1)
    }
    static func hex(_ h: UInt32) -> Color { Color(nsColor: ns(h)) }

    static let paper = dynamic(0xFDFCFE, 0x272036)   // pages
    static let pane = dynamic(0xF5F1FA, 0x211A2F)    // search field and list
    static let raised = dynamic(0xFFFFFF, 0x332A46)  // buttons, fields
    static let line = dynamic(0xE6DFEE, 0x3D3352)
    static let ink = dynamic(0x1C1433, 0xF5F0FC)
    static let soft = dynamic(0x5E5671, 0xB9AFCC)
    static let accent = dynamic(0x4A2FD0, 0xB09DFF)
    static let fill = dynamic(0x4A2FD0, 0x6B4DE6)    // behind white text
    static let selection = dynamic(0xE3DAFB, 0x463A68)
    static let hover = dynamic(0xECE6F6, 0x2E2640)
    static let good = dynamic(0x0B7A57, 0x74DBB0)
    static let warn = dynamic(0xAD4006, 0xFFB37E)
    static let bad = dynamic(0xBF2317, 0xFF988E)

    // Activity chart. Checked for contrast and colour blindness on `paper`.
    static let agent = dynamic(0x5A36DB, 0x9478FF)
    static let you = dynamic(0x1B8FA6, 0x2E9DB5)
    static let blocked = dynamic(0xD9481C, 0xE8663C)

    static let sunrise = LinearGradient(colors: [hex(0x3A2BD1), hex(0x8A3EE6), hex(0xC8429D)], startPoint: .leading, endPoint: .trailing)
    static let corner: CGFloat = 8
}

/// The logo as a shape: a sun behind blinds. Slats match `Brand`.
struct BlindSun: Shape {
    func path(in r: CGRect) -> Path {
        var slats = Path()
        for s in Brand.slats {
            slats.addRect(CGRect(x: r.minX, y: r.minY + s.0 * r.height, width: r.width, height: (s.1 - s.0) * r.height))
        }
        return slats.intersection(Path(ellipseIn: r))
    }
}

/// A key's life as a day: the sun rises when the key is new and sets when it runs out.
struct Sky: View {
    enum Mood { case day, evening, night }
    let mood: Mood
    /// 0 = just replaced, 1 = run out, nil = no end known.
    var fraction: Double?
    var from = ""
    var to = ""
    var inset: CGFloat = 22
    @Environment(\.colorScheme) private var scheme

    static func colors(_ mood: Mood, _ scheme: ColorScheme) -> [Color] {
        let day: [UInt32] = scheme == .dark ? [0x3B3168, 0x59406F, 0x7A4E6A] : [0xE6DFFF, 0xF6E3F2, 0xFFE6D3]
        let evening: [UInt32] = [0x3A2BD1, 0x8A3EE6, 0xD4489A, 0xFF8A55]
        let night: [UInt32] = [0x1E1548, 0x40205E, 0x6B2A55]
        switch mood {
        case .day: return day.map(Theme.hex)
        case .evening: return evening.map(Theme.hex)
        case .night: return night.map(Theme.hex)
        }
    }
    /// Text that reads on this sky.
    static func ink(_ mood: Mood) -> Color { mood == .day ? Theme.ink : .white }

    var body: some View {
        let pale = mood == .day && scheme == .light
        let ink = Self.ink(mood)
        GeometryReader { g in
            let labels: CGFloat = from.isEmpty && to.isEmpty ? 14 : 30
            let horizon = g.size.height - labels
            let rx = max(g.size.width / 2 - inset, 1)
            let ry = max(horizon - 30, 1)
            let mid = CGPoint(x: g.size.width / 2, y: horizon)
            let f = min(max(fraction ?? 0.5, 0), 1)
            let sun = CGPoint(x: mid.x - cos(.pi * f) * rx, y: mid.y - sin(.pi * f) * ry + (mood == .night ? 5 : 0))
            ZStack(alignment: .topLeading) {
                way(fraction == nil ? 0 : f, 1, mid, rx, ry, sun).stroke(ink.opacity(pale ? 0.35 : 0.5), style: StrokeStyle(lineWidth: 1.5, lineCap: .round, dash: [1, 5]))
                if fraction != nil { way(0, f, mid, rx, ry, sun).stroke(ink.opacity(pale ? 0.35 : 0.7), style: StrokeStyle(lineWidth: 1.5, lineCap: .round)) }
                ZStack(alignment: .topLeading) {
                    Circle().fill(RadialGradient(colors: [Theme.hex(0xFFC36B).opacity(pale ? 0.75 : 0.5), Theme.hex(0xFFC36B).opacity(0)], center: .center, startRadius: 6, endRadius: 46))
                        .frame(width: 92, height: 92).position(sun)
                    BlindSun().fill(LinearGradient(colors: sunColors, startPoint: .top, endPoint: .bottom)).frame(width: 30, height: 30).position(sun)
                }
                .frame(width: g.size.width, height: g.size.height)
                .mask(alignment: .top) { Rectangle().frame(width: g.size.width + 120, height: max(horizon, 0) + 60).offset(y: -60) } // it sinks behind the horizon
                Rectangle().fill(ink.opacity(pale ? 0.25 : 0.4)).frame(width: max(g.size.width - 8, 0), height: 1).offset(x: 4, y: horizon)
                HStack {
                    Text(from)
                    Spacer(minLength: 4)
                    Text(to).fontWeight(.semibold)
                }
                .font(.system(size: 11)).lineLimit(1).foregroundStyle(ink.opacity(pale ? 0.8 : 0.95))
                .padding(.horizontal, 6).offset(y: horizon + 7)
            }
        }
        .accessibilityHidden(true)
    }

    /// The way travelled or still ahead, with a gap around the sun.
    private func way(_ from: Double, _ to: Double, _ mid: CGPoint, _ rx: CGFloat, _ ry: CGFloat, _ sun: CGPoint) -> Path {
        var p = Path(), drawing = false
        for x in stride(from: from, through: to, by: 0.01) {
            let a = Double.pi * x
            let pt = CGPoint(x: mid.x - cos(a) * rx, y: mid.y - sin(a) * ry)
            if hypot(pt.x - sun.x, pt.y - sun.y) <= 19 { drawing = false; continue }
            if drawing { p.addLine(to: pt) } else { p.move(to: pt); drawing = true }
        }
        return p
    }

    private var sunColors: [Color] {
        switch mood {
        case .day: return scheme == .dark ? [Theme.hex(0xFFE3A6), Theme.hex(0xFFA96B)] : [Theme.hex(0xFFA63D), Theme.hex(0xF2603E)]
        case .evening: return [Theme.hex(0xFFF3CF), Theme.hex(0xFFD184)]
        case .night: return [Theme.hex(0xFF9C7A), Theme.hex(0xE4564F)]
        }
    }
}

/// The coloured surface a sky sits on.
struct SkyBackground: View {
    let mood: Sky.Mood
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        LinearGradient(colors: Sky.colors(mood, scheme), startPoint: .topLeading, endPoint: .bottomTrailing)
            .overlay(Slats().opacity(mood == .day && scheme == .light ? 5 : 1))
    }
}

/// Faint slats across a coloured surface, the blinds from the logo.
struct Slats: View {
    var body: some View {
        Canvas { c, size in
            var y: CGFloat = 0, h: CGFloat = 5
            while y < size.height {
                c.fill(Path(CGRect(x: 0, y: y, width: size.width, height: h)), with: .color(.white.opacity(0.055)))
                y += h + 11
                h += 1.6
            }
        }
        .accessibilityHidden(true)
    }
}

// MARK: - Controls

/// The one main button on a page.
struct MainButton: ButtonStyle {
    var strong = true
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration c: Configuration) -> some View {
        c.label
            .font(.system(size: 13, weight: .semibold)).lineLimit(1).fixedSize()
            .padding(.horizontal, 14).frame(height: 30)
            .foregroundStyle(strong ? .white : Theme.ink)
            .background(strong ? Theme.fill : Theme.raised, in: RoundedRectangle(cornerRadius: Theme.corner, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: Theme.corner, style: .continuous).strokeBorder(strong ? .clear : Theme.line))
            .brightness(c.isPressed ? -0.08 : 0)
            .opacity(enabled ? 1 : 0.45)
            .contentShape(Rectangle())
    }
}

/// Small button inside a row.
struct PillButton: ButtonStyle {
    var strong = false
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration c: Configuration) -> some View {
        c.label
            .font(.system(size: 11.5, weight: .semibold)).lineLimit(1).fixedSize()
            .padding(.horizontal, 10).frame(height: 22)
            .foregroundStyle(strong ? .white : Theme.accent)
            .background(strong ? Theme.fill : Theme.raised, in: Capsule(style: .circular))
            .overlay(RoundedRectangle(cornerRadius: 11, style: .circular).strokeBorder(strong ? .clear : Theme.line))
            .brightness(c.isPressed ? -0.08 : 0)
            .opacity(enabled ? 1 : 0.45)
            .contentShape(Capsule())
    }
}

struct IconButton: ButtonStyle {
    func makeBody(configuration c: Configuration) -> some View { Face(configuration: c) }
    private struct Face: View {
        let configuration: Configuration
        @Environment(\.isEnabled) private var enabled
        @State private var over = false
        var body: some View {
            configuration.label
                .font(.system(size: 14, weight: .medium)).foregroundStyle(Theme.ink)
                .frame(width: 30, height: 30)
                .background(over || configuration.isPressed ? Theme.hover : .clear, in: RoundedRectangle(cornerRadius: Theme.corner, style: .continuous))
                .opacity(enabled ? 1 : 0.4)
                .contentShape(Rectangle())
                .onHover { over = $0 }
        }
    }
}

/// "⇧⌘C" on the gradient bar.
struct KeyCap: View {
    let text: String
    var body: some View {
        Text(text).font(.system(size: 11, weight: .semibold, design: .rounded)).lineLimit(1).fixedSize()
            .padding(.horizontal, 6).frame(minWidth: 22, minHeight: 20)
            .background(.white.opacity(0.22), in: RoundedRectangle(cornerRadius: 5, style: .continuous))
            .accessibilityHidden(true)
    }
}

/// A vertically scrolling page.
struct Scroll<Content: View>: View {
    @ViewBuilder var content: Content
    var body: some View { ScrollView(.vertical) { content.frame(maxWidth: .infinity, alignment: .topLeading) } }
}

/// Small heading above a group of rows.
struct Heading: View {
    let text: String
    var detail = ""
    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            Text(text).font(.system(size: 13, weight: .semibold)).foregroundStyle(Theme.ink).accessibilityAddTraits(.isHeader)
            Spacer(minLength: 8)
            Text(detail).font(.system(size: 12)).foregroundStyle(Theme.soft)
        }
        .lineLimit(1)
    }
}

/// A centred message for empty, loading and failed pages.
struct Blank<Actions: View>: View {
    let title: String
    var text = ""
    var mood = Sky.Mood.day
    @ViewBuilder var actions: Actions
    var body: some View {
        VStack(spacing: 14) {
            Sky(mood: mood, fraction: mood == .night ? 1 : nil, inset: 22).frame(width: 170, height: 84)
                .background(SkyBackground(mood: mood))
                .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
            VStack(spacing: 6) {
                Text(title).font(.system(size: 17, weight: .semibold)).foregroundStyle(Theme.ink).accessibilityAddTraits(.isHeader)
                if !text.isEmpty { Text(text).font(.system(size: 13)).foregroundStyle(Theme.soft).textSelection(.enabled) }
            }
            .multilineTextAlignment(.center).fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 8) { actions }
        }
        .frame(maxWidth: 400).padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

extension Blank where Actions == EmptyView {
    init(title: String, text: String = "", mood: Sky.Mood = .day) { self.init(title: title, text: text, mood: mood) { EmptyView() } }
}
