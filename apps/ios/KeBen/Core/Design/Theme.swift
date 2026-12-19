import Observation
import SwiftUI
import UIKit

enum AppAppearance: String, CaseIterable {
    case system
    case light
    case dark

    var title: LocalizedStringKey {
        switch self {
        case .system: "Theo hệ thống"
        case .light: "Sáng"
        case .dark: "Tối"
        }
    }

    var shortTitle: String {
        switch self {
        case .system: "Hệ thống"
        case .light: "Sáng"
        case .dark: "Tối"
        }
    }

    var symbolName: String {
        switch self {
        case .system: "circle.lefthalf.filled"
        case .light: "sun.max.fill"
        case .dark: "moon.fill"
        }
    }

    var accessibilityName: String {
        switch self {
        case .system: "Theo hệ thống"
        case .light: "Sáng"
        case .dark: "Tối"
        }
    }

    var colorScheme: ColorScheme? {
        switch self {
        case .system: nil
        case .light: .light
        case .dark: .dark
        }
    }

    var userInterfaceStyle: UIUserInterfaceStyle {
        switch self {
        case .system: .unspecified
        case .light: .light
        case .dark: .dark
        }
    }
}

@MainActor
@Observable
private final class TypographyState {
    static let shared = TypographyState()

    var isBoldTextEnabled = UIAccessibility.isBoldTextEnabled
}

@MainActor
@Observable
final class SystemPerformanceMonitor {
    static let shared = SystemPerformanceMonitor()

    private(set) var isLowPowerModeEnabled = ProcessInfo.processInfo.isLowPowerModeEnabled
    private(set) var thermalState = ProcessInfo.processInfo.thermalState

    @ObservationIgnored nonisolated(unsafe) private var observerTokens: [NSObjectProtocol] = []

    var isConstrained: Bool {
        isLowPowerModeEnabled || thermalState == .serious || thermalState == .critical
    }

    private init() {
        let center = NotificationCenter.default
        let powerToken = center.addObserver(
            forName: .NSProcessInfoPowerStateDidChange,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.isLowPowerModeEnabled = ProcessInfo.processInfo.isLowPowerModeEnabled
            }
        }
        let thermalToken = center.addObserver(
            forName: ProcessInfo.thermalStateDidChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.thermalState = ProcessInfo.processInfo.thermalState
            }
        }
        observerTokens = [powerToken, thermalToken]
    }

    deinit {
        for token in observerTokens {
            NotificationCenter.default.removeObserver(token)
        }
    }
}

nonisolated enum AppLayout {
    static let pageHorizontal: CGFloat = 20
    static let compactHorizontal: CGFloat = 16
    static let pageTop: CGFloat = 12
    static let pageBottom: CGFloat = 32
    static let cardPadding: CGFloat = 18
    static let compactCardPadding: CGFloat = 16
    static let cardCornerRadius: CGFloat = 18
    static let innerCornerRadius: CGFloat = 14
    static let sectionSpacing: CGFloat = 24
    static let itemSpacing: CGFloat = 14
    static let compactSpacing: CGFloat = 10
    static let minTouchTarget: CGFloat = 44
    static let primaryButtonMinHeight: CGFloat = 52
    static let secondaryButtonMinHeight: CGFloat = 46
    static let inputMinHeight: CGFloat = 48
    static let readingMaxWidth: CGFloat = 620
    static let sheetFormMaxWidth: CGFloat = 520
}

enum AppTheme {
    static let fontFamily = "Google Sans"
    @MainActor private static var typographyObserverTokens: [NSObjectProtocol] = []
    @MainActor private static var lastConfiguredBoldText: Bool?
    @MainActor private static var lastConfiguredContentSizeCategory: UIContentSizeCategory?

    private static func postScriptName(for weight: Font.Weight) -> String {
        switch weight {
        case .bold, .heavy, .black:
            return "GoogleSans-Bold"
        case .semibold:
            return "GoogleSans-SemiBold"
        case .medium:
            return "GoogleSans-Medium"
        default:
            return "GoogleSans-Regular"
        }
    }

    static func resolvedWeight(
        _ weight: Font.Weight,
        legibilityWeight: LegibilityWeight?
    ) -> Font.Weight {
        guard legibilityWeight == .bold else { return weight }
        switch weight {
        case .ultraLight, .thin, .light, .regular:
            return .medium
        case .medium:
            return .semibold
        default:
            return .bold
        }
    }

    private static func resolvedUIWeight(
        _ weight: UIFont.Weight,
        boldTextEnabled: Bool
    ) -> UIFont.Weight {
        guard boldTextEnabled else { return weight }
        if weight.rawValue >= UIFont.Weight.semibold.rawValue {
            return .bold
        }
        if weight.rawValue >= UIFont.Weight.medium.rawValue {
            return .semibold
        }
        return .medium
    }

    @MainActor
    static func font(
        _ style: Font.TextStyle,
        weight: Font.Weight = .regular,
        legibilityWeight: LegibilityWeight? = nil
    ) -> Font {
        let baseSize: CGFloat = switch style {
        case .largeTitle: 34
        case .title: 28
        case .title2: 22
        case .title3: 20
        case .headline: 17
        case .subheadline: 15
        case .callout: 16
        case .footnote: 13
        case .caption: 12
        case .caption2: 11
        default: 17
        }
        let resolvedLegibility = legibilityWeight ?? (TypographyState.shared.isBoldTextEnabled ? .bold : .regular)
        let effectiveWeight = resolvedWeight(weight, legibilityWeight: resolvedLegibility)
        return Font.custom(postScriptName(for: effectiveWeight), size: baseSize, relativeTo: style)
    }

    @MainActor
    static func font(
        size: CGFloat,
        weight: Font.Weight = .regular,
        relativeTo style: Font.TextStyle = .body,
        legibilityWeight: LegibilityWeight? = nil
    ) -> Font {
        let resolvedLegibility = legibilityWeight ?? (TypographyState.shared.isBoldTextEnabled ? .bold : .regular)
        let effectiveWeight = resolvedWeight(weight, legibilityWeight: resolvedLegibility)
        return Font.custom(postScriptName(for: effectiveWeight), size: size, relativeTo: style)
    }

    static func fixedUIFont(size: CGFloat, weight: UIFont.Weight = .regular) -> UIFont {
        let postScriptName: String = if weight.rawValue >= UIFont.Weight.bold.rawValue {
            "GoogleSans-Bold"
        } else if weight.rawValue >= UIFont.Weight.semibold.rawValue {
            "GoogleSans-SemiBold"
        } else if weight.rawValue >= UIFont.Weight.medium.rawValue {
            "GoogleSans-Medium"
        } else {
            "GoogleSans-Regular"
        }
        return UIFont(name: postScriptName, size: size) ?? UIFont.systemFont(ofSize: size, weight: weight)
    }

