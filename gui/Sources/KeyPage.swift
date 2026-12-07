import SwiftUI

/// Everything about one key, on one page.
struct KeyPage: View {
    let token: Token
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @State private var earlier: [ActivityTask] = []
    @State private var allFolders = false

    var body: some View {
        let t = token
        Scroll {
            VStack(alignment: .leading, spacing: 16) {
                header(t)
                LifeCard(token: t)
                unfinished(t)
                if t.hasValue { AgentAccess(token: t) }
                if t.isElsewhere, t.needsAttention {
                    Text("Change this key in \(t.storeLabel). Then press “I've changed it”, and Ocluso checks the new one.").font(.system(size: 13)).foregroundStyle(Theme.ink).fixedSize(horizontal: false, vertical: true)
                }
                facts(t)
                folders(t)
                activity(t)
            }
            .padding(.horizontal, 34).padding(.top, 10).padding(.bottom, 30)
            .frame(maxWidth: 900, alignment: .leading).frame(maxWidth: .infinity)
        }
        .task(id: store.activityRevision) {
            guard today(t).isEmpty else { return }
            if let log = await store.log([t.name, "-n", "30"]), !Task.isCancelled { earlier = Array(ActivityTask.group(log, roots: store.roots).prefix(4)) }
        }
    }

    private func header(_ t: Token) -> some View {
        let s = KeyWords.status(t)
        let main = nav.mainAction(t)
        return HStack(alignment: .center, spacing: 14) {
            ProviderMark(provider: t.provider, name: t.name, size: 46)
            VStack(alignment: .leading, spacing: 2) {
                Text(t.name).font(.system(size: 22, weight: .bold)).foregroundStyle(Theme.ink).lineLimit(2).minimumScaleFactor(0.7).truncationMode(.middle)
                    .textSelection(.enabled).help(t.name).accessibilityAddTraits(.isHeader)
                ViewThatFits(in: .horizontal) { // in a small window, when it was checked goes first
                    status(s.word, s.rest, s.color).lineLimit(1)
                    status(s.word, s.rest.components(separatedBy: ", checked")[0], s.color).lineLimit(2)
                }
                .font(.system(size: 13)).help(s.word + s.rest)
            }
            Spacer(minLength: 8)
            Button(main.title) { main.run() }.buttonStyle(MainButton(strong: t.needsAttention || main.title != "Replace")).disabled(!main.enabled || store.loadState == .cliMissing)
            Menu { MenuItems(entries: nav.actions(t)) } label: { Image(systemName: "ellipsis").font(.system(size: 14, weight: .bold)).foregroundStyle(Theme.ink) }
                .menuStyle(.borderlessButton).menuIndicator(.hidden).frame(width: 26, height: 30).help("More actions (⌘.)").accessibilityLabel("More actions")
        }
    }

    private func status(_ word: String, _ rest: String, _ color: Color) -> Text {
        Text(word).foregroundStyle(color).fontWeight(.semibold) + Text(rest).foregroundStyle(Theme.soft)
    }

    /// A replacement that was started and not finished.
    @ViewBuilder private func unfinished(_ t: Token) -> some View {
        let stage = store.replaceStage(t)
        let unsure = KeyWords.unconfirmed(t) // the old key is the way back
        if stage != .none {
            HStack(spacing: 12) {
                SymbolMark(symbol: stage == .stored ? "key.slash" : "arrow.triangle.2.circlepath", tint: Theme.warn)
                VStack(alignment: .leading, spacing: 1) {
                    Text(stage == .stored ? (unsure ? "The new key is stored, but not confirmed" : "The new key is stored. Revoke the old one") : "You started replacing this key").font(.system(size: 13, weight: .semibold)).foregroundStyle(Theme.ink)
                    Text(stage == .stored ? (unsure ? "Keep the old one until a check says the new one works." : "Until then the old key may still work.") : "Nothing has changed yet. The current key is still the one in use.").font(.system(size: 12)).foregroundStyle(Theme.soft)
                }
                .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 4)
                Button(stage == .stored ? "It's revoked" : "Never mind") { store.finishReplacing(t.name) }.buttonStyle(PillButton())
            }
            .padding(12)
            .background(Theme.warn.opacity(0.09), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
        }
    }

