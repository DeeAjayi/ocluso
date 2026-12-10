import SwiftUI

/// Mirrors `ocluso log --trace REF --json`. The CLI works out the answer; the app shows it.
struct TraceResponse: Decodable {
    var ref: String
    var summary: String
    var why: String
    var then: String?
    var fix: String?
    var who: String
    var session: String?
    var folder: String?
    var flags: [Flag]?
    var entries: [AuditEntry] // oldest first, with "end" entries

    /// Something in the session worth a look: what happened and why it stands out. Not a verdict.
    struct Flag: Decodable, Hashable {
        var kind: String
        var level: String // warn | note
        var text: String
        var ref: String?
    }
}

/// What happened with one entry of the log, why, and what came of it; below, its whole session on a line of time.
struct TracePage: View {
    let ref: String
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var names = SessionNames.shared
    @State private var trace: TraceResponse?
    @State private var failed: String?
    @State private var session = false // the whole session on a line of time, instead of this one's story

    var body: some View {
        Scroll {
            VStack(alignment: .leading, spacing: 18) {
                if let t = trace {
                    let entries = Array(AuditEntry.joined(t.entries).reversed())
                    let commands = entries.filter { $0.role != "change" && $0.event != "end" }.count
                    header(t)
                    if let f = t.flags, !f.isEmpty { WorthALook(flags: f, focus: t.ref) }
                    if commands > 1 {
                        ViewSwitch(choices: ["This one", "The whole session"], picked: Binding(get: { session ? 1 : 0 }, set: { session = $0 == 1 }))
                    }
                    if session, commands > 1 { SessionTrace(entries: entries) } else { WhatHappened(trace: t, entries: entries) }
                } else if let f = failed {
                    Blank(title: "This can't be traced", text: f, failed: true).frame(minHeight: 280)
                } else {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 240).accessibilityLabel("Loading")
                }
            }
            .page(1000)
        }
        .task(id: ref) { await load() }
    }

    private func load() async {
        session = false // another one was picked on the line of time: show its story
        let r = await CLI.run(["log", "--trace", ref, "--json"], timeout: 30)
        if let t = r.json(TraceResponse.self) { trace = t } else { failed = r.ok ? "Your ocluso command can't trace yet. Update it with: brew upgrade ocluso" : KeyWords.sentence(r.message) }
    }

    private func header(_ t: TraceResponse) -> some View {
        let focus = t.entries.first { $0.role == "focus" }
        var parts = [t.who]
        if let s = t.session { parts.append(names.name(s).map { "“\(Outside.shorten($0, 40))”" } ?? "session " + String(s.prefix(8))) }
        if let f = t.folder, !f.isEmpty { parts.append(Folder.short(f)) }
        return PageHeader(title: t.summary, text: parts.joined(separator: " · ")) {
            ActorMark(actor: focus?.actor ?? "human", size: 30)
        } action: {
            if let f = focus { Text(f.time.formatted(date: .abbreviated, time: .standard)).font(.ui(size: 12)).monospacedDigit().foregroundStyle(Theme.soft) }
        }
    }
}

// MARK: - Worth a look

/// What in the session stands out against what was normal before it. Facts to judge, not a verdict.
private struct WorthALook: View {
    let flags: [TraceResponse.Flag]
    let focus: String
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        let warn = flags.contains { $0.level == "warn" }
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline) {
                Eyebrow(text: warn ? "Worth a look" : "Of note")
                Spacer()
                Text("Ocluso points these out; whether they were wrong is yours to say").font(.ui(size: 11.5)).foregroundStyle(Theme.faint).lineLimit(1)
            }
            ForEach(flags, id: \.self) { f in
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    Image(systemName: f.level == "warn" ? "exclamationmark.triangle" : "info.circle").font(.ui(size: 12, weight: .semibold))
                        .foregroundStyle(f.level == "warn" ? Theme.warn : Theme.soft).frame(width: S(16))
                    Text(f.text).font(.ui(size: 13)).foregroundStyle(Theme.ink).fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 8)
                    if let r = f.ref, r != focus { Button("Trace") { nav.open(.trace(r)) }.buttonStyle(LinkButton()).fixedSize() }
                }
            }
        }
        .padding(16).card(tint: warn ? Theme.warn.opacity(0.6) : nil)
    }
}

