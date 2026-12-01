import UIKit
import FirebaseCore
import Measure

@main
class AppDelegate: UIResponder, UIApplicationDelegate {
    func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
    ) -> Bool {
        let credentials = CredentialOverrides.effectiveCredentials()
        let clientInfo = ClientInfo(apiKey: credentials.apiKey, apiUrl: credentials.apiUrl)
        let config = BaseMeasureConfig(
            enableLogging: true,
            enableFullCollectionMode: true,
            enableDiagnosticMode: true,
            enableDiagnosticModeGesture: false,
            logAutocollectEnabled: false,
            logMinSeverity: .warning
        )
        Measure.initialize(with: clientInfo, config: config)

        FirebaseApp.configure()

        let measureGreen = UIColor(red: 0x2E/255.0, green: 0x7D/255.0, blue: 0x32/255.0, alpha: 1.0)
        UINavigationBar.appearance().tintColor = measureGreen
        return true
    }
}