    // MARK: Facts

    private func facts(_ t: Token) -> some View {
        Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: 18, verticalSpacing: 9) {
            fact("Goes to") {
                VStack(alignment: .leading, spacing: 5) {
                    if let c = t.commands, !c.isEmpty {
                        FlowLayout(spacing: 5) {
                            ForEach(c, id: \.self) { Chip(text: $0) }
                            if simpleName(t) { Text("as").foregroundStyle(Theme.soft).padding(.horizontal, 3).padding(.vertical, 1); Chip(text: t.envLabels[0]) }
                        }
                    } else { runHint(t) }
                    if let shell = store.setupStatus["shell"], shell != "set up", t.commands?.isEmpty == false {
                        HStack(spacing: 8) {
                            Text("Your terminal isn't connected yet").foregroundStyle(Theme.warn)
                            Button("Connect") { store.sheet = .agents }.buttonStyle(PillButton())
                        }
                    }
                }
            }
            if !simpleName(t) { fact("Arrives as") { if let p = t.aws_profile { Text("temporary sign-in for \(p)") } else { ChipRow(items: t.envLabels.map { $0.replacingOccurrences(of: " (", with: " for ").replacingOccurrences(of: ")", with: "") }) } } }
            fact("Kept in") {
                VStack(alignment: .leading, spacing: 2) {
                    Text(t.hasValue ? t.storeLabel : "Nowhere. Each use signs in through your AWS profile")
                    if let f = t.from, !f.isEmpty { Text(Outside.text(f, max: 200)).font(.system(size: 12, design: .monospaced)).foregroundStyle(Theme.soft).textSelection(.enabled).lineLimit(2) }
                }
            }
            if let c = t.copies, !c.isEmpty {
                fact("Copies in") {
                    VStack(alignment: .leading, spacing: 5) {
                        ForEach(c, id: \.self) { x in
                            HStack(spacing: 6) {
                                Text(x.label).textSelection(.enabled)
                                if t.oldCopies.contains(x) { Text("old key").foregroundStyle(Theme.warn) }
                            }
                        }
                        if !t.oldCopies.isEmpty {
                            Text("Bring them up to date in a terminal:").foregroundStyle(Theme.soft)
                            CommandSnippet(command: "ocluso send \(t.name)")
                        }
                    }
                }
            }
            if let s = t.last_check?.scopes, !s.isEmpty { fact("Allowed to") { ChipRow(items: s) } }
            if let n = t.note, !n.isEmpty { fact("Note") { Text(n).textSelection(.enabled) } }
        }
        .font(.system(size: 13)).foregroundStyle(Theme.ink)
    }

    /// One variable for every command, so it fits behind them.
    private func simpleName(_ t: Token) -> Bool { t.hasValue && t.envLabels.count == 1 && t.commands?.isEmpty == false }

    private func fact(_ label: String, @ViewBuilder value: () -> some View) -> some View {
        GridRow {
            Text(label).foregroundStyle(Theme.soft).fixedSize()
            value().frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func runHint(_ t: Token) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Text("No command by itself. Use it like this:")
            CommandSnippet(command: "ocluso run -t \(t.name) -- COMMAND")
        }
    }

    // MARK: Folders

    @ViewBuilder private func folders(_ t: Token) -> some View {
        let all = store.folders(of: t.name)
        if !all.isEmpty {
            VStack(alignment: .leading, spacing: 2) {
                Heading(text: "Used in").padding(.bottom, 3)
                ForEach(allFolders ? all : Array(all.prefix(3))) { p in FolderRow(place: p) }
                if all.count > 3, !allFolders { Button("\(all.count - 3) more") { allFolders = true }.buttonStyle(.plain).font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent).padding(.top, 3) }
            }
        }
    }

    // MARK: Activity

    /// The last 24 hours, including blocked commands that named this key.
    private func today(_ t: Token) -> [ActivityTask] {
        let names = Set([t.name] + (t.env ?? []) + (t.command_env ?? [:]).values.flatMap { $0 })
        return ActivityTask.group(store.activity.filter { e in
            e.tokens?.contains(t.name) == true || (e.event == "denied" && names.contains { (e.command ?? "").contains($0) })
        }, roots: store.roots)
    }

    @ViewBuilder private func activity(_ t: Token) -> some View {
        let now = today(t)
        let lines = (now.isEmpty ? earlier : now).flatMap { KeyLine.lines($0) }
        VStack(alignment: .leading, spacing: 6) {
            Heading(text: now.isEmpty && !lines.isEmpty ? "Earlier" : "Last 24 hours")
            if lines.isEmpty {
                Text("Not used yet. Every use through Ocluso and every blocked attempt shows up here.").font(.system(size: 13)).foregroundStyle(Theme.soft)
            }
            ForEach(lines.prefix(6)) { l in
                Button { nav.open(.task(l.task)) } label: {
                    HStack(alignment: .firstTextBaseline, spacing: 10) {
                        Text(l.text).foregroundStyle(l.blocked ? Theme.warn : Theme.ink).lineLimit(1).truncationMode(.middle)
                        Spacer(minLength: 8)
                        Text(Fmt.ago(l.time)).foregroundStyle(Theme.soft).fixedSize()
                    }
                    .font(.system(size: 13)).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(now.isEmpty)
            }
            if lines.count > 6 { Button("Show all") { nav.go(.activity); nav.query = t.name }.buttonStyle(.plain).font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent) }
        }
    }
}

