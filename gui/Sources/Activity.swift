import SwiftUI

/// Who, what and when, in one bar above the chart. Each choice says how much it leaves.
private struct ActivityBar: View {
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        let agents = nav.actors.filter { $0 != "human" }
        let named = Array(Set(nav.actors + [nav.who]).subtracting(["all", "agents"])).sorted { ($0 != "human" ? 1 : 0, $0) < ($1 != "human" ? 1 : 0, $1) }
        VStack(alignment: .leading, spacing: 8) {
            line("Who") {
                chip("Everyone", n: nav.count(who: "all"), on: nav.who == "all") { nav.who = "all" }
                if agents.count > 1 || nav.who == "agents" { chip("All AI agents", n: nav.count(who: "agents"), on: nav.who == "agents") { nav.who = "agents" } }
                ForEach(named, id: \.self) { a in
                    chip(a == "human" ? "You" : Agents.label(a), actor: a, n: nav.count(who: a), on: nav.who == a) { nav.who = a }
                }
            }
            line("What") {
                ForEach([("all", "Everything"), ("access", "Commands with a key"), ("denied", "Stopped"), ("other", "Changes and checks")], id: \.0) { k in
                    chip(k.1, n: nav.count(kind: k.0), on: nav.kind == k.0, tint: k.0 == "denied" ? Theme.blocked : Theme.accent) { nav.kind = k.0 }
                }
            }
            line("Where") {
                let tasks = nav.loadedTasks ?? []
                let folders = Dictionary(grouping: tasks.filter { $0.folder != nil }, by: { $0.folder! }).sorted { $0.value[0].last > $1.value[0].last }
                FilterMenu(title: "Project", options: folders.map { f in (f.key, Outside.name(Folder.name(f.key), max: 40), nav.count(project: f.key)) }, selection: $nav.project)
                let sessions = Dictionary(grouping: tasks.filter { $0.session != nil }, by: { $0.session! }).sorted { $0.value[0].last > $1.value[0].last }.prefix(40)
                if !sessions.isEmpty || !nav.session.isEmpty {
                    FilterMenu(title: "Session", options: sessions.map { s in (s.key, sessionName(s.key, s.value), nav.count(session: s.key)) }, selection: $nav.session,
                               note: "Claude Code and Codex say which session a command came from")
                }
                let keys = Set(tasks.flatMap(\.tokens)).sorted()
                FilterMenu(title: "Key", options: keys.map { k in (k, k, nav.count(key: k)) }, selection: $nav.keyName)
                Text("Model").font(.ui(size: 12.5, weight: .medium)).foregroundStyle(Theme.faint).padding(.horizontal, 11).frame(minHeight: S(28))
                    .overlay(Theme.shape.strokeBorder(Theme.line, style: StrokeStyle(lineWidth: 1, dash: [3, 3])))
                    .help("Ocluso doesn't record which model an agent runs yet").accessibilityLabel("Model: not recorded yet")
                if !nav.project.isEmpty || !nav.session.isEmpty || !nav.keyName.isEmpty {
                    Button("Clear") { nav.project = ""; nav.session = ""; nav.keyName = "" }.buttonStyle(LinkButton()).frame(minHeight: S(28))
                }
            }
        }
    }

    /// "“Fix the login page” · Claude Code · 14:02–14:28", or its id when it has no title.
    private func sessionName(_ id: String, _ tasks: [ActivityTask]) -> String {
        let first = tasks.map { $0.entries.last!.time }.min() ?? Date(), last = tasks.map(\.last).max() ?? Date()
        let day = Calendar.current.isDateInToday(first) ? "" : first.formatted(.dateTime.day().month(.abbreviated)) + " "
        let span = day + first.formatted(date: .omitted, time: .shortened) + "–" + last.formatted(date: .omitted, time: .shortened)
        let name = SessionNames.shared.name(id).map { "“\(Outside.shorten($0, 40))”" } ?? String(id.prefix(8))
        return "\(name) · \(tasks[0].who) · \(span)"
    }

    private func line(_ title: String, @ViewBuilder chips: () -> some View) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text(title).font(.ui(size: 12, weight: .medium)).foregroundStyle(Theme.faint).fixedSize().frame(width: S(38), alignment: .leading).padding(.top, 6)
            FlowLayout(spacing: 6) { chips() }
        }
    }

    private func chip(_ title: String, actor: String? = nil, n: Int, on: Bool, tint: Color = Theme.accent, pick: @escaping () -> Void) -> some View {
        Button { pick(); nav.slot = nil; nav.focusSearch += 1 } label: {
            HStack(spacing: 6) {
                if let actor { ActorMark(actor: actor, size: 18) }
                Text(title).font(.ui(size: 12.5, weight: on ? .semibold : .medium)).foregroundStyle(on ? Theme.ink : Theme.soft).lineLimit(1)
                Text("\(n)").font(.ui(size: 11.5)).monospacedDigit().foregroundStyle(on ? tint : Theme.faint)
            }
            .padding(.leading, actor == nil ? 11 : 5).padding(.trailing, 11).frame(minHeight: S(28))
            .background(on ? Theme.selection : Theme.raised, in: Theme.shape)
            .overlay(Theme.shape.strokeBorder(on ? tint : Theme.line))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).opacity(n == 0 && !on ? 0.5 : 1)
        .accessibilityLabel("\(title), \(n)").accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// 24 hours, 7 days or 30: one control, three choices.
private struct RangePicker: View {
    @ObservedObject private var nav = Nav.shared
    var body: some View {
        HStack(spacing: 2) {
            ForEach([("24h", "24 hours"), ("7d", "7 days"), ("30d", "30 days")], id: \.0) { r in
                let on = nav.range == r.0
                Button { nav.pick(range: r.0); nav.focusSearch += 1 } label: {
                    Text(r.1).font(.ui(size: 12.5, weight: on ? .semibold : .medium)).foregroundStyle(on ? Theme.ink : Theme.soft)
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

/// Who used which key, by task. Each opens to show its commands.
struct ActivityView: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        let tasks = nav.shownTasks
        let charted = nav.chartTasks
        let selected = nav.selected
        let days = Dictionary(grouping: tasks) { Calendar.current.startOfDay(for: $0.last) }
        ScrollViewReader { proxy in
            Scroll {
                LazyVStack(alignment: .leading, spacing: 2) {
                    PageTop(title: "Activity", text: "Who used which key, and what was stopped. Keys themselves are never logged.") { RangePicker() }.padding(.bottom, 16)
                    if nav.loadedTasks != nil, !nav.olderFailed { ActivityBar().padding(.bottom, 16) }
                    if nav.olderFailed {
                        Blank(title: "The log could not be read", text: "Try it in a terminal: ocluso log --since \(nav.range)", failed: true) {
                            Button("Try again") { let r = nav.range; nav.pick(range: "24h"); nav.pick(range: r) }.buttonStyle(MainButton())
                        }
                        .frame(minHeight: 300)
                    } else if nav.loadedTasks == nil {
                        ProgressView().frame(maxWidth: .infinity, minHeight: 240).accessibilityLabel("Loading activity")
                    } else if charted.isEmpty, nav.filtering {
                        Blank(title: "Nothing matches") { Button("Show everything") { nav.clearFilters() }.buttonStyle(MainButton(strong: false)) }.frame(minHeight: 300)
                    } else if charted.isEmpty {
                        Blank(title: "All quiet", text: "Every time you or an AI agent uses a key through Ocluso, it shows up here. So do blocked attempts. Keys themselves are never logged.").frame(minHeight: 300)
                    } else {
                        if charted.contains(where: \.isUse) { ActivityChart(tasks: charted, range: nav.range).padding(.bottom, 10) }
                        if let from = nav.slot {
                            HStack(spacing: 10) {
                                Image(systemName: "line.3.horizontal.decrease").font(.ui(size: 11, weight: .semibold)).foregroundStyle(Theme.accent).accessibilityHidden(true)
                                Text("Only \(Self.span(from, nav.slotEnd, nav.range))").font(.ui(size: 13, weight: .medium)).foregroundStyle(Theme.ink)
                                Text("\(tasks.count) of \(charted.count)").font(.ui(size: 12)).monospacedDigit().foregroundStyle(Theme.soft)
                                Button("Show all") { nav.slot = nil }.buttonStyle(PillButton())
                                Spacer(minLength: 0)
                            }
                            .padding(.top, 2)
                        }
                        ForEach(days.keys.sorted(by: >), id: \.self) { day in
                            Heading(text: dayTitle(day)).padding(.top, 14).padding(.bottom, 4)
                            ForEach(days[day] ?? []) { t in TaskRow(task: t, selected: selected == .task(t.id)) }
                        }
                        footnotes
                    }
                }
                .page()
            }
            .onChange(of: nav.selected) { _, s in if case .task(let id) = s { proxy.scrollTo(id) } }
        }
        .task(id: "\(nav.range) \(store.activityRevision)") {
            store.markBlockedSeen()
            await nav.loadOlder()
        }
    }

    /// What else is worth knowing about the log, said quietly at the end.
    @ViewBuilder private var footnotes: some View {
        VStack(alignment: .leading, spacing: 6) {
            if store.removedKeys > 0 {
                Text("\(store.removedKeys) \(store.removedKeys == 1 ? "key" : "keys") taken out of plain-text files so far. This number stays on your Mac. To tell others, without names: ocluso report --share")
            }
            if let l = store.logTo, l.on { Text("Also sent to \(Outside.shorten(l.host, 40)). " + l.text + " See exactly what: ocluso log --to --preview") }
        }
        .font(.ui(size: 12)).foregroundStyle(Theme.faint).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
        .padding(.top, 22)
    }

    /// "16:00 to 17:00", or the day.
    static func span(_ from: Date, _ to: Date?, _ range: String) -> String {
        guard range == "24h", let to else { return from.formatted(.dateTime.weekday(.wide).day().month(.wide)) }
        return "\(from.formatted(date: .omitted, time: .shortened)) to \(to.formatted(date: .omitted, time: .shortened))"
    }

    private func dayTitle(_ d: Date) -> String {
        if Calendar.current.isDateInToday(d) { return "Today" }
        if Calendar.current.isDateInYesterday(d) { return "Yesterday" }
        return d.formatted(.dateTime.weekday(.wide).day().month(.wide))
    }
}

/// Key use over the period: agents, you, and what was blocked.
struct ActivityChart: View {
    let tasks: [ActivityTask]
    let range: String
    @ObservedObject private var nav = Nav.shared
    @State private var over: Int?

    private struct Slot: Identifiable {
        let id: Int
        let start: Date
        var agent = 0, you = 0, blocked = 0
        var total: Int { agent + you + blocked }
    }

    private var slots: [Slot] {
        let cal = Calendar.current
        let (unit, n): (Calendar.Component, Int) = range == "24h" ? (.hour, 25) : (.day, range == "7d" ? 7 : 30)
        let now = cal.dateInterval(of: unit, for: Date())?.start ?? Date()
        var out = (0..<n).map { i in Slot(id: i, start: cal.date(byAdding: unit, value: i - n + 1, to: now) ?? now) }
        for e in tasks.filter(\.isUse).flatMap(\.entries) {
            guard let i = out.lastIndex(where: { $0.start <= e.time }) else { continue }
            if e.event == "denied" { out[i].blocked += 1 } else if e.isAgent { out[i].agent += 1 } else { out[i].you += 1 }
        }
        return out
    }

    var body: some View {
        let s = slots
        let top = max(s.map(\.total).max() ?? 0, 4)
        let sum = { (k: KeyPath<Slot, Int>) in s.reduce(0) { $0 + $1[keyPath: k] } }
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 16) {
                legend(Fmt.count(sum(\.agent), "command") + " by AI agents", Theme.agent)
                legend("\(sum(\.you)) by you", Theme.you)
                legend("\(sum(\.blocked)) stopped", Theme.blocked)
                Spacer(minLength: 0)
                Text(nav.slot == nil ? "Click a bar to see only that \(range == "24h" ? "hour" : "day")" : "").font(.ui(size: 11.5)).foregroundStyle(Theme.faint).lineLimit(1)
            }
            VStack(spacing: 4) {
                HStack(alignment: .bottom, spacing: range == "7d" ? 8 : 3) {
                    ForEach(s) { x in
                        let picked = nav.slot == x.start
                        Button { if x.total > 0 { nav.pick(slot: x.start) } } label: {
                        VStack(spacing: 2) {
                            Spacer(minLength: 0)
                            ForEach(Array([(x.blocked, Theme.blocked), (x.you, Theme.you), (x.agent, Theme.agent)].enumerated()), id: \.offset) { _, part in
                                if part.0 > 0 { Rectangle().fill(part.1).frame(height: max(3, 60 * CGFloat(part.0) / CGFloat(top))) }
                            }
                            if x.total == 0 { Rectangle().fill(Theme.line).frame(height: 1) }
                        }
                        .frame(maxWidth: 34).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
                        .background(picked || (over == x.id && x.total > 0) ? (picked ? Theme.selection : Theme.hover) : .clear, in: RoundedRectangle(cornerRadius: 5, style: .continuous))
                        .opacity(nav.slot == nil || picked ? 1 : 0.35)
                        .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain).disabled(x.total == 0)
                        .onHover { over = $0 ? x.id : (over == x.id ? nil : over) }
                        .help(x.total > 0 ? tip(x) + (picked ? ". Click to show everything again" : ". Click to show only this") : tip(x))
                        .accessibilityLabel(tip(x)).accessibilityHidden(x.total == 0).accessibilityAddTraits(picked ? .isSelected : [])
                    }
                }
                .frame(height: 74)
                HStack {
                    Text(label(s.first!.start))
                    Spacer()
                    Text(label(s[s.count / 2].start))
                    Spacer()
                    Text(range == "24h" ? "now" : "today")
                }
                .font(.ui(size: 11)).monospacedDigit().foregroundStyle(Theme.soft).accessibilityHidden(true)
            }
        }
        .padding(16)
        .card()
    }

    private func legend(_ text: String, _ c: Color) -> some View {
        HStack(spacing: 6) { Rectangle().fill(c).frame(width: 8, height: 8); Text(text).font(.ui(size: 12, weight: .medium)).foregroundStyle(Theme.soft) }
            .lineLimit(1).fixedSize().accessibilityElement(children: .combine)
    }
    private func label(_ d: Date) -> String { range == "24h" ? d.formatted(date: .omitted, time: .shortened) : Fmt.short(d) }
    private func tip(_ x: Slot) -> String { "\(label(x.start)): \(x.agent) by AI agents, \(x.you) by you, \(x.blocked) stopped" }
}

/// "Claude Code in ~/api   3 commands, 1 blocked", opening to its commands.
struct TaskRow: View {
    let task: ActivityTask
    let selected: Bool
    @ObservedObject private var nav = Nav.shared
    @ObservedObject private var names = SessionNames.shared
    @State private var over = false

    var body: some View {
        let open = nav.expanded.contains(task.id)
        VStack(alignment: .leading, spacing: 0) {
            Button { nav.select(.task(task.id)); nav.toggle(task.id); nav.focusSearch += 1 } label: {
                HStack(spacing: 11) {
                    ActorMark(actor: task.mark)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(task.title).font(.ui(size: 13, weight: .semibold)).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle)
                        HStack(spacing: 0) {
                            if let n = names.name(task.session) { Text("“\(n)”  ").foregroundStyle(Theme.ink) }
                            Text(task.summary).foregroundStyle(task.blocked.isEmpty ? Theme.soft : Theme.warn)
                            if task.isUse, !task.tokens.isEmpty { Text("  with " + task.tokens.prefix(2).joined(separator: ", ") + (task.tokens.count > 2 ? " and \(task.tokens.count - 2) more" : "")).foregroundStyle(Theme.soft) }
                        }
                        .font(.ui(size: 12)).lineLimit(1).frame(height: task.summary.isEmpty && names.name(task.session) == nil ? 0 : nil)
                    }
                    Spacer(minLength: 8)
                    Text(task.last.formatted(date: .omitted, time: .shortened)).font(.ui(size: 12)).monospacedDigit().foregroundStyle(Theme.soft).fixedSize()
                    Image(systemName: "chevron.right").font(.ui(size: 10, weight: .bold)).foregroundStyle(Theme.soft).rotationEffect(.degrees(open ? 90 : 0)).frame(width: 12)
                }
                .padding(.horizontal, 8).frame(minHeight: S(46)).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("\(task.title), \(task.summary), \(Fmt.ago(task.last))").accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
            .accessibilityValue(open ? "open" : "closed")
            .accessibilityAction { nav.toggle(task.id) }
            if open {
                TaskEntries(task: task).padding(.leading, 43).padding(.trailing, 14).padding(.bottom, 10)
            }
        }
        .background(selected ? Theme.selection : (over ? Theme.hover : .clear), in: Theme.shape)
        .onHover { over = $0 }.padding(.horizontal, -8)
    }
}

struct TaskEntries: View {
    let task: ActivityTask
    @State private var all = false
    var body: some View {
        VStack(alignment: .leading, spacing: 7) {
            ForEach(all ? task.entries : Array(task.entries.prefix(12))) { EntryRow(e: $0) }
            if task.entries.count > 12, !all { Button("\(task.entries.count - 12) more") { all = true }.buttonStyle(LinkButton()) }
        }
    }
}

struct EntryRow: View {
    let e: AuditEntry
    var body: some View {
        let blocked = e.event == "denied"
        let failed = e.exit != nil && e.exit != "exit 0"
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: blocked ? "hand.raised" : (failed ? "xmark" : "checkmark")).font(.ui(size: 9.5, weight: .bold))
                .foregroundStyle(blocked || failed ? Theme.warn : Theme.good).frame(width: 14)
                .accessibilityLabel(blocked ? "Blocked" : (failed ? "Failed" : "Done")).opacity(blocked || e.exit != nil || e.event != "access" ? 1 : 0)
            VStack(alignment: .leading, spacing: 2) {
                if let c = e.command, !c.isEmpty {
                    Text(c).font(.ui(size: 12, design: .monospaced)).foregroundStyle(Theme.ink).lineLimit(3).textSelection(.enabled)
                } else if let t = e.tokens, !t.isEmpty {
                    Text(t.joined(separator: ", ")).font(.ui(size: 12.5)).foregroundStyle(Theme.ink).lineLimit(2)
                }
                let d = detail(blocked)
                if !d.isEmpty { Text(d).font(.ui(size: 12)).foregroundStyle(blocked ? Theme.warn : Theme.soft).lineLimit(3) }
            }
            .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            Text([failed ? e.exit : nil, (e.took ?? e.duration_ms).flatMap { $0 > 0 ? Fmt.took($0) : nil }, e.time.formatted(date: .omitted, time: .shortened)].compactMap { $0 }.joined(separator: "  "))
                .font(.ui(size: 12)).monospacedDigit().foregroundStyle(Theme.soft).fixedSize().help(e.time.formatted(date: .abbreviated, time: .standard) + (e.parent.map { ", started by \($0)" } ?? ""))
        }
        .accessibilityElement(children: .combine)
    }

    private func detail(_ blocked: Bool) -> String {
        if blocked { return "Blocked: \(e.reason)" }
        var parts: [String] = []
        if e.event != "access", let r = e.result, !r.isEmpty { parts.append(r.replacingOccurrences(of: "valid: ", with: "Works: ").replacingOccurrences(of: "inWorks: ", with: "Doesn't work: ")) }
        if let h = e.hidden, h > 0 { parts.append("The key showed up in the output \(h == 1 ? "once" : "\(h) times") and was hidden") }
        if let cwd = e.cwd, let f = Optional(Folder.short(cwd)), e.event == "access" || e.event == "denied", f.split(separator: "/").count > 3 { parts.append(f) }
        return parts.joined(separator: ". ")
    }
}
