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
    document.documentElement.dataset.theme = theme;
    if (theme === 'dark') {
        const tinted = {
            svg: '/favicon-tinted.svg',
            96: '/favicon-tinted-96x96.png',
            32: '/favicon-tinted-32x32.png',
            16: '/favicon-tinted-16x16.png',
            ico: '/favicon-tinted.ico',
        };
        const links = document.querySelectorAll('link[data-theme-favicon]');
        for (let index = 0; index < links.length; index += 1) {
            const next = tinted[links[index].getAttribute('data-theme-favicon')];
            if (next) links[index].setAttribute('href', next);
        }
        const themeMeta = document.querySelector('meta[data-theme-color]');
        if (themeMeta) themeMeta.setAttribute('content', '#121318');
    }
})();