/// "Claude Code ran 3 commands in ~/api" or "Claude Code was blocked: …"
struct KeyLine: Identifiable {
    let id: String
    let task: String
    let text: AttributedString
    let time: Date
    var blocked = false

    static func lines(_ t: ActivityTask) -> [KeyLine] {
        guard t.isUse else { return [KeyLine(id: t.id, task: t.id, text: AttributedString(t.title + (t.summary.isEmpty ? "" : ": \(t.summary)")), time: t.last)] }
        var out: [KeyLine] = []
        let place = t.place.map { " in \($0)" } ?? ""
        if let b = t.blocked.first {
            let what = t.blocked.count == 1 ? "was blocked" : "was blocked \(t.blocked.count) times"
            out.append(KeyLine(id: t.id + "-blocked", task: t.id, text: AttributedString("\(t.who) \(t.isAgent ? what : what.replacingOccurrences(of: "was", with: "were"))\(place): \(b.reason)"), time: b.time, blocked: true))
        }
        if let u = t.used.first {
            var s = AttributedString("\(t.who) ran ")
            if t.used.count == 1, let c = u.command, !c.isEmpty {
                var code = AttributedString(c)
                code.font = .system(size: 12, design: .monospaced)
                s += code
            } else {
                s += AttributedString(Fmt.count(t.used.count, "command"))
            }
            out.append(KeyLine(id: t.id, task: t.id, text: s + AttributedString(place), time: u.time))
        }
        return out.sorted { $0.time > $1.time }
    }
}

