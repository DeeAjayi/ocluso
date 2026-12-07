import SwiftUI

// MARK: - A key's state in words

@MainActor enum KeyWords {
    /// What is wrong, for a list row: "Runs out in 9 days".
    static func short(_ t: Token) -> String {
        if t.isInvalid { return "Doesn't work any more" }
        if let e = t.expires_at, t.ends == e { return left(e, t.health.expires_in_days, "Runs out", "Ran out") }
        if let due = t.health.rotation_due { return left(due, t.health.rotation_in_days, "Replace", "Was due") }
        return t.health.reasons?.first.map(sentence) ?? "Needs a look"
    }

    private static func left(_ d: Date, _ days: Int?, _ ahead: String, _ past: String) -> String {
        let n = days ?? Int((d.timeIntervalSinceNow / 86400).rounded())
        if d <= Date() { return n == 0 ? "\(past) today" : "\(past) \(Fmt.count(-n, "day")) ago" }
        return n == 0 ? "\(ahead) today" : (n == 1 ? "\(ahead) tomorrow" : "\(ahead) in \(n) days")
    }

    /// What to do about it, for a notification.
    static func advice(_ t: Token) -> String {
        if t.isInvalid { return t.canReplace ? "\(provider(t)) no longer accepts it. Replace it to keep your commands working." : "\(provider(t)) no longer accepts it." }
        return t.canReplace ? "Make a new one at \(provider(t)) and paste it into Ocluso." : (t.isElsewhere ? "Change it in \(t.storeLabel), then check it in Ocluso." : "Sign in again.")
    }

    private static func provider(_ t: Token) -> String { providerName(t) ?? "its provider" }
    static func providerName(_ t: Token) -> String? { ["", "custom", "jwt"].contains(t.provider ?? "") ? nil : ProviderStyle.info(t.provider).label }

    /// The quiet text at the end of a list row.
    static func trailing(_ t: Token) -> String {
        if t.isUnverified { return t.last_check?.status == "error" ? "couldn't check" : (hasCheck(t) ? "not checked" : "no check") }
        return t.ends.map(Fmt.short) ?? ""
    }
    /// It could be checked, but the last check did not say it works.
    static func unconfirmed(_ t: Token) -> Bool { hasCheck(t) && t.last_check?.status != "valid" }
    static func hasCheck(_ t: Token) -> Bool { t.check != nil || !["", "custom"].contains(t.provider ?? "") }

    /// The one status line on the key's page.
    static func status(_ t: Token) -> (word: String, rest: String, color: Color) {
        guard let c = t.last_check else {
            return ("Not checked yet", hasCheck(t) ? "" : ". Choose its provider under Edit", Theme.soft)
        }
        let when = ", checked \(Fmt.ago(c.at))"
        switch c.status {
        case "valid":
            if let e = t.expires_at, e <= Date() { return ("Ran out", " since the last check, \(Fmt.ago(c.at))", Theme.bad) }
            return ("Works", (c.identity.map { $0.isEmpty ? "" : " as \($0)" } ?? "") + when, Theme.good)
        case "invalid": return ("Doesn't work", c.message.map { ": \($0)" } ?? "", Theme.bad)
        default: return ("Couldn't be checked", c.message.map { ": \(plain($0, t))" } ?? "", Theme.soft)
        }
    }

    /// Go's network errors, for people.
    static func plain(_ message: String, _ t: Token) -> String {
        let offline = ["dial tcp", "no such host", "connection refused", "network is unreachable", "timeout", "deadline exceeded"]
        return offline.contains { message.contains($0) } ? "\(provider(t)) didn't answer. Are you online?" : message
    }

    static func sentence(_ s: String) -> String { s.prefix(1).uppercased() + s.dropFirst() }

    static func agents(_ t: Token) -> String {
        guard let some = t.agents else { return "Can use it, not print it" }
        return some.isEmpty ? "Off-limits" : "Only \(some.map(Agents.label).formatted(.list(type: .and))), without being shown it"
    }

    /// Everything VoiceOver should say for a row.
    static func spoken(_ t: Token) -> String {
        "\(t.name), " + (t.needsAttention ? "needs you: \(short(t))" : (t.isUnverified ? trailing(t) : "works" + (t.ends.map { ", until \(Fmt.long($0))" } ?? "")))
    }
}