    @MainActor
    static func uiFont(
        _ style: UIFont.TextStyle,
        weight: UIFont.Weight = .regular,
        maximumPointSize: CGFloat? = nil,
        boldTextEnabled: Bool? = nil
    ) -> UIFont {
        let baseSize: CGFloat = switch style {
        case .largeTitle: 34
        case .title1: 28
        case .title2: 22
        case .title3: 20
        case .headline: 17
        case .subheadline: 15
        case .callout: 16
        case .footnote: 13
        case .caption1: 12
        case .caption2: 11
        default: 17
        }
        let resolvedBold = boldTextEnabled ?? UIAccessibility.isBoldTextEnabled
        let effectiveWeight = resolvedUIWeight(weight, boldTextEnabled: resolvedBold)
        let base = fixedUIFont(size: baseSize, weight: effectiveWeight)
        let metrics = UIFontMetrics(forTextStyle: style)
        if let maximumPointSize {
            return metrics.scaledFont(for: base, maximumPointSize: maximumPointSize)
        }
        return metrics.scaledFont(for: base)
    }

    @MainActor
    static func configureTypography(legibilityWeight: LegibilityWeight? = nil) {
        let boldTextEnabled = legibilityWeight.map { $0 == .bold } ?? UIAccessibility.isBoldTextEnabled
        let contentSizeCategory = UIApplication.shared.preferredContentSizeCategory
        if TypographyState.shared.isBoldTextEnabled != boldTextEnabled {
            TypographyState.shared.isBoldTextEnabled = boldTextEnabled
        }

        if typographyObserverTokens.isEmpty {
            let boldToken = NotificationCenter.default.addObserver(
                forName: UIAccessibility.boldTextStatusDidChangeNotification,
                object: nil,
                queue: .main
            ) { _ in
                Task { @MainActor in
                    AppTheme.configureTypography()
                }
            }
            let sizeToken = NotificationCenter.default.addObserver(
                forName: UIContentSizeCategory.didChangeNotification,
                object: nil,
                queue: .main
            ) { _ in
                Task { @MainActor in
                    AppTheme.configureTypography()
                }
            }
            typographyObserverTokens = [boldToken, sizeToken]
        }

        guard lastConfiguredBoldText != boldTextEnabled
                || lastConfiguredContentSizeCategory != contentSizeCategory else {
            return
        }
        lastConfiguredBoldText = boldTextEnabled
        lastConfiguredContentSizeCategory = contentSizeCategory

        let largeTitleFont = uiFont(.largeTitle, weight: .bold, maximumPointSize: 44, boldTextEnabled: boldTextEnabled)
        let inlineTitleFont = uiFont(.headline, weight: .semibold, maximumPointSize: 22, boldTextEnabled: boldTextEnabled)

        let navigationAppearance = UINavigationBarAppearance()
        navigationAppearance.configureWithDefaultBackground()
        navigationAppearance.largeTitleTextAttributes = [.font: largeTitleFont]
        navigationAppearance.titleTextAttributes = [.font: inlineTitleFont]

        let transparentAppearance = UINavigationBarAppearance()
        transparentAppearance.configureWithTransparentBackground()
        transparentAppearance.largeTitleTextAttributes = [.font: largeTitleFont]
        transparentAppearance.titleTextAttributes = [.font: inlineTitleFont]

        let navigationBar = UINavigationBar.appearance()
        navigationBar.standardAppearance = navigationAppearance
        navigationBar.compactAppearance = navigationAppearance
        navigationBar.scrollEdgeAppearance = transparentAppearance
        navigationBar.largeTitleTextAttributes = [.font: largeTitleFont]
        navigationBar.titleTextAttributes = [.font: inlineTitleFont]

        let barButtonFont = uiFont(.body, weight: .medium, maximumPointSize: 21, boldTextEnabled: boldTextEnabled)
        let barButtonAppearance = UIBarButtonItem.appearance()
        barButtonAppearance.setTitleTextAttributes([.font: barButtonFont], for: .normal)
        barButtonAppearance.setTitleTextAttributes([.font: barButtonFont], for: .highlighted)
        barButtonAppearance.setTitleTextAttributes([.font: barButtonFont], for: .disabled)

        let tabFont = uiFont(.caption2, weight: .semibold, maximumPointSize: 15, boldTextEnabled: boldTextEnabled)
        UITabBarItem.appearance().setTitleTextAttributes([.font: tabFont], for: .normal)
        UITabBarItem.appearance().setTitleTextAttributes([.font: tabFont], for: .selected)

        let segmentedMetrics = UIFontMetrics(forTextStyle: .footnote)
        let segmentedBaseNormal = fixedUIFont(size: 13, weight: resolvedUIWeight(.medium, boldTextEnabled: boldTextEnabled))
        let segmentedBaseSelected = fixedUIFont(size: 13, weight: resolvedUIWeight(.semibold, boldTextEnabled: boldTextEnabled))
        let segmentedNormal = segmentedMetrics.scaledFont(for: segmentedBaseNormal, maximumPointSize: 17)
        let segmentedSelected = segmentedMetrics.scaledFont(for: segmentedBaseSelected, maximumPointSize: 17)
        UISegmentedControl.appearance().setTitleTextAttributes([.font: segmentedNormal], for: .normal)
        UISegmentedControl.appearance().setTitleTextAttributes([.font: segmentedSelected], for: .selected)

        refreshLiveBarAppearances(
            navigationAppearance: navigationAppearance,
            transparentNavigationAppearance: transparentAppearance,
            largeTitleFont: largeTitleFont,
            inlineTitleFont: inlineTitleFont,
            tabFont: tabFont,
            segmentedNormalFont: segmentedNormal,
            segmentedSelectedFont: segmentedSelected
        )
    }

    @MainActor
    private static func refreshLiveBarAppearances(
        navigationAppearance: UINavigationBarAppearance,
        transparentNavigationAppearance: UINavigationBarAppearance,
        largeTitleFont: UIFont,
        inlineTitleFont: UIFont,
        tabFont: UIFont,
        segmentedNormalFont: UIFont,
        segmentedSelectedFont: UIFont
    ) {
        for scene in UIApplication.shared.connectedScenes {
            guard let windowScene = scene as? UIWindowScene else { continue }
            for window in windowScene.windows {
                applyLiveTypography(
                    in: window,
                    navigationAppearance: navigationAppearance,
                    transparentNavigationAppearance: transparentNavigationAppearance,
                    largeTitleFont: largeTitleFont,
                    inlineTitleFont: inlineTitleFont,
                    tabFont: tabFont,
                    segmentedNormalFont: segmentedNormalFont,
                    segmentedSelectedFont: segmentedSelectedFont
                )
            }
        }
    }