struct FolderRow: View {
    let place: WhereResponse.Place
    var body: some View {
        Button { if !place.isUnknown { Nav.shared.open(.folder(Folder.short(place.folder))) } } label: {
            HStack(spacing: 10) {
                Image(systemName: place.isUnknown ? "server.rack" : (place.isGone ? "questionmark.folder" : "folder.fill")).font(.system(size: 12)).foregroundStyle(Theme.accent).frame(width: 16).accessibilityHidden(true)
                Text(place.isUnknown ? (place.mcp_servers?.joined(separator: ", ") ?? "No known folder") : Folder.name(place.folder)).fontWeight(.medium).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle).layoutPriority(1)
                Text(([Self.how(place)] + (place.isUnknown ? [] : [Folder.short((Folder.short(place.folder) as NSString).deletingLastPathComponent)])).filter { !$0.isEmpty }.joined(separator: " · ")).foregroundStyle(Theme.soft).lineLimit(1).truncationMode(.middle)
                Spacer(minLength: 6)
                Text(place.last.map { Fmt.ago($0) } ?? "not used yet").foregroundStyle(Theme.soft).fixedSize()
            }
            .font(.system(size: 13)).frame(minHeight: 24).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(Folder.short(place.folder))
    }

    static func how(_ p: WhereResponse.Place) -> String {
        if p.isGone { return "folder is gone" }
        if let c = p.commands, !c.isEmpty { return c.joined(separator: ", ") }
        let d = p.declared ?? []
        if d.contains("mcp") { return p.isUnknown ? "MCP server" : (p.mcp_servers?.joined(separator: ", ") ?? "MCP server") }
        if d.contains("env") { return ".env file" }
        return d.isEmpty ? "" : "asks for it"
    }
}

/// How long the key has left, as the sun's way across the sky.
struct LifeCard: View {
    let token: Token

    var body: some View {
        let t = token
        let bad = t.isInvalid || (t.ends.map { $0 <= Date() && !t.endIsReminder } ?? false)
        let mood: Sky.Mood = bad ? .night : (t.needsAttention ? .evening : .day)
        let ink = Sky.ink(mood)
        HStack(alignment: .center, spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                Text(headline(t)).font(.system(size: 24, weight: .bold)).lineLimit(2).minimumScaleFactor(0.7)
                Text(detail(t)).font(.system(size: 13)).opacity(0.9).lineLimit(3)
            }
            .foregroundStyle(ink).fixedSize(horizontal: false, vertical: true)
            .frame(minWidth: 150, maxWidth: .infinity, alignment: .leading)
            Sky(mood: mood, fraction: fraction(t), from: t.ends == nil && !t.isInvalid ? "" : start(t), to: t.isInvalid ? "now" : (t.ends.map(Fmt.short) ?? ""))
                .frame(minWidth: 170, idealWidth: 300, maxWidth: 340)
        }
        .padding(.leading, 18).padding(.trailing, 10)
        .frame(height: 112)
        .background(SkyBackground(mood: mood))
        .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
        .accessibilityElement(children: .combine)
    }

    private func start(_ t: Token) -> String { t.lastRotated.map { "\(t.rotated_at == nil ? "Added" : "Replaced") \(Fmt.short($0))" } ?? "" }

    private func fraction(_ t: Token) -> Double? {
        if t.isInvalid { return 1 }
        guard let end = t.ends, let from = t.lastRotated, end > from else { return t.ends.map { $0 <= Date() ? 1 : 0.5 } }
        return min(max(Date().timeIntervalSince(from) / end.timeIntervalSince(from), 0.03), 1)
    }

    private func days(_ t: Token) -> Int {
        (t.endIsReminder ? t.health.rotation_in_days : t.health.expires_in_days) ?? Int(((t.ends ?? Date()).timeIntervalSinceNow / 86400).rounded())
    }

    private func headline(_ t: Token) -> String {
        if t.isInvalid { return "Doesn't work" }
        guard let end = t.ends else { return "No end date" }
        let n = days(t)
        if end <= Date() { return t.endIsReminder ? "Due for a new one" : "Ran out" }
        return n == 0 ? "Last day" : "\(Fmt.count(n, "day")) left"
    }

    private func detail(_ t: Token) -> String {
        if t.isInvalid { return "\(KeyWords.providerName(t) ?? "The provider") no longer accepts this key." }
        guard let end = t.ends else {
            return t.rotated_at == nil ? "Added \(Fmt.ago(t.created_at)), never replaced." : "Last replaced \(Fmt.ago(t.rotated_at))."
        }
        let day = end.formatted(.dateTime.day().month(.wide))
        if end <= Date() { return t.endIsReminder ? "You planned to replace it every \(t.rotate_every_days ?? 0) days." : "It stopped working on \(day)." }
        return t.endIsReminder ? "Replace it by \(day), as you planned." : "Runs out on \(day)."
    }
}

