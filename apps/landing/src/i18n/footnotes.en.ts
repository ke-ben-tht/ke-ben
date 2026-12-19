import type { FooterBundleCopy } from './types';

export const FOOTER_COPY_EN: FooterBundleCopy = {
    footer: {
        backToTop: 'Top',
        contactAriaLabel: 'Contact information',
        copyright: '© 2026 Kề Bên',
        wordmarkAriaLabel: 'Kề Bên — toggle binary display mode',
        wordmarkBinaryCaption: '01001011 01000010 · Kề Bên',
    },
    footnotes: {
        ariaLabel: 'Disclosures and technical notes',
        symbols: [
            {
                id: 'release',
                marker: '•',
                text: 'Kề Bên is currently in pre-release development and internal testing ahead of pilot rollouts at participating middle and high schools. The iOS, Android, and Web buttons are inactive until public or pilot distribution opens. Student registration requires an active network connection and a valid invite code issued by a participating school; each invite code carries its own usage cap and expiration date, verified automatically when an account is created.',
            },
            {
                id: 'emergency',
                marker: '•',
                text: 'Kề Bên is not a replacement for emergency responders or law enforcement. If a student faces immediate threat to life or physical safety, active violence, or self-harm risk, contact a trusted adult immediately or call the Vietnam National Child Protection Hotline at 111 (toll-free, 24/7 nationwide). Direct emergency call buttons on mobile devices require cellular voice calling capability.',
            },
            {
                id: 'anonymity',
                marker: '•',
                text: 'Each student account receives two separate identifiers: an anonymous KB-XXXXXXXX code attached to incident reports and a separate FR-XXXXXXXX code for friend requests. Internal sender identifiers are never shown to school staff receiving the report. However, Kề Bên cannot guarantee strict confidentiality when a report or message indicates imminent physical danger, abuse, or self-harm; in those situations, the system prioritizes student protection procedures and Hotline 111.',
            },
            {
                id: 'wellbeing',
                marker: '•',
                text: 'Daily mood check-ins (1 to 5 scale), 2-week check-ins (5 items, 0 to 25 total score), and the AI companion are designed solely for self-reflection and short-term calming support. They do not provide medical diagnoses, clinical therapy, or treatment prescriptions. When a 2-week check-in total drops to 12 or lower, includes two or more zero-scored items, or declines sharply within a 180-day window, the app only suggests reaching out to a trusted adult or designated school support staff.',
            },
        ],
        numbered: [
            'Device requirements and platform scope: the iOS app requires iOS 17.0 or later and supports Face ID or Touch ID, a three-pulse haptic confirmation when holding the urgent button for 2.5 seconds (with a silent toggle in privacy settings), and an automatic privacy veil in the app switcher. The Android app requires Android 8.0 (API 26) or later and supports biometric unlock, a privacy overlay, and camera QR scanning for friends. The Web client runs on browsers supporting WebAuthn Passkeys with resident keys and user verification (90-second ceremony timeout). The locally encrypted Evidence Vault and PDF evidence pack export are available on mobile apps; the Web client supports direct file uploads or SHA-256 hash-only metadata attachments.',
            'App lock, auto-lock, and PIN lockout: a 4-digit passcode protects submitted reports, mood history, and the Friends tab. Mobile apps lock automatically after 20 seconds in the background; the Web client locks after 30 seconds in a hidden tab or 10 minutes of inactivity. Starting at 5 consecutive failed attempts, progressive lockouts apply for 1 minute, 5 minutes, 15 minutes, and up to 1 hour, accompanied by a security audit event. Sign-in sessions store SHA-256 hashed bearer tokens valid for up to 30 days and terminate all active real-time event streams immediately upon sign-out.',
            'Locally encrypted Evidence Vault: on iOS and Android, photos and files stored in the Evidence Vault are encrypted directly on the device using AES-GCM, with keys derived from a dedicated vault PIN (4 to 12 digits) via PBKDF2-HMAC-SHA256 backed by operating-system key storage (iOS Keychain restricted to unlocked access on the same device without migration, or Android Keystore). Previews blur by default and record timestamps, SHA-256 integrity hashes, and context notes. Vault items never upload to the server unless a student explicitly attaches them to a report or exports a PDF pack. If the vault PIN is forgotten or the app is deleted before export, encrypted local files cannot be recovered by the server.',
            'Attachment limits and under-18 intimate media blocking: each report accepts up to 20 attachments of at most 5 MiB per file; the server verifies MIME types and calculates or validates SHA-256 digests. Mobile vault items larger than 5 MiB automatically fall back to sending only the SHA-256 hash and descriptive metadata. For reports involving intimate media or flagged as sensitive content involving anyone under 18, the server refuses to write the raw file to disk, records only the SHA-256 hash and descriptive note, and routes the case straight to the Red Lane.',
            'Automated lane triage and response targets: priority lanes are assigned from incident category, risk triage answers (imminent danger, repeated incidents, sleep disruption or fear of school, or log-only preference), and Vietnamese context risk analysis. The 15-minute Red Lane target is fixed for imminent danger, self-harm signals, or threatened exposure of intimate media. Default targets of 4 hours (240 minutes) for Orange Lane and 24 hours (1,440 minutes) for Yellow Lane may be configured by each school according to local operating hours and on-duty schedules. Green Lane records timestamped evidence without a fixed response deadline and escalates automatically to Red Lane if later messages introduce crisis signals.',
            'AI companion ephemeral sessions and safety boundaries: AI companion conversations live only in server RAM for up to 30 minutes and at most 12 turns per session, are never written to persistent database storage, and are excluded from logging or model training. Every turn passes through a three-layer safety proxy: cross-turn pre-check scanning (including signals split across adjacent turns), structured calming skill routing (4-4-6 paced breathing, 5-4-3-2-1 grounding, and reply practice), and post-check reply verification. If self-harm or immediate danger appears, the proxy clears session memory immediately, bypasses model generation, and displays static safety guidance with Hotline 111.',
            'Personal privacy controls and data ownership: mood check-ins and 2-week check-ins are voluntary, with no daily streaks or gamified scores. Students can rename the quick-report button label, set a custom AI nickname (up to 40 characters), and enable discreet local reminders using neutral notification text that omits sender names and message previews on lock screens. Students can close or permanently delete their own reports along with uploaded server attachments at any time; closed reports lock further messaging.',
            'Anonymous friend pairing and language filtering: friend connections via FR-XXXXXXXX code or QR scan support up to 200 friends per account, messages up to 2,000 characters, quoted replies, emoji reactions, and message recall within 15 minutes of sending. All friend messages pass through a real-time Vietnamese profanity filter that accounts for diacritic variants, Telex/VNI typos, obfuscated characters, and split words sent across consecutive messages; blocked messages are rejected before delivery.',
            'k-anonymity thresholds for school aggregates: incident heatmaps by location and time window, as well as school-wide mood trends, display aggregate numbers only when at least 10 distinct students participate during the selected window, and suppress any category bucket or day containing fewer than 3 records to prevent re-identification of individuals or classrooms. Every detailed case view by authorized school personnel is recorded in an audit log.',
            'Abuse prevention and operating conditions: per-action rate limits prevent duplicate submissions while reserving higher burst quotas for urgent Red Lane flows. Reporting, real-time messaging, and the AI companion require a stable internet connection; background notification timing and rendering performance vary by device hardware, OS version, battery saver settings, and network conditions.',
        ],
        closing: [
            'Screen recordings shown on this page were captured directly from pre-release builds running on test devices with simulated data. Interface layout, language support, feature scope, and system requirements are subject to change before release.',
        ],
        attribution: {
            prefix: 'Notification and interface feedback sounds in Kề Bên are adapted from Google\'s ',
            sourceLabel: 'Material Design Product Sounds',
            sourceUrl: 'https://m2.material.io/design/sound/about-sound.html',
            middle: ' under ',
            licenseLabel: 'CC BY 4.0',
            licenseUrl: 'https://creativecommons.org/licenses/by/4.0/',
            suffix: '.',
        },
    },
};

export default FOOTER_COPY_EN;
