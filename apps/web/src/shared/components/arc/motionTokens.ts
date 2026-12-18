export const motionTokens = {
    duration: {
        instant: 0.1,
        fast: 0.15,
        exit: 0.14,
        standard: 0.2,
        considered: 0.36,
    },
    ease: {
        enter: [0.16, 1, 0.3, 1] as const,
        exit: [0.7, 0, 0.84, 0] as const,
        standard: [0.22, 1, 0.36, 1] as const,
        inOut: [0.65, 0, 0.35, 1] as const,
    },
    spring: {
        snappy: { type: 'spring' as const, visualDuration: 0.2, bounce: 0 },
        smooth: { type: 'spring' as const, visualDuration: 0.3, bounce: 0 },
        morph: { type: 'spring' as const, visualDuration: 0.3, bounce: 0 },
    },
    stagger: {
        char: 0.016,
        word: 0.04,
        line: 0.08,
        item: 0.035,
    },
} as const;