// MARK: - Other things the list can select

struct FolderPage: View {
    let folder: String
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared
    @State private var looking = false

    var body: some View {
        let keys = store.knownFolders.first { $0.folder == folder }?.keys ?? []
        let gone = !keys.isEmpty && !keys.contains { !$0.place.isGone }
        Scroll {
            VStack(alignment: .leading, spacing: 18) {
                PageHeader(title: Folder.name(folder), text: Folder.short(folder) + (gone ? " · this folder is gone" : " · " + Fmt.count(keys.count, "key") + " used here")) { SymbolMark(symbol: gone ? "questionmark.folder" : "folder.fill", size: 46) } action: {
                    if !gone { Button("Show in Finder") { Nav.reveal(folder) }.buttonStyle(MainButton(strong: false)) }
                }
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(keys, id: \.name) { k in
                        Button { nav.open(.key(k.name)) } label: {
                            HStack(spacing: 10) {
                                ProviderMark(provider: store.tokens.first { $0.name == k.name }?.provider, name: k.name, size: 24)
                                Text(k.name).fontWeight(.medium).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle)
                                Text(FolderRow.how(k.place)).foregroundStyle(Theme.soft).lineLimit(1)
                                Spacer(minLength: 6)
                                Text([k.place.uses.flatMap { $0 > 0 ? Fmt.count($0, "time") : nil }, k.place.last.map { Fmt.ago($0) }].compactMap { $0 }.joined(separator: ", ")).foregroundStyle(Theme.soft).fixedSize()
                            }
                            .font(.system(size: 13)).frame(minHeight: 32).contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
                if !gone { envFiles }
            }
            .padding(.horizontal, 34).padding(.top, 10).padding(.bottom, 30).frame(maxWidth: 900, alignment: .leading).frame(maxWidth: .infinity)
        }
    }

    @ViewBuilder private var envFiles: some View {
        if let files = store.envFiles[folder] {
            ForEach(files) { f in
                let name = (f.file as NSString).lastPathComponent
                let plain = f.plain ?? [], refs = f.refs ?? []
                VStack(alignment: .leading, spacing: 8) {
                    Heading(text: name, detail: plain.isEmpty ? (refs.isEmpty ? "no keys" : "no plain keys") : "\(Fmt.count(plain.count, "plain key"))")
                    ForEach(plain, id: \.self) { p in
                        HStack(alignment: .firstTextBaseline, spacing: 10) {
                            Image(systemName: "eye.fill").font(.system(size: 10)).foregroundStyle(Theme.warn).frame(width: 16).accessibilityLabel("Plain text")
                            Text(p.var).font(.system(size: 12, design: .monospaced)).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle)
                            Text([p.line.map { "line \($0)" }, p.reason.flatMap { $0.isEmpty ? nil : "stays: \($0)" }].compactMap { $0 }.joined(separator: ", ")).font(.system(size: 12)).foregroundStyle(Theme.soft)
                        }
                    }
                    ForEach(refs, id: \.self) { r in
                        HStack(alignment: .firstTextBaseline, spacing: 10) {
                            Image(systemName: r.stored == false ? "questionmark" : "checkmark").font(.system(size: 10, weight: .bold)).foregroundStyle(r.stored == false ? Theme.warn : Theme.good).frame(width: 16).accessibilityHidden(true)
                            Text(r.var).font(.system(size: 12, design: .monospaced)).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle)
                            Text(r.stored == false ? "\(r.token ?? r.var) is not in Ocluso yet" : "comes from Ocluso").font(.system(size: 12)).foregroundStyle(Theme.soft)
                        }
                    }
                    if plain.contains(where: { ($0.reason ?? "").isEmpty }) {
                        if store.canConvert {
                            Button("Convert \(name)") { store.sheet = .convert(URL(fileURLWithPath: Folder.full(f.file))) }.buttonStyle(MainButton())
                        } else {
                            Text("Move \(plain.count == 1 ? "it" : "them") into Ocluso from a terminal:").font(.system(size: 13)).foregroundStyle(Theme.soft)
                            CommandSnippet(command: "ocluso dotenv move \(Folder.quoted(f.file))")
                        }
                    }
                    if let p = f.problem, !p.isEmpty { Text(KeyWords.sentence(p)).font(.system(size: 12)).foregroundStyle(Theme.warn).fixedSize(horizontal: false, vertical: true) }
                    if f.in_git == true, !plain.isEmpty { Text("Git has this file, so its history keeps the old keys. Replace them after moving.").font(.system(size: 12)).foregroundStyle(Theme.warn).fixedSize(horizontal: false, vertical: true) }
                    if !refs.isEmpty, ["untrusted", "changed", "replaced"].contains(f.trust ?? "") {
                        Text(f.trust == "untrusted" ? "Commands here get these keys once you approve the folder:" : "This file changed since you approved it. Look at it, then approve it again:").font(.system(size: 13)).foregroundStyle(Theme.soft).fixedSize(horizontal: false, vertical: true)
                        CommandSnippet(command: "ocluso trust \(Folder.quoted(folder))")
                    }
                }
            }
        } else if Folder.isPrivate(folder), store.places != nil {
            HStack(spacing: 10) {
                Text(looking ? "Looking…" : "Ocluso hasn't looked for .env files here, because macOS may ask you first.").font(.system(size: 13)).foregroundStyle(Theme.soft).fixedSize(horizontal: false, vertical: true)
                Button("Look") {
                    looking = true
                    Task {
                        if await !store.lookForEnvFiles(in: folder) { store.failed("This version of the ocluso command can't read .env files yet. Update it and try again.") }
                        looking = false
                    }
                }
                .buttonStyle(PillButton()).disabled(looking)
            }
        }
    }
}

