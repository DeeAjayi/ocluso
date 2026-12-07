import SwiftUI

// MARK: - Health presentation

enum HealthStyle {
    static func color(_ t: Token) -> Color {
        switch t.health.level {
        case 0: return t.isUnverified ? .blue : .green
        case 1: return .orange
        case 2: return .red
        default: return .gray
        }
    }

    static func title(_ t: Token) -> String {
        switch t.health.status {
        case "ok": return t.isUnverified ? "No check set up" : "Healthy"
        case "unchecked": return "Not checked yet"
        case "expiring": return "Expiring soon"
        case "expired": return "Expired"
        case "rotation_due": return "Rotation due"
        case "rotation_overdue": return "Rotation overdue"
        case "invalid": return "Invalid"
        case "check_error": return "Check failed"
        default: return t.health.status.replacingOccurrences(of: "_", with: " ").capitalized
        }
    }

    static func symbol(_ t: Token) -> String {
        switch t.health.level {
        case 0: return t.isUnverified ? "questionmark.circle.fill" : "checkmark.circle.fill"
        case 1: return "exclamationmark.triangle.fill"
        case 2: return "xmark.octagon.fill"
        default: return "questionmark.diamond.fill"
        }
    }

    /// One short line for lists: the most relevant fact about the token.
    static func subtitle(_ t: Token) -> String {
        let h = t.health
        if h.level != 0, let r = h.reasons?.first { return r.prefix(1).uppercased() + r.dropFirst() }
        if let d = h.expires_in_days { return d == 0 ? "Expires today" : "Expires in \(d) day\(d == 1 ? "" : "s")" }
        if let c = t.commands, !c.isEmpty { return "Auto: " + c.joined(separator: ", ") }
        return "$" + (t.env ?? [t.name]).joined(separator: ", $")
    }
}

struct HealthPill: View {
    let token: Token
    var body: some View {
        let c = HealthStyle.color(token)
        Label(HealthStyle.title(token), systemImage: HealthStyle.symbol(token))
            .font(.callout.weight(.semibold))
            .padding(.horizontal, 10).padding(.vertical, 5)
            .background(c.opacity(0.15), in: Capsule())
            .labelStyle(TintedIcon(tint: c))
            .help((token.health.reasons ?? []).joined(separator: "\n"))
    }
}

/// Normal text with a coloured icon: orange or green text is hard to read in light mode.
struct TintedIcon: LabelStyle {
    let tint: Color
    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 6) { configuration.icon.foregroundStyle(tint); configuration.title }
    }
}

/// Status for list rows. Each state has its own shape, so it reads without colour.
struct HealthIcon: View {
    let token: Token
    var body: some View {
        Image(systemName: HealthStyle.symbol(token)).foregroundStyle(HealthStyle.color(token))
            .help(HealthStyle.title(token))
            .accessibilityLabel(HealthStyle.title(token))
    }
}

// MARK: - Provider badge

enum ProviderStyle {
    /// Where to create a new token. Only for the provider's own site: `api_url`
    /// is editable metadata, so never build a link from it.
    @MainActor static func tokenPage(_ t: Token) -> URL? {
        guard (t.api_url ?? "").isEmpty else { return nil }
        if let page = ProviderInfo.all.first(where: { $0.name == t.provider })?.page { return URL(string: page) }
        return nil
    }

    @MainActor static func info(_ p: String?) -> (label: String, color: Color, symbol: String) {
        switch p ?? "" {
        case "github": return ("GitHub", Color(red: 0.55, green: 0.42, blue: 0.95), "chevron.left.forwardslash.chevron.right")
        case "gitlab": return ("GitLab", .orange, "point.3.connected.trianglepath.dotted")
        case "openai": return ("OpenAI", .teal, "sparkles")
        case "anthropic": return ("Anthropic", Color(red: 0.85, green: 0.55, blue: 0.38), "asterisk")
        case "gemini": return ("Gemini", .blue, "diamond.fill")
        case "jwt": return ("JWT", .purple, "signature")
        case "custom": return ("Custom check", .gray, "wrench.and.screwdriver.fill")
        case "aws": return ("AWS", .orange, "cloud.fill")
        default: return (ProviderInfo.all.first { $0.name == p }?.label ?? "Token", .secondary, "key.fill")
        }
    }
}

struct ProviderBadge: View {
    let provider: String?
    var size: CGFloat = 30
    var body: some View {
        let i = ProviderStyle.info(provider)
        RoundedRectangle(cornerRadius: size * 0.28, style: .continuous)
            .fill(LinearGradient(colors: [i.color.opacity(0.95), i.color.opacity(0.6)], startPoint: .topLeading, endPoint: .bottomTrailing))
            .frame(width: size, height: size)
            .overlay(Image(systemName: i.symbol).font(.system(size: size * 0.45, weight: .semibold)).foregroundStyle(.white))
            .shadow(color: i.color.opacity(0.25), radius: 3, y: 1)
            .accessibilityLabel(i.label)
    }
}

