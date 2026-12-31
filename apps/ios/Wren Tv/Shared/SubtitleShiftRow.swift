import SwiftUI

/// Moves the subtitles that are on earlier or later. The server times them by
/// itself; this is for when they're still a little off. For the player's menu
/// on iPhone, iPad and Mac.
struct SubtitleShiftRow: View {
    let shift: Double
    let move: (Double) -> Void

    var body: some View {
        VStack(spacing: 8) {
            Text(SubtitleShift.name(shift)).font(.subheadline.weight(.semibold).monospacedDigit())
            HStack(spacing: 6) {
                ForEach([-1, -0.1, 0.1, 1], id: \.self) { d in
                    Button(d < 0 ? "−\((-d).formatted()) s" : "+\(d.formatted()) s") { move(d) }
                        .buttonStyle(.softCapsule).monospacedDigit()
                        .accessibilityLabel("\(abs(d).formatted()) seconds \(d < 0 ? "earlier" : "later")")
                }
            }
            .fixedSize()
        }
        .frame(maxWidth: .infinity).padding(.vertical, 8)
        if shift != 0 { MenuRow("Reset", symbol: "arrow.counterclockwise", keepsOpen: true) { move(-shift) } }
    }
}
