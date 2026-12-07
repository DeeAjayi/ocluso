import SwiftUI

/// One thing that needs the user: an agent's question, a key, or a suggestion.
enum Need: Identifiable {
    case ask(Ask), key(Token), tip(Tip)
    var id: String {
        switch self {
        case .ask(let a): return "ask-" + a.id
        case .key(let t): return "key-" + t.name
        case .tip(let t): return "tip-" + t.id
        }
    }
    var item: Nav.Item {
        switch self {
        case .ask(let a): return .ask(a.id)
        case .key(let t): return .key(t.name)
        case .tip(let t): return .tip(t.id)
        }
    }
}

/// What one agent, or you, did with keys in the last 24 hours.
struct AgentDay: Identifiable {
    let actor: String
    var client: String?
    var uses: [AuditEntry] = []
    var blocked: [AuditEntry] = []
    var tool: IntegrationsResponse.Tool?

    var id: String { actor }
    var isYou: Bool { actor == "human" }
    var last: Date? { (uses.first?.time).flatMap { u in blocked.first.map { max(u, $0.time) } ?? u } ?? blocked.first?.time }
    var live: Bool { last.map { Date().timeIntervalSince($0) < 150 } ?? false }
    var label: String {
        if isYou { return "You" }
        if actor.hasPrefix("mcp"), let c = client, !c.isEmpty { return Outside.name(c, max: 30) }
        return Agents.known.contains(actor) ? Agents.label(actor) : Outside.name(Agents.label(actor), max: 30)
    }
    /// Its conversations today, the latest first.
    var sessions: [String] {
        var seen = Set<String>()
        return (uses + blocked).sorted { $0.time > $1.time }.compactMap(\.session).filter { seen.insert($0).inserted }
    }
    /// Keys it used, the most used first.
    var keys: [(name: String, count: Int)] {
        var n: [String: Int] = [:]
        for e in uses { for t in e.tokens ?? [] { n[t, default: 0] += 1 } }
        return n.sorted { ($0.value, $1.key) > ($1.value, $0.key) }.map { ($0.key, $0.value) }
    }
}

extension Agents {
    /// The name an agent goes by in the log, for a tool `setup` connects.
    static func actor(tool id: String) -> String { ["claude": "claude-code", "gemini": "gemini-cli", "claude_desktop": "claude-desktop", "vs-code": "vscode"][id] ?? id }
}

extension TokenStore {
    /// Everyone who used a key today, the latest first, then the connected agents that were quiet, then you.
    var agentDays: [AgentDay] {
        var days: [String: AgentDay] = [:]
        for e in activity where e.event == "access" || e.event == "denied" { // newest first
            var d = days[e.actor] ?? AgentDay(actor: e.actor, client: e.client)
            if e.event == "access" { d.uses.append(e) } else { d.blocked.append(e) }
            days[e.actor] = d
        }
        for t in tools where t.id != "shell" && t.status != "not_installed" {
            let a = Agents.actor(tool: t.id)
            var d = days[a] ?? AgentDay(actor: a)
            d.tool = t
            days[a] = d
        }
        return days.values.sorted { a, b in
            if a.isYou != b.isYou { return b.isYou }
            if let x = a.last, let y = b.last { return x > y }
            if (a.last == nil) != (b.last == nil) { return a.last != nil }
            return a.label < b.label
        }
    }

    /// Keys still readable by any program, by where they are.
    var plainKeys: (shell: Int, env: Int, mcp: Int) {
        let env = envFiles.values.flatMap { $0 }.reduce(0) { $0 + ($1.plain?.count ?? 0) }
        let mcp = (integrations?.mcp_servers ?? []).filter { $0.status == "exposed" }.reduce(0) { $0 + max($1.keys?.count ?? 1, 1) }
        return (rcFindings.count, env, mcp)
    }
}

// MARK: - Home

extension TokenStore {
    /// When a key was last used and by whom ("human", "claude-code"…), as far as the log goes back.
    func lastUse(of name: String) -> (when: Date, who: String?)? {
        if let e = activity.first(where: { $0.event == "access" && $0.tokens?.contains(name) == true }) { return (e.time, e.actor) }
        let places = self.places?.tokens.first { $0.name == name }?.places ?? []
        guard let p = places.filter({ $0.last != nil }).max(by: { $0.last! < $1.last! }), let when = p.last else { return nil }
        return (when, p.agents?.first)
    }

    /// The one thing about a key worth a line today, or else what it is for.
    func line(for t: Token) -> String {
        if activity.contains(where: { $0.event == "access" && $0.tokens?.first == t.name && $0.exit != nil && $0.exit != "exit 0" && ($0.time > (t.last_check?.at ?? .distantPast)) }) { return "A command with it failed today" }
        let hidden = activity.filter { $0.tokens?.contains(t.name) == true }.reduce(0) { $0 + ($1.hidden ?? 0) }
        if hidden > 0 { return "Hidden in output \(hidden == 1 ? "once" : "\(hidden) times") today" }
        if let e = t.ends, e.timeIntervalSinceNow < 60 * 86400, e > Date() { return KeyWords.short(t) }
        var parts: [String] = []
        if let c = t.commands, !c.isEmpty { parts.append(c.prefix(3).joined(separator: ", ")) }
        if t.isUnverified { parts.append(KeyWords.trailing(t)) } else if let id = t.last_check?.identity, !id.isEmpty { parts.append("works as \(Outside.text(id, max: 30))") } else { parts.append("works") }
        return parts.joined(separator: " · ")
    }
}

