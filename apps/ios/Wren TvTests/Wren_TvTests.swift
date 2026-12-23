//
//  Wren_TvTests.swift
//  Wren TvTests
//
//  Created by Logan Turner on 10/16/26.
//

import Foundation
import Testing
@testable import Wren_Tv

struct Wren_TvTests {

    @Test func example() async throws {
        // Write your test here and use APIs like `#expect(...)` to check expected conditions.
        // Swift Testing Documentation
        // https://developer.apple.com/documentation/testing
    }

}

struct PlaybackRuleTests {
    private let t0 = Date(timeIntervalSince1970: 1_000_000)

    @Test func recoveryIsLimited() {
        var limit = RecoveryLimit()
        func allow(_ seconds: Double) -> Bool { limit.allow(t0 + seconds) }
        let first = allow(0), tooSoon = allow(4)
        #expect(first && !tooSoon)
        let next = (1...5).map { allow(Double($0) * 5) }
        #expect(next == Array(repeating: true, count: 5))
        let seventh = allow(60), later = allow(600)
        #expect(!seventh && later)
    }

    @Test func onlyMidPlayRebuffersAreStalls() {
        var s = PlaybackStats(pressed: t0)
        s.waiting(t0 + 1)
        s.playing(t0 + 2)
        #expect(s.firstFrameMs == 2000)
        #expect(s.stalls == 0)
        s.sought(t0 + 10)
        s.waiting(t0 + 12)
        #expect(s.stalls == 0)
        s.waiting(t0 + 20)
        s.playing(t0 + 23)
        #expect(s.stalls == 1)
        #expect(s.stallMs == 3000)
    }
}
