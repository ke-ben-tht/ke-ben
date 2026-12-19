import SwiftUI
import UIKit

@MainActor
final class KeBenAppDelegate: NSObject, UIApplicationDelegate {
    func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
        SharedStore.clearKeychainOnFreshInstallIfNeeded(
            isProtectedDataAvailable: application.isProtectedDataAvailable
        )
        EvidenceVaultStore.purgeOrphanedTemporaryArtifactsOnLaunchIfNeeded(
            isProtectedDataAvailable: application.isProtectedDataAvailable
        )
        MessageNotificationCenter.shared.configureOnLaunch()
        return true
    }
}

@main
struct KeBenApp: App {
    @UIApplicationDelegateAdaptor(KeBenAppDelegate.self) private var appDelegate

    init() {
        AppTheme.configureTypography()
    }

    var body: some Scene {
        WindowGroup {
            ContentView()
        }
    }
}