// MARK: - What happened

/// Why, then what, and the few things around it: before, the thing itself, and after.
private struct WhatHappened: View {
    let trace: TraceResponse
    let entries: [AuditEntry]
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        let at = entries.firstIndex { $0.role == "focus" } ?? 0
        let before = entries[..<at].filter { $0.role == "session" }.suffix(3)
        let after = Array(entries[(at + 1)...].prefix(8))
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 8) {
                line("Why", trace.why, tint: entries[at].event == "denied" ? Theme.blocked : Theme.ink)
                if let then = trace.then, !then.isEmpty { line("Then", then, tint: Theme.ink) }
                if let fix = trace.fix, !fix.isEmpty {
                    let parts = fix.components(separatedBy: ", or ")
                    HStack(alignment: .firstTextBaseline, spacing: 12) {
                        Text("To let it").font(.ui(size: 12, weight: .medium)).foregroundStyle(Theme.faint).frame(width: S(64), alignment: .leading)
                        VStack(alignment: .leading, spacing: 6) {
                            CommandSnippet(command: parts[0])
                            if parts.count > 1 { Text("or " + parts[1...].joined(separator: ", or ")).font(.ui(size: 12)).foregroundStyle(Theme.soft) }
                        }
                    }
                }
            }
            Hairline()
            VStack(alignment: .leading, spacing: 2) {
                if !before.isEmpty { label("Before") }
                ForEach(Array(before)) { StoryRow(e: $0, focus: false) }
                label(entries[at].event == "denied" ? "Blocked" : "This")
                StoryRow(e: entries[at], focus: true)
                if !after.isEmpty { label("After") }
                ForEach(after) { StoryRow(e: $0, focus: false) }
            }
        }
        .padding(16).card()
    }

    private func line(_ title: String, _ text: String, tint: Color) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            Text(title).font(.ui(size: 12, weight: .medium)).foregroundStyle(Theme.faint).frame(width: S(64), alignment: .leading)
            Text(text).font(.ui(size: 13.5)).foregroundStyle(tint).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
        }
    }
    private func label(_ t: String) -> some View {
        Text(t).font(.ui(size: 11.5, weight: .semibold)).foregroundStyle(Theme.faint).padding(.top, 8).padding(.bottom, 2).accessibilityAddTraits(.isHeader)
    }
}

/// One line of the story. Click it to trace that one instead.
private struct StoryRow: View {
    let e: AuditEntry
    let focus: Bool
    @ObservedObject private var nav = Nav.shared
    @State private var over = false

    var body: some View {
        Button { if let r = e.ref, !focus { nav.open(.trace(r)) } } label: {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Text(e.time.formatted(date: .omitted, time: .standard)).font(.ui(size: 12)).monospacedDigit().foregroundStyle(Theme.soft).frame(width: S(70), alignment: .leading)
                TraceMark(e: e).frame(width: S(14))
                VStack(alignment: .leading, spacing: 2) {
                    Text(TraceWords.title(e)).font(.ui(size: 12.5, design: e.command == nil || e.role == "change" ? .default : .monospaced)).foregroundStyle(Theme.ink).lineLimit(2).truncationMode(.middle)
                    let d = TraceWords.detail(e)
                    if !d.isEmpty { Text(d).font(.ui(size: 12)).foregroundStyle(e.event == "denied" ? Theme.blocked : Theme.soft).lineLimit(2) }
                }
                Spacer(minLength: 8)
                if !focus, e.ref != nil { Image(systemName: "chevron.right").font(.ui(size: 9.5, weight: .bold)).foregroundStyle(over ? Theme.soft : .clear) }
            }
            .padding(.horizontal, 8).padding(.vertical, 6)
            .background(focus ? Theme.selection : (over ? Theme.hover : .clear), in: Theme.shape)
            .overlay { if focus { Theme.shape.strokeBorder(e.event == "denied" ? Theme.blocked.opacity(0.6) : Theme.accent.opacity(0.6)) } }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).onHover { over = $0 }
        .help(focus ? "" : "Trace this one")
    }
}