/// The first page: a headline that says how things stand, what needs you, and what your agents did.
struct HomePage: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let needs = nav.needs
        let asks = needs.filter { if case .ask = $0 { return true }; return false }
        let cards = needs.filter { if case .ask = $0 { return false }; return true }
        let working = nav.working
        let selected = nav.selected
        GeometryReader { g in
            let wide = g.size.width >= 1000
            ScrollViewReader { proxy in
                Scroll {
                    VStack(alignment: .leading, spacing: 26) {
                        Hero(needs: needs, wide: wide)
                        HStack(alignment: .top, spacing: 22) {
                            VStack(alignment: .leading, spacing: 20) {
                                if let done = store.justAnswered { AskDone(done: done).transition(.opacity) }
                                ForEach(asks) { FocusCard(need: $0).id($0.item).transition(reduceMotion ? .opacity : .asymmetric(insertion: .move(edge: .top).combined(with: .opacity), removal: .opacity)) }
                                if !cards.isEmpty {
                                    VStack(alignment: .leading, spacing: 12) {
                                        HomeHeading(title: "Needs you", detail: "\(cards.count)")
                                        LazyVGrid(columns: [GridItem(.adaptive(minimum: 250, maximum: 420), spacing: 14, alignment: .top)], alignment: .leading, spacing: 14) {
                                            ForEach(cards) { NeedCard(need: $0, selected: selected == $0.item).id($0.item) }
                                        }
                                    }
                                }
                                if !wide { TodayNumbers(trailing: false).padding(.horizontal, 2) }
                                if !store.tokens.isEmpty {
                                    VStack(alignment: .leading, spacing: 12) {
                                        HomeHeading(title: working.count < store.tokens.count ? "Working keys" : "Keys", detail: "\(working.count)") {
                                            Text("last used first").font(.system(size: 12)).foregroundStyle(Theme.faint)
                                            Button { nav.go(.vault) } label: {
                                                HStack(spacing: 3) { Text("All \(store.tokens.count) keys"); Image(systemName: "chevron.right").font(.system(size: 9, weight: .bold)) }
                                            }
                                            .buttonStyle(.plain).font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent).padding(.leading, 8)
                                        }
                                        KeyList(keys: Array(working.prefix(6)), selected: selected)
                                    }
                                }
                                if !wide { side }
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            if wide { VStack(spacing: 18) { side }.frame(width: 372) }
                        }
                    }
                    .padding(.horizontal, 34).padding(.top, 14).padding(.bottom, 30)
                    .frame(maxWidth: 1320, alignment: .leading).frame(maxWidth: .infinity)
                    .animation(reduceMotion ? nil : .spring(response: 0.45, dampingFraction: 0.86), value: asks.map(\.id))
                    .animation(reduceMotion ? nil : .easeOut(duration: 0.3), value: store.justAnswered)
                }
                .onChange(of: selected) { _, s in if let s { withAnimation(.easeOut(duration: 0.12)) { proxy.scrollTo(s) } } }
            }
        }
    }

    @ViewBuilder private var side: some View {
        AgentsPanel()
        MacPanel()
        Horizon()
    }
}

/// The headline: one sentence on how things stand, and today in four numbers.
private struct Hero: View {
    let needs: [Need]
    let wide: Bool
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let s = statement
        let layout = wide ? AnyLayout(HStackLayout(alignment: .bottom, spacing: 28)) : AnyLayout(VStackLayout(alignment: .leading, spacing: 22))
        layout {
            VStack(alignment: .leading, spacing: 9) {
                Eyebrow(text: Date().formatted(.dateTime.weekday(.wide).day().month(.wide)))
                (Text(s.before).foregroundStyle(LinearGradient(colors: scheme == .dark ? [.white, Theme.hex(0xB9C9C7)] : [Theme.ink, Theme.hex(0x33403E)], startPoint: .top, endPoint: .bottom))
                    + Text(s.accent).foregroundStyle(s.tint)
                    + Text(s.after).foregroundStyle(LinearGradient(colors: scheme == .dark ? [.white, Theme.hex(0xB9C9C7)] : [Theme.ink, Theme.hex(0x33403E)], startPoint: .top, endPoint: .bottom)))
                    .font(.system(size: wide ? 38 : 30, weight: .semibold)).tracking(-0.9).lineLimit(2).minimumScaleFactor(0.7)
                    .fixedSize(horizontal: false, vertical: true).accessibilityAddTraits(.isHeader)
                sub.font(.system(size: 14)).foregroundStyle(Theme.soft).lineLimit(2)
            }
            if wide { Spacer(minLength: 0); TodayNumbers(trailing: true) }
        }
        .padding(.top, 14)
    }

    private struct Statement { var before = "", accent = "", after = ""; var tint = Theme.accent }
    private var statement: Statement {
        let asks = store.asks
        if asks.count > 1 { return Statement(before: "\(asks.count) agents are ", accent: "waiting", after: " for you.") }
        switch needs.first {
        case .ask(let a): return Statement(before: "\(a.who) is ", accent: "waiting", after: " for you.")
        case .key(let t):
            let short = KeyWords.short(t)
            if t.isInvalid { return Statement(before: "\(t.name) ", accent: "stopped working", after: ".", tint: Theme.bad) }
            if let r = short.range(of: "Replace ") , r.lowerBound == short.startIndex { return Statement(before: "Replace \(t.name) ", accent: String(short[r.upperBound...]), after: ".", tint: Theme.warn) }
            if let r = short.range(of: " in ") ?? short.range(of: " today") ?? short.range(of: " tomorrow") {
                return Statement(before: "\(t.name) \(short[..<r.lowerBound].lowercased()) ", accent: short[r.lowerBound...].trimmingCharacters(in: .whitespaces), after: ".", tint: t.rank == 0 ? Theme.bad : Theme.warn)
            }
            return Statement(before: "\(t.name): ", accent: short.prefix(1).lowercased() + short.dropFirst(), after: ".", tint: t.rank == 0 ? Theme.bad : Theme.warn)
        case .tip(let t): return Statement(before: t.title, after: ".")
        case nil: return Statement(before: "Everything is ", accent: "in order", after: ".")
        }
    }

    private var sub: Text {
        let n = store.tokens.count
        var out = Text("\(n) \(n == 1 ? "key" : "keys")").foregroundStyle(Theme.ink).fontWeight(.semibold) + Text(" in Ocluso")
        let others = max(needs.count - 1, 0)
        if others > 0 { out = out + Text("  ·  ") + Text("\(others)").foregroundStyle(Theme.ink).fontWeight(.semibold) + Text(others == 1 ? " other thing needs you" : " other things need you") }
        if let next = store.tokens.compactMap(\.ends).filter({ $0 > Date() }).min(), next.timeIntervalSinceNow < 60 * 86400 {
            let d = max(Int((next.timeIntervalSinceNow / 86400).rounded()), 0)
            out = out + Text("  ·  next key runs out ") + Text(d == 0 ? "today" : (d == 1 ? "tomorrow" : "in \(d) days")).foregroundStyle(Theme.ink).fontWeight(.semibold)
        }
        return out
    }
}