    @MainActor
    private static func applyLiveTypography(
        in view: UIView,
        navigationAppearance: UINavigationBarAppearance,
        transparentNavigationAppearance: UINavigationBarAppearance,
        largeTitleFont: UIFont,
        inlineTitleFont: UIFont,
        tabFont: UIFont,
        segmentedNormalFont: UIFont,
        segmentedSelectedFont: UIFont
    ) {
        if let navigationBar = view as? UINavigationBar {
            navigationBar.standardAppearance = navigationAppearance
            navigationBar.compactAppearance = navigationAppearance
            navigationBar.scrollEdgeAppearance = transparentNavigationAppearance
            navigationBar.largeTitleTextAttributes = [.font: largeTitleFont]
            navigationBar.titleTextAttributes = [.font: inlineTitleFont]
            navigationBar.setNeedsLayout()
        } else if let tabBar = view as? UITabBar {
            let tabAppearance = tabBar.standardAppearance.copy()
            for itemAppearance in [
                tabAppearance.stackedLayoutAppearance,
                tabAppearance.inlineLayoutAppearance,
                tabAppearance.compactInlineLayoutAppearance
            ] {
                itemAppearance.normal.titleTextAttributes[.font] = tabFont
                itemAppearance.selected.titleTextAttributes[.font] = tabFont
            }
            tabBar.standardAppearance = tabAppearance
            if let scrollEdge = tabBar.scrollEdgeAppearance?.copy() {
                for itemAppearance in [
                    scrollEdge.stackedLayoutAppearance,
                    scrollEdge.inlineLayoutAppearance,
                    scrollEdge.compactInlineLayoutAppearance
                ] {
                    itemAppearance.normal.titleTextAttributes[.font] = tabFont
                    itemAppearance.selected.titleTextAttributes[.font] = tabFont
                }
                tabBar.scrollEdgeAppearance = scrollEdge
            }
            for item in tabBar.items ?? [] {
                item.setTitleTextAttributes([.font: tabFont], for: .normal)
                item.setTitleTextAttributes([.font: tabFont], for: .selected)
            }
            tabBar.setNeedsLayout()
        } else if let segmentedControl = view as? UISegmentedControl {
            segmentedControl.setTitleTextAttributes([.font: segmentedNormalFont], for: .normal)
            segmentedControl.setTitleTextAttributes([.font: segmentedSelectedFont], for: .selected)
        }
        for subview in view.subviews {
            applyLiveTypography(
                in: subview,
                navigationAppearance: navigationAppearance,
                transparentNavigationAppearance: transparentNavigationAppearance,
                largeTitleFont: largeTitleFont,
                inlineTitleFont: inlineTitleFont,
                tabFont: tabFont,
                segmentedNormalFont: segmentedNormalFont,
                segmentedSelectedFont: segmentedSelectedFont
            )
        }
    }

    static let accent = dynamicColor(
        light: (0.04, 0.36, 0.86),
        dark: (0.14, 0.48, 0.98),
        lightHigh: (0.02, 0.25, 0.66),
        darkHigh: (0.28, 0.60, 1.0)
    )
    @MainActor static var title: Font { font(.title, weight: .bold) }
    @MainActor static var title2: Font { font(.title2, weight: .bold) }
    @MainActor static var title3: Font { font(.title3, weight: .bold) }
    @MainActor static var body: Font { font(.body, weight: .regular) }
    @MainActor static var bodyMedium: Font { font(.body, weight: .medium) }
    @MainActor static var bodySemibold: Font { font(.body, weight: .semibold) }
    @MainActor static var action: Font { font(.headline, weight: .semibold) }
    @MainActor static var detail: Font { font(.footnote, weight: .regular) }
    @MainActor static var detailMedium: Font { font(.footnote, weight: .medium) }
    @MainActor static var detailSemibold: Font { font(.footnote, weight: .semibold) }
    @MainActor static var detailBold: Font { font(.footnote, weight: .bold) }
    @MainActor static var caption: Font { font(.caption, weight: .regular) }
    @MainActor static var captionMedium: Font { font(.caption, weight: .medium) }
    @MainActor static var captionSemibold: Font { font(.caption, weight: .semibold) }
    @MainActor static var captionBold: Font { font(.caption, weight: .bold) }
    @MainActor static var caption2: Font { font(.caption2, weight: .regular) }
    @MainActor static var caption2Medium: Font { font(.caption2, weight: .medium) }
    @MainActor static var caption2Semibold: Font { font(.caption2, weight: .semibold) }
    @MainActor static var caption2Bold: Font { font(.caption2, weight: .bold) }
    @MainActor static var introHint: Font { font(.footnote, weight: .medium) }
    static let feedbackAnimation = Animation.easeOut(duration: 0.18)
    static let gentleSpring = Animation.spring(response: 0.30, dampingFraction: 0.90)
    static let snappySpring = Animation.spring(response: 0.22, dampingFraction: 0.88)

    static func motion(_ animation: Animation, reduceMotion: Bool) -> Animation? {
        reduceMotion ? nil : animation
    }

    static var feedbackAppearance: AnyTransition {
        .asymmetric(insertion: .opacity, removal: .identity)
    }

    static func gentleAppearance(reduceMotion: Bool) -> AnyTransition {
        guard !reduceMotion else { return .identity }
        return .asymmetric(
            insertion: .opacity.combined(with: .offset(y: 6)),
            removal: .opacity
        )
    }

    static func typingTransition(reduceMotion: Bool) -> AnyTransition {
        guard !reduceMotion else { return .identity }
        return .asymmetric(
            insertion: .scale(scale: 0.86, anchor: .bottomLeading).combined(with: .opacity),
            removal: .scale(scale: 0.86, anchor: .bottomLeading).combined(with: .opacity)
        )
    }

    static let accentSoft = Color(red: 0.22, green: 0.62, blue: 0.99)

    static let accentText = dynamicColor(
        light: (0.04, 0.34, 0.80),
        dark: (0.42, 0.72, 1.0),
        lightHigh: (0.02, 0.25, 0.66),
        darkHigh: (0.58, 0.82, 1.0)
    )

    static let prominentAccentFill = dynamicColor(
        light: (0.04, 0.34, 0.80),
        dark: (0.05, 0.36, 0.84),
        lightHigh: (0.02, 0.25, 0.66),
        darkHigh: (0.04, 0.30, 0.74)
    )

    static let prominentRedFill = dynamicColor(
        light: (0.76, 0.10, 0.14),
        dark: (0.72, 0.09, 0.14),
        lightHigh: (0.64, 0.05, 0.08),
        darkHigh: (0.66, 0.06, 0.10)
    )

    static let laneRed = dynamicColor(
        light: (0.78, 0.12, 0.15),
        dark: (1.0, 0.42, 0.42),
        lightHigh: (0.64, 0.06, 0.09),
        darkHigh: (1.0, 0.56, 0.56)
    )
    static let laneOrange = dynamicColor(
        light: (0.74, 0.30, 0.0),
        dark: (1.0, 0.62, 0.24),
        lightHigh: (0.60, 0.22, 0.0),
        darkHigh: (1.0, 0.72, 0.38)
    )
    static let laneYellow = dynamicColor(
        light: (0.56, 0.39, 0.0),
        dark: (0.98, 0.80, 0.24),
        lightHigh: (0.45, 0.30, 0.0),
        darkHigh: (1.0, 0.86, 0.40)
    )
    static let laneGreen = dynamicColor(
        light: (0.08, 0.48, 0.24),
        dark: (0.34, 0.84, 0.52),
        lightHigh: (0.04, 0.38, 0.18),
        darkHigh: (0.48, 0.92, 0.64)
    )

