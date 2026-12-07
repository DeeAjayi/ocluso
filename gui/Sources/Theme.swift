import SwiftUI

/// The app's colours, the ones of its icon: ink, paper and one mint. Colour is kept for what
/// matters: a state, an agent, the one button to press.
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

    static let bg = dynamic(0xF2F5F5, 0x070B0D)      // the window, under the glow
    static let paper = dynamic(0xF7F9F9, 0x0B1114)   // sheets and plain pages
    static let pane = dynamic(0xECF0F0, 0x0A0F12)    // a quieter surface beside a page
    static let raised = dynamic(0xFFFFFF, 0x151D21)  // fields, small buttons
    static let line = dynamic(0xDCE3E2, 0x1F292D)
    static let ink = dynamic(0x0B1012, 0xEEF4F3)
    static let soft = dynamic(0x55615F, 0x8FA09E)
    static let faint = dynamic(0x7B8886, 0x5F6F6D)   // labels in small capitals
    static let accent = dynamic(0x0A7566, 0x5EEAD4)  // links, and what is chosen
    static let fill = dynamic(0x0A7566, 0x5EEAD4)    // flat stand-in for the main button's gradient
    static let onFill = dynamic(0xFFFFFF, 0x04211D)  // text on it
    static let selection = dynamic(0xD7EFEA, 0x16302F)
    static let hover = dynamic(0xE6ECEB, 0x131B1F)
    static let good = dynamic(0x1A7F37, 0x86D98B)
    static let warn = dynamic(0x9A5B00, 0xF5B36B)
    static let bad = dynamic(0xBF2317, 0xFF8E84)

    // Who did it, in the charts. Checked for contrast and colour blindness on the page
    // (dataviz validator, both modes); a blocked attempt also has its own shape.
    static let agent = dynamic(0x00897A, 0x22B39F)
    static let you = dynamic(0x2F6FE4, 0x5B96F2)
    static let blocked = dynamic(0xD9481C, 0xE66A40)

    /// The main button: lit from above.
    static func button(_ scheme: ColorScheme) -> LinearGradient {
        LinearGradient(colors: scheme == .dark ? [hex(0x8AF5E3), hex(0x3FD6BE)] : [hex(0x14917F), hex(0x0A7566)], startPoint: .top, endPoint: .bottom)
    }
    static func glow(_ scheme: ColorScheme) -> Color { hex(0x2EBFA8).opacity(scheme == .dark ? 0.38 : 0.26) }
    static let corner: CGFloat = 10
}

/// The window's own light: a mint glow from the top left, a little blue and amber far off.
struct Aurora: View {
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        let dark = scheme == .dark
        GeometryReader { g in
            ZStack {
                Theme.bg
                RadialGradient(colors: [Theme.hex(0x2EBFA8).opacity(dark ? 0.22 : 0.20), .clear], center: UnitPoint(x: 0.22, y: -0.08), startRadius: 0, endRadius: max(g.size.width * 0.62, 520))
                RadialGradient(colors: [Theme.hex(0x6FA3F7).opacity(dark ? 0.10 : 0.10), .clear], center: UnitPoint(x: 0.96, y: 0.04), startRadius: 0, endRadius: max(g.size.width * 0.5, 420))
                RadialGradient(colors: [Theme.hex(0xF5B36B).opacity(dark ? 0.06 : 0.08), .clear], center: UnitPoint(x: 0.6, y: 1.18), startRadius: 0, endRadius: max(g.size.width * 0.55, 460))
            }
        }
        .ignoresSafeArea().accessibilityHidden(true)
    }
}

