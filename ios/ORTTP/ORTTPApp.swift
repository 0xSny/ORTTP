import SwiftUI

@main
struct ORTTPApp: App {
    @StateObject private var client = RelayClient()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            ContentView()
                .environmentObject(client)
                .onChange(of: scenePhase) { phase in
                    if phase == .active {
                        client.handleBecameActive()
                    }
                }
        }
    }
}