    static let statusPositive = laneGreen
    static let statusWarning = laneOrange
    static let statusCritical = laneRed
    static let statusInfo = dynamicColor(
        light: (0.05, 0.43, 0.72),
        dark: (0.36, 0.76, 1.0),
        lightHigh: (0.02, 0.34, 0.60),
        darkHigh: (0.54, 0.84, 1.0)
    )

    static let canvasUIColor = elevatedDynamicUIColor(
        lightBase: (1.0, 1.0, 1.0),
        lightElevated: (1.0, 1.0, 1.0),
        darkBase: (0.059, 0.067, 0.090),
        darkElevated: (0.082, 0.094, 0.125),
        lightHighBase: (1.0, 1.0, 1.0),
        lightHighElevated: (1.0, 1.0, 1.0),
        darkHighBase: (0.0, 0.0, 0.0),
        darkHighElevated: (0.075, 0.086, 0.118)
    )

    static let canvasBackground = Color(uiColor: canvasUIColor)

    static let surfaceBackground = elevatedDynamicColor(
        lightBase: (0.969, 0.961, 0.949),
        lightElevated: (0.969, 0.961, 0.949),
        darkBase: (0.059, 0.067, 0.090),
        darkElevated: (0.082, 0.094, 0.125),
        lightHighBase: (0.949, 0.937, 0.918),
        lightHighElevated: (0.949, 0.937, 0.918),
        darkHighBase: (0.0, 0.0, 0.0),
        darkHighElevated: (0.075, 0.086, 0.118)
    )

    static let cardBackground = elevatedDynamicColor(
        lightBase: (1.0, 1.0, 1.0),
        lightElevated: (1.0, 1.0, 1.0),
        darkBase: (0.102, 0.114, 0.145),
        darkElevated: (0.137, 0.153, 0.196),
        lightHighBase: (1.0, 1.0, 1.0),
        lightHighElevated: (1.0, 1.0, 1.0),
        darkHighBase: (0.110, 0.122, 0.157),
        darkHighElevated: (0.157, 0.173, 0.220)
    )

    static let inputBackground = elevatedDynamicColor(
        lightBase: (0.957, 0.949, 0.933),
        lightElevated: (0.957, 0.949, 0.933),
        darkBase: (0.075, 0.086, 0.114),
        darkElevated: (0.102, 0.118, 0.157),
        lightHighBase: (0.941, 0.929, 0.910),
        lightHighElevated: (0.941, 0.929, 0.910),
        darkHighBase: (0.055, 0.063, 0.086),
        darkHighElevated: (0.086, 0.098, 0.133)
    )

    static let cardStroke = Color(uiColor: UIColor { traits in
        let isDark = traits.userInterfaceStyle == .dark
        let isHighContrast = traits.accessibilityContrast == .high
        if isDark {
            return UIColor.white.withAlphaComponent(isHighContrast ? 0.28 : 0.09)
        }
        return UIColor.black.withAlphaComponent(isHighContrast ? 0.24 : 0.07)
    })

    static let inputStroke = Color(uiColor: UIColor { traits in
        let isDark = traits.userInterfaceStyle == .dark
        let isHighContrast = traits.accessibilityContrast == .high
        if isDark {
            return UIColor.white.withAlphaComponent(isHighContrast ? 0.36 : 0.13)
        }
        return UIColor.black.withAlphaComponent(isHighContrast ? 0.32 : 0.11)
    })

    static let pillTrackBackground = Color(uiColor: UIColor { traits in
        let isDark = traits.userInterfaceStyle == .dark
        let isHighContrast = traits.accessibilityContrast == .high
        if isDark {
            return UIColor.white.withAlphaComponent(isHighContrast ? 0.18 : 0.09)
        }
        return UIColor.black.withAlphaComponent(isHighContrast ? 0.12 : 0.055)
    })

    static let urgentSurfaceBackground = dynamicColor(
        light: (0.996, 0.949, 0.949),
        dark: (0.165, 0.106, 0.122),
        lightHigh: (1.0, 0.922, 0.922),
        darkHigh: (0.215, 0.118, 0.138)
    )


    static func surface(_ scheme: ColorScheme) -> Color {
        scheme == .dark
            ? Color(red: 0.059, green: 0.067, blue: 0.090)
            : Color(red: 0.969, green: 0.961, blue: 0.949)
    }