/// A card of glass: a faint fill that is lighter at the top, a hairline, and a shadow under it.
struct Glass: ViewModifier {
    var radius: CGFloat = 18
    var tint: Color? // the edge and a wash of this colour, for the one card that matters
    var lifted = true
    @Environment(\.colorScheme) private var scheme
    func body(content: Content) -> some View {
        let dark = scheme == .dark
        let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
        content
            .background {
                ZStack {
                    shape.fill(LinearGradient(colors: dark ? [.white.opacity(0.060), .white.opacity(0.024)] : [.white.opacity(0.96), .white.opacity(0.74)], startPoint: .top, endPoint: .bottom))
                    if let t = tint { shape.fill(LinearGradient(colors: [t.opacity(dark ? 0.15 : 0.12), .clear], startPoint: .topLeading, endPoint: UnitPoint(x: 0.6, y: 0.9))) }
                }
                .shadow(color: (tint ?? .black).opacity(lifted ? (tint != nil ? 0.20 : (dark ? 0.34 : 0.09)) : 0), radius: lifted ? 22 : 0, y: lifted ? 12 : 0)
            }
            .overlay {
                shape.strokeBorder(LinearGradient(colors: tint.map { [$0.opacity(0.55), $0.opacity(0.22)] } ?? (dark ? [.white.opacity(0.13), .white.opacity(0.05)] : [.black.opacity(0.05), .black.opacity(0.10)]), startPoint: .top, endPoint: .bottom), lineWidth: 1)
            }
    }
}
extension View {
    func glass(_ radius: CGFloat = 18, tint: Color? = nil, lifted: Bool = true) -> some View { modifier(Glass(radius: radius, tint: tint, lifted: lifted)) }
}

/// "TODAY, WITH YOUR KEYS": a quiet label over a part of a page.
struct Eyebrow: View {
    let text: String
    var body: some View {
        Text(text.uppercased()).font(.system(size: 11, weight: .semibold)).kerning(1.4).foregroundStyle(Theme.faint).lineLimit(1)
    }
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
        let day: [UInt32] = scheme == .dark ? [0x14302E, 0x1D3F3B, 0x4A3A28] : [0xD9F2EC, 0xECF5F1, 0xFFEAD3]
        let evening: [UInt32] = [0x0A2F38, 0x135B5C, 0x8C5A2B, 0xCB7230]
        let night: [UInt32] = [0x0A1416, 0x162B30, 0x4D2A26]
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
    func makeBody(configuration c: Configuration) -> some View { Face(c: c, strong: strong) }
    private struct Face: View {
        let c: Configuration
        let strong: Bool
        @Environment(\.isEnabled) private var enabled
        @Environment(\.colorScheme) private var scheme
        @State private var over = false
        var body: some View {
            let shape = RoundedRectangle(cornerRadius: Theme.corner, style: .continuous)
            c.label
                .font(.system(size: 13, weight: .semibold)).lineLimit(1).fixedSize()
                .padding(.horizontal, 15).frame(height: 32)
                .foregroundStyle(strong ? Theme.onFill : Theme.ink)
                .background {
                    if strong {
                        shape.fill(Theme.button(scheme)).overlay(shape.strokeBorder(LinearGradient(colors: [.white.opacity(0.5), .clear], startPoint: .top, endPoint: .center), lineWidth: 1))
                            .shadow(color: Theme.glow(scheme).opacity(enabled ? 1 : 0), radius: over ? 16 : 11, y: 6)
                    } else {
                        shape.fill(scheme == .dark ? Color.white.opacity(over ? 0.10 : 0.06) : Color.white.opacity(over ? 1 : 0.8)).overlay(shape.strokeBorder(Theme.line))
                    }
                }
                .brightness(c.isPressed ? -0.07 : (over && strong ? 0.03 : 0))
                .scaleEffect(c.isPressed ? 0.98 : 1)
                .opacity(enabled ? 1 : 0.45)
                .contentShape(Rectangle())
                .onHover { over = $0 }
                .animation(.easeOut(duration: 0.12), value: over)
        }
    }
}

/// Small button inside a row.
struct PillButton: ButtonStyle {
    var strong = false
    func makeBody(configuration c: Configuration) -> some View { Face(c: c, strong: strong) }
    private struct Face: View {
        let c: Configuration
        let strong: Bool
        @Environment(\.isEnabled) private var enabled
        @Environment(\.colorScheme) private var scheme
        var body: some View {
            c.label
                .font(.system(size: 11.5, weight: .semibold)).lineLimit(1).fixedSize()
                .padding(.horizontal, 11).frame(height: 24)
                .foregroundStyle(strong ? Theme.onFill : Theme.accent)
                .background {
                    if strong { Capsule().fill(Theme.button(scheme)).shadow(color: Theme.glow(scheme).opacity(0.7), radius: 8, y: 4) }
                    else { Capsule().fill(scheme == .dark ? Color.white.opacity(0.07) : Color.white.opacity(0.9)).overlay(Capsule().strokeBorder(Theme.line)) }
                }
                .brightness(c.isPressed ? -0.08 : 0)
                .opacity(enabled ? 1 : 0.45)
                .contentShape(Capsule())
        }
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