// MARK: - Provider marks

enum ProviderStyle {
    /// Where to create a new key. Only for the provider's own site: `api_url`
    /// is editable metadata, so never build a link from it.
    @MainActor static func tokenPage(_ t: Token) -> URL? {
        guard (t.api_url ?? "").isEmpty else { return nil }
        if let page = ProviderInfo.all.first(where: { $0.name == t.provider })?.page { return URL(string: page) }
        return nil
    }

    /// A colour people know the service by, and its initials. No logos.
    private static let marks: [String: (String, String, UInt32)] = [
        "github": ("GitHub", "GH", 0x24292F), "gitlab": ("GitLab", "GL", 0xE2512A), "openai": ("OpenAI", "O", 0x0F8F73),
        "anthropic": ("Anthropic", "A", 0xC8623F), "gemini": ("Gemini", "G", 0x2F6FE4), "aws": ("AWS", "aws", 0xB85C00),
        "jwt": ("JWT", "jwt", 0x7A2F8F), "custom": ("Custom check", "", 0x586A6D), "cloudflare": ("Cloudflare", "CF", 0xD9650B),
        "vercel": ("Vercel", "V", 0x171717), "netlify": ("Netlify", "N", 0x0E7F86), "digitalocean": ("DigitalOcean", "DO", 0x0B62E0),
        "heroku": ("Heroku", "H", 0x6B3FA0), "render": ("Render", "R", 0x5A2FD6), "supabase": ("Supabase", "S", 0x1E8A5B),
        "neon": ("Neon", "N", 0x0B8F5F), "terraform": ("HCP Terraform", "TF", 0x6D3FD1), "pulumi": ("Pulumi", "P", 0xB8459A),
        "npm": ("npm", "npm", 0xC22A2A), "circleci": ("CircleCI", "CI", 0x2B3440), "buildkite": ("Buildkite", "BK", 0x128A55),
        "snyk": ("Snyk", "SN", 0x43397D), "postman": ("Postman", "PM", 0xDE5425), "sentry": ("Sentry", "SE", 0x4B2E74),
        "datadog": ("Datadog", "DD", 0x632CA6), "pagerduty": ("PagerDuty", "PD", 0x04803A), "slack": ("Slack", "SL", 0x4A154B),
        "linear": ("Linear", "L", 0x4F5BD0), "notion": ("Notion", "N", 0x2F2B29), "figma": ("Figma", "F", 0xD8452B),
        "airtable": ("Airtable", "AT", 0x1A74C9), "asana": ("Asana", "AS", 0xD9484A), "stripe": ("Stripe", "S", 0x5B52E8),
        "sendgrid": ("SendGrid", "SG", 0x1578B8), "resend": ("Resend", "R", 0x1C1C1E), "typesafe": ("TypeSafe", "TS", 0x2A5FB0),
        "huggingface": ("Hugging Face", "HF", 0xA66A00), "openrouter": ("OpenRouter", "OR", 0x5560C8), "groq": ("Groq", "GQ", 0xD94A2B),
        "mistral": ("Mistral", "M", 0xD8560B), "xai": ("xAI", "xAI", 0x1A1A1D), "deepseek": ("DeepSeek", "DS", 0x3D5BEA),
        "cohere": ("Cohere", "CO", 0x39594D), "replicate": ("Replicate", "RE", 0x28242B), "elevenlabs": ("ElevenLabs", "11", 0x232323),
    ]

    /// The provider's own mark, where there is one to use.
    static func slug(_ p: String?) -> String? {
        guard let p else { return nil }
        let other = ["gemini": "googlegemini", "mistral": "mistralai", "jwt": "jsonwebtokens"]
        let s = other[p] ?? p
        return BrandIcons.paths[s] == nil ? nil : s
    }

    @MainActor static func info(_ p: String?) -> (label: String, letters: String, color: UInt32) {
        if let m = marks[p ?? ""] { return (m.0, m.1, m.2) }
        let label = ProviderInfo.all.first { $0.name == p }?.label ?? p ?? ""
        return (label.isEmpty || label == "none" ? "Key" : label, String(label.prefix(2)).uppercased(), 0x4F6266)
    }
}