    static func card(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.102, green: 0.114, blue: 0.145) : .white
    }

    static func pillTrack(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color.white.opacity(0.09) : Color.black.opacity(0.055)
    }

    static func urgentSurface(_ scheme: ColorScheme) -> Color {
        scheme == .dark
            ? Color(red: 0.165, green: 0.106, blue: 0.122)
            : Color(red: 0.996, green: 0.949, blue: 0.949)
    }

    static func mark(_ scheme: ColorScheme) -> Color {
        scheme == .dark
            ? Color(red: 0.88, green: 0.96, blue: 1.0)
            : Color(red: 0.06, green: 0.30, blue: 0.80)
    }

    static func laneColor(_ lane: String) -> Color {
        switch lane {
        case "red": laneRed
        case "orange": laneOrange
        case "yellow": laneYellow
        case "green": laneGreen
        default: .secondary
        }
    }

    static func laneLabel(_ lane: String) -> String {
        switch lane {
        case "red": "Khẩn cấp"
        case "orange": "Ưu tiên cao"
        case "yellow": "Cần theo dõi"
        case "green": "Đã lưu"
        default: "Chưa phân loại"
        }
    }

    static func laneSymbol(_ lane: String) -> String {
        switch lane {
        case "red": "exclamationmark.octagon.fill"
        case "orange": "exclamationmark.triangle.fill"
        case "yellow": "exclamationmark.circle.fill"
        case "green": "checkmark.shield.fill"
        default: "circle.fill"
        }
    }

    static func statusColor(_ status: String) -> Color {
        switch status {
        case "new": statusInfo
        case "accepted": accentText
        case "in_progress": laneOrange
        case "pending_verification": laneYellow
        case "closed": laneGreen
        default: .secondary
        }
    }

    static func statusLabel(_ status: String) -> String {
        switch status {
        case "new": "Mới gửi"
        case "accepted": "Đã tiếp nhận"
        case "in_progress": "Đang xử lý"
        case "pending_verification": "Chờ xác minh"
        case "closed": "Đã đóng"
        default: status
        }
    }

    static func statusSymbol(_ status: String) -> String {
        switch status {
        case "new": "tray.and.arrow.down.fill"
        case "accepted": "person.crop.circle.badge.checkmark"
        case "in_progress": "hourglass"
        case "pending_verification": "questionmark.circle.fill"
        case "closed": "checkmark.seal.fill"
        default: "circle"
        }
    }

    static func moodColor(_ level: Int) -> Color {
        switch level {
        case 1: laneRed
        case 2: laneOrange
        case 3: laneYellow
        case 4: statusInfo
        case 5: laneGreen
        default: .secondary
        }
    }

    static func moodLabel(_ level: Int) -> String {
        switch level {
        case 1: "Rất tệ"
        case 2: "Không vui"
        case 3: "Bình thường"
        case 4: "Khá ổn"
        case 5: "Vui vẻ"
        default: "Chưa chọn"
        }
    }

    static func moodSymbol(_ level: Int) -> String {
        switch level {
        case 1: "cloud.bolt.rain.fill"
        case 2: "cloud.rain.fill"
        case 3: "cloud.fill"
        case 4: "cloud.sun.fill"
        case 5: "sun.max.fill"
        default: "circle"
        }
    }

    @MainActor
    static func dismissKeyboard() {
        UIApplication.shared.sendAction(
            #selector(UIResponder.resignFirstResponder),
            to: nil,
            from: nil,
            for: nil
        )
    }

    private static func dynamicColor(
        light: (Double, Double, Double),
        dark: (Double, Double, Double),
        lightHigh: (Double, Double, Double),
        darkHigh: (Double, Double, Double)
    ) -> Color {
        Color(uiColor: UIColor { traits in
            let isDark = traits.userInterfaceStyle == .dark
            let isHighContrast = traits.accessibilityContrast == .high
            let rgb = switch (isDark, isHighContrast) {
            case (true, true): darkHigh
            case (true, false): dark
            case (false, true): lightHigh
            case (false, false): light
            }
            return UIColor(red: rgb.0, green: rgb.1, blue: rgb.2, alpha: 1)
        })
    }

    private static func elevatedDynamicUIColor(
        lightBase: (Double, Double, Double),
        lightElevated: (Double, Double, Double),
        darkBase: (Double, Double, Double),
        darkElevated: (Double, Double, Double),
        lightHighBase: (Double, Double, Double),
        lightHighElevated: (Double, Double, Double),
        darkHighBase: (Double, Double, Double),
        darkHighElevated: (Double, Double, Double)
    ) -> UIColor {
        UIColor { traits in
            let isDark = traits.userInterfaceStyle == .dark
            let isHighContrast = traits.accessibilityContrast == .high
            let isElevated = traits.userInterfaceLevel == .elevated
            let rgb = switch (isDark, isHighContrast, isElevated) {
            case (true, true, true): darkHighElevated
            case (true, true, false): darkHighBase
            case (true, false, true): darkElevated
            case (true, false, false): darkBase
            case (false, true, true): lightHighElevated
            case (false, true, false): lightHighBase
            case (false, false, true): lightElevated
            case (false, false, false): lightBase
            }
            return UIColor(red: rgb.0, green: rgb.1, blue: rgb.2, alpha: 1)
        }
    }

    private static func elevatedDynamicColor(
        lightBase: (Double, Double, Double),
        lightElevated: (Double, Double, Double),
        darkBase: (Double, Double, Double),
        darkElevated: (Double, Double, Double),
        lightHighBase: (Double, Double, Double),
        lightHighElevated: (Double, Double, Double),
        darkHighBase: (Double, Double, Double),
        darkHighElevated: (Double, Double, Double)
    ) -> Color {
        Color(uiColor: elevatedDynamicUIColor(
            lightBase: lightBase,
            lightElevated: lightElevated,
            darkBase: darkBase,
            darkElevated: darkElevated,
            lightHighBase: lightHighBase,
            lightHighElevated: lightHighElevated,
            darkHighBase: darkHighBase,
            darkHighElevated: darkHighElevated
        ))
    }
}

struct CardPressButtonStyle: ButtonStyle {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    var pressedScale: CGFloat = 0.982

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed && !reduceMotion ? pressedScale : 1.0)
            .opacity(configuration.isPressed ? 0.90 : 1.0)
            .animation(
                reduceMotion ? nil : .spring(response: 0.22, dampingFraction: 0.78),
                value: configuration.isPressed
            )
    }
}

private struct AppCardModifier: ViewModifier {
    let cornerRadius: CGFloat
    let strokeColor: Color?
    let strokeWidth: CGFloat

    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
        content
            .background(AppTheme.cardBackground, in: shape)
            .overlay {
                shape
                    .strokeBorder(strokeColor ?? AppTheme.cardStroke, lineWidth: strokeWidth)
                    .allowsHitTesting(false)
            }
    }
}

private struct AppInputFieldModifier: ViewModifier {
    let isFocused: Bool
    let cornerRadius: CGFloat

    @Environment(\.colorSchemeContrast) private var contrast

    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
        content
            .background(AppTheme.inputBackground, in: shape)
            .overlay {
                if isFocused || contrast == .increased {
                    shape
                        .strokeBorder(
                            isFocused ? AppTheme.accentText : AppTheme.inputStroke,
                            lineWidth: isFocused ? 1.5 : 1
                        )
                        .allowsHitTesting(false)
                } else {
                    shape
                        .strokeBorder(AppTheme.inputStroke.opacity(0.55), lineWidth: 0.5)
                        .allowsHitTesting(false)
                }
            }
    }
}

extension View {
    func appCard(
        cornerRadius: CGFloat = 18,
        strokeColor: Color? = nil,
        strokeWidth: CGFloat = 1
    ) -> some View {
        modifier(
            AppCardModifier(
                cornerRadius: cornerRadius,
                strokeColor: strokeColor,
                strokeWidth: strokeWidth
            )
        )
    }

    func appInputField(isFocused: Bool = false, cornerRadius: CGFloat = 12) -> some View {
        modifier(AppInputFieldModifier(isFocused: isFocused, cornerRadius: cornerRadius))
    }

    nonisolated func appPageScrollPadding(top: CGFloat = AppLayout.pageTop, bottom: CGFloat = AppLayout.pageBottom) -> some View {
        padding(.horizontal, AppLayout.pageHorizontal)
            .padding(.top, top)
            .padding(.bottom, bottom)
    }

    nonisolated func appButtonContentPadding(vertical: CGFloat = 6, horizontal: CGFloat = 8) -> some View {
        padding(.vertical, vertical)
            .padding(.horizontal, horizontal)
    }

    @ViewBuilder
    func appProminentCapsuleButton(
        tint: Color? = AppTheme.prominentAccentFill,
        reduceTransparency: Bool = false,
        increasedContrast: Bool = false
    ) -> some View {
        if #available(iOS 26, *), !reduceTransparency, !increasedContrast {
            if let tint {
                buttonStyle(.glassProminent)
                    .buttonBorderShape(.capsule)
                    .tint(tint)
            } else {
                buttonStyle(.glassProminent)
                    .buttonBorderShape(.capsule)
            }
        } else if let tint {
            buttonStyle(.borderedProminent)
                .buttonBorderShape(.capsule)
                .tint(tint)
        } else {
            buttonStyle(.borderedProminent)
                .buttonBorderShape(.capsule)
        }
    }

    func hotlineFallbackAlert(isPresented: Binding<Bool>, number: String = "111") -> some View {
        modifier(HotlineFallbackAlertModifier(isPresented: isPresented, number: number))
    }

    func statusToast(_ toast: Binding<StatusToast?>) -> some View {
        modifier(StatusToastOverlayModifier(toast: toast))
    }
}

enum StatusToastTone: Equatable, Sendable {
    case positive
    case warning
    case info

