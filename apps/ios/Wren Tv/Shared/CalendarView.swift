import SwiftUI

/// What's coming out, on iPhone, iPad and Mac: a month, a week or an agenda
/// of episodes and movies, with the next two weeks beside it where there's
/// room. A phone has the agenda, and a month with a dot for each release
/// over the picked day's list.
struct CalendarView: View {
    @Environment(AppState.self) private var state
    #if os(iOS)
    @Environment(\.horizontalSizeClass) private var sizeClass
    private var compact: Bool { sizeClass == .compact }
    private var gutter: CGFloat { compact ? 16 : 28 }
    #else
    private let compact = false
    private let gutter = pageGutter
    #endif
    @AppStorage("calendarView") private var saved = ""
    @State private var types = "all"
    @State private var mine = false
    /// The day the page is on: its month, its week, or where the agenda starts.
    @State private var at = CalendarEntry.today
    @State private var calendar: CalendarResponse?
    @State private var soon: [CalendarEntry] = []
    @State private var error: String?

    private var view: String {
        let v = saved.isEmpty ? (compact ? "agenda" : "month") : saved
        return compact && v == "week" ? "agenda" : v
    }

    private var span: [String] {
        switch view {
        case "month": CalendarEntry.month(of: at)
        case "week": CalendarEntry.week(of: at)
        default: (0..<35).map { CalendarEntry.adding($0, to: at) }
        }
    }

    var body: some View {
        let span = span
        // While the next stretch loads, the last one isn't shown as if it were it.
        let ready = calendar?.from == span[0]
        let days = Dictionary(grouping: ready ? kept(calendar?.all ?? []) : [], by: \.date)
        HStack(alignment: .top, spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    #if os(macOS)
                    Text("Calendar").font(.heading(size: 34)).foregroundStyle(Color.wrenText).padding(.horizontal, gutter).underMenu()
                    #endif
                    choices
                    range(span)
                    if ready {
                        Group {
                            switch view {
                            case "month": MonthGrid(span: span, at: $at, days: days, compact: compact)
                            case "week": WeekColumns(span: span, days: days)
                            default: Agenda(span: span, days: days)
                            }
                        }
                        .padding(.horizontal, gutter)
                    } else if let error {
                        ContentUnavailableView("Couldn't load", systemImage: "exclamationmark.triangle", description: Text(error)).padding(.top, 60)
                    } else {
                        ProgressView().frame(maxWidth: .infinity).padding(.top, 80)
                    }
                }
                .padding(.top, 8)
                .padding(.bottom, 32)
            }
            .refreshable { await load(span) }
            #if os(macOS)
            .pageScroll()
            #endif
            if !compact {
                UpNext(entries: Array(kept(soon).filter { !$0.watched }.prefix(14)))
                    #if os(macOS)
                    .frame(width: 320)
                    #else
                    .frame(width: 290)
                    #endif
                    #if os(macOS)
                    .underMenu()
                    #else
                    .padding(.leading, 16)
                    #endif
            }
        }
        #if os(macOS)
        .background { HeaderArt(path: soon.first { $0.art != nil }?.art) }
        #endif
        .navigationTitle("Calendar")
        .task(id: "\(span[0])|\(span.count)|\(types)|\(state.refreshTick)") { await load(span) }
        .task(id: "\(compact)|\(types)|\(state.refreshTick)") {
            guard !compact else { return }
            let today = CalendarEntry.today
            if let c = try? await state.api?.calendar(from: today, to: CalendarEntry.adding(14, to: today), types: types) { soon = c.all }
        }
    }

    private func kept(_ list: [CalendarEntry]) -> [CalendarEntry] { mine ? list.filter(\.isMine) : list }

    private var choices: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(compact ? ["agenda", "month"] : ["month", "week", "agenda"], id: \.self) { v in
                    Chip(v.capitalized, selected: view == v) { saved = v }
                }
                Divider().frame(height: 20).padding(.horizontal, 4)
                Chip("Everything", selected: !mine) { mine = false }
                Chip("My shows", selected: mine) { mine = true }
                ChipMenu(symbol: "line.3.horizontal.decrease", options: CalendarEntry.kinds, selection: $types)
            }
            .padding(.horizontal, gutter)
        }
    }

    private func range(_ span: [String]) -> some View {
        HStack(spacing: 6) {
            Text(view == "month" ? long(at, .dateTime.month(.wide).year()) : "\(long(span[0], .dateTime.month(.abbreviated).day())) – \(long(span[span.count - 1], .dateTime.month(.abbreviated).day()))")
                .font(.headline)
            Spacer()
            if at != CalendarEntry.today { Chip("Today", selected: false) { at = CalendarEntry.today } }
            arrow("chevron.left", "Earlier", -1)
            arrow("chevron.right", "Later", 1)
        }
        .padding(.horizontal, gutter)
    }

    private func arrow(_ symbol: String, _ label: String, _ n: Int) -> some View {
        Button {
            switch view {
            case "month": at = CalendarEntry.addingMonths(n, to: at)
            case "week": at = CalendarEntry.adding(7 * n, to: at)
            default: at = CalendarEntry.adding(14 * n, to: at)
            }
        } label: {
            Image(systemName: symbol).font(.body.weight(.semibold)).frame(width: 36, height: 36).contentShape(Rectangle())
        }
        .buttonStyle(.plain).handPointer()
        .accessibilityLabel(label)
    }

    private func load(_ span: [String]) async {
        do {
            let c = try await state.api?.calendar(from: span[0], to: span[span.count - 1], types: types)
            guard !Task.isCancelled else { return }
            calendar = c
            error = nil
        } catch is CancellationError {
        } catch {
            if calendar?.from != span[0] { self.error = error.localizedDescription }
        }
    }
}

