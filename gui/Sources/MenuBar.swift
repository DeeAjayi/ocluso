import SwiftUI

struct MenuBarLabel: View {
    @ObservedObject var store: TokenStore
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        let n = store.attentionCount
        HStack(spacing: 3) {
            (store.clipboard != nil ? Image(systemName: "doc.on.clipboard.fill") : Image(nsImage: n > 0 ? Brand.badged : Brand.template))
                .accessibilityLabel("Ocluso")
            // A waiting agent says so in words: it is the one thing that can't wait.
            if !store.asks.isEmpty { Text(store.asks.count == 1 ? "1 waiting" : "\(store.asks.count) waiting").accessibilityLabel(store.asks.count == 1 ? "An agent is waiting for you" : "\(store.asks.count) agents are waiting for you") }
            else if n > 1 { Text("\(n)").accessibilityLabel("\(n) things need you") }
        }
        // This view lives as long as the app, so notifications and the shortcut can open the window through it.
        .onAppear { store.openMainWindow = { openWindow(id: "main") } }
    }
}

/// The panel under the menu bar icon.
struct MenuBarPanel: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @ObservedObject private var hotKey = HotKey.shared

    var body: some View {
        let keys = store.tokens.sorted { ($0.rank, $0.ends ?? .distantFuture, $0.name) < ($1.rank, $1.ends ?? .distantFuture, $1.name) }
        VStack(spacing: 0) {
            header
            if let n = store.notice, n.isError {
                Text(n.text).font(.system(size: 12)).foregroundStyle(Theme.bad).lineLimit(3).frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, 14).padding(.top, 10)
            }
            // What can't wait is answered right here, without opening the window.
            if let first = nav.needs.first, store.loadState != .cliMissing {
                FocusCard(need: first, compact: true).id(first.id).padding(.horizontal, 10).padding(.top, 10)
                if nav.needs.count > 1 {
                    Button { store.show(); nav.go(.keys) } label: {
                        HStack(spacing: 3) { Text("\(nav.needs.count - 1) more on Home"); Image(systemName: "chevron.right").font(.system(size: 8.5, weight: .bold)) }
                            .font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent).frame(maxWidth: .infinity, alignment: .trailing).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain).padding(.horizontal, 16).padding(.top, 8)
                }
            }
            let rest = keys.filter { k in if case .key(let t) = nav.needs.first { return t.name != k.name }; return true }
            pulse
            if !rest.isEmpty {
                Scroll { LazyVStack(spacing: 1) { ForEach(rest) { PanelRow(token: $0) } }.padding(8) }
                    .frame(height: min(CGFloat(rest.reduce(0) { $0 + ($1.needsAttention ? 47 : 37) }) + 16, 250))
            }
            Rectangle().fill(Theme.line).frame(height: 1)
            HStack(spacing: 8) {
                Button("Open Ocluso") { store.show() }.buttonStyle(MainButton())
                    .help(hotKey.active ? "\(HotKey.label) from anywhere" : "")
                Button("Check all") { Task { await store.check() } }.buttonStyle(MainButton(strong: false))
                    .disabled(store.busy || store.tokens.isEmpty || store.loadState == .cliMissing)
                if store.busy { ProgressView().controlSize(.small) }
                Spacer(minLength: 0)
                SettingsLink { Image(systemName: "gearshape") }.buttonStyle(IconButton()).help("Settings").accessibilityLabel("Settings")
                    // Without a Dock icon the app is not active, and Settings would open behind other windows.
                    .simultaneousGesture(TapGesture().onEnded { NSApp.setActivationPolicy(.regular); NSApp.activate(ignoringOtherApps: true) })
                Button { NSApp.terminate(nil) } label: { Image(systemName: "power") }.buttonStyle(IconButton()).help("Quit Ocluso").accessibilityLabel("Quit Ocluso")
            }
            .padding(.horizontal, 12).padding(.vertical, 10)
        }
        .frame(width: 330)
        .background(Theme.paper).tint(Theme.accent)
    }

    private var header: some View {
        let mood: Sky.Mood = store.loadState == .loaded || !store.tokens.isEmpty ? (store.attentionCount > 0 ? .evening : .day) : .night
        return HStack(spacing: 0) {
            VStack(alignment: .leading, spacing: 2) {
                Text(summary).font(.system(size: 16, weight: .bold)).lineLimit(2).minimumScaleFactor(0.8)
                if let hold = store.clipboard {
                    HStack(spacing: 8) {
                        ClipboardCountdown(hold: hold).lineLimit(2)
                        Button("Clear") { store.clearClipboard() }.buttonStyle(PillButton())
                    }
                    .font(.system(size: 12))
                } else {
                    Text(second).font(.system(size: 12)).opacity(0.9).lineLimit(2)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            if store.clipboard == nil { Sky(mood: mood, fraction: mood == .day ? 0.4 : 0.86, inset: 18).frame(width: 130) }
        }
        .foregroundStyle(Sky.ink(mood))
        .padding(.leading, 16).padding(.trailing, 6).frame(height: 76).frame(maxWidth: .infinity)
        .background(SkyBackground(mood: mood))
    }

    /// Who is using keys: a face for each, lit while it works.
    @ViewBuilder private var pulse: some View {
        let days = store.agentDays.filter { $0.last != nil }
        if !days.isEmpty {
            HStack(spacing: 10) {
                ForEach(days.prefix(5)) { d in
                    Button { nav.who = d.actor; nav.kind = "all"; store.show(); nav.go(.activity) } label: {
                        HStack(spacing: 5) {
                            ActorMark(actor: d.actor, size: 20)
                            if days.count <= 2 { Text(d.label).font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.ink).lineLimit(1) }
                            Text(d.live ? "now" : Fmt.ago(d.last).replacingOccurrences(of: " ago", with: "")).font(.system(size: 11.5, weight: d.live ? .semibold : .regular)).monospacedDigit().foregroundStyle(d.live ? Theme.good : Theme.soft)
                        }
                    }
                    .buttonStyle(.plain)
                    .help("\(d.label): \(Fmt.count(d.uses.count, "command")) with a key today" + (d.blocked.isEmpty ? "" : ", \(d.blocked.count) blocked"))
                    .accessibilityLabel("\(d.label), \(d.live ? "working now" : "last used a key \(Fmt.ago(d.last))")")
                }
                Spacer(minLength: 0)
                let blocked = days.reduce(0) { $0 + $1.blocked.count }
                if blocked > 0 { Label("\(blocked) blocked", systemImage: "hand.raised.fill").font(.system(size: 11.5, weight: .medium)).foregroundStyle(Theme.warn) }
            }
            .padding(.horizontal, 16).padding(.top, 10)
        }
    }

    private var second: String {
        if store.tokens.isEmpty { return store.loadState == .loaded ? "Open Ocluso to add one." : "" }
        let checked = store.tokens.compactMap { $0.last_check?.at }.max()
        return checked.map { "Checked \(Fmt.ago($0))" } ?? "Not checked yet"
    }

    private var summary: String {
        if !store.tokens.isEmpty { return store.healthSummary }
        switch store.loadState {
        case .loading: return "Loading your keys…"
        case .loaded: return "No keys yet"
        case .cliMissing: return "The ocluso command is missing"
        case .failed: return "Your keys could not be loaded"
        }
    }
}