    var tint: Color {
        switch self {
        case .positive: AppTheme.statusPositive
        case .warning: AppTheme.statusWarning
        case .info: AppTheme.statusInfo
        }
    }

    var defaultSymbol: String {
        switch self {
        case .positive: "checkmark.circle.fill"
        case .warning: "exclamationmark.triangle.fill"
        case .info: "info.circle.fill"
        }
    }
}

struct StatusToast: Identifiable, Equatable, Sendable {
    let id: UUID
    let message: String
    let symbol: String
    let tone: StatusToastTone
    let reaction: ShieldReaction?

    init(
        id: UUID = UUID(),
        message: String,
        symbol: String? = nil,
        tone: StatusToastTone = .positive,
        reaction: ShieldReaction? = nil
    ) {
        self.id = id
        self.message = message
        self.reaction = reaction
        self.symbol = symbol ?? tone.defaultSymbol
        self.tone = tone
    }
}

private struct StatusToastOverlayModifier: ViewModifier {
    @Binding var toast: StatusToast?

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func body(content: Content) -> some View {
        content
            .overlay(alignment: .top) {
                if let current = toast {
                    HStack(spacing: 10) {
                        if let reaction = current.reaction {
                            ReactionShield(reaction: reaction, size: 52)
                        } else {
                            Image(systemName: current.symbol)
                                .font(.subheadline.weight(.semibold))
                                .symbolRenderingMode(.hierarchical)
                                .foregroundStyle(current.tone.tint)
                                .accessibilityHidden(true)
                        }

                        Text(current.message)
                            .font(AppTheme.detailSemibold)
                            .foregroundStyle(.primary)
                            .multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .padding(.horizontal, 16)
                    .padding(.vertical, 12)
                    .background(AppTheme.cardBackground, in: Capsule())
                    .overlay {
                        Capsule()
                            .strokeBorder(current.tone.tint.opacity(0.32), lineWidth: 1)
                            .allowsHitTesting(false)
                    }
                    .shadow(color: .black.opacity(0.12), radius: 12, x: 0, y: 5)
                    .padding(.horizontal, AppLayout.pageHorizontal)
                    .padding(.top, 10)
                    .allowsHitTesting(false)
                    .transition(AppTheme.gentleAppearance(reduceMotion: reduceMotion))
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(current.message)
                }
            }
            .animation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion), value: toast)
            .task(id: toast?.id) {
                guard let current = toast else { return }
                AccessibilityNotification.Announcement(current.message).post()
                try? await Task.sleep(for: .seconds(2.2))
                guard !Task.isCancelled, toast?.id == current.id else { return }
                toast = nil
            }
    }
}

private struct HotlineFallbackAlertModifier: ViewModifier {
    @Binding var isPresented: Bool
    let number: String

    @State private var copiedToast: StatusToast?

    func body(content: Content) -> some View {
        content
            .statusToast($copiedToast)
            .alert("Tổng đài \(number) (24/7, miễn phí)", isPresented: $isPresented) {
                Button("Sao chép số \(number)") {
                    PrivateClipboard.copy(number)
                    copiedToast = StatusToast(message: "Đã sao chép số \(number)")
                }
                Button("Đóng", role: .cancel) {}
            } message: {
                Text("Thiết bị không gọi trực tiếp được. Hãy gọi \(number) miễn phí 24/7.")
            }
    }
}

struct IconBadge: View {
    let symbol: String
    let tint: Color
    let size: CGFloat
    var cornerRadius: CGFloat? = nil
    @ScaledMetric private var scaledSize: CGFloat

    init(symbol: String, tint: Color, size: CGFloat = 38, cornerRadius: CGFloat? = nil) {
        self.symbol = symbol
        self.tint = tint
        self.size = size
        self.cornerRadius = cornerRadius
        _scaledSize = ScaledMetric(wrappedValue: size, relativeTo: .body)
    }

    private var effectiveSize: CGFloat {
        min(scaledSize, size * 1.35)
    }

    private var iconFont: Font {
        if size >= 44 {
            return .title3.weight(.semibold)
        }
        if size >= 34 {
            return .body.weight(.semibold)
        }
        return .footnote.weight(.semibold)
    }

    var body: some View {
        let icon = Image(systemName: symbol)
            .font(iconFont)
            .symbolRenderingMode(.hierarchical)
            .foregroundStyle(tint)
            .dynamicTypeSize(...DynamicTypeSize.accessibility2)
            .frame(width: effectiveSize, height: effectiveSize)

        Group {
            if let cornerRadius {
                icon.background(
                    tint.opacity(0.14),
                    in: RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
                )
            } else {
                icon.background(tint.opacity(0.14), in: Circle())
            }
        }
        .accessibilityHidden(true)
    }
}

struct NoticeBanner: View {
    let symbol: String
    let tint: Color
    let text: String
    var embeddedInForm: Bool = false
    var onDismiss: (() -> Void)? = nil

    @Environment(\.colorSchemeContrast) private var contrast

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
        let row = HStack(alignment: .top, spacing: 10) {
            Image(systemName: symbol)
                .font(.subheadline.weight(.semibold))
                .symbolRenderingMode(.hierarchical)
                .foregroundStyle(tint)
                .padding(.top, 1)
                .accessibilityHidden(true)
            Text(text)
                .font(AppTheme.detail)
                .lineSpacing(2)
                .foregroundStyle(.primary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 4)
            if let onDismiss {
                Button(action: onDismiss) {
                    Image(systemName: "xmark")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                        .frame(width: AppLayout.minTouchTarget, height: AppLayout.minTouchTarget)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Đóng thông báo")
            }
        }

        if embeddedInForm {
            row
                .padding(.vertical, 4)
        } else {
            row
                .padding(.horizontal, 14)
                .padding(.vertical, 11)
                .background(tint.opacity(0.08), in: shape)
                .overlay {
                    if contrast == .increased {
                        shape
                            .strokeBorder(tint.opacity(0.38), lineWidth: 1)
                            .allowsHitTesting(false)
                    }
                }
        }
    }
}

struct ProtectedEvidenceImage: View {
    let image: UIImage
    let isRevealed: Bool
    var blurredImage: UIImage? = nil
    var blurRadius: CGFloat = 24
    var blurredHeight: CGFloat? = nil
    var maxRevealedHeight: CGFloat? = nil
    var cornerRadius: CGFloat = 0
    var fillWhenRevealed: Bool = false

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)

        Group {
            if isRevealed {
                if fillWhenRevealed {
                    Color.clear
                        .frame(maxWidth: .infinity)
                        .frame(height: blurredHeight)
                        .background(AppTheme.pillTrackBackground)
                        .overlay {
                            Image(uiImage: image)
                                .resizable()
                                .scaledToFill()
                        }
                        .clipShape(shape)
                } else {
                    Image(uiImage: image)
                        .resizable()
                        .scaledToFit()
                        .frame(maxWidth: .infinity, maxHeight: maxRevealedHeight)
                        .background(AppTheme.pillTrackBackground)
                        .clipShape(shape)
                }
            } else if let blurredImage {
                Color.clear
                    .frame(maxWidth: .infinity)
                    .frame(height: blurredHeight)
                    .background(AppTheme.pillTrackBackground)
                    .overlay {
                        Image(uiImage: blurredImage)
                            .resizable()
                            .scaledToFill()
                    }
                    .clipped()
                    .overlay(Color.black.opacity(0.08))
                    .clipShape(shape)
            } else {
                Color.clear
                    .frame(maxWidth: .infinity)
                    .frame(height: blurredHeight)
                    .background(AppTheme.pillTrackBackground)
                    .overlay {
                        Image(uiImage: image)
                            .resizable()
                            .scaledToFill()
                    }
                    .clipped()
                    .compositingGroup()
                    .blur(radius: blurRadius, opaque: true)
                    .overlay(Color.black.opacity(0.08))
                    .clipShape(shape)
            }
        }
        .animation(AppTheme.motion(AppTheme.feedbackAnimation, reduceMotion: reduceMotion), value: isRevealed)
    }
}