struct TipPage: View {
    let tip: Tip
    @EnvironmentObject var store: TokenStore
    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            PageHeader(title: tip.title, text: tip.short) { SymbolMark(symbol: tip.symbol, size: 46) } action: {
                Button(tip.button) { tip.run() }.buttonStyle(MainButton())
            }
            Text(tip.text).font(.system(size: 14)).foregroundStyle(Theme.ink).lineSpacing(3).fixedSize(horizontal: false, vertical: true)
            if let c = tip.command {
                VStack(alignment: .leading, spacing: 6) {
                    Text("Or in a terminal:").font(.system(size: 13)).foregroundStyle(Theme.soft)
                    CommandSnippet(command: c)
                }
            }
            if tip.hideable { Button("Don't suggest this again") { store.hiddenTips.insert(tip.id) }.buttonStyle(.plain).font(.system(size: 12)).foregroundStyle(Theme.accent) }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 24).padding(.vertical, 20).frame(maxWidth: 680, maxHeight: .infinity, alignment: .topLeading).frame(maxWidth: .infinity)
    }
}

struct PageHeader<Mark: View, Action: View>: View {
    let title: String
    let text: String
    @ViewBuilder var mark: Mark
    @ViewBuilder var action: Action
    var body: some View {
        HStack(spacing: 14) {
            mark
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.system(size: 22, weight: .bold)).foregroundStyle(Theme.ink).lineLimit(2).minimumScaleFactor(0.7).truncationMode(.middle).accessibilityAddTraits(.isHeader).help(title)
                if !text.isEmpty { Text(text).font(.system(size: 13)).foregroundStyle(Theme.soft).lineLimit(2) }
            }
            Spacer(minLength: 8)
            action
        }
        .frame(minHeight: 46)
    }
}