private func long(_ date: String, _ style: Date.FormatStyle) -> String {
    CalendarEntry.parser.date(from: date)?.formatted(style) ?? date
}

extension CalendarEntry {
    var stateColor: Color {
        switch standing {
        case .available: .wrenGood
        case .today: .wrenEmber
        case .upcoming: .wrenInfo
        case .unavailable: .wrenWarn
        }
    }
}

/// Opens what the entry is about: the title itself, its show, or TMDB's page
/// for it when the server streams.
private struct EntryLink<Label: View>: View {
    @Environment(AppState.self) private var state
    let entry: CalendarEntry
    @ViewBuilder var label: Label

    var body: some View {
        Group {
            if let id = entry.itemId ?? entry.show?.id {
                NavigationLink(value: ItemIDRoute(id: id)) { label }
            } else if state.canStream, let tmdb = entry.tmdbId {
                NavigationLink(value: StreamTitleRoute(tmdbId: tmdb, mediaType: entry.isMovie ? "movie" : "show", title: entry.name)) { label }
            } else {
                label
            }
        }
        .buttonStyle(.plain).handPointer()
        .opacity(entry.watched ? 0.55 : 1)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(entry.name), \(entry.detail), \(entry.stateLabel)")
        .accessibilityAddTraits(.isButton)
        #if os(macOS)
        .help("\(entry.name)\n\(entry.detail)\n\(entry.stateLabel)")
        #endif
    }
}

private struct Dot: View {
    let entry: CalendarEntry
    var size: CGFloat = 8
    var body: some View { Circle().fill(entry.stateColor).frame(width: size, height: size) }
}

private struct DayHeader: View {
    let date: String

    var body: some View {
        let name = CalendarEntry.dayName(date)
        let near = ["Today", "Tomorrow", "Yesterday"].contains(name)
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(near ? name : long(date, .dateTime.weekday(.wide))).font(.heading(.title3))
                .foregroundStyle(name == "Today" ? Color.wrenEmber : Color.wrenText)
            Text(long(date, .dateTime.month(.wide).day())).font(.callout).foregroundStyle(Color.wrenMuted)
        }
    }
}

