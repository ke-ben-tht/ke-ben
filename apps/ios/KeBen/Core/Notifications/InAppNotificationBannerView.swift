import SwiftUI

struct InAppNotificationBannerView: View {
    let banner: InAppMessageBanner
    let onTap: () -> Void
    let onDismiss: () -> Void

    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.accessibilityReduceTransparency) private var reduceTransparency
    @Environment(\.colorSchemeContrast) private var contrast
    @GestureState private var dragOffsetY: CGFloat = 0

    var body: some View {
        Button {
            onTap()
        } label: {
            HStack(spacing: 12) {
                avatarBadge

                VStack(alignment: .leading, spacing: 2) {
                    Text(banner.title)
                        .font(AppTheme.font(.subheadline, weight: .semibold))
                        .foregroundStyle(.primary)
                        .lineLimit(1)

                    Text(banner.body)
                        .font(AppTheme.font(.footnote, weight: .regular))
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                }

                Spacer(minLength: 4)

                Image(systemName: "chevron.right")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
                    .accessibilityHidden(true)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .frame(maxWidth: 460)
            .background(bannerSurface)
            .overlay(
                RoundedRectangle(cornerRadius: 20, style: .continuous)
                    .strokeBorder(
                        AppTheme.cardStroke,
                        lineWidth: contrast == .increased ? 1.5 : 1
                    )
            )
            .clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
            .background {
                RoundedRectangle(cornerRadius: 21, style: .continuous)
                    .fill(
                        LinearGradient(
                            colors: [
                                Color.black.opacity(colorScheme == .dark ? 0.24 : 0.045),
                                Color.black.opacity(colorScheme == .dark ? 0.34 : 0.085)
                            ],
                            startPoint: .top,
                            endPoint: .bottom
                        )
                    )
                    .padding(.horizontal, -1.5)
                    .padding(.vertical, -1.5)
                    .offset(y: 4)
                    .allowsHitTesting(false)
            }
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 12)
        .padding(.top, 6)
        .offset(y: min(0, dragOffsetY))
        .animation(reduceMotion ? nil : AppTheme.gentleSpring, value: dragOffsetY)
        .gesture(
            DragGesture(minimumDistance: 8)
                .updating($dragOffsetY) { value, state, _ in
                    state = min(0, value.translation.height)
                }
                .onEnded { value in
                    if value.translation.height < -24 || value.predictedEndTranslation.height < -56 {
                        onDismiss()
                    }
                }
        )
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(banner.title). \(banner.body)")
        .accessibilityHint(banner.isFriend ? "Chạm để mở cuộc trò chuyện." : "Chạm để mở hồ sơ.")
        .accessibilityAddTraits(.isButton)
        .accessibilityAction(named: "Đóng") {
            onDismiss()
        }
        .accessibilityAction(.escape) {
            onDismiss()
        }
    }

    @ViewBuilder
    private var avatarBadge: some View {
        ZStack {
            Circle()
                .fill(banner.isFriend ? AppTheme.accent.opacity(0.16) : AppTheme.statusInfo.opacity(0.16))
                .frame(width: 40, height: 40)

            if banner.isFriend && !banner.avatarInitial.isEmpty {
                Text(banner.avatarInitial)
                    .font(AppTheme.font(.callout, weight: .semibold))
                    .foregroundStyle(AppTheme.accentText)
                    .lineLimit(1)
                    .minimumScaleFactor(0.6)
                    .dynamicTypeSize(...DynamicTypeSize.accessibility1)
            } else {
                Image(systemName: banner.isFriend ? "message.fill" : "shield.lefthalf.filled")
                    .font(.callout.weight(.semibold))
                    .dynamicTypeSize(...DynamicTypeSize.accessibility1)
                    .foregroundStyle(banner.isFriend ? AppTheme.accentText : AppTheme.statusInfo)
                    .accessibilityHidden(true)
            }
        }
    }

    @ViewBuilder
    private var bannerSurface: some View {
        if reduceTransparency {
            RoundedRectangle(cornerRadius: 20, style: .continuous)
                .fill(AppTheme.cardBackground)
        } else {
            RoundedRectangle(cornerRadius: 20, style: .continuous)
                .fill(.regularMaterial)
        }
    }
}