/// ✓ a command that got a key, ✗ one that failed, ◆ blocked, ● something you changed, ? a request.
private struct TraceMark: View {
    let e: AuditEntry
    var body: some View {
        switch TraceWords.kind(e) {
        case "blocked": Diamond()
        case "failed": Image(systemName: "xmark").font(.ui(size: 10, weight: .bold)).foregroundStyle(Theme.warn)
        case "change": Circle().fill(Theme.you).frame(width: 8, height: 8)
        case "request": Image(systemName: "questionmark").font(.ui(size: 10, weight: .bold)).foregroundStyle(Theme.accent)
        case "use": Image(systemName: "checkmark").font(.ui(size: 10, weight: .bold)).foregroundStyle(Theme.good)
        default: Circle().strokeBorder(Theme.faint, lineWidth: 1.5).frame(width: 8, height: 8)
        }
    }
}

@MainActor enum TraceWords {
    static func kind(_ e: AuditEntry) -> String {
        switch e.event {
        case "denied": return "blocked"
        case "access": return e.exit != nil && e.exit != "exit 0" ? "failed" : "use"
        case "failed": return "failed"
        case "request": return "request"
        case "edit", "trust", "untrust", "add", "rotate", "remove": return "change"
        default: return "other"
        }
    }
    static func who(_ e: AuditEntry) -> String { e.isAgent ? Agents.label(e.client?.lowercased() ?? e.actor) : "You" }
    static func title(_ e: AuditEntry) -> String {
        let keys = (e.tokens ?? []).joined(separator: ", ")
        switch e.event {
        case "access", "denied", "failed": return (e.command ?? "").isEmpty ? "\(who(e)) used \(keys)" : Outside.shorten(e.command ?? "", 90)
        case "edit": return "\(who(e)) changed \(keys.isEmpty ? "settings" : keys)"
        case "trust": return "\(who(e)) approved \(Folder.short(e.cwd ?? "a folder"))"
        case "untrust": return "\(who(e)) withdrew the approval of \(Folder.short(e.cwd ?? "a folder"))"
        case "add": return "\(who(e)) stored \(keys)"
        case "rotate": return "\(who(e)) replaced \(keys)"
        case "remove": return "\(who(e)) deleted \(keys)"
        case "request": return "\(who(e)) asked for \(keys)"
        case "check": return "Checked \(keys)"
        default: return "\(who(e)): \(e.event)"
        }
    }
    static func detail(_ e: AuditEntry) -> String {
        let keys = (e.tokens ?? []).joined(separator: ", ")
        switch e.event {
        case "denied": return KeyWords.sentence(e.reason)
        case "access":
            var p: [String] = []
            if !keys.isEmpty { p.append(keys) }
            if let t = e.took, t > 0 { p.append(Fmt.took(t)) }
            if let x = e.exit { p.append(x) }
            if let h = e.hidden, h > 0 { p.append("key hidden \(h == 1 ? "once" : "\(h) times") in the output") }
            if let h = e.hosts, !h.isEmpty { p.append(Fmt.wentTo(h)) }
            if e.role == "change" || e.isAgent == false { p.append("by you") }
            return p.joined(separator: " · ")
        case "edit": return e.command.map { Outside.shorten($0, 80) } ?? ""
        default: return e.result.map { KeyWords.sentence($0) } ?? ""
        }
    }
}

// MARK: - The session on a line of time

/// Every entry of the session as a row: a bar as long as the command ran, a diamond where one was blocked,
/// a dot where you changed something. A dashed line joins a block to the use that got the key later.
private struct SessionTrace: View {
    let entries: [AuditEntry]
    @ObservedObject private var nav = Nav.shared
    @State private var over: Int?
    private static let rowH: CGFloat = 26