struct ProviderMark: View {
    let provider: String?
    var name = "" // its initial stands in when the provider is unknown
    var size: CGFloat = 28
    var body: some View {
        let i = ProviderStyle.info(provider)
        let letters = provider == nil || provider == "none" ? String(name.prefix(1)).uppercased() : i.letters
        let c = Theme.hex(i.color)
        RoundedRectangle(cornerRadius: size * 0.27, style: .continuous).fill(c)
            .overlay(LinearGradient(colors: [.white.opacity(0.2), .clear], startPoint: .top, endPoint: .center).clipShape(RoundedRectangle(cornerRadius: size * 0.27, style: .continuous)))
            .overlay(RoundedRectangle(cornerRadius: size * 0.27, style: .continuous).strokeBorder(.white.opacity(0.16)))
            .frame(width: size, height: size)
            .overlay {
                if let slug = ProviderStyle.slug(provider), let mark = BrandIcons.image(slug) {
                    Image(nsImage: mark).resizable().renderingMode(.template).scaledToFit().frame(width: size * 0.56, height: size * 0.56)
                } else if letters.isEmpty {
                    Image(systemName: "key.fill").font(.system(size: size * 0.42, weight: .semibold))
                } else {
                    Text(letters).font(.system(size: size * (letters.count > 2 ? 0.33 : 0.42), weight: .bold, design: .rounded)).fixedSize()
                }
            }
            .foregroundStyle(.white)
            .accessibilityHidden(true)
    }
}

/// A symbol in the shape of a provider mark, for things that are not keys.
struct SymbolMark: View {
    let symbol: String
    var tint = Theme.accent
    var size: CGFloat = 28
    var body: some View {
        Image(systemName: symbol).font(.system(size: size * 0.46, weight: .semibold)).foregroundStyle(tint)
            .frame(width: size, height: size)
            .background(tint.opacity(0.14), in: RoundedRectangle(cornerRadius: size * 0.27, style: .continuous))
            .accessibilityHidden(true)
    }
}

/// Who did something: you, or an agent.
struct ActorMark: View {
    let actor: String
    var size: CGFloat = 28
    var body: some View {
        switch actor {
        case "human": round(Image(systemName: "person.fill").font(.system(size: size * 0.44)), Theme.you)
        case "check": round(Image(systemName: "checkmark").font(.system(size: size * 0.4, weight: .bold)), Theme.good)
        case "claude-code": letters("CC", 0xC8623F, "claude")
        case "codex": letters("CX", 0x0F8F73)
        case "cursor": letters("CU", 0x2B2B33, "cursor")
        case "claude-desktop": letters("CD", 0xC8623F, "claude")
        case "gemini-cli": letters("G", 0x2F6FE4, "googlegemini")
        case "windsurf": letters("W", 0x0E7F86, "windsurf")
        case "devin": letters("D", 0x0E7F86)
        case "copilot": letters("CP", 0x24292F, "githubcopilot")
        case "vscode": letters("VS", 0x1F6FB8)
        default: round(Image(systemName: "sparkles").font(.system(size: size * 0.46, weight: .semibold)), Theme.agent)
        }
    }
    private func round(_ i: some View, _ tint: Color) -> some View {
        i.foregroundStyle(tint).frame(width: size, height: size).background(tint.opacity(0.15), in: Circle()).accessibilityHidden(true)
    }
    /// The agent's own mark on its colour, or its initials where there is no mark to use.
    private func letters(_ s: String, _ c: UInt32, _ slug: String? = nil) -> some View {
        ZStack {
            Circle().fill(LinearGradient(colors: [Theme.hex(c).opacity(0.86), Theme.hex(c)], startPoint: .top, endPoint: .bottom))
            if let slug, let mark = BrandIcons.image(slug) {
                Image(nsImage: mark).resizable().renderingMode(.template).scaledToFit().frame(width: size * 0.56, height: size * 0.56)
            } else {
                Text(s).font(.system(size: size * 0.4, weight: .bold, design: .rounded))
            }
        }
        .foregroundStyle(.white)
        .frame(width: size, height: size)
        .overlay(Circle().strokeBorder(LinearGradient(colors: [.white.opacity(0.35), .white.opacity(0.05)], startPoint: .top, endPoint: .bottom)))
        .accessibilityHidden(true)
    }
}

