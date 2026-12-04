import SwiftUI

struct ToastView: View {
    let message: String

    var body: some View {
        Text(message)
            .font(.subheadline.weight(.semibold))
            .foregroundColor(.white)
            .padding(.horizontal, 16)
            .padding(.vertical, 9)
            .background(Color.black.opacity(0.84))
            .clipShape(Capsule())
            .shadow(color: .black.opacity(0.18), radius: 8, y: 4)
            .padding(.top, 8)
    }
}
