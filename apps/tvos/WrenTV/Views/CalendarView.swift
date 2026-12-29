import SwiftUI

/// What's coming out: a month, a week or an agenda of episodes and movies.
struct CalendarView: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    @Environment(Menus.self) private var menus
    @AppStorage("calendarView") private var view = "month"
    @State private var types = "all"
    @State private var mine = false
    /// The day the page is on: its month, its week, or where the agenda starts.
    @State private var at = CalendarEntry.today
    @State private var calendar: CalendarResponse?
    @State private var error: String?

    private var span: [String] {
        switch view {
        case "month": CalendarEntry.month(of: at)
        case "week": CalendarEntry.week(of: at)
        default: (0..<35).map { CalendarEntry.adding($0, to: at) }
        }
    }

    var body: some View {
        let span = span, from = span.first ?? at, to = span.last ?? at
        // While the next stretch loads, the last one isn't shown as if it were it.
        let ready = calendar?.from == from && calendar?.to == to
        let entries = ready ? (calendar?.all ?? []).filter { !mine || $0.isMine } : []
        let days = Dictionary(grouping: entries, by: \.date)
        let today = CalendarEntry.today
        ZStack(alignment: .top) {
            Backdrop(entry: HeroEntry(id: "calendar", title: "", backdrop: (entries.first { $0.date >= today && $0.wide != nil } ?? entries.first { $0.wide != nil })?.wide, meta: ""), floor: 0.5)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    header(from, to)
                    if ready {
                        switch view {
                        case "month": month(span, days)
                        case "week": week(span, days)
                        default: agenda(span, days)
                        }
                    } else if let error {
                        EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark")
                    } else {
                        Loading()
                    }
                }
                .padding(.horizontal, TV.gutter).padding(.top, TopMenu.height).padding(.bottom, 100)
            }
            .scrollIndicators(.hidden)
            .reportsScroll()
        }
        .ignoresSafeArea()
        .task(id: "\(from)|\(to)|\(types)|\(state.refreshTick)") {
            do {
                let c = try await state.api?.calendar(from: from, to: to, types: types)
                guard !Task.isCancelled else { return }
                calendar = c
                error = nil
            } catch is CancellationError {
            } catch {
                if calendar?.from != from { self.error = error.localizedDescription }
            }
        }
    }

    private func step(_ n: Int) {
        switch view {
        case "month": at = CalendarEntry.addingMonths(n, to: at)
        case "week": at = CalendarEntry.adding(7 * n, to: at)
        default: at = CalendarEntry.adding(14 * n, to: at)
        }
    }

    private func open(_ e: CalendarEntry) {
        if let id = e.itemId ?? e.show?.id { router.push(ItemRoute(id: id, title: e.name)) }
        else if state.canStream, let id = e.tmdbId, id > 0 { router.push(StreamTitleRoute(tmdbId: id, mediaType: e.isMovie ? "movie" : "show", title: e.name)) }
    }

    @ViewBuilder private func header(_ from: String, _ to: String) -> some View {
        Text("Calendar").font(.heading(size: 68))
        HStack(spacing: 18) {
            ForEach([("month", "Month"), ("week", "Week"), ("agenda", "Agenda")], id: \.0) { v, name in Chip(name, on: view == v) { view = v } }
            Rectangle().fill(.white.opacity(0.12)).frame(width: 2, height: 48).padding(.horizontal, 8)
            Chip("Everything", on: !mine) { mine = false }
            Chip("My shows", on: mine) { mine = true }
            PickChip(options: CalendarEntry.kinds, selection: $types, symbol: "line.3.horizontal.decrease", on: types != "all")
        }
        .padding(.top, 24)
        .focusSection()
        HStack(spacing: 16) {
            Text(view == "month" ? say(at, .dateTime.month(.wide).year()) : "\(say(from, .dateTime.month(.abbreviated).day())) – \(say(to, .dateTime.month(.abbreviated).day()))")
                .font(.heading(size: 40))
            Spacer()
            if at != CalendarEntry.today { Chip("Today") { at = CalendarEntry.today } }
            RoundButton(symbol: "chevron.left", name: "Earlier", size: 72, above: true) { step(-1) }
            RoundButton(symbol: "chevron.right", name: "Later", size: 72, above: true) { step(1) }
        }
        .frame(height: 80).padding(.top, 28).padding(.bottom, 20)
        .focusSection()
    }

    // MARK: Month

    @ViewBuilder private func month(_ span: [String], _ days: [String: [CalendarEntry]]) -> some View {
        HStack(spacing: 12) {
            ForEach(span.prefix(7), id: \.self) { d in
                Text(say(d, .dateTime.weekday(.abbreviated))).font(.ui(26)).foregroundStyle(Color.wrenMuted).padding(.leading, 8).frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(.bottom, 12)
        ForEach(Array(stride(from: 0, to: span.count, by: 7)), id: \.self) { w in
            HStack(spacing: 12) {
                ForEach(span[w..<min(w + 7, span.count)], id: \.self) { d in
                    DayCell(day: d, inMonth: d.prefix(7) == at.prefix(7), entries: days[d] ?? []) {
                        let list = days[d] ?? []
                        if list.count == 1 { open(list[0]) } else if !list.isEmpty { more(d, list) }
                    }
                }
            }
            .padding(.bottom, 12)
            .focusSection()
        }
    }

    private func more(_ day: String, _ list: [CalendarEntry]) {
        menus.panel(width: 1100) {
            Text(CalendarEntry.dayName(day)).font(.heading(size: 44)).padding(.bottom, 24)
            ForEach(list) { e in
                EntryRow(entry: e, first: e.id == list.first?.id) { menus.close(); open(e) }.padding(.bottom, 12)
            }
        }
    }

    // MARK: Week

    private func week(_ span: [String], _ days: [String: [CalendarEntry]]) -> some View {
        HStack(alignment: .top, spacing: 16) {
            ForEach(span, id: \.self) { d in
                let list = days[d] ?? []
                VStack(alignment: .leading, spacing: 16) {
                    // A day with nothing out still takes the remote, so moving along the week doesn't jump.
                    if list.isEmpty {
                        Press(grow: 1, name: "\(CalendarEntry.dayName(d)), nothing out", action: {}) { on in
                            VStack(alignment: .leading, spacing: 0) {
                                dayHead(d)
                                Text("Nothing out").font(.ui(26)).foregroundStyle(on ? Color.wrenCream : .wrenFaint).padding(.top, 16)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    } else {
                        dayHead(d)
                    }
                    ForEach(list) { e in WeekCard(entry: e) { open(e) } }
                }
                .frame(maxWidth: .infinity, alignment: .topLeading)
                .focusSection()
            }
        }
    }

    private func dayHead(_ d: String) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(say(d, .dateTime.weekday(.abbreviated))).font(.ui(26)).foregroundStyle(Color.wrenMuted)
            Text(say(d, .dateTime.day())).font(.heading(size: 44)).foregroundStyle(d == CalendarEntry.today ? Color.wrenEmberText : .wrenCream)
        }
    }

    // MARK: Agenda

    @ViewBuilder private func agenda(_ span: [String], _ days: [String: [CalendarEntry]]) -> some View {
        let shown = span.filter { days[$0] != nil }
        if shown.isEmpty { EmptyState(title: "Nothing coming up here", message: "Try a later date, or show more kinds of release.", symbol: "calendar") }
        ForEach(shown, id: \.self) { d in
            Text(CalendarEntry.dayName(d)).font(.heading(size: 38)).foregroundStyle(d == CalendarEntry.today ? Color.wrenEmberText : .wrenCream).padding(.top, 28).padding(.bottom, 16)
            ForEach(days[d] ?? []) { e in EntryRow(entry: e) { open(e) }.frame(width: 1520).padding(.bottom, 16) }
        }
    }
}

private func say(_ day: String, _ f: Date.FormatStyle) -> String { CalendarEntry.parser.date(from: day)?.formatted(f) ?? day }

private struct StateDot: View {
    let entry: CalendarEntry
    var size: CGFloat = 12
    var body: some View { Circle().fill(color).frame(width: size, height: size) }
    private var color: Color {
        switch entry.standing {
        case .available: .wrenGood
        case .today: .wrenEmber
        case .upcoming: .wrenInfo
        case .unavailable: .wrenWarn
        }
    }
}

/// A day of the month. OK opens what's out, or a list when it's more than one.
private struct DayCell: View {
    @Environment(AppState.self) private var state
    let day: String
    let inMonth: Bool
    let entries: [CalendarEntry]
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 20, style: .continuous)
        let today = day == CalendarEntry.today
        let shown = entries.count > 3 ? 2 : entries.count
        Press(grow: 1.04, name: "\(CalendarEntry.dayName(day)), \(entries.count) release\(entries.count == 1 ? "" : "s")", action: action) { on in
            ZStack(alignment: .topLeading) {
                Color.wrenCream.opacity(0.04)
                if let art = entries.first(where: { $0.art != nil })?.art {
                    RemoteImage(url: state.api?.imageURL(art, size: "w500"), quiet: true).opacity(0.55)
                    LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.25), location: 0), .init(color: .wrenBackground.opacity(0.95), location: 0.75)], startPoint: .top, endPoint: .bottom)
                }
                Text(day.hasSuffix("-01") ? say(day, .dateTime.month(.abbreviated).day()) : say(day, .dateTime.day()))
                    .font(.ui(30, .semibold)).foregroundStyle(today ? Color.wrenEmberText : .wrenCream).padding(.horizontal, 18).padding(.vertical, 12)
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(entries.prefix(shown)) { e in
                        HStack(spacing: 10) {
                            StateDot(entry: e)
                            Text(e.name).font(.ui(24)).lineLimit(1)
                        }
                        .opacity(e.watched ? 0.55 : 1)
                    }
                    if entries.count > shown { Text("+\(entries.count - shown) more").font(.ui(23)).foregroundStyle(Color.wrenMuted).padding(.leading, 22) }
                }
                .foregroundStyle(Color.wrenCream)
                .padding(.horizontal, 18).padding(.vertical, 14)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomLeading)
            }
            .frame(height: 192).frame(maxWidth: .infinity)
            .clipShape(shape)
            .overlay(shape.strokeBorder(on ? Color.wrenCream : today ? .wrenEmber : .clear, lineWidth: on ? 6 : 3))
        }
        .opacity(inMonth ? 1 : 0.45)
    }
}

