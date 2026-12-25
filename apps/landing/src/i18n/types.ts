export type Locale = 'vi' | 'en';
export type LandingRoute = 'home' | 'devlogs';
export type LaneId = 'red' | 'orange' | 'yellow' | 'green';
export type ShowcaseOrientation = 'portrait' | 'landscape';
export type PlatformId = 'ios' | 'android' | 'web';

export interface ShowcaseItem {
    id: 'mobile' | 'student' | 'report';
    orientation: ShowcaseOrientation;
    src: string;
    poster: string;
    title: string;
    body: string;
    alt: string;
}

export interface LaneItem {
    id: LaneId;
    label: string;
    responseTime: string;
    detail: string;
}

export interface RoleItem {
    id: 'student' | 'counselor' | 'school';
    title: string;
    body: string;
}

export interface WorkflowStep {
    stepNumber: string;
    title: string;
    body: string;
    startSeconds: number;
    endSeconds: number;
}

export interface BoundaryItem {
    id: 'safety' | 'ai' | 'sensitive' | 'voluntary';
    title: string;
    body: string;
}

export interface FaqItem {
    id: 'witness' | 'privacy' | 'vault' | 'join';
    question: string;
    answer: string;
}

export interface DownloadOption {
    id: PlatformId;
    label: string;
    sublabel: string;
}

export interface DownloadSectionCopy {
    headline: string;
    inDevelopmentTooltip: string;
    inDevelopmentStatus: string;
    downloads: readonly DownloadOption[];
}

export interface FooterCopy {
    backToTop: string;
    contactAriaLabel: string;
    copyright: string;
    wordmarkAriaLabel: string;
    wordmarkBinaryCaption: string;
}

export interface HeroMessages {
    meta: {
        title: string;
        description: string;
    };
    nav: {
        skipToMain: string;
        homeAriaLabel: string;
        devlogsLabel: string;
        backHomeLabel: string;
        languageLabel: string;
        themeToDark: string;
        themeToLight: string;
    };
    hero: {
        title: string;
        subtitle: string;
        shieldButtonAriaLabel: string;
        scrollPrompt: string;
    };
    recovery: {
        sectionsMessage: string;
        footerMessage: string;
        devlogsMessage: string;
        retryLabel: string;
        hotlineLabel: string;
    };
}

export type IconGridStageId = 'grid' | 'shield' | 'cutout' | 'final';

export interface IconGridStage {
    id: IconGridStageId;
    stepNumber: string;
    label: string;
    caption: string;
}

export interface IconGridCopy {
    ariaLabel: string;
    stagesNavLabel: string;
    gridToggleLabel: string;
    specSummary: string;
    stages: readonly IconGridStage[];
}

export interface DevlogEntryCopy {
    id: string;
    number: string;
    title: string;
    paragraphs: readonly string[];
}

export interface DevlogsBundleCopy {
    meta: {
        title: string;
        description: string;
    };
    title: string;
    backToHome: string;
    backToTop: string;
    entryOne: DevlogEntryCopy;
    entryTwo: DevlogEntryCopy & {
        iconGrid: IconGridCopy;
    };
}

export interface SectionMessages {
    showcase: {
        sectionLabel: string;
        playVideo: string;
        pauseVideo: string;
        replayVideo: string;
        items: readonly ShowcaseItem[];
    };
    roles: {
        heading: string;
        description: string;
        items: readonly RoleItem[];
    };
    lanes: {
        heading: string;
        columns: {
            tier: string;
            response: string;
            scope: string;
        };
        items: readonly LaneItem[];
    };
    workflow: {
        heading: string;
        src: string;
        poster: string;
        alt: string;
        stepsNavLabel: string;
        items: readonly WorkflowStep[];
    };
    boundaries: {
        heading: string;
        items: readonly BoundaryItem[];
    };
    faq: {
        heading: string;
        items: readonly FaqItem[];
    };
    download: DownloadSectionCopy;
}

export interface SymbolFootnote {
    id: string;
    marker: string;
    text: string;
}

export interface FootnoteAttribution {
    prefix: string;
    sourceLabel: string;
    sourceUrl: string;
    middle: string;
    licenseLabel: string;
    licenseUrl: string;
    suffix: string;
}

export interface FooterBundleCopy {
    footer: FooterCopy;
    footnotes: {
        ariaLabel: string;
        symbols: readonly SymbolFootnote[];
        numbered: readonly string[];
        closing: readonly string[];
        attribution: FootnoteAttribution;
    };
}