/// Which AI agents may use this key. Click one to let it in or keep it out.
struct AgentAccess: View {
    let token: Token
    @EnvironmentObject var store: TokenStore
    @State private var working = false

    /// The agents on this Mac, and any others the key names.
    private var agents: [String] {
        let here = store.tools.filter { $0.id != "shell" && $0.status != "not_installed" }.map { Agents.actor(tool: $0.id) }
        return here + (token.agents ?? []).filter { !here.contains($0) }
    }
    private func allowed(_ a: String) -> Bool { token.agents.map { $0.contains(a) } ?? true }

    var body: some View {
        let all = agents
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text("AI agents").font(.system(size: 13, weight: .semibold)).foregroundStyle(Theme.ink)
                Text(summary).font(.system(size: 12)).foregroundStyle(token.agents == nil ? Theme.soft : Theme.warn).lineLimit(1)
                Spacer(minLength: 8)
                Menu {
                    Button("Every Agent Can Use It") { Task { await set(["--agents"]) } }.disabled(token.agents == nil)
                    Button("No Agent Can Use It") { Task { await set(["--no-agents"]) } }.disabled(token.agents?.isEmpty == true)
                } label: { Text("All or none").font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent) }
                    .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
            }
            if !all.isEmpty {
                FlowLayout(spacing: 7) {
                    ForEach(all, id: \.self) { a in
                        let on = allowed(a)
                        Button { Task { await toggle(a) } } label: {
                            HStack(spacing: 6) {
                                ActorMark(actor: a, size: 20).saturation(on ? 1 : 0)
                                Text(Agents.label(a)).font(.system(size: 12.5, weight: .medium)).foregroundStyle(Theme.ink).strikethrough(!on, color: Theme.soft)
                                Image(systemName: on ? "checkmark" : "hand.raised.fill").font(.system(size: 9, weight: .bold)).foregroundStyle(on ? Theme.good : Theme.warn)
                            }
                            .padding(.leading, 5).padding(.trailing, 10).frame(height: 30)
                            .background(Theme.raised, in: Capsule()).overlay(Capsule().strokeBorder(on ? Theme.line : Theme.warn.opacity(0.5)))
                            .opacity(on ? 1 : 0.75).contentShape(Capsule())
                        }
                        .buttonStyle(.plain)
                        .help(on ? "\(Agents.label(a)) can use it. Click to keep it out" : "\(Agents.label(a)) can't use it. Click to let it in")
                        .accessibilityLabel(Agents.label(a)).accessibilityValue(on ? "can use it" : "can't use it").accessibilityAddTraits(.isToggle)
                    }
                }
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Theme.pane, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .disabled(working || store.loadState == .cliMissing)
    }

    private var summary: String {
        guard let some = token.agents else { return "Can use it. None is ever shown it" }
        return some.isEmpty ? "Off-limits to all of them" : "Only \(some.map(Agents.label).formatted(.list(type: .and)))"
    }

    private func toggle(_ a: String) async {
        var now = Set(agents.filter(allowed))
        if now.remove(a) == nil { now.insert(a) }
        let here = Set(agents)
        // "Every agent" also covers ones installed later; a list doesn't.
        await set(now.isEmpty ? ["--no-agents"] : (now == here && token.agents?.isEmpty == true ? ["--agents"] : (now == here ? ["--agents"] : ["--agents=" + agents.filter(now.contains).joined(separator: ",")])))
    }

    private func set(_ option: [String]) async {
        working = true
        defer { working = false }
        let r = await store.perform(["edit", token.name] + option)
        if !r.ok { store.failed(r.message) }
    }
}