private struct WeekCard: View {
    @Environment(AppState.self) private var state
    let entry: CalendarEntry
    let action: () -> Void

    var body: some View {
        let e = entry, shape = RoundedRectangle(cornerRadius: 20, style: .continuous)
        Press(grow: 1.04, name: "\(e.name), \(e.detail), \(e.stateLabel)", action: action) { on in
            VStack(alignment: .leading, spacing: 4) {
                RemoteImage(url: state.api?.imageURL(e.art, size: "w500")).aspectRatio(16 / 9, contentMode: .fit).clipShape(RoundedRectangle(cornerRadius: 14))
                Text(e.name).font(.ui(26, .semibold)).lineLimit(2).padding(.top, 6)
                Text(e.detail).font(.ui(24)).foregroundStyle(Color.wrenMuted).lineLimit(1)
                HStack(spacing: 10) {
                    StateDot(entry: e)
                    Text(e.stateLabel).font(.ui(24)).foregroundStyle(Color.wrenMuted).lineLimit(1)
                }
            }
            .foregroundStyle(Color.wrenCream).multilineTextAlignment(.leading)
            .padding(12).frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.wrenRaised, in: shape)
            .overlay(shape.strokeBorder(Color.wrenCream, lineWidth: 5).opacity(on ? 1 : 0))
        }
        .opacity(e.watched ? 0.55 : 1)
    }
}

