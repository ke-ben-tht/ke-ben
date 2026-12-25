import type { DevlogsBundleCopy } from './types';

export const DEVLOGS_MESSAGES_EN: DevlogsBundleCopy = {
    meta: {
        title: 'Devlogs · Kề Bên',
        description: 'Build notes on why we created Kề Bên and how we constructed the 01 shield app icon.',
    },
    title: 'Devlogs',
    backToHome: 'Back to home',
    backToTop: 'Back to top',
    entryOne: {
        id: 'devlog-1',
        number: 'Devlog #01',
        title: 'Why we built Kề Bên',
        paragraphs: [
            'School bullying often starts with a few teasing remarks in class and spills into group chats and social media. When that happens, many students stay quiet because they feel awkward speaking up, worry about blowing things out of proportion, or have no idea who to ask for help.',
            'That is why we built Kề Bên as a safe, straightforward space right on a student\'s phone. Students can speak up anonymously when needed, store evidence neatly, check in on how they feel each day, and reach someone who listens in time so nobody has to deal with it alone.',
        ],
    },
    entryTwo: {
        id: 'devlog-2',
        number: 'Devlog #02',
        title: 'Designing the app icon',
        paragraphs: [
            'If you looked closely at the Kề Bên logo and wondered why the shield\'s eyes are a 0 and a 1, here is how we drew it.',
            'The outer silhouette is a shield for protection and peace of mind. We did not want it to look stiff or feel like a monitoring tool, so we added a smile in the center to keep it warm and approachable. Even after sketching it out, I still think the shield looks a little more like a mask.',
            'The 0 and 1 eyes come from binary code in the digital world. Bullying today moves straight from the classroom to social media, and Kề Bên is also a piece of technology standing beside students. Putting those two digits together with a smile gives the shield a technical touch while staying friendly, true to the name Kề Bên.',
            'Blue and white were an easy choice: gentle on the eyes, clear at small sizes, and calm every time you open the app.',
        ],
        iconGrid: {
            ariaLabel: 'Construction grid for the Kề Bên app icon on a 1024 by 1024 canvas',
            stagesNavLabel: 'Icon construction stages',
            gridToggleLabel: 'Show grid',
            specSummary: '1024 × 1024 · 64 px grid · squircle r = 224 · shield 576 × 666 · 34 / 36 px cutouts',
            stages: [
                {
                    id: 'grid',
                    stepNumber: '01',
                    label: 'Grid & keylines',
                    caption: 'A 1024 × 1024 canvas on a 16 × 16 grid, r = 224 continuous squircle, concentric keylines, and a 576 × 666 safe box.',
                },
                {
                    id: 'shield',
                    stepNumber: '02',
                    label: 'Shield geometry',
                    caption: 'Mirrored across x = 512 with quadratic crown curves and cubic lower flanks, nudged +5 px downward for optical balance.',
                },
                {
                    id: 'cutout',
                    stepNumber: '03',
                    label: '01 eyes & smile',
                    caption: 'The 0 and 1 share an exact 134 px height (y = 394 to 528), cut through the shield as negative space above the smile at y = 604.',
                },
                {
                    id: 'final',
                    stepNumber: '04',
                    label: 'Finished mark',
                    caption: 'Layered with the #0B338C to #0D6EFD cobalt gradient and soft white shield, with an optional grid overlay to inspect alignment.',
                },
            ],
        },
    },
};

export default DEVLOGS_MESSAGES_EN;