/// Today in four numbers. Each one opens Activity with just those.
private struct TodayNumbers: View {
    let trailing: Bool
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        VStack(alignment: trailing ? .trailing : .leading, spacing: 10) {
            Eyebrow(text: "Today, with your keys")
            HStack(alignment: .top, spacing: trailing ? 22 : 30) {
                let uses = store.activity.filter { $0.event == "access" }
                let byAgents = uses.filter(\.isAgent).count
                number(byAgents, "commands\nby agents", Theme.agent) { nav.clearFilters(); nav.who = "agents"; nav.kind = "access"; nav.go(.activity) }
                number(uses.count - byAgents, "commands\nby you", Theme.you) { nav.clearFilters(); nav.who = "human"; nav.kind = "access"; nav.go(.activity) }
                number(store.activity.filter { $0.event == "denied" }.count, "attempts\nstopped", Theme.blocked) { nav.clearFilters(); nav.kind = "denied"; nav.go(.activity) }
                number(store.activity.reduce(0) { $0 + ($1.hidden ?? 0) }, "keys hidden\nin output", Theme.ink) { nav.clearFilters(); nav.kind = "access"; nav.go(.activity) }
            }
        }
    }

    private func number(_ n: Int, _ label: String, _ tint: Color, go: @escaping () -> Void) -> some View {
        Number(n: n, label: label, tint: tint, trailing: trailing, go: go)
    }

    private struct Number: View {
        let n: Int
        let label: String
        let tint: Color
        let trailing: Bool
        let go: () -> Void
        @State private var over = false
        var body: some View {
            Button(action: go) {
                VStack(alignment: trailing ? .trailing : .leading, spacing: 5) {
                    Text("\(n)").font(.system(size: 27, weight: .semibold, design: .rounded)).monospacedDigit().foregroundStyle(n > 0 ? tint : Theme.faint).contentTransition(.numericText())
                    Text(label).font(.system(size: 11.5)).foregroundStyle(over ? Theme.ink : Theme.soft).multilineTextAlignment(trailing ? .trailing : .leading).lineSpacing(1)
                }
                .padding(.horizontal, 8).padding(.vertical, 6)
                .background(over ? Theme.hover.opacity(0.7) : .clear, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain).onHover { over = $0 }.padding(.horizontal, -8)
            .help("Show them in Activity").accessibilityLabel("\(n) \(label.replacingOccurrences(of: "\n", with: " ")) today")
        }
    }
}

/// Heading of a part of a page.
struct HomeHeading<Trailing: View>: View {
    let title: String
    var detail = ""
    @ViewBuilder var trailing: Trailing
    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 7) {
            Text(title).font(.system(size: 14, weight: .semibold)).foregroundStyle(Theme.ink).accessibilityAddTraits(.isHeader)
            if !detail.isEmpty { Text(detail).font(.system(size: 12.5)).monospacedDigit().foregroundStyle(Theme.faint) }
            Spacer(minLength: 8)
            trailing
        }
        .lineLimit(1).padding(.horizontal, 2)
    }
}
extension HomeHeading where Trailing == EmptyView {
    init(title: String, detail: String = "") { self.init(title: title, detail: detail) { EmptyView() } }
}

/// A request that was just answered says so for a moment, then goes.
private struct AskDone: View {
    let done: TokenStore.Answered
    @Environment(\.colorScheme) private var scheme
    var body: some View {
        HStack(spacing: 14) {
            Image(systemName: done.stored ? "checkmark" : "xmark").font(.system(size: 16, weight: .bold)).foregroundStyle(done.stored ? Theme.onFill : Theme.ink)
                .frame(width: 40, height: 40)
                .background { if done.stored { Circle().fill(Theme.button(scheme)).shadow(color: Theme.glow(scheme), radius: 12, y: 6) } else { Circle().fill(Theme.hover) } }
            VStack(alignment: .leading, spacing: 3) {
                Text(done.stored ? (done.ask.isRotation ? "Replaced \(done.ask.name)." : "Stored \(done.ask.name).") : "Declined.").font(.system(size: 17, weight: .semibold)).foregroundStyle(Theme.ink)
                Text(done.stored ? "\(done.ask.who) is carrying on. It was only told the key is there." : "\(done.ask.who) was told no. It can ask again in two minutes.")
                    .font(.system(size: 13, weight: done.stored ? .medium : .regular)).foregroundStyle(done.stored ? Theme.accent : Theme.soft)
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 22).frame(minHeight: 92)
        .glass(18, tint: done.stored ? Theme.accent : nil)
        .accessibilityElement(children: .combine)
    }
}

/// One thing that needs you: what it is, why, and the button that settles it.
private struct NeedCard: View {
    let need: Need
    let selected: Bool
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @State private var over = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 11) {
                mark
                // The name and how it stands side by side where they fit, else one under the other.
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 6) { name.lineLimit(1).fixedSize(); Spacer(minLength: 4); pill }
                    VStack(alignment: .leading, spacing: 5) { name.lineLimit(isKey ? 1 : 2).truncationMode(.middle).fixedSize(horizontal: false, vertical: true); pill }.frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            Text(why).font(.system(size: 12.5)).foregroundStyle(Theme.soft).lineLimit(2).fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            HStack(spacing: 12) {
                if let a = action { Button(a.title) { nav.select(need.item); a.run() }.buttonStyle(MainButton()).disabled(!a.enabled || store.loadState == .cliMissing) }
                Spacer(minLength: 0)
                if case .key(let t) = need { Button("Open") { nav.open(.key(t.name)) }.buttonStyle(.plain).font(.system(size: 12.5)).foregroundStyle(Theme.faint) }
                if case .tip(let t) = need, t.hideable { Button("Not now") { store.hiddenTips.formUnion([t.id] + t.covers) }.buttonStyle(.plain).font(.system(size: 12.5)).foregroundStyle(Theme.faint).help("Don't suggest this again") }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, minHeight: 150, maxHeight: .infinity, alignment: .topLeading)
        .glass(18, tint: selected ? Theme.accent : nil)
        .scaleEffect(over ? 1.012 : 1).animation(.easeOut(duration: 0.15), value: over)
        .contentShape(Rectangle())
        .onTapGesture {
            nav.select(need.item)
            switch need {
            case .key(let t): nav.open(.key(t.name))
            case .tip(let t): if store.loadState != .cliMissing { t.run() }
            case .ask: break
            }
        }
        .onHover { over = $0 }
        .contextMenu { if case .key(let t) = need { MenuItems(entries: nav.actions(t)) } }
        .accessibilityElement(children: .contain)
    }

    private var isKey: Bool { if case .key = need { return true }; return false }
    private var name: Text { Text(title).font(.system(size: 14.5, weight: .semibold)).foregroundStyle(Theme.ink) }
    @ViewBuilder private var pill: some View {
        if !state.isEmpty {
            Text(state).font(.system(size: 11, weight: .semibold)).foregroundStyle(tint).lineLimit(1).fixedSize()
                .padding(.horizontal, 9).frame(height: 22).background(tint.opacity(0.13), in: Capsule()).overlay(Capsule().strokeBorder(tint.opacity(0.28)))
        }
    }

    @ViewBuilder private var mark: some View {
        switch need {
        case .ask(let a): ActorMark(actor: a.agent, size: 34)
        case .key(let t): ProviderMark(provider: t.provider, name: t.name, size: 34)
        case .tip(let t): SymbolMark(symbol: t.symbol, size: 34)
        }
    }
    private var title: String {
        switch need {
        case .ask(let a): return a.title
        case .key(let t): return t.name
        case .tip(let t): return t.title
        }
    }
    private var state: String {
        guard case .key(let t) = need else { return "" }
        let s = KeyWords.short(t)
        return s.replacingOccurrences(of: "Runs out in ", with: "").replacingOccurrences(of: " days", with: " days left").replacingOccurrences(of: "Doesn't work any more", with: "Stopped working")
    }
    private var tint: Color {
        if case .key(let t) = need { return t.rank == 0 ? Theme.bad : Theme.warn }
        return Theme.soft
    }
    /// For a key: where it is used and who may use it. For the rest: what the button is for.
    private var why: String {
        switch need {
        case .ask(let a): return a.reason ?? ""
        case .tip(let t): return t.text
        case .key(let t):
            var parts: [String] = []
            if let a = t.agents { parts.append(a.isEmpty ? "Off-limits to agents" : "Only for \(a.map(Agents.label).joined(separator: ", "))") }
            if let f = store.folders(of: t.name).first { parts.append("used in \(Outside.name((Folder.short(f.folder) as NSString).lastPathComponent, max: 28))") } else if let c = t.commands, !c.isEmpty { parts.append("for \(c.prefix(3).joined(separator: ", "))") }
            return parts.isEmpty ? KeyWords.advice(t) : KeyWords.sentence(parts.joined(separator: " · "))
        }
    }
    private var action: MenuEntry? {
        switch need {
        case .ask: return nil
        case .key(let t): return nav.mainAction(t)
        case .tip(let t): return MenuEntry(title: t.button, run: t.run)
        }
    }
}

