import type { SectionMessages } from './types';

export const SECTION_MESSAGES_EN: SectionMessages = {
    showcase: {
        sectionLabel: 'App preview',
        playVideo: 'Play preview video',
        pauseVideo: 'Pause preview video',
        replayVideo: 'Replay preview video',
        items: [
            {
                id: 'mobile',
                orientation: 'portrait',
                src: '/media/ios-intro.mp4',
                poster: '/media/ios-intro-poster.webp',
                title: 'Private on your phone',
                body: 'Locks with a PIN or biometrics, hides the screen when you switch apps, and keeps evidence encrypted on your device.',
                alt: 'Screen recording of the Kề Bên mobile app',
            },
            {
                id: 'student',
                orientation: 'landscape',
                src: '/media/web-student.mp4',
                poster: '/media/web-student-poster.webp',
                title: 'Mood check-in and AI companion',
                body: 'Log how you feel in seconds, take a 2-week check-in when you want, or talk with an AI companion that keeps no chat history.',
                alt: 'Screen recording of Kề Bên student mood check-in',
            },
            {
                id: 'report',
                orientation: 'landscape',
                src: '/media/web-report.mp4',
                poster: '/media/web-report-poster.webp',
                title: 'Anonymous reporting',
                body: 'Pick what happened, answer three short questions to set urgency, and reply privately with a KB code.',
                alt: 'Screen recording of the Kề Bên anonymous report flow',
            },
        ],
    },
    lanes: {
        heading: 'Four priority lanes',
        columns: {
            tier: 'Lane',
            response: 'Response',
            scope: 'Covers',
        },
        items: [
            {
                id: 'red',
                label: 'Red Lane',
                responseTime: '15 min',
                detail: 'Immediate danger, self-harm, or threatened exposure of intimate media; opens Hotline 111 right away.',
            },
            {
                id: 'orange',
                label: 'Orange Lane',
                responseTime: '4 hours',
                detail: 'Physical assault, planned ambushes, or repeated bullying affecting sleep or school attendance.',
            },
            {
                id: 'yellow',
                label: 'Yellow Lane',
                responseTime: '24 hours',
                detail: 'Online harassment, exclusion, or a bystander reporting on a friend\'s behalf.',
            },
            {
                id: 'green',
                label: 'Green Lane',
                responseTime: 'Record',
                detail: 'Saves a timestamped log as evidence; escalates if later messages show higher risk.',
            },
        ],
    },
    roles: {
        heading: 'Who sees what',
        description: 'Kề Bên is not a monitoring app. Each group only sees what is needed to help.',
        items: [
            {
                id: 'student',
                title: 'Students',
                body: 'Keep your 4-digit passcode, mood history, 2-week check-in scores, and Evidence Vault on your device. Reports appear only under an anonymous KB-XXXXXXXX code.',
            },
            {
                id: 'counselor',
                title: 'Counselors',
                body: 'Review the four-lane queue, reply two-way through the KB code, and verify reports without seeing the student\'s real identity.',
            },
            {
                id: 'school',
                title: 'School staff',
                body: 'Only view escalated cases that need on-campus follow-up, plus anonymous heatmaps once at least 10 students participate. Every case view is written to an audit log.',
            },
        ],
    },
    workflow: {
        heading: 'What happens after a report',
        src: '/media/web-workflow.mp4',
        poster: '/media/web-workflow-poster.webp',
        alt: 'Screen recording of what happens after a report is submitted on Kề Bên',
        stepsNavLabel: 'Steps after submitting a report',
        items: [
            {
                stepNumber: '01',
                title: 'Receive a case code',
                body: 'The app assigns a private KB code and places the report into a priority lane from three short risk questions.',
                startSeconds: 0,
                endSeconds: 4.5,
            },
            {
                stepNumber: '02',
                title: 'Reply two-way',
                body: 'A counselor responds directly inside the case thread. Students stay anonymous and only meet in person when they choose to.',
                startSeconds: 4.5,
                endSeconds: 9,
            },
            {
                stepNumber: '03',
                title: 'Verify and coordinate',
                body: 'Reports never trigger automatic punishment. When on-campus support or family contact is needed, the counselor shares only the necessary details with the school contact.',
                startSeconds: 9,
                endSeconds: 13.5,
            },
            {
                stepNumber: '04',
                title: 'Close with a recorded outcome',
                body: 'A case closes only with a written outcome. Students can also close or permanently delete their own reports at any time.',
                startSeconds: 13.5,
                endSeconds: 18,
            },
        ],
    },
    boundaries: {
        heading: 'Clear boundaries from the start',
        items: [
            {
                id: 'safety',
                title: 'No strict secrecy in immediate danger',
                body: 'When a report or message shows self-harm, abuse, or immediate physical threat, the system prioritizes adult intervention and opens Hotline 111 right away.',
            },
            {
                id: 'ai',
                title: 'No saved AI chat history',
                body: 'AI companion turns stay only in temporary session memory, are never written to a database, and are never used to train models. The AI does not diagnose or replace a professional.',
            },
            {
                id: 'sensitive',
                title: 'No under-18 intimate media stored on servers',
                body: 'For reports involving intimate media of anyone under 18, the server refuses to store the raw file, records only the SHA-256 hash and note, and routes the case straight to Red Lane.',
            },
            {
                id: 'voluntary',
                title: 'No streaks or reward points',
                body: 'Daily mood check-ins and 2-week check-ins are completely voluntary so students never feel pressured to keep a streak.',
            },
        ],
    },
    faq: {
        heading: 'Common questions',
        items: [
            {
                id: 'witness',
                question: 'Can I report if I only witnessed a friend being bullied?',
                answer: 'Yes. Kề Bên includes a dedicated bystander path to report on a friend\'s behalf and see safe ways to help without confronting anyone alone.',
            },
            {
                id: 'privacy',
                question: 'What if someone else picks up my phone?',
                answer: 'The app locks with a 4-digit PIN or biometrics, hides its screen in the app switcher, and locks automatically after 20 seconds in the background. You can also rename the quick-report button and use neutral reminder wording.',
            },
            {
                id: 'vault',
                question: 'Does the Evidence Vault upload my files automatically?',
                answer: 'No. Photos and files in the Vault stay encrypted on your device with a separate PIN and are only sent when you attach them to a report or export a PDF pack.',
            },
            {
                id: 'join',
                question: 'How do students join Kề Bên?',
                answer: 'Students register with an invite code issued by a participating school. Kề Bên is currently in internal testing ahead of middle and high school pilots.',
            },
        ],
    },
    download: {
        headline: 'Get Kề Bên',
        inDevelopmentTooltip: 'App is still in development',
        inDevelopmentStatus: 'Preparing for school pilots — download links will open at launch.',
        downloads: [
            { id: 'ios', label: 'iOS', sublabel: 'Download for' },
            { id: 'android', label: 'Android', sublabel: 'Download for' },
            { id: 'web', label: 'Web', sublabel: 'Open on' },
        ],
    },
};

export default SECTION_MESSAGES_EN;
