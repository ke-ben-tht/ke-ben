(() => {
    let theme;
    try {
        theme = localStorage.getItem('keben_web_theme');
    } catch {}
    if (theme !== 'light' && theme !== 'dark') {
        theme =
            typeof window.matchMedia === 'function' &&
            window.matchMedia('(prefers-color-scheme: dark)')?.matches
                ? 'dark'
                : 'light';
    }
    const root = document.documentElement;
    root.dataset.theme = theme;
    root.style.colorScheme = theme;
    root.style.backgroundColor = theme === 'dark' ? '#121318' : '#f9f7f5';
    if (theme === 'dark') {
        const darkFavicons = {
            svg: '/favicon-tinted.svg',
            96: '/favicon-tinted-96x96.png',
            32: '/favicon-tinted-32x32.png',
            16: '/favicon-tinted-16x16.png',
            ico: '/favicon-tinted.ico',
        };
        const links = document.querySelectorAll('link[data-theme-favicon]');
        for (let index = 0; index < links.length; index += 1) {
            const faviconHref = darkFavicons[links[index].getAttribute('data-theme-favicon')];
            if (faviconHref) {
                links[index].setAttribute('href', faviconHref);
            }
        }
        const themeColorMeta = document.querySelector('meta[data-theme-color]');
        if (themeColorMeta) {
            themeColorMeta.setAttribute('content', '#121318');
        }
    }
})();