/// Keys as rows in one sheet of glass.
struct KeyList: View {
    let keys: [Token]
    let selected: Nav.Item?
    var body: some View {
        VStack(spacing: 0) {
            ForEach(Array(keys.enumerated()), id: \.element.name) { i, t in
                if i > 0 { Rectangle().fill(Theme.line.opacity(0.7)).frame(height: 1).padding(.horizontal, 14) }
                KeyRow(token: t, selected: selected == .key(t.name)).id(Nav.Item.key(t.name))
            }
        }
        .padding(6)
        .glass(18)
    }
}

/// A key in one row: how it stands, what it is, the one thing to know about it, who used it last.
private struct KeyRow: View {
    let token: Token
    let selected: Bool
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @State private var over = false

    var body: some View {
        let t = token
        let use = store.lastUse(of: t.name)
        let tint = t.needsAttention ? (t.rank == 0 ? Theme.bad : Theme.warn) : (t.isHealthy ? Theme.accent : Theme.faint)
        Button { nav.open(.key(t.name)) } label: {
            HStack(spacing: 12) {
                Circle().fill(t.isHealthy || t.needsAttention ? tint : .clear).overlay(Circle().strokeBorder(tint.opacity(t.isHealthy || t.needsAttention ? 0.22 : 1), lineWidth: t.isHealthy || t.needsAttention ? 3 : 1.5).padding(t.isHealthy || t.needsAttention ? -3 : 0)).frame(width: 9, height: 9)
                    .padding(.leading, 3).help(t.needsAttention ? KeyWords.short(t) : (t.isHealthy ? "Works" : "Not confirmed by a check"))
                ProviderMark(provider: t.provider, name: t.name, size: 28)
                VStack(alignment: .leading, spacing: 1) {
                    HStack(spacing: 6) {
                        Text(t.name).font(.system(size: 13.5, weight: .semibold)).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle)
                        if t.agents != nil { Image(systemName: "hand.raised.fill").font(.system(size: 9)).foregroundStyle(Theme.faint).help(KeyWords.agents(t)) }
                    }
                    Text(t.needsAttention ? KeyWords.short(t) : store.line(for: t)).font(.system(size: 12)).foregroundStyle(t.needsAttention ? tint : Theme.faint).lineLimit(1)
                }
                Spacer(minLength: 8)
                if let u = use {
                    HStack(spacing: 7) {
                        if let w = u.who { ActorMark(actor: w, size: 20) }
                        Text(Fmt.ago(u.when).replacingOccurrences(of: " ago", with: "")).font(.system(size: 12)).monospacedDigit().foregroundStyle(Theme.soft)
                    }
                    .help("Last used \(Fmt.ago(u.when))" + (u.who.map { " by \($0 == "human" ? "you" : Agents.label($0))" } ?? ""))
                } else {
                    Text("never used").font(.system(size: 12)).foregroundStyle(Theme.faint)
                }
            }
            .padding(.horizontal, 10).frame(height: 50)
            .background(selected ? Theme.accent.opacity(0.12) : (over ? Theme.hover.opacity(0.7) : .clear), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).onHover { over = $0 }
        .contextMenu { MenuItems(entries: nav.actions(t)) }
        .accessibilityElement(children: .ignore).accessibilityLabel(KeyWords.spoken(t) + (use.map { ", last used \(Fmt.ago($0.when))" } ?? ", never used"))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction { nav.open(.key(t.name)) }
    }
}

/// Every key, the ones that need you first.
struct KeysPage: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    var body: some View {
        let keys = store.tokens.filter(\.needsAttention).sorted { ($0.rank, $0.name) < ($1.rank, $1.name) } + nav.working
        ScrollViewReader { proxy in
            Scroll {
                VStack(alignment: .leading, spacing: 16) {
                    HStack(alignment: .lastTextBaseline) {
                        VStack(alignment: .leading, spacing: 8) {
                            Eyebrow(text: store.storesInUse)
                            Text("\(keys.count) \(keys.count == 1 ? "key" : "keys")").font(.system(size: 30, weight: .semibold)).tracking(-0.6).foregroundStyle(Theme.ink)
                        }
                        Spacer()
                        Button("Check all") { Task { await store.check() } }.buttonStyle(MainButton(strong: false)).disabled(store.busy || keys.isEmpty)
                        Button("Add a key") { store.sheet = .add }.buttonStyle(MainButton())
                    }
                    .padding(.top, 14)
                    KeyList(keys: keys, selected: nav.selected)
                }
                .padding(.horizontal, 34).padding(.top, 14).padding(.bottom, 30)
                .frame(maxWidth: 900, alignment: .leading).frame(maxWidth: .infinity)
            }
            .onChange(of: nav.selected) { _, s in if let s { withAnimation(.easeOut(duration: 0.12)) { proxy.scrollTo(s) } } }
        }
    }
}