private struct EntryRow: View {
    @Environment(AppState.self) private var state
    let entry: CalendarEntry

    var body: some View {
        EntryLink(entry: entry) {
            HStack(spacing: 12) {
                RemoteImage(url: state.api?.imageURL(entry.art, size: "w300"))
                    .frame(width: 124, height: 70)
                    .clipShape(RoundedRectangle(cornerRadius: 7))
                VStack(alignment: .leading, spacing: 3) {
                    Text(entry.name).font(.body.weight(.semibold)).lineLimit(1)
                    Text(entry.detail).font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
                    HStack(spacing: 6) {
                        Dot(entry: entry)
                        Text(entry.stateLabel).font(.caption).foregroundStyle(Color.wrenMuted)
                        ForEach(entry.badgeLabels, id: \.self) { Badge(text: $0) }
                    }
                }
                Spacer(minLength: 0)
            }
            .padding(8)
            .background(Color.wrenPanel, in: RoundedRectangle(cornerRadius: 10))
            .contentShape(Rectangle())
        }
    }
}

private struct Agenda: View {
    let span: [String]
    let days: [String: [CalendarEntry]]

    var body: some View {
        let shown = span.filter { !(days[$0] ?? []).isEmpty }
        if shown.isEmpty {
            ContentUnavailableView("Nothing coming up here", systemImage: "calendar", description: Text("Try a later date, or show more kinds of release."))
                .padding(.top, 40)
        }
        LazyVStack(alignment: .leading, spacing: 24) {
            ForEach(shown, id: \.self) { d in
                VStack(alignment: .leading, spacing: 8) {
                    DayHeader(date: d)
                    ForEach(days[d] ?? []) { EntryRow(entry: $0) }
                }
            }
        }
        .frame(maxWidth: 900, alignment: .leading)
    }
}