struct RateLimitCooldownNotice: Equatable, Sendable {
    let summary: String
    let startedAt: Date
    let expiresAt: Date

    func remainingTime(at now: Date) -> TimeInterval {
        max(0, expiresAt.timeIntervalSince(now))
    }

    func remainingSeconds(at now: Date) -> Int {
        max(0, Int(ceil(remainingTime(at: now))))
    }

    func remainingFraction(at now: Date) -> Double {
        let total = expiresAt.timeIntervalSince(startedAt)
        guard total > 0.05 else { return 0 }
        return min(max(remainingTime(at: now) / total, 0), 1)
    }

    func merged(with previous: RateLimitCooldownNotice?) -> RateLimitCooldownNotice {
        guard let previous,
              previous.expiresAt > startedAt,
              abs(previous.expiresAt.timeIntervalSince(expiresAt)) < 0.75 else {
            return self
        }
        return RateLimitCooldownNotice(
            summary: summary,
            startedAt: previous.startedAt,
            expiresAt: max(previous.expiresAt, expiresAt)
        )
    }
}

struct ChatSpamGuard: Sendable {
    enum BlockReason: Equatable, Sendable {
        case cooldown(seconds: Int)
        case burst(seconds: Int)
        case duplicate(seconds: Int)

        var waitSeconds: Int {
            switch self {
            case .cooldown(let seconds), .burst(let seconds), .duplicate(let seconds):
                return max(1, seconds)
            }
        }

        var summary: String {
            switch self {
            case .cooldown:
                return "Bạn đang nhắn hơi nhanh"
            case .burst:
                return "Bạn gửi nhiều tin liên tiếp quá"
            case .duplicate:
                return "Bạn vừa gửi nội dung giống hệt"
            }
        }

        var message: String {
            switch self {
            case .cooldown(let seconds):
                return "Bạn đang nhắn hơi nhanh. Chờ \(seconds) giây rồi gửi tiếp nhé."
            case .burst(let seconds):
                return "Bạn gửi nhiều tin liên tiếp quá. Chờ \(seconds) giây rồi nhắn tiếp nhé."
            case .duplicate(let seconds):
                return "Bạn vừa gửi nội dung giống hệt. Chờ \(seconds) giây rồi thử lại nhé."
            }
        }
    }

    let minimumInterval: TimeInterval
    let burstLimit: Int
    let burstWindow: TimeInterval
    let duplicateWindow: TimeInterval

    private var sentTimestamps: [Date] = []
    private var lastNormalizedText: String?
    private var lastSentAt: Date?
    private var serverCooldownUntil: Date?

    init(
        minimumInterval: TimeInterval = 1.0,
        burstLimit: Int = 4,
        burstWindow: TimeInterval = 6.0,
        duplicateWindow: TimeInterval = 5.0
    ) {
        self.minimumInterval = minimumInterval
        self.burstLimit = burstLimit
        self.burstWindow = burstWindow
        self.duplicateWindow = duplicateWindow
    }

    mutating func evaluate(text: String, now: Date = Date(), bypassUrgent: Bool = false) -> BlockReason? {
        guard let evaluated = evaluateBlock(text: text, now: now, bypassUrgent: bypassUrgent) else {
            return nil
        }
        return evaluated.reason
    }

    mutating func evaluateCooldown(
        text: String,
        now: Date = Date(),
        bypassUrgent: Bool = false
    ) -> RateLimitCooldownNotice? {
        guard let evaluated = evaluateBlock(text: text, now: now, bypassUrgent: bypassUrgent) else {
            return nil
        }
        return RateLimitCooldownNotice(
            summary: evaluated.summary,
            startedAt: now,
            expiresAt: evaluated.expiresAt
        )
    }

    private mutating func evaluateBlock(
        text: String,
        now: Date,
        bypassUrgent: Bool
    ) -> (reason: BlockReason, summary: String, expiresAt: Date)? {
        prune(now: now)
        if bypassUrgent && Self.containsUrgentHelpSignal(text) {
            return nil
        }
        if let serverCooldownUntil, serverCooldownUntil > now {
            let remaining = max(1, Int(ceil(serverCooldownUntil.timeIntervalSince(now))))
            return (.burst(seconds: remaining), "Tạm dừng gửi trong chốc lát", serverCooldownUntil)
        }
        let normalized = Self.normalize(text)
        if !normalized.isEmpty,
           let lastNormalizedText,
           let lastSentAt,
           lastNormalizedText == normalized {
            let duplicateUntil = lastSentAt.addingTimeInterval(duplicateWindow)
            if duplicateUntil > now {
                let remaining = max(1, Int(ceil(duplicateUntil.timeIntervalSince(now))))
                let reason = BlockReason.duplicate(seconds: remaining)
                return (reason, reason.summary, duplicateUntil)
            }
        }
        if let lastSentAt {
            let cooldownUntil = lastSentAt.addingTimeInterval(minimumInterval)
            if cooldownUntil > now {
                let remaining = max(1, Int(ceil(cooldownUntil.timeIntervalSince(now))))
                let reason = BlockReason.cooldown(seconds: remaining)
                return (reason, reason.summary, cooldownUntil)
            }
        }
        if sentTimestamps.count >= burstLimit, let oldest = sentTimestamps.first {
            let windowEnd = oldest.addingTimeInterval(burstWindow)
            if windowEnd > now {
                let remaining = max(1, Int(ceil(windowEnd.timeIntervalSince(now))))
                let reason = BlockReason.burst(seconds: remaining)
                return (reason, reason.summary, windowEnd)
            }
        }
        return nil
    }

    mutating func recordSent(text: String, now: Date = Date()) {
        prune(now: now)
        sentTimestamps.append(now)
        lastNormalizedText = Self.normalize(text)
        lastSentAt = now
    }

    @discardableResult
    mutating func applyServerCooldown(seconds: TimeInterval, now: Date = Date()) -> RateLimitCooldownNotice {
        let clamped = max(1, seconds)
        let until = now.addingTimeInterval(clamped)
        if let existing = serverCooldownUntil, existing > until {
            return RateLimitCooldownNotice(
                summary: "Tạm dừng gửi trong chốc lát",
                startedAt: now,
                expiresAt: existing
            )
        }
        serverCooldownUntil = until
        return RateLimitCooldownNotice(
            summary: "Tạm dừng gửi trong chốc lát",
            startedAt: now,
            expiresAt: until
        )
    }