private struct PanelRow: View {
    let token: Token
    @EnvironmentObject var store: TokenStore
    @State private var over = false
    var body: some View {
        let t = token
        Button { store.show(.key(t.name)) } label: {
            HStack(spacing: 10) {
                ProviderMark(provider: t.provider, name: t.name, size: 24)
                VStack(alignment: .leading, spacing: 0) {
                    Text(t.name).font(.system(size: 13, weight: .medium)).foregroundStyle(Theme.ink).truncationMode(.middle)
                    if t.needsAttention { Text(KeyWords.short(t)).font(.system(size: 11.5)).foregroundStyle(t.rank == 0 ? Theme.bad : Theme.warn) }
                }
                .lineLimit(1)
                Spacer(minLength: t.needsAttention ? 76 : 6) // room for the button on top
                if !t.needsAttention { Text(t.isUnverified ? KeyWords.trailing(t) : (t.ends.map { "until " + Fmt.short($0) } ?? "")).font(.system(size: 12)).monospacedDigit().foregroundStyle(Theme.soft).fixedSize() }
            }
            .padding(.horizontal, 8).frame(height: t.needsAttention ? 46 : 36)
            .background(over ? Theme.hover : .clear, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).onHover { over = $0 }
        .contextMenu { MenuItems(entries: Nav.shared.actions(t)) }
        .accessibilityLabel(KeyWords.spoken(t)).help(t.name)
        .overlay(alignment: .trailing) {
            if t.needsAttention {
                let replace = t.canReplace
                Button(replace ? "Replace" : "Open") { store.show(.key(t.name), sheet: replace ? .rotate(t) : nil) }.buttonStyle(PillButton(strong: true)).padding(.trailing, 8)
            }
        }
    }
}