/// Six weeks of days. A phone shows dots; with room, a day shows names.
private struct MonthGrid: View {
    @Environment(AppState.self) private var state
    let span: [String]
    @Binding var at: String
    let days: [String: [CalendarEntry]]
    let compact: Bool
    @State private var more: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 20) {
            Grid(horizontalSpacing: compact ? 4 : 6, verticalSpacing: compact ? 4 : 6) {
                GridRow {
                    ForEach(span.prefix(7), id: \.self) { d in
                        Text(long(d, .dateTime.weekday(.abbreviated))).font(.caption).foregroundStyle(Color.wrenMuted)
                            .frame(maxWidth: .infinity, alignment: compact ? .center : .leading)
                    }
                }
                ForEach(0..<6, id: \.self) { w in
                    GridRow { ForEach(span[(w * 7)..<(w * 7 + 7)], id: \.self) { cell($0) } }
                }
            }
            if compact {
                VStack(alignment: .leading, spacing: 8) {
                    DayHeader(date: at)
                    let list = days[at] ?? []
                    ForEach(list) { EntryRow(entry: $0) }
                    if list.isEmpty { Text("Nothing out").foregroundStyle(Color.wrenMuted) }
                }
            }
        }
    }

    @ViewBuilder private func cell(_ d: String) -> some View {
        let list = days[d] ?? []
        let today = d == CalendarEntry.today, inMonth = d.prefix(7) == at.prefix(7)
        // The first of a month names it, where there's room.
        let number = ViewThatFits(in: .horizontal) {
            if d.hasSuffix("-01") && !compact { Text(long(d, .dateTime.month(.abbreviated).day())).lineLimit(1) }
            Text(String(Int(d.suffix(2)) ?? 0)).lineLimit(1)
        }
            .font(.callout.weight(.semibold)).foregroundStyle(today ? Color.wrenEmber : Color.wrenText)
        let box = RoundedRectangle(cornerRadius: 10)
        Group {
            if compact {
                Button { at = d } label: {
                    VStack(spacing: 4) {
                        number
                        HStack(spacing: 3) { ForEach(list.prefix(4)) { Dot(entry: $0, size: 5) } }.frame(height: 5)
                    }
                    .frame(maxWidth: .infinity, minHeight: 48)
                    .background(d == at ? Color.wrenEmber.opacity(0.28) : Color.wrenPanel, in: box)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain).handPointer()
                .accessibilityLabel("\(CalendarEntry.dayName(d)), \(list.count) release\(list.count == 1 ? "" : "s")")
            } else {
                #if os(macOS)
                wide(d, list, number: AnyView(number))
                    .popover(isPresented: Binding(get: { more == d }, set: { if !$0 { more = nil } })) { everything(d, list) }
                #else
                VStack(alignment: .leading, spacing: 3) {
                    number
                    let show = list.count > 3 ? 2 : list.count
                    ForEach(list.prefix(show)) { e in
                        EntryLink(entry: e) {
                            HStack(spacing: 5) {
                                Dot(entry: e, size: 6)
                                Text(e.name).font(.caption).lineLimit(1)
                                Spacer(minLength: 0)
                            }
                            .padding(.horizontal, 6).padding(.vertical, 3)
                            .background(Color.wrenRaised, in: RoundedRectangle(cornerRadius: 6))
                            .contentShape(Rectangle())
                        }
                    }
                    if list.count > show {
                        Button("+\(list.count - show) more") { more = d }
                            .font(.caption).foregroundStyle(Color.wrenMuted).buttonStyle(.plain).handPointer().padding(.leading, 6)
                            .popover(isPresented: Binding(get: { more == d }, set: { if !$0 { more = nil } })) {
                                ScrollView {
                                    VStack(alignment: .leading, spacing: 8) {
                                        DayHeader(date: d)
                                        ForEach(list) { EntryRow(entry: $0) }
                                    }
                                    .padding(16)
                                }
                                .frame(width: 400, height: 420)
                            }
                    }
                    Spacer(minLength: 0)
                }
                .padding(6)
                .frame(maxWidth: .infinity, minHeight: 104, alignment: .topLeading)
                .background(Color.wrenPanel, in: box)
                #endif
            }
        }
        .overlay(box.strokeBorder(today ? Color.wrenEmber : .clear))
        .opacity(inMonth ? 1 : 0.45)
    }

    #if os(macOS)
    /// A day on the Mac: the first release's art, with everything out over it.
    private func wide(_ d: String, _ list: [CalendarEntry], number: AnyView) -> some View {
        let show = list.count > 3 ? 2 : list.count
        return VStack(alignment: .leading, spacing: 3) {
            number.shadow(color: .black, radius: 3)
            Spacer(minLength: 24)
            ForEach(list.prefix(show)) { e in
                EntryLink(entry: e) {
                    HStack(spacing: 6) {
                        Dot(entry: e, size: 7)
                        Text(e.name).font(.system(size: 12)).lineLimit(1)
                        Spacer(minLength: 0)
                    }
                    .contentShape(Rectangle())
                }
            }
            if list.count > show {
                Button("+\(list.count - show) more") { more = d }
                    .font(.system(size: 11)).foregroundStyle(Color.wrenMuted).buttonStyle(.plain).handPointer().padding(.leading, 13)
            }
        }
        .padding(8)
        .frame(maxWidth: .infinity, minHeight: 112, alignment: .topLeading)
        .background {
            Color.wrenCream.opacity(0.04).overlay {
                if let art = list.first(where: { $0.art != nil })?.art {
                    RemoteImage(url: state.api?.imageURL(art, size: "w300")).opacity(0.55)
                    LinearGradient(colors: [.wrenBackground.opacity(0.25), .wrenBackground.opacity(0.95)], startPoint: .top, endPoint: UnitPoint(x: 0.5, y: 0.75))
                }
            }
        }
        .clipShape(RoundedRectangle(cornerRadius: 10))
    }

    private func everything(_ d: String, _ list: [CalendarEntry]) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 8) {
                DayHeader(date: d)
                ForEach(list) { EntryRow(entry: $0) }
            }
            .padding(16)
        }
        .frame(width: 400, height: 420)
    }
    #endif
}

