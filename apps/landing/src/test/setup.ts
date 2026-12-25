const CACHEABLE_DEFAULT_TAGS = new Set([
    'HTML',
    'BODY',
    'DIV',
    'SPAN',
    'BUTTON',
    'P',
    'LI',
    'SECTION',
    'HEADER',
    'FOOTER',
    'MAIN',
    'ASIDE',
    'NAV',
    'ARTICLE',
    'H1',
    'H2',
    'H3',
    'H4',
    'H5',
    'H6',
    'LABEL',
    'STRONG',
    'EM',
    'B',
    'I',
    'SMALL',
    'CODE',
    'TIME',
    'FORM',
    'FIELDSET',
    'SELECT',
    'OPTION',
    'OPTGROUP',
    'TEXTAREA',
    'SVG',
    'PATH',
    'CIRCLE',
    'RECT',
    'LINE',
    'G',
    'POLYLINE',
    'POLYGON',
    'ELLIPSE',
    'svg',
    'path',
    'circle',
    'rect',
    'line',
    'g',
    'polyline',
    'polygon',
    'ellipse',
]);

if (typeof window !== 'undefined' && typeof window.getComputedStyle === 'function') {
    const originalGetComputedStyle = window.getComputedStyle.bind(window);
    const defaultStyleByKey = new Map<string, CSSStyleDeclaration>();

    const hasInlineStyle = (element: Element): boolean => {
        const inlineStyle = (element as HTMLElement).style;
        return Boolean(inlineStyle && inlineStyle.length > 0);
    };

    const hasInheritedInlineStyle = (element: Element): boolean => {
        const inlineStyle = (element as HTMLElement).style;
        if (!inlineStyle || inlineStyle.length === 0) {
            return false;
        }
        return Boolean(
            inlineStyle.visibility ||
                inlineStyle.pointerEvents ||
                inlineStyle.color ||
                inlineStyle.caretColor ||
                inlineStyle.getPropertyValue('color-scheme') ||
                inlineStyle.getPropertyValue('all'),
        );
    };

    const hasDynamicAncestorStyle = (element: Element): boolean => {
        let current = element.parentElement;
        while (current !== null) {
            if (
                hasInheritedInlineStyle(current) ||
                current.hasAttribute('dir') ||
                (current.tagName === 'A' && current.hasAttribute('href'))
            ) {
                return true;
            }
            current = current.parentElement;
        }
        return false;
    };

    const getCacheKey = (element: Element): string | null => {
        if (CACHEABLE_DEFAULT_TAGS.has(element.tagName)) {
            return element.tagName;
        }
        if (element.tagName === 'DIALOG') {
            return element.hasAttribute('open') ? 'DIALOG:open' : 'DIALOG:closed';
        }
        return null;
    };

    window.getComputedStyle = ((element: Element, pseudoElement?: string | null) => {
        if (
            (pseudoElement === undefined || pseudoElement === null || pseudoElement === '') &&
            element instanceof Element &&
            element.ownerDocument === window.document &&
            window.document.styleSheets.length === 0 &&
            !element.hasAttribute('hidden') &&
            !element.hasAttribute('popover') &&
            !element.hasAttribute('dir') &&
            !hasInlineStyle(element) &&
            !hasDynamicAncestorStyle(element)
        ) {
            const cacheKey = getCacheKey(element);
            if (cacheKey !== null) {
                const cached = defaultStyleByKey.get(cacheKey);
                if (cached) {
                    return cached;
                }
                const computed = originalGetComputedStyle(element);
                defaultStyleByKey.set(cacheKey, computed);
                return computed;
            }
        }
        return originalGetComputedStyle(element, pseudoElement);
    }) as typeof window.getComputedStyle;
}