/// A part of the right-hand column.
private struct Panel<Content: View, Trailing: View>: View {
    let title: String
    @ViewBuilder var trailing: Trailing
    @ViewBuilder var content: Content
    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(alignment: .firstTextBaseline) { Eyebrow(text: title); Spacer(minLength: 8); trailing }
            content
        }
        .padding(18).frame(maxWidth: .infinity, alignment: .leading)
        .glass(18)
    }
}

/// Each agent's last 24 hours on one line of time, and you.
private struct AgentsPanel: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    var body: some View {
        let days = store.agentDays.filter { $0.last != nil || $0.tool?.status == "connected" }
        Panel(title: "Agents, last 24 hours") {
            Button("All activity") { nav.go(.activity) }.buttonStyle(.plain).font(.system(size: 12)).foregroundStyle(Theme.soft)
        } content: {
            if days.isEmpty {
                HStack(spacing: 10) {
                    Text("No AI agent is connected yet.").font(.system(size: 13)).foregroundStyle(Theme.soft)
                    Button("Connect") { store.sheet = .agents }.buttonStyle(PillButton(strong: true))
                }
            }
            VStack(alignment: .leading, spacing: 16) {
                ForEach(days.prefix(5)) { AgentRow(day: $0, compact: true) }
                if days.contains(where: { $0.last != nil }) {
                    HStack { Text("24h ago"); Spacer(); Text("12h"); Spacer(); Text("now") }.font(.system(size: 10)).monospacedDigit().foregroundStyle(Theme.faint).padding(.leading, 40).padding(.top, -8).accessibilityHidden(true)
                }
            }
        }
    }
}

/// How many keys are out of plain text, as a ring.
private struct MacPanel: View {
    @EnvironmentObject var store: TokenStore
    @Environment(\.colorScheme) private var scheme
    @State private var over = false
    var body: some View {
        let p = store.plainKeys, plain = p.shell + p.env + p.mcp, safe = store.tokens.count
        let share = safe + plain == 0 ? 1 : Double(safe) / Double(safe + plain)
        Button { if plain > 0 { Nav.shared.open(.plain) } else { Nav.shared.go(.vault) } } label: { panel(plain, safe, share) }
            .buttonStyle(.plain).onHover { over = $0 }
            .help(plain > 0 ? "Show where they are, and move them" : "Show your keys")
    }

    private func panel(_ plain: Int, _ safe: Int, _ share: Double) -> some View {
        Panel(title: "This Mac") {
            if plain > 0 {
                HStack(spacing: 3) { Text("Clean up"); Image(systemName: "chevron.right").font(.system(size: 9, weight: .bold)) }.font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent).opacity(over ? 1 : 0.85)
            } else if store.removedKeys > 0 { Text("\(store.removedKeys) taken out so far").font(.system(size: 12)).foregroundStyle(Theme.soft) }
        } content: {
            HStack(spacing: 18) {
                ZStack {
                    Circle().stroke(plain > 0 ? Theme.warn.opacity(0.28) : Theme.line, lineWidth: 9)
                    Circle().trim(from: 0, to: share).stroke(Theme.button(scheme), style: StrokeStyle(lineWidth: 9, lineCap: .round)).rotationEffect(.degrees(-90))
                        .shadow(color: Theme.glow(scheme).opacity(0.6), radius: 6)
                    Text("\(Int((share * 100).rounded()))%").font(.system(size: 17, weight: .bold, design: .rounded)).monospacedDigit().foregroundStyle(Theme.ink)
                }
                .frame(width: 84, height: 84).padding(4)
                .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 5) {
                    (Text("\(safe)").font(.system(size: 28, weight: .semibold, design: .rounded)).foregroundStyle(Theme.ink) + Text(" of \(safe + plain)").font(.system(size: 16, weight: .medium, design: .rounded)).foregroundStyle(Theme.faint)).monospacedDigit()
                    Text(plain == 0 ? "No key is in plain text" : "keys are out of plain text").font(.system(size: 12.5)).foregroundStyle(Theme.soft)
                    legend(Theme.accent, "\(safe) in Ocluso")
                    if plain > 0 { legend(Theme.warn, "\(plain) still in files") }
                }
                Spacer(minLength: 0)
            }
            .accessibilityElement(children: .combine)
        }
        .contentShape(Rectangle())
    }
    private func legend(_ c: Color, _ s: String) -> some View {
        HStack(spacing: 8) { Circle().fill(c).frame(width: 8, height: 8); Text(s).font(.system(size: 12)).foregroundStyle(Theme.soft) }
    }
}

/// The next 30 days as a line, with a mark where each key runs out or is due for a new one.
private struct Horizon: View {
    @EnvironmentObject var store: TokenStore
    private static let days = 30.0

    var body: some View {
        let now = Date()
        let end = now.addingTimeInterval(Self.days * 86400)
        let due = store.tokens.compactMap { t in t.ends.map { (t, $0) } }.filter { $0.1 < end }.sorted { $0.1 < $1.1 }
        Panel(title: "Running out") {
            Text("next 30 days").font(.system(size: 12)).foregroundStyle(Theme.soft)
        } content: {
            if due.isEmpty {
                Text("Nothing runs out in the next 30 days.").font(.system(size: 13)).foregroundStyle(Theme.soft)
            } else {
                GeometryReader { g in
                    let w = max(g.size.width - 28, 1)
                    let x = { (d: Date) -> CGFloat in 14 + w * CGFloat(min(max(d.timeIntervalSince(now) / (Self.days * 86400), 0), 1)) }
                    ZStack(alignment: .topLeading) {
                        Capsule().fill(LinearGradient(colors: [Theme.warn.opacity(0.7), Theme.line], startPoint: .leading, endPoint: UnitPoint(x: 0.35, y: 0.5))).frame(height: 2).offset(y: 21)
                        ForEach(0..<4, id: \.self) { i in
                            Text(["today", "1 week", "2 weeks", "30 days"][i]).font(.system(size: 10.5)).foregroundStyle(Theme.faint).fixedSize()
                                .frame(width: 60, alignment: i == 0 ? .leading : (i == 3 ? .trailing : .center))
                                .offset(x: i == 0 ? 0 : (i == 3 ? g.size.width - 60 : 14 + w * [0, 7.0 / 30, 14.0 / 30, 1][i] - 30), y: 32)
                        }
                        ForEach(Array(due.enumerated()), id: \.element.0.name) { i, d in
                            let px = x(d.1), near = due[..<i].filter { abs(x($0.1) - px) < 26 }.count
                            Button { Nav.shared.open(.key(d.0.name)) } label: {
                                ProviderMark(provider: d.0.provider, name: d.0.name, size: 24)
                                    .overlay(RoundedRectangle(cornerRadius: 9, style: .continuous).strokeBorder(d.1 <= now || d.0.isInvalid ? Theme.bad : Theme.warn, lineWidth: 1.5).padding(-3))
                            }
                            .buttonStyle(.plain)
                            .help("\(d.0.name): \(KeyWords.short(d.0))").accessibilityLabel("\(d.0.name), \(KeyWords.short(d.0))")
                            .offset(x: px - 12 + CGFloat(near) * 10, y: 9)
                        }
                    }
                }
                .frame(height: 48)
            }
        }
    }
}