    var body: some View {
        let rows = rowsAround()
        let start = rows.map(\.time).min() ?? Date()
        let end = rows.map { $0.time.addingTimeInterval(Double($0.took ?? 0) / 1000) }.max() ?? Date()
        let length = max(end.timeIntervalSince(start), 1)
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline) {
                Eyebrow(text: "The session")
                Spacer()
                Text("\(start.formatted(date: .omitted, time: .shortened))–\(end.formatted(date: .omitted, time: .shortened)) · \(Fmt.count(rows.filter { $0.event == "access" }.count, "command")) with a key")
                    .font(.ui(size: 12)).monospacedDigit().foregroundStyle(Theme.soft)
            }
            HStack(alignment: .top, spacing: 12) {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(rows.enumerated()), id: \.offset) { i, e in
                        HStack(spacing: 6) {
                            TraceMark(e: e).frame(width: 12)
                            Text(TraceWords.title(e)).font(.ui(size: 11.5, design: e.command == nil || TraceWords.kind(e) == "change" ? .default : .monospaced))
                                .foregroundStyle(e.role == "focus" ? Theme.ink : Theme.soft).lineLimit(1).truncationMode(.middle)
                        }
                        .frame(height: Self.rowH).frame(maxWidth: .infinity, alignment: .leading)
                        .background(e.role == "focus" ? Theme.selection : (over == i ? Theme.hover : .clear))
                        .contentShape(Rectangle())
                        .onHover { over = $0 ? i : (over == i ? nil : over) }
                        .onTapGesture { if let r = e.ref, e.role != "focus" { nav.open(.trace(r)) } }
                    }
                }
                .frame(width: S(230))
                GeometryReader { g in
                    let w = g.size.width
                    let x = { (d: Date) in CGFloat(d.timeIntervalSince(start) / length) * (w - 12) + 6 }
                    Canvas { ctx, _ in draw(ctx, rows: rows, x: x, width: w, length: length) }
                        .onContinuousHover { phase in
                            if case .active(let p) = phase { let i = Int(p.y / Self.rowH); over = rows.indices.contains(i) ? i : nil } else { over = nil }
                        }
                        .overlay(alignment: .topLeading) {
                            if let i = over, rows.indices.contains(i) {
                                tip(rows[i]).fixedSize()
                                    .offset(x: min(max(x(rows[i].time) - 40, 0), max(w - 260, 0)), y: CGFloat(i + 1) * Self.rowH + 2)
                                    .allowsHitTesting(false)
                            }
                        }
                }
                .frame(height: CGFloat(rows.count) * Self.rowH)
                .zIndex(1)
            }
            Text("Hover a row for what it was; click one to trace it.").font(.ui(size: 11.5)).foregroundStyle(Theme.faint)
        }
        .padding(16).card()
    }

    /// At most 60 rows, around the one being traced.
    private func rowsAround() -> [AuditEntry] {
        let at = entries.firstIndex { $0.role == "focus" } ?? 0
        let lo = max(0, min(at - 20, entries.count - 60)), hi = min(entries.count, lo + 60)
        return Array(entries[lo..<hi])
    }

    private func draw(_ ctx: GraphicsContext, rows: [AuditEntry], x: (Date) -> CGFloat, width: CGFloat, length: Double) {
        let h = Self.rowH
        for (i, e) in rows.enumerated() {
            let y = CGFloat(i) * h + h / 2
            let x0 = x(e.time)
            // A faint line per row, so the eye can follow it across.
            ctx.stroke(Path { p in p.move(to: CGPoint(x: 0, y: y)); p.addLine(to: CGPoint(x: width, y: y)) }, with: .color(Theme.line.opacity(0.5)), lineWidth: 0.5)
            switch TraceWords.kind(e) {
            case "use", "failed":
                let w = max(CGFloat(Double(e.took ?? 0) / 1000 / length) * (width - 12), 5)
                ctx.fill(Path(roundedRect: CGRect(x: x0, y: y - 6, width: w, height: 12), cornerRadius: 3), with: .color(TraceWords.kind(e) == "failed" ? Theme.warn : Theme.good))
            case "blocked":
                var d = Path(); d.move(to: CGPoint(x: x0, y: y - 6)); d.addLine(to: CGPoint(x: x0 + 6, y: y)); d.addLine(to: CGPoint(x: x0, y: y + 6)); d.addLine(to: CGPoint(x: x0 - 6, y: y)); d.closeSubpath()
                ctx.fill(d, with: .color(Theme.blocked))
            case "change": ctx.fill(Path(ellipseIn: CGRect(x: x0 - 5, y: y - 5, width: 10, height: 10)), with: .color(Theme.you))
            case "request": ctx.stroke(Path(ellipseIn: CGRect(x: x0 - 5, y: y - 5, width: 10, height: 10)), with: .color(Theme.accent), lineWidth: 2)
            default: ctx.fill(Path(ellipseIn: CGRect(x: x0 - 3, y: y - 3, width: 6, height: 6)), with: .color(Theme.faint))
            }
            if e.role == "focus" { ctx.stroke(Path(roundedRect: CGRect(x: 0, y: y - h / 2 + 1, width: width, height: h - 2), cornerRadius: 5), with: .color(Theme.accent.opacity(0.5)), lineWidth: 1) }
        }
        // From each block to the use of the same key by the same agent that came after it.
        for (i, d) in rows.enumerated() where d.event == "denied" && !(d.tokens ?? []).isEmpty { // a block about no key has no later use
            guard let j = rows.indices.first(where: { $0 > i && rows[$0].event == "access" && rows[$0].actor == d.actor && !Set(rows[$0].tokens ?? []).isDisjoint(with: d.tokens ?? []) }) else { continue }
            let a = CGPoint(x: x(d.time), y: CGFloat(i) * h + h / 2 + 6), b = CGPoint(x: x(rows[j].time), y: CGFloat(j) * h + h / 2)
            var p = Path(); p.move(to: a); p.addCurve(to: b, control1: CGPoint(x: a.x, y: b.y), control2: CGPoint(x: b.x - 20, y: b.y))
            ctx.stroke(p, with: .color(Theme.blocked.opacity(0.8)), style: StrokeStyle(lineWidth: 1.2, dash: [3, 3]))
        }
    }

    private func tip(_ e: AuditEntry) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(e.time.formatted(date: .omitted, time: .standard) + " · " + TraceWords.who(e)).font(.ui(size: 11)).foregroundStyle(Theme.soft).monospacedDigit()
            Text(TraceWords.title(e)).font(.ui(size: 12, weight: .semibold, design: e.command == nil ? .default : .monospaced)).foregroundStyle(Theme.ink).lineLimit(2)
            let d = TraceWords.detail(e)
            if !d.isEmpty { Text(d).font(.ui(size: 12)).foregroundStyle(e.event == "denied" ? Theme.blocked : Theme.ink).lineLimit(3) }
            if e.role != "focus" { Text("Click to trace this one").font(.ui(size: 11)).foregroundStyle(Theme.faint) }
        }
        .frame(maxWidth: 300, alignment: .leading)
        .padding(.horizontal, 10).padding(.vertical, 8)
        .background(Theme.raised, in: RoundedRectangle(cornerRadius: 7, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 7, style: .continuous).strokeBorder(Theme.edge))
    }
}

/// Two or more views of one thing, one shown at a time.
struct ViewSwitch: View {
    let choices: [String]
    @Binding var picked: Int
    var body: some View {
        HStack(spacing: 2) {
            ForEach(Array(choices.enumerated()), id: \.offset) { i, c in
                let on = picked == i
                Button { picked = i } label: {
                    Text(c).font(.ui(size: 12.5, weight: on ? .semibold : .medium)).foregroundStyle(on ? Theme.ink : Theme.soft).monospacedDigit()
                        .padding(.horizontal, 12).frame(minHeight: S(26))
                        .background { if on { RoundedRectangle(cornerRadius: 4, style: .continuous).fill(Theme.raised).strokeBorder(Theme.edge) } }
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain).accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .padding(2).background(Theme.field, in: Theme.shape).overlay(Theme.shape.strokeBorder(Theme.line))
        .fixedSize()
    }
}