// MARK: - Layout helpers

struct InlineError: View {
    let text: String
    var body: some View {
        Label(text, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red).font(.callout)
            .fixedSize(horizontal: false, vertical: true)
    }
}

struct Card<Content: View>: View {
    let title: String
    let symbol: String
    @ViewBuilder var content: Content
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label(title, systemImage: symbol).font(.subheadline.weight(.semibold)).foregroundStyle(.secondary)
            content
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .padding(16)
        .background(.background.secondary, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(.separator.opacity(0.6)))
    }
}

struct StatTile: View {
    let value: String
    let label: String
    let symbol: String
    let tint: Color
    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: symbol).font(.title2).foregroundStyle(tint).accessibilityHidden(true)
                .frame(width: 40, height: 40).background(tint.opacity(0.14), in: RoundedRectangle(cornerRadius: 10))
            VStack(alignment: .leading, spacing: 2) {
                Text(value).font(.title2.weight(.bold)).monospacedDigit()
                Text(label).font(.callout).foregroundStyle(.secondary).lineLimit(1)
            }
            Spacer(minLength: 0)
        }
        .accessibilityElement(children: .combine)
        .padding(14)
        .background(.background.secondary, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(.separator.opacity(0.6)))
    }
}

struct Chip: View {
    let text: String
    var mono = false
    var tint: Color = .secondary
    var body: some View {
        Text(text)
            .font(mono ? .system(.callout, design: .monospaced) : .callout)
            .padding(.horizontal, 8).padding(.vertical, 3)
            .background(tint.opacity(0.12), in: RoundedRectangle(cornerRadius: 6))
            .foregroundStyle(tint == .secondary ? Color.primary : tint)
    }
}

/// A horizontal flow of chips.
struct ChipRow: View {
    let items: [String]
    var mono = false
    var tint: Color = .secondary
    var empty = "—"
    var body: some View {
        if items.isEmpty {
            Text(empty).foregroundStyle(.secondary)
        } else {
            FlowLayout(spacing: 6) { ForEach(items, id: \.self) { Chip(text: $0, mono: mono, tint: tint) } }
        }
    }
}

struct FlowLayout: Layout {
    var spacing: CGFloat = 6
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let maxW = proposal.width ?? .infinity
        var x: CGFloat = 0, y: CGFloat = 0, rowH: CGFloat = 0, widest: CGFloat = 0
        for s in subviews {
            let sz = s.sizeThatFits(.unspecified)
            if x > 0 && x + sz.width > maxW { x = 0; y += rowH + spacing; rowH = 0 }
            x += sz.width + spacing
            rowH = max(rowH, sz.height)
            widest = max(widest, x - spacing)
        }
        return CGSize(width: min(widest, maxW), height: y + rowH)
    }
    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX, y = bounds.minY, rowH: CGFloat = 0
        for s in subviews {
            let sz = s.sizeThatFits(.unspecified)
            if x > bounds.minX && x + sz.width > bounds.maxX { x = bounds.minX; y += rowH + spacing; rowH = 0 }
            s.place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(sz))
            x += sz.width + spacing
            rowH = max(rowH, sz.height)
        }
    }
}

/// A command the user can copy (commands only - never values).
struct CommandSnippet: View {
    let command: String
    @State private var copied = false
    var body: some View {
        HStack {
            Text("$ ").foregroundStyle(.secondary) + Text(command)
            Spacer()
            Button {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(command, forType: .string)
                copied = true
                DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { copied = false }
            } label: {
                Image(systemName: copied ? "checkmark" : "doc.on.doc")
            }
            .buttonStyle(.borderless).help("Copy command").accessibilityLabel(copied ? "Copied" : "Copy command")
        }
        .font(.system(.callout, design: .monospaced))
        .textSelection(.enabled)
        .padding(.horizontal, 10).padding(.vertical, 7)
        .background(.background, in: RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(.separator))
    }
}

/// Progress through a time window (e.g. rotation period), coloured by urgency.
struct TimeBar: View {
    let fraction: Double
    var body: some View {
        let f = min(max(fraction, 0), 1)
        let c: Color = f >= 1 ? .red : (f > 0.85 ? .orange : .green)
        GeometryReader { g in
            ZStack(alignment: .leading) {
                Capsule().fill(.quaternary)
                Capsule().fill(c.gradient).frame(width: max(6, g.size.width * f))
            }
        }
        .frame(height: 6)
    }
}