/// The one thing on stage, with what settles it.
struct FocusCard: View {
    let need: Need
    var compact = false // in the menu bar panel
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        VStack(alignment: .leading, spacing: compact ? 10 : 14) {
            HStack(alignment: .center, spacing: 13) {
                mark.background { if case .ask = need, !compact { Waiting() } }
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).font(.system(size: compact ? 13.5 : 17, weight: .semibold)).foregroundStyle(Theme.ink).lineLimit(2).minimumScaleFactor(0.8).truncationMode(.middle)
                    if !line.isEmpty { Text(line).font(.system(size: compact ? 12 : 12.5, weight: .semibold)).foregroundStyle(tint).lineLimit(1) }
                }
                Spacer(minLength: 0)
            }
            content
        }
        .padding(compact ? 12 : 22)
        .frame(maxWidth: .infinity, alignment: .leading)
        .glass(compact ? 14 : 18, tint: isAsk ? Theme.accent : (isBroken ? Theme.bad : nil), lifted: !compact)
    }

    private var isAsk: Bool { if case .ask = need { return true }; return false }
    private var isBroken: Bool { if case .key(let t) = need { return t.rank == 0 }; return false }

    /// A ring that widens and fades around an agent that waits.
    private struct Waiting: View {
        @Environment(\.accessibilityReduceMotion) private var reduceMotion
        @State private var out = false
        var body: some View {
            Circle().strokeBorder(Theme.accent.opacity(0.6), lineWidth: 1.5).padding(-5)
                .scaleEffect(out ? 1.3 : 0.9).opacity(out ? 0 : 1)
                .onAppear { if !reduceMotion { withAnimation(.easeOut(duration: 2).repeatForever(autoreverses: false)) { out = true } } }
                .accessibilityHidden(true)
        }
    }

    @ViewBuilder private var mark: some View {
        let size: CGFloat = compact ? 30 : 40
        switch need {
        case .ask(let a): ActorMark(actor: a.agent, size: size)
        case .key(let t): ProviderMark(provider: t.provider, name: t.name, size: size)
        case .tip(let t): SymbolMark(symbol: t.symbol, size: size)
        }
    }

    private var title: String {
        switch need {
        case .ask(let a): return a.title
        case .key(let t): return t.name
        case .tip(let t): return t.title
        }
    }
    private var line: String {
        switch need {
        case .ask(let a):
            let since = a.at.map { "waiting since \($0.formatted(date: .omitted, time: .shortened))" } ?? "waiting for you"
            return SessionNames.shared.name(a.session).map { "\($0) · \(since)" } ?? KeyWords.sentence(since)
        case .key(let t): return KeyWords.short(t)
        case .tip(let t): return compact ? t.short : ""
        }
    }
    private var tint: Color {
        switch need {
        case .ask: return Theme.accent
        case .key(let t): return t.rank == 0 ? Theme.bad : Theme.warn
        case .tip: return Theme.soft
        }
    }

    @ViewBuilder private var content: some View {
        switch need {
        case .ask(let a): AskForm(ask: a, compact: compact)
        case .key(let t):
            if !compact { words(KeyWords.advice(t)) }
            HStack(spacing: 8) {
                let main = nav.mainAction(t)
                Button(main.title == "Open" ? "Replace" : main.title) { store.show(); if main.title == "Open" { store.sheet = .rotate(t) } else { main.run() } }.buttonStyle(MainButton()).disabled(!main.enabled || store.loadState == .cliMissing)
                Button("Open") { store.show(.key(t.name)) }.buttonStyle(MainButton(strong: false))
            }
        case .tip(let t):
            if !compact { words(t.text) }
            HStack(spacing: 8) {
                Button(t.button) { store.show(); t.run() }.buttonStyle(MainButton())
                Spacer(minLength: 0)
                if t.hideable, !compact { Button("Don't suggest this") { store.hiddenTips.insert(t.id) }.buttonStyle(.plain).font(.system(size: 12)).foregroundStyle(Theme.soft) }
            }
        }
    }

    private func words(_ s: String) -> some View {
        Text(s).font(.system(size: 13.5)).foregroundStyle(Theme.ink).lineSpacing(2.5).fixedSize(horizontal: false, vertical: true)
    }
}

// MARK: Agents