    mutating func reset() {
        sentTimestamps.removeAll()
        lastNormalizedText = nil
        lastSentAt = nil
        serverCooldownUntil = nil
    }

    private mutating func prune(now: Date) {
        let cutoff = now.addingTimeInterval(-burstWindow)
        sentTimestamps.removeAll { $0 < cutoff }
        if let serverCooldownUntil, serverCooldownUntil <= now {
            self.serverCooldownUntil = nil
        }
    }

    static func normalize(_ raw: String) -> String {
        raw.trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
            .split(whereSeparator: \.isWhitespace)
            .joined(separator: " ")
    }

    private static let vietnameseLocale = Locale(identifier: "vi_VN")
    private static let urgentHelpSignals: [String] = [
        "tu tu", "tu hai", "tu sat", "cat tay", "rach tay", "muon chet", "nhay lau",
        "dang bi danh", "dang bi nhot", "cuu em", "cuu minh", "cuu voi",
        "xam hai", "hiep dam", "tong tien", "anh nong", "clip nong", "suicide", "kill myself"
    ]

    static func containsUrgentHelpSignal(_ raw: String) -> Bool {
        let folded = raw
            .folding(options: [.diacriticInsensitive, .caseInsensitive], locale: vietnameseLocale)
            .replacingOccurrences(of: "đ", with: "d")
        return urgentHelpSignals.contains { folded.contains($0) }
    }
}

struct RateLimitCountdownBanner: View {
    let notice: RateLimitCooldownNotice
    var retryAccessibilityVerb: String = "gửi tiếp"

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var scenePhase
    @State private var barFraction: Double = 1

    var body: some View {
        TimelineView(.animation(minimumInterval: 1.0, paused: scenePhase != .active)) { context in
            let remaining = max(1, notice.remainingSeconds(at: context.date))

            VStack(spacing: 8) {
                HStack(spacing: 10) {
                    Image(systemName: "clock.badge.exclamationmark")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(AppTheme.statusWarning)
                        .accessibilityHidden(true)

                    Text(notice.summary)
                        .font(AppTheme.detail)
                        .foregroundStyle(.primary)
                        .fixedSize(horizontal: false, vertical: true)

                    Spacer(minLength: 8)

                    Text("\(remaining)s")
                        .font(AppTheme.detailSemibold.monospacedDigit())
                        .foregroundStyle(AppTheme.statusWarning)
                        .contentTransition(reduceMotion ? .identity : .numericText(countsDown: true))
                        .animation(reduceMotion ? nil : .snappy(duration: 0.2), value: remaining)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 4)
                        .background(AppTheme.statusWarning.opacity(0.12), in: Capsule())
                }

                ZStack(alignment: .leading) {
                    Capsule()
                        .fill(AppTheme.statusWarning.opacity(0.16))
                    Capsule()
                        .fill(AppTheme.statusWarning)
                        .scaleEffect(
                            x: max(0, reduceMotion ? notice.remainingFraction(at: context.date) : barFraction),
                            y: 1,
                            anchor: .leading
                        )
                }
                .clipShape(Capsule())
                .frame(height: 3)
                .accessibilityHidden(true)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .background(
                AppTheme.statusWarning.opacity(0.08),
                in: RoundedRectangle(cornerRadius: 14, style: .continuous)
            )
            .overlay {
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(AppTheme.statusWarning.opacity(0.24), lineWidth: 1)
                    .allowsHitTesting(false)
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("\(notice.summary). Chờ \(remaining) giây rồi \(retryAccessibilityVerb)")
        }
        .task(id: notice) {
            await syncProgressBar()
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active {
                Task { @MainActor in
                    await syncProgressBar()
                }
            }
        }
    }

    @MainActor
    private func syncProgressBar() async {
        guard !reduceMotion else {
            barFraction = notice.remainingFraction(at: Date())
            return
        }
        let now = Date()
        let currentFraction = notice.remainingFraction(at: now)
        let remainingDuration = notice.remainingTime(at: now)
        var resetTransaction = Transaction()
        resetTransaction.disablesAnimations = true
        withTransaction(resetTransaction) {
            barFraction = currentFraction
        }
        guard remainingDuration > 0.05 else {
            barFraction = 0
            return
        }
        await Task.yield()
        guard !Task.isCancelled else { return }
        withAnimation(.linear(duration: remainingDuration)) {
            barFraction = 0
        }
    }
}

struct HorizontalShakeEffect: GeometryEffect {
    var amount: CGFloat = 10
    var shakesPerTrigger: Double = 3.5
    var animatableData: CGFloat

    func effectValue(size: CGSize) -> ProjectionTransform {
        let phase = animatableData.truncatingRemainder(dividingBy: 1)
        let damping = phase == 0 ? 0 : (1 - phase)
        let offsetX = amount * damping * sin(phase * .pi * 2 * shakesPerTrigger)
        return ProjectionTransform(CGAffineTransform(translationX: offsetX, y: 0))
    }
}

struct TypingIndicatorBubble: View {
    let reduceMotion: Bool
    var accessibilityLabelText: String = "Đang trả lời"
    var isVisible: Bool = true

    @Environment(\.scenePhase) private var scenePhase

    private static let bubbleShape = UnevenRoundedRectangle(
        topLeadingRadius: 20,
        bottomLeadingRadius: 6,
        bottomTrailingRadius: 20,
        topTrailingRadius: 20,
        style: .continuous
    )

    var body: some View {
        let performanceMonitor = SystemPerformanceMonitor.shared
        let interval: TimeInterval = reduceMotion
            ? 0.4
            : (performanceMonitor.isConstrained ? (1.0 / 20.0) : (1.0 / 30.0))
        TimelineView(.animation(minimumInterval: interval, paused: !isVisible || scenePhase != .active)) { context in
            let phase = context.date.timeIntervalSinceReferenceDate * 4.2
            Canvas { canvasContext, _ in
                let dotDiameter: CGFloat = 7
                let dotSpacing: CGFloat = 4
                let baseY: CGFloat = 12
                for dotIndex in 0..<3 {
                    let wave = (sin(phase - Double(dotIndex) * 0.75) + 1) * 0.5
                    let dotX = 14 + CGFloat(dotIndex) * (dotDiameter + dotSpacing)
                    let dotY = baseY - (reduceMotion ? 0 : CGFloat(wave) * 3.0)
                    let rect = CGRect(x: dotX, y: dotY, width: dotDiameter, height: dotDiameter)
                    canvasContext.fill(
                        Path(ellipseIn: rect),
                        with: .color(Color.secondary.opacity(0.42 + wave * 0.48))
                    )
                }
            }
            .frame(width: 57, height: 31)
            .background(Color(.secondarySystemFill), in: Self.bubbleShape)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(accessibilityLabelText)
    }
}
