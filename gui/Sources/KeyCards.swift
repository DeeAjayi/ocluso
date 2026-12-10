import SwiftUI

/// Keys as cards, in three groups: what needs you, what works, and what nobody has confirmed.
struct KeyCards: View {
    let keys: [Token]
    let selected: Nav.Item?
    let width: CGFloat

    var body: some View {
        let needs = keys.filter(\.needsAttention)
        let works = keys.filter { !$0.needsAttention && $0.last_check?.status == "valid" }
        let other = keys.filter { !$0.needsAttention && $0.last_check?.status != "valid" }
        let columns = max(1, min(3, Int((width + 10) / S(250))))
        VStack(alignment: .leading, spacing: 22) {
            group("Needs you", needs, columns)
            group("Works", works, columns)
            group("Not confirmed", other, columns, help: "Key files, and keys Ocluso can't check or hasn't checked yet")
        }
    }

    @ViewBuilder private func group(_ title: String, _ keys: [Token], _ columns: Int, help: String = "") -> some View {
        if !keys.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                Heading(text: title, detail: "\(keys.count)").help(help)
                LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 10, alignment: .top), count: columns), alignment: .leading, spacing: 10) {
                    ForEach(keys) { KeyCard(token: $0, selected: selected == .key($0.name)).id(Nav.Item.key($0.name)) }
                }
            }
        }
    }
}

/// One key: what it is, whether it works, when it was used and when it ends.
struct KeyCard: View {
    let token: Token
    let selected: Bool
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @State private var over = false

    var body: some View {
        let t = token
        let use = store.lastUse(of: t.name)
        let tint = t.needsAttention ? (t.rank == 0 ? Theme.bad : Theme.warn) : nil
        Button { nav.open(.key(t.name)) } label: {
            VStack(alignment: .leading, spacing: 8) {
                HStack(spacing: 8) {
                    KeyMark(token: t)
                    Text(t.name).font(.ui(size: 12.5, weight: .semibold, design: .monospaced)).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle)
                    Spacer(minLength: 4)
                    if t.asksTouchID { Image(systemName: "touchid").font(.ui(size: 12)).foregroundStyle(Theme.soft).help("Asks for Touch ID each use") }
                    if t.agents != nil { Image(systemName: "hand.raised").font(.ui(size: 11)).foregroundStyle(Theme.soft).help(KeyWords.agents(t)) }
                }
                Text(kind).font(.ui(size: 12)).foregroundStyle(Theme.soft).lineLimit(1)
                HStack(spacing: 6) {
                    if let u = use, let w = u.who { ActorMark(actor: w, size: 16) }
                    Text(used(use)).foregroundStyle(use.map { Date().timeIntervalSince($0.when) < 150 } == true ? Theme.accent : Theme.soft)
                    Spacer(minLength: 6)
                    Text(state).fontWeight(tint == nil ? .regular : .semibold).foregroundStyle(tint ?? Theme.faint)
                }
                .font(.ui(size: 12)).monospacedDigit().lineLimit(1)
                if t.ends != nil { LifeBar(spent: t.lifeSpent, tint: tint ?? Theme.soft, height: 3) }
                if hasAction { Color.clear.frame(height: S(24)) } // room for the button laid over it
            }
            .padding(12).frame(maxWidth: .infinity, alignment: .leading)
            .background(over ? Theme.hover : Theme.bg)
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(selected ? Theme.accent : (tint?.opacity(0.6) ?? Theme.line), lineWidth: selected ? 1.5 : 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).onHover { over = $0 }
        .contextMenu { MenuItems(entries: nav.actions(t)) }
        .overlay(alignment: .bottomTrailing) {
            // On top, because a button inside a button gets no clicks.
            if hasAction {
                let a = nav.mainAction(t)
                Button(a.title) { a.run() }.buttonStyle(PillButton(strong: t.rank == 0)).disabled(!a.enabled || store.loadState == .cliMissing).padding(10)
            }
        }
        .accessibilityElement(children: .ignore).accessibilityLabel(KeyWords.spoken(t) + (use.map { ", last used \(Fmt.ago($0.when))" } ?? ", never used"))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction { nav.open(.key(t.name)) }
    }

    private var hasAction: Bool { token.needsAttention && nav.mainAction(token).title != "Open" }

    /// "GitHub · gh, tofu", or "SSH key · ssh, git".
    private var kind: String {
        let t = token
        let type = KeyFilter.type(t)
        let what = type.id == "text" ? (KeyWords.providerName(t) ?? "Text key") : type.name
        let goes = t.key_file?.isSSH == true ? "ssh, git" : (t.commands ?? []).prefix(3).joined(separator: ", ")
        return goes.isEmpty ? what : "\(what) · \(goes)"
    }

    /// "used 2 min ago · 5,259 times"
    private func used(_ u: (when: Date, who: String?)?) -> String {
        guard let u else { return "never used" }
        let when = Date().timeIntervalSince(u.when) < 150 ? "in use now" : "used " + Fmt.ago(u.when)
        let e = store.places?.tokens.first { $0.name == token.name }
        let n = e?.uses ?? (e?.places ?? []).reduce(0) { $0 + ($1.uses ?? 0) }
        return n > 1 ? "\(when) · \(n.formatted(.number)) times" : when
    }

    private var state: String {
        let t = token
        if t.isInvalid { return "Stopped" }
        if let e = t.ends {
            if e <= Date() { return t.endIsReminder ? "Replace now" : "Ran out" }
            let n = Int((e.timeIntervalSinceNow / 86400).rounded())
            if t.needsAttention || n <= 30 { return n == 0 ? "Ends today" : "Ends in \(Fmt.count(n, "day"))" }
        }
        if t.needsAttention { return KeyWords.short(t) }
        return t.last_check?.status == "valid" ? "Works" : ""
    }
}