/// The Agents page as a board: each agent's last 24 hours, the terminal, and the MCP servers they start.
struct AgentsBoard: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        let days = store.agentDays
        let shell = store.tools.first { $0.id == "shell" }
        let servers = store.integrations?.mcp_servers ?? []
        let selected = nav.selected
        Scroll {
            VStack(alignment: .leading, spacing: 24) {
                if !store.problems.isEmpty {
                    let p = store.problems
                    line(SymbolMark(symbol: "stethoscope", tint: Theme.warn), p.count == 1 ? KeyWords.sentence(p[0].title) : "\(p.count) things to fix in your setup", p.count == 1 ? KeyWords.sentence(p[0].detail ?? "") : p.prefix(3).map(\.title).joined(separator: ", "), Theme.warn, selected == .health) { nav.open(.health) } action: {
                        Button("Show") { nav.open(.health) }.buttonStyle(PillButton())
                    }
                }
                VStack(alignment: .leading, spacing: 8) {
                    Eyebrow(text: "Who used your keys")
                    Text("Agents").font(.system(size: 30, weight: .semibold)).tracking(-0.6).foregroundStyle(Theme.ink)
                }
                .padding(.top, 14)
                VStack(alignment: .leading, spacing: 12) {
                    HomeHeading(title: "Last 24 hours") {
                        HStack(spacing: 14) {
                            legend { RoundedRectangle(cornerRadius: 1).fill(Theme.agent).frame(width: 2.5, height: 10) } text: { "command with a key" }
                            legend { BlockedMark().fill(Theme.blocked).frame(width: 8, height: 12) } text: { "stopped" }
                        }
                    }
                    if days.isEmpty {
                        line(SymbolMark(symbol: "sparkles"), "No AI agent is connected yet", "Connected, they use your keys without being shown one", Theme.soft, false) { store.sheet = .agents } action: {
                            Button("Connect") { store.sheet = .agents }.buttonStyle(PillButton(strong: true))
                        }
                    }
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 380, maximum: 640), spacing: 12, alignment: .top)], alignment: .leading, spacing: 12) {
                        ForEach(days) { d in
                            AgentRow(day: d)
                                .padding(18)
                                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                                .glass(18, tint: d.tool.map { selected == .tool($0.id) } == true ? Theme.accent : nil)
                        }
                    }
                }
                if let t = shell {
                    VStack(alignment: .leading, spacing: 8) {
                        HomeHeading(title: "Terminal")
                        line(ToolMark(id: "shell"), IntegrationWords.tool(t.status), t.status == "connected" ? "Commands like gh and tofu get their keys by themselves" : "Once connected, commands like gh and tofu get their keys by themselves", t.status == "connected" ? Theme.good : Theme.warn, selected == .tool("shell")) { nav.open(.tool("shell")) } action: {
                            if let a = nav.toolAction(t) { Button(a.title) { a.run() }.buttonStyle(PillButton(strong: t.status != "connected")) }
                        }
                    }
                }
                if !servers.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        HomeHeading(title: "MCP servers", detail: "\(servers.count)")
                        VStack(spacing: 6) {
                            ForEach(servers.sorted { rank($0) < rank($1) }) { s in
                                line(SymbolMark(symbol: "server.rack", tint: s.status == "exposed" ? Theme.warn : Theme.accent), s.title, [s.appName, IntegrationWords.server(s.status)].compactMap { $0 }.joined(separator: " · "), s.status == "exposed" ? Theme.warn : Theme.soft, selected == .server(s.id)) { nav.open(.server(s.id)) } action: {
                                    if s.status == "exposed", s.move != nil { Button("Move the key") { store.sheet = .moveMCP(s) }.buttonStyle(PillButton(strong: true)) }
                                    else if s.status == "protected" { Image(systemName: "checkmark").font(.system(size: 11, weight: .bold)).foregroundStyle(Theme.good).accessibilityLabel("Its key is in Ocluso") }
                                }
                            }
                        }
                    }
                }
            }
            .padding(.horizontal, 34).padding(.top, 14).padding(.bottom, 30)
            .frame(maxWidth: 1320, alignment: .leading).frame(maxWidth: .infinity)
        }
    }

    private func rank(_ s: IntegrationsResponse.Server) -> Int { ["exposed": 0, "check": 1, "protected": 2][s.status] ?? 3 }

    private func legend(@ViewBuilder _ mark: () -> some View, text: () -> String) -> some View {
        HStack(spacing: 6) { mark(); Text(text()).font(.system(size: 11)).foregroundStyle(Theme.soft) }.accessibilityHidden(true)
    }

    /// One thing in a line of its own: what it is, how it stands, and its button.
    private func line(_ mark: some View, _ title: String, _ detail: String, _ tint: Color, _ selected: Bool, open: @escaping () -> Void, @ViewBuilder action: () -> some View) -> some View {
        HStack(spacing: 11) {
            mark
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.system(size: 13.5, weight: .semibold)).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle)
                if !detail.isEmpty { Text(detail).font(.system(size: 12)).foregroundStyle(tint).lineLimit(1) }
            }
            Spacer(minLength: 8)
            action()
        }
        .padding(.horizontal, 16).frame(minHeight: 58)
        .glass(16, tint: selected ? Theme.accent : nil, lifted: false)
        .contentShape(Rectangle())
        .onTapGesture(perform: open)
    }
}

/// A blocked attempt on the line of time: taller, with a point on top, so it reads without colour too.
struct BlockedMark: Shape {
    func path(in r: CGRect) -> Path {
        var p = Path()
        let w = r.width, cap = min(w, r.height / 2)
        p.move(to: CGPoint(x: r.midX, y: r.minY))
        p.addLine(to: CGPoint(x: r.maxX, y: r.minY + cap / 2))
        p.addLine(to: CGPoint(x: r.midX, y: r.minY + cap))
        p.addLine(to: CGPoint(x: r.minX, y: r.minY + cap / 2))
        p.closeSubpath()
        p.addRoundedRect(in: CGRect(x: r.midX - 1.25, y: r.minY + cap - 1, width: 2.5, height: r.height - cap + 1), cornerSize: CGSize(width: 1, height: 1))
        return p
    }
}

struct AgentRow: View {
    let day: AgentDay
    var compact = false // on Home: no key chips
    var links = true // false on the agent's own page
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @ObservedObject private var names = SessionNames.shared
    @State private var over = false