/// A column a day.
private struct WeekColumns: View {
    @Environment(AppState.self) private var state
    let span: [String]
    let days: [String: [CalendarEntry]]

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            ForEach(span, id: \.self) { d in
                let list = days[d] ?? []
                VStack(alignment: .leading, spacing: 10) {
                    VStack(alignment: .leading, spacing: 0) {
                        Text(long(d, .dateTime.weekday(.abbreviated))).font(.caption).foregroundStyle(Color.wrenMuted)
                        Text(String(Int(d.suffix(2)) ?? 0)).font(.heading(.title2)).foregroundStyle(d == CalendarEntry.today ? Color.wrenEmber : Color.wrenText)
                    }
                    ForEach(list) { e in
                        EntryLink(entry: e) {
                            VStack(alignment: .leading, spacing: 4) {
                                Color.clear.aspectRatio(16 / 9, contentMode: .fit)
                                    .overlay { RemoteImage(url: state.api?.imageURL(e.art, size: "w300")) }
                                    .clipShape(RoundedRectangle(cornerRadius: 7))
                                Text(e.name).font(.caption.weight(.semibold)).lineLimit(2)
                                Text(e.detail).font(.caption2).foregroundStyle(Color.wrenMuted).lineLimit(1)
                                HStack(spacing: 5) {
                                    Dot(entry: e, size: 6)
                                    Text(e.stateLabel).font(.caption2).foregroundStyle(Color.wrenMuted).lineLimit(1)
                                }
                            }
                            .padding(6)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(Color.wrenPanel, in: RoundedRectangle(cornerRadius: 10))
                            .contentShape(Rectangle())
                        }
                    }
                    if list.isEmpty { Text("Nothing out").font(.caption).foregroundStyle(Color.wrenFaint) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }
}

/// The next two weeks, down the side.
private struct UpNext: View {
    @Environment(AppState.self) private var state
    let entries: [CalendarEntry]

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 8) {
                Text("Up next").font(.heading(.title3))
                ForEach(entries) { e in
                    let name = CalendarEntry.dayName(e.date)
                    EntryLink(entry: e) {
                        HStack(spacing: 10) {
                            RemoteImage(url: state.api?.imageURL(e.poster ?? e.show?.posterPath, size: "w154"))
                                .frame(width: 44, height: 66)
                                .clipShape(RoundedRectangle(cornerRadius: 6))
                            VStack(alignment: .leading, spacing: 2) {
                                Text(name == "Today" || name == "Tomorrow" ? name : long(e.date, .dateTime.weekday(.abbreviated).month(.abbreviated).day()))
                                    .font(.caption.weight(.semibold)).foregroundStyle(name == "Today" ? Color.wrenEmber : Color.wrenMuted)
                                Text(e.name).font(.body.weight(.semibold)).lineLimit(1)
                                Text(e.detail).font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
                            }
                            Spacer(minLength: 0)
                        }
                        .padding(8)
                        .background(Color.wrenPanel, in: RoundedRectangle(cornerRadius: 10))
                        .contentShape(Rectangle())
                    }
                }
                if entries.isEmpty { Text("Nothing in the next two weeks.").font(.callout).foregroundStyle(Color.wrenMuted) }
            }
            #if os(macOS)
            .padding(.trailing, pageGutter).padding(.bottom, 32)
            #else
            .padding(.trailing, 28).padding(.top, 14).padding(.bottom, 32)
            #endif
        }
    }
}
