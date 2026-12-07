import SwiftUI

/// Left side of the Activity page: who, what and when, with counts.
struct ActivityFilters: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        Scroll {
            VStack(alignment: .leading, spacing: 1) {
                title("Who")
                row("Everyone", on: nav.who == "all", n: nav.count(who: "all")) { nav.who = "all" } mark: { SymbolMark(symbol: "person.2.fill", size: 24) }
                ForEach(Array(Set(nav.actors + [nav.who]).subtracting(["all"])).sorted { ($0 != "human" ? 1 : 0, $0) < ($1 != "human" ? 1 : 0, $1) }, id: \.self) { a in
                    row(a == "human" ? "You" : Agents.label(a), on: nav.who == a, n: nav.count(who: a)) { nav.who = a } mark: { ActorMark(actor: a, size: 24) }
                }
                title("What")
                ForEach([("all", "Everything", "square.stack.3d.up.fill"), ("access", "Key use", "key.fill"), ("denied", "Blocked", "hand.raised.fill"), ("other", "Changes and checks", "checkmark.seal.fill")], id: \.0) { k in
                    row(k.1, on: nav.kind == k.0, n: nav.count(kind: k.0)) { nav.kind = k.0 } mark: { SymbolMark(symbol: k.2, tint: k.0 == "denied" ? Theme.blocked : Theme.accent, size: 24) }
                }
                title("When")
                HStack(spacing: 6) {
                    ForEach([("24h", "24 hours"), ("7d", "7 days"), ("30d", "30 days")], id: \.0) { r in
                        Button(r.1) { nav.pick(range: r.0); nav.focusSearch += 1 }.buttonStyle(PillButton(strong: nav.range == r.0)).accessibilityAddTraits(nav.range == r.0 ? .isSelected : [])
                    }
                }
                .padding(.horizontal, 10)
                if store.removedKeys > 0 {
                    title("Cleaned up")
                    Text("\(store.removedKeys) \(store.removedKeys == 1 ? "key" : "keys") taken out of plain-text files so far. This number stays on your Mac. To tell others, without names: ocluso report --share")
                        .font(.system(size: 12)).foregroundStyle(Theme.soft).fixedSize(horizontal: false, vertical: true).textSelection(.enabled).padding(.horizontal, 10)
                }
                if let l = store.logTo, l.on {
                    title("Also sent to \(Outside.shorten(l.host, 40))")
                    Text(l.text + " See exactly what: ocluso log --to --preview").font(.system(size: 12)).foregroundStyle(Theme.soft)
                        .fixedSize(horizontal: false, vertical: true).textSelection(.enabled).padding(.horizontal, 10)
                }
            }
            .padding(.horizontal, 10).padding(.bottom, 14)
        }
    }

    private func title(_ s: String) -> some View {
        Text(s).font(.system(size: 12, weight: .semibold)).foregroundStyle(Theme.soft).padding(.horizontal, 10).padding(.top, 14).padding(.bottom, 5).accessibilityAddTraits(.isHeader)
    }

    private func row(_ title: String, on: Bool, n: Int, pick: @escaping () -> Void, @ViewBuilder mark: () -> some View) -> some View {
        Button { pick(); nav.focusSearch += 1 } label: {
            HStack(spacing: 10) {
                mark()
                Text(title).font(.system(size: 13, weight: .medium)).foregroundStyle(Theme.ink).lineLimit(1)
                Spacer(minLength: 6)
                Text("\(n)").font(.system(size: 12)).monospacedDigit().foregroundStyle(Theme.soft)
            }
            .padding(.horizontal, 10).frame(height: 34)
            .background(on ? Theme.selection : .clear, in: RoundedRectangle(cornerRadius: 9, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// Who used which key, by task. Each opens to show its commands.
struct ActivityView: View {
    @EnvironmentObject var store: TokenStore
    @ObservedObject private var nav = Nav.shared

    var body: some View {
        let tasks = nav.shownTasks
        let selected = nav.selected
        let days = Dictionary(grouping: tasks) { Calendar.current.startOfDay(for: $0.last) }
        Group {
            if nav.olderFailed {
                Blank(title: "The log could not be read", text: "Try it in a terminal: ocluso log --since \(nav.range)", mood: .night) {
                    Button("Try again") { let r = nav.range; nav.pick(range: "24h"); nav.pick(range: r) }.buttonStyle(MainButton())
                }
            } else if nav.loadedTasks == nil {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity).accessibilityLabel("Loading activity")
            } else if tasks.isEmpty, nav.filtering {
                Blank(title: "Nothing matches") { Button("Show everything") { nav.clearFilters() }.buttonStyle(MainButton(strong: false)) }
            } else if tasks.isEmpty {
                Blank(title: "All quiet", text: "Every time you or an AI agent uses a key through Ocluso, it shows up here. So do blocked attempts. Keys themselves are never logged.")
            } else {
                ScrollViewReader { proxy in
                    Scroll {
                        LazyVStack(alignment: .leading, spacing: 2) {
                            if tasks.contains(where: \.isUse) { ActivityChart(tasks: tasks, range: nav.range).padding(.bottom, 10) }
                            ForEach(days.keys.sorted(by: >), id: \.self) { day in
                                Heading(text: dayTitle(day)).padding(.top, 12).padding(.bottom, 4).padding(.horizontal, 10)
                                ForEach(days[day] ?? []) { t in TaskRow(task: t, selected: selected == .task(t.id)) }
                            }
                        }
                        .padding(.horizontal, 14).padding(.vertical, 18).frame(maxWidth: 860, alignment: .leading)
                    }
                    .onChange(of: nav.selected) { _, s in if case .task(let id) = s { proxy.scrollTo(id) } }
                }
            }
        }
        .task(id: "\(nav.range) \(store.activityRevision)") {
            store.markBlockedSeen()
            await nav.loadOlder()
        }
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

    private struct Slot: Identifiable {
        let id: Int
        let start: Date
        var agent = 0, you = 0, blocked = 0
        var total: Int { agent + you + blocked }
    }

    private var slots: [Slot] {
        let cal = Calendar.current
        let (unit, n): (Calendar.Component, Int) = range == "24h" ? (.hour, 24) : (.day, range == "7d" ? 7 : 30)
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
                legend("\(sum(\.blocked)) blocked", Theme.blocked)
                Spacer(minLength: 0)
            }
            VStack(spacing: 4) {
                HStack(alignment: .bottom, spacing: range == "7d" ? 8 : 3) {
                    ForEach(s) { x in
                        VStack(spacing: 2) {
                            Spacer(minLength: 0)
                            ForEach(Array([(x.blocked, Theme.blocked), (x.you, Theme.you), (x.agent, Theme.agent)].enumerated()), id: \.offset) { _, part in
                                if part.0 > 0 { RoundedRectangle(cornerRadius: 2).fill(part.1).frame(height: max(3, 44 * CGFloat(part.0) / CGFloat(top))) }
                            }
                            if x.total == 0 { RoundedRectangle(cornerRadius: 1).fill(Theme.line).frame(height: 2) }
                        }
                        .frame(maxWidth: 34).frame(maxWidth: .infinity)
                        .contentShape(Rectangle())
                        .help(tip(x))
                        .accessibilityElement().accessibilityLabel(tip(x)).accessibilityHidden(x.total == 0)
                    }
                }
                .frame(height: 52)
                HStack {
                    Text(label(s.first!.start))
                    Spacer()
                    Text(label(s[s.count / 2].start))
                    Spacer()
                    Text(range == "24h" ? "now" : "today")
                }
                .font(.system(size: 11)).monospacedDigit().foregroundStyle(Theme.soft).accessibilityHidden(true)
            }
        }
        .padding(14)
        .background(Theme.pane, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
    }

    private func legend(_ text: String, _ c: Color) -> some View {
        HStack(spacing: 6) { RoundedRectangle(cornerRadius: 2.5).fill(c).frame(width: 9, height: 9); Text(text).font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.ink) }.fixedSize()
    }
    private func label(_ d: Date) -> String { range == "24h" ? d.formatted(date: .omitted, time: .shortened) : Fmt.short(d) }
    private func tip(_ x: Slot) -> String { "\(label(x.start)): \(x.agent) by AI agents, \(x.you) by you, \(x.blocked) blocked" }
}

/// "Claude Code in ~/api   3 commands, 1 blocked", opening to its commands.
struct TaskRow: View {
    let task: ActivityTask
    let selected: Bool
    @ObservedObject private var nav = Nav.shared
    @State private var over = false

    var body: some View {
        let open = nav.expanded.contains(task.id)
        VStack(alignment: .leading, spacing: 0) {
            Button { nav.select(.task(task.id)); nav.toggle(task.id); nav.focusSearch += 1 } label: {
                HStack(spacing: 11) {
                    ActorMark(actor: task.mark)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(task.title).font(.system(size: 13, weight: .semibold)).foregroundStyle(Theme.ink).lineLimit(1).truncationMode(.middle)
                        HStack(spacing: 0) {
                            Text(task.summary).foregroundStyle(task.blocked.isEmpty ? Theme.soft : Theme.warn)
                            if task.isUse, !task.tokens.isEmpty { Text("  with " + task.tokens.prefix(2).joined(separator: ", ") + (task.tokens.count > 2 ? " and \(task.tokens.count - 2) more" : "")).foregroundStyle(Theme.soft) }
                        }
                        .font(.system(size: 12)).lineLimit(1).frame(height: task.summary.isEmpty ? 0 : nil)
                    }
                    Spacer(minLength: 8)
                    Text(task.last.formatted(date: .omitted, time: .shortened)).font(.system(size: 12)).monospacedDigit().foregroundStyle(Theme.soft).fixedSize()
                    Image(systemName: "chevron.right").font(.system(size: 10, weight: .bold)).foregroundStyle(Theme.soft).rotationEffect(.degrees(open ? 90 : 0)).frame(width: 12)
                }
                .padding(.horizontal, 10).frame(minHeight: 46).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("\(task.title), \(task.summary), \(Fmt.ago(task.last))").accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
            .accessibilityValue(open ? "open" : "closed")
            .accessibilityAction { nav.toggle(task.id) }
            if open {
                TaskEntries(task: task).padding(.leading, 49).padding(.trailing, 14).padding(.bottom, 10)
            }
        }
        .background(selected ? Theme.selection.opacity(open ? 0.45 : 0.8) : (over ? Theme.hover.opacity(0.6) : .clear), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
        .onHover { over = $0 }
    }
}

struct TaskEntries: View {
    let task: ActivityTask
    @State private var all = false
    var body: some View {
        VStack(alignment: .leading, spacing: 7) {
            ForEach(all ? task.entries : Array(task.entries.prefix(12))) { EntryRow(e: $0) }
            if task.entries.count > 12, !all { Button("\(task.entries.count - 12) more") { all = true }.buttonStyle(.plain).font(.system(size: 12, weight: .medium)).foregroundStyle(Theme.accent) }
        }
    }
}

struct EntryRow: View {
    let e: AuditEntry
    var body: some View {
        let blocked = e.event == "denied"
        let failed = e.exit != nil && e.exit != "exit 0"
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: blocked ? "hand.raised.fill" : (failed ? "xmark" : "checkmark")).font(.system(size: 9.5, weight: .bold))
                .foregroundStyle(blocked || failed ? Theme.warn : Theme.good).frame(width: 14)
                .accessibilityLabel(blocked ? "Blocked" : (failed ? "Failed" : "Done")).opacity(blocked || e.exit != nil || e.event != "access" ? 1 : 0)
            VStack(alignment: .leading, spacing: 2) {
                if let c = e.command, !c.isEmpty {
                    Text(c).font(.system(size: 12, design: .monospaced)).foregroundStyle(Theme.ink).lineLimit(3).textSelection(.enabled)
                } else if let t = e.tokens, !t.isEmpty {
                    Text(t.joined(separator: ", ")).font(.system(size: 12.5)).foregroundStyle(Theme.ink).lineLimit(2)
                }
                let d = detail(blocked)
                if !d.isEmpty { Text(d).font(.system(size: 12)).foregroundStyle(blocked ? Theme.warn : Theme.soft).lineLimit(3) }
            }
            .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            Text([failed ? e.exit : nil, (e.took ?? e.duration_ms).flatMap { $0 > 0 ? Fmt.took($0) : nil }, e.time.formatted(date: .omitted, time: .shortened)].compactMap { $0 }.joined(separator: "  "))
                .font(.system(size: 12)).monospacedDigit().foregroundStyle(Theme.soft).fixedSize().help(e.time.formatted(date: .abbreviated, time: .standard) + (e.parent.map { ", started by \($0)" } ?? ""))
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

/// A task found by searching on the Keys page.
struct TaskPage: View {
    let task: ActivityTask
    var body: some View {
        Scroll {
            VStack(alignment: .leading, spacing: 18) {
                PageHeader(title: task.title, text: [task.summary, Fmt.ago(task.last)].filter { !$0.isEmpty }.joined(separator: ", ")) { ActorMark(actor: task.mark, size: 46) } action: {
                    Button("Show in Activity") { Nav.shared.open(.task(task.id)) }.buttonStyle(MainButton(strong: false))
                }
                TaskEntries(task: task)
            }
            .padding(.horizontal, 24).padding(.vertical, 20).frame(maxWidth: 760, alignment: .leading)
        }
    }
}