    var body: some View {
        let keys = day.keys
        let titles = day.sessions.compactMap { names.name($0) }
        HStack(alignment: .top, spacing: 12) {
            ActorMark(actor: day.actor, size: compact ? 28 : 34)
                .overlay(alignment: .bottomTrailing) { if day.live { LiveDot().offset(x: 2, y: 2) } }
            VStack(alignment: .leading, spacing: 7) {
                Button { nav.who = day.actor; nav.kind = "all"; nav.go(.activity) } label: {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(day.label).font(.system(size: 13.5, weight: .semibold)).foregroundStyle(Theme.ink)
                        if !compact { Text(summary).font(.system(size: 12)).foregroundStyle(Theme.soft) }
                        Spacer(minLength: 8)
                        Text(when).font(.system(size: 12, weight: day.live ? .semibold : .regular)).monospacedDigit().foregroundStyle(day.live ? Theme.accent : Theme.soft)
                    }
                    .lineLimit(1).contentShape(Rectangle()).opacity(over ? 0.75 : 1)
                }
                .buttonStyle(.plain).onHover { over = $0 }.disabled(day.last == nil)
                .help(day.last == nil ? "" : "Show what \(day.label == "You" ? "you" : day.label) did")
                if !titles.isEmpty {
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Image(systemName: "bubble.left.fill").font(.system(size: 9)).foregroundStyle(Theme.soft).accessibilityHidden(true)
                        Text(titles.prefix(3).joined(separator: "  ·  ") + (titles.count > 3 ? "  +\(titles.count - 3)" : "")).font(.system(size: 12)).foregroundStyle(compact ? Theme.soft : Theme.ink).lineLimit(compact ? 1 : 2)
                    }
                    .help("The sessions that used a key today")
                }
                if day.last != nil {
                    VStack(spacing: 3) {
                        Lane(day: day).frame(height: compact ? 18 : 20)
                        if !compact { HStack { Text("24h ago"); Spacer(); Text("12h"); Spacer(); Text("now") }.font(.system(size: 10)).monospacedDigit().foregroundStyle(Theme.faint) }
                    }
                    .accessibilityElement().accessibilityLabel("\(Fmt.count(day.uses.count, "command")) with a key and \(day.blocked.count) stopped in the last 24 hours")
                }
                if !keys.isEmpty, !compact {
                    FlowLayout(spacing: 6) {
                        ForEach(keys.prefix(4), id: \.name) { k in KeyChip(name: k.name, count: k.count) }
                        if keys.count > 4 { Text("+\(keys.count - 4)").font(.system(size: 11.5, weight: .medium)).foregroundStyle(Theme.soft).frame(height: 24) }
                    }
                }
                if let b = day.blocked.first {
                    Button { nav.who = day.actor; nav.kind = "denied"; nav.go(.activity) } label: {
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Image(systemName: "hand.raised.fill").font(.system(size: 10)).accessibilityHidden(true)
                            Text("\(day.blocked.count) stopped: \(Outside.text(b.reason, max: 120))").lineLimit(compact ? 1 : 2).multilineTextAlignment(.leading)
                        }
                        .font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.warn).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain).help("Show what was blocked")
                }
                if links, !compact || day.tool.map({ $0.status != "connected" }) == true { connection }
            }
        }
    }

    private var summary: String {
        guard day.last != nil else { return day.tool.map { $0.status == "connected" ? "quiet" : "" } ?? "" }
        var parts = [Fmt.count(day.uses.count, "command")]
        if !day.blocked.isEmpty { parts.append("\(day.blocked.count) stopped") }
        return parts.joined(separator: ", ")
    }
    private var when: String { day.live ? "working now" : (day.last.map { Fmt.ago($0) } ?? "") }

    /// Only said when something is off: not connected, or its guard is switched off.
    @ViewBuilder private var connection: some View {
        if let t = day.tool {
            if t.status == "missing" || t.status == "partial" {
                HStack(spacing: 8) {
                    Text(t.status == "partial" ? "Partly connected" : "Not connected").font(.system(size: 12)).foregroundStyle(t.status == "partial" ? Theme.warn : Theme.soft)
                    if let a = nav.toolAction(t), t.automatic != false { Button(a.title) { a.run() }.buttonStyle(PillButton(strong: !compact)) }
                    if !compact { Button("Details") { nav.open(.tool(t.id)) }.buttonStyle(.plain).font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent) }
                }
            } else if t.id == "claude", let n = store.notes.first(where: { $0.id == "claude-hooks" }) {
                HStack(spacing: 6) {
                    Image(systemName: "shield.slash").font(.system(size: 10)).accessibilityHidden(true)
                    Text("Guard off: your company switched off its hooks")
                }
                .font(.system(size: 12)).foregroundStyle(Theme.soft).help(KeyWords.sentence(n.detail ?? "") + ".")
            } else if t.status == "connected" {
                HStack(spacing: 8) {
                    Label("Connected", systemImage: "checkmark").font(.system(size: 12)).foregroundStyle(Theme.good)
                    Button("Details") { nav.open(.tool(t.id)) }.buttonStyle(.plain).font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent)
                }
            }
        }
    }
}

/// Green and breathing while an agent is at work.
private struct LiveDot: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var out = false
    var body: some View {
        Circle().fill(Theme.accent).frame(width: 9, height: 9)
            .overlay(Circle().strokeBorder(Theme.bg, lineWidth: 2))
            .background(Circle().fill(Theme.accent.opacity(0.4)).scaleEffect(out ? 2.3 : 1).opacity(out ? 0 : 1))
            .onAppear { if !reduceMotion { withAnimation(.easeOut(duration: 1.6).repeatForever(autoreverses: false)) { out = true } } }
            .accessibilityLabel("Working now")
    }
}

/// 24 hours from left to right: a tick for each command with a key, a taller pointed one for each blocked attempt.
private struct Lane: View {
    let day: AgentDay
    var body: some View {
        let tint = day.isYou ? Theme.you : Theme.agent
        GeometryReader { g in
            let now = Date()
            let x = { (t: Date) -> CGFloat in g.size.width * CGFloat(1 - min(max(now.timeIntervalSince(t) / 86400, 0), 1)) }
            ZStack(alignment: .topLeading) {
                Rectangle().fill(Theme.line).frame(height: 1).offset(y: g.size.height - 1)
                ForEach(Array(day.uses.prefix(400).enumerated()), id: \.offset) { _, e in
                    RoundedRectangle(cornerRadius: 1.25).fill(LinearGradient(colors: [tint, tint.opacity(0.6)], startPoint: .top, endPoint: .bottom)).frame(width: 2.5, height: 11).offset(x: x(e.time) - 1.25, y: g.size.height - 12)
                }
                ForEach(Array(day.blocked.prefix(100).enumerated()), id: \.offset) { _, e in
                    BlockedMark().fill(Theme.blocked).frame(width: 8, height: g.size.height - 1).shadow(color: Theme.blocked.opacity(0.6), radius: 4).offset(x: x(e.time) - 4, y: 0)
                }
            }
        }
        .help("\(Fmt.count(day.uses.count, "command")) with a key, \(day.blocked.count) blocked")
    }
}

/// A key an agent used, and how often. Opens the key.
struct KeyChip: View {
    let name: String
    var count: Int? // how often it was used; nil leaves the number out
    @EnvironmentObject var store: TokenStore
    var body: some View {
        let t = store.tokens.first { $0.name == name }
        Button { if t != nil { Nav.shared.open(.key(name)) } } label: {
            HStack(spacing: 5) {
                ProviderMark(provider: t?.provider, name: name, size: 16)
                Text(Outside.name(name, max: 28)).font(.system(size: 11.5, weight: .medium)).foregroundStyle(Theme.ink).lineLimit(1)
                if let count { Text("\(count)").font(.system(size: 11.5)).monospacedDigit().foregroundStyle(Theme.soft) }
            }
            .padding(.leading, 4).padding(.trailing, 9).frame(height: 24)
            .background(Theme.raised, in: Capsule())
            .overlay(Capsule().strokeBorder(Theme.line))
        }
        .buttonStyle(.plain).disabled(t == nil)
        .accessibilityLabel(count.map { "\(name), used \(Fmt.count($0, "time"))" } ?? name).help(t == nil ? "" : "Open \(name)")
    }
}