// MARK: - Layout helpers

struct InlineError: View {
    let text: String
    var body: some View {
        Label(text, systemImage: "exclamationmark.triangle.fill").foregroundStyle(Theme.bad).font(.callout)
            .lineLimit(6).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
    }
}

/// A command or name in a list of facts.
struct Chip: View {
    let text: String
    var body: some View {
        Text(text).font(.system(size: 12, design: .monospaced)).lineLimit(1).truncationMode(.middle)
            .padding(.horizontal, 7).padding(.vertical, 2)
            .background(Theme.selection.opacity(0.55), in: RoundedRectangle(cornerRadius: 5, style: .continuous))
            .foregroundStyle(Theme.ink)
    }
}

struct ChipRow: View {
    let items: [String]
    var body: some View { FlowLayout(spacing: 5) { ForEach(items, id: \.self) { Chip(text: $0) } } }
}

struct FlowLayout: Layout {
    var spacing: CGFloat = 6
    /// Items wider than the line are offered the line's width, so they can truncate.
    private func size(_ s: LayoutSubview, _ maxW: CGFloat) -> CGSize {
        let sz = s.sizeThatFits(.unspecified)
        return sz.width > maxW ? s.sizeThatFits(ProposedViewSize(width: maxW, height: nil)) : sz
    }
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let maxW = proposal.width ?? .infinity
        var x: CGFloat = 0, y: CGFloat = 0, rowH: CGFloat = 0, widest: CGFloat = 0
        for s in subviews {
            let sz = size(s, maxW)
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
            let sz = size(s, bounds.width)
            if x > bounds.minX && x + sz.width > bounds.maxX + 0.5 { x = bounds.minX; y += rowH + spacing; rowH = 0 }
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
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(command).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            Button {
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(command, forType: .string)
                copied = true
                DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { copied = false }
            } label: {
                Text(copied ? "Copied" : "Copy").font(.system(size: 11.5, weight: .semibold)).foregroundStyle(Theme.accent)
            }
            .buttonStyle(.plain).help("Copy this command").accessibilityLabel(copied ? "Copied" : "Copy command")
        }
        .font(.system(size: 12, design: .monospaced)).foregroundStyle(Theme.ink)
        .padding(.horizontal, 10).padding(.vertical, 7)
        .background(Theme.raised, in: RoundedRectangle(cornerRadius: Theme.corner, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: Theme.corner, style: .continuous).strokeBorder(Theme.line))
    }
}

/// A `fix` from the CLI, only ever shown: a command gets a copy button, with any
/// remark after three spaces below it. Anything else is a sentence.
struct FixText: View {
    let fix: String
    var body: some View {
        let parts = fix.components(separatedBy: "   ")
        let first = parts[0].trimmingCharacters(in: .whitespaces)
        let remark = parts.dropFirst().joined(separator: " ").trimmingCharacters(in: CharacterSet(charactersIn: " ()"))
        let known = ["ocluso", "sudo", "chmod", "rm", "security", "export", "brew", "cd", "tokenward", "claude", "codex", "gemini", "code"]
        let isCommand = known.contains(first.prefix { $0 != " " }.description) && !first.contains(", ")
        VStack(alignment: .leading, spacing: 6) {
            if isCommand { CommandSnippet(command: first.replacingOccurrences(of: " \(NSHomeDirectory())/", with: " ~/")) } else { sentence(first) }
            if !remark.isEmpty { sentence(remark) }
        }
    }
    private func sentence(_ s: String) -> some View {
        Text(KeyWords.sentence(s)).font(.system(size: 13)).foregroundStyle(Theme.soft).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
    }
}

/// "GITHUB_TOKEN is on the clipboard. Clears in 0:23"
struct ClipboardCountdown: View {
    let hold: ClipboardHold
    var body: some View {
        Text("\(hold.name) copied. Clears in ")
            + Text(timerInterval: Date()...max(Date(), hold.until), countsDown: true).monospacedDigit()
    }
}