private struct EntryRow: View {
    @Environment(AppState.self) private var state
    let entry: CalendarEntry
    var first = false
    let action: () -> Void

    var body: some View {
        let e = entry
        Press(grow: 1.01, first: first, action: action) { on in
            let quiet = on ? Color.wrenInk.opacity(0.7) : .wrenMuted
            HStack(spacing: 28) {
                RemoteImage(url: state.api?.imageURL(e.art, size: "w500")).frame(width: 248, height: 140).clipShape(RoundedRectangle(cornerRadius: 14))
                VStack(alignment: .leading, spacing: 4) {
                    Text(e.name).font(.ui(32, .semibold)).foregroundStyle(on ? Color.wrenInk : .wrenCream).lineLimit(1)
                    Text(e.detail).font(.ui(28)).foregroundStyle(quiet).lineLimit(1)
                    HStack(spacing: 14) {
                        StateDot(entry: e, size: 16)
                        Text(e.stateLabel).font(.ui(28)).foregroundStyle(quiet).lineLimit(1)
                        if !on { ForEach(e.badgeLabels, id: \.self) { Badge(text: $0) } }
                    }
                }
                Spacer(minLength: 0)
            }
            .padding(16)
            .background(on ? Color.wrenCream : .wrenRaised, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        }
        .opacity(e.watched ? 0.55 : 1)
    }
}
