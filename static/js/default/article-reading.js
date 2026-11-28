(() => {
    const content = document.getElementById('article-content');
    if (!content) return;
    const header = document.querySelector('.site-header');
    const mobile = document.getElementById('mobileReading');
    const mobileToc = document.getElementById('mobileToc');
    const lists = ['articleToc', 'mobileArticleToc'].map(id => document.getElementById(id)).filter(Boolean);
    const reduced = matchMedia('(prefers-reduced-motion: reduce)');
    const actions = document.getElementById('articleReadingActions');
    const returnTop = document.getElementById('articleReturnTop');
    if (returnTop) returnTop.addEventListener('click', event => {
        event.preventDefault();
        const title = document.getElementById('article-title');
        if (title) {
            title.setAttribute('tabindex', '-1');
            title.focus({ preventScroll: true });
        }
        history.replaceState(null, '', location.pathname + location.search);
        requestAnimationFrame(() => {
            window.scrollTo({ top: 0, behavior: reduced.matches ? 'instant' : 'smooth' });
        });
    });
    const headings = [...content.querySelectorAll('h1,h2,h3,h4,h5,h6')];
    const counts = new Map();
    document.querySelectorAll('[id]').forEach(el => counts.set(el.id, (counts.get(el.id) || 0) + 1));
    const used = new Set(counts.keys());
    const minLevel = headings.length ? Math.min(...headings.map(h => Number(h.tagName.slice(1)))) : 1;
    const links = [];
    function offset() {
        const top = (header ? header.offsetHeight : 64) + 24;
        document.body.style.setProperty('--toc-top', top + 'px');
        const extra = innerWidth <= 768 && mobile ? mobile.offsetHeight + 12 : 0;
        document.body.style.setProperty('--article-scroll-offset', top + extra + 'px');
        return top + extra;
    }
    headings.forEach((heading, index) => {
        if (!heading.id || counts.get(heading.id) > 1) {
            let id = 'article-section-' + (index + 1);
            while (used.has(id)) id += '-section';
            heading.id = id;
            used.add(id);
        }
        lists.forEach(list => {
            const link = document.createElement('a');
            link.className = 'toc-link';
            const depth = Number(heading.tagName.slice(1)) - minLevel;
            link.classList.toggle('is-top-level', depth === 0);
            link.dataset.depth = depth;
            link.href = '#' + encodeURIComponent(heading.id);
            link.style.paddingLeft = 12 + Math.min(Number(heading.tagName.slice(1)) - minLevel, 4) * 12 + 'px';
            link.textContent = heading.textContent.trim() || '未命名小节';
            link.addEventListener('click', event => {
                event.preventDefault();
                mobileToc.open = false;
                offset();
                heading.scrollIntoView({ behavior: reduced.matches ? 'auto' : 'smooth', block: 'start' });
                history.replaceState(null, '', link.getAttribute('href'));
                heading.setAttribute('tabindex', '-1');
                heading.focus({ preventScroll: true });
            });
            list.append(link);
            links.push({ heading, link });
        });
    });
    mobile.hidden = false;
    mobileToc.hidden = !headings.length;
    document.getElementById('article-toc-empty').hidden = !!headings.length;
    let queued = false, activeHeading = null;
    function update() {
        queued = false;
        const top = offset();
        const bounds = content.getBoundingClientRect();
        const viewport = Math.max(1, innerHeight - top - 24);
        const distance = Math.max(1, bounds.height - viewport);
        const percent = bounds.height <= viewport
            ? (bounds.bottom <= innerHeight - 24 ? 100 : 0)
            : Math.round(Math.max(0, Math.min(1, (top - bounds.top) / distance)) * 100);
        if (actions) actions.hidden = percent < 100 || scrollY <= 0;
        ['article', 'mobile'].forEach(prefix => {
            const progress = document.getElementById(prefix + '-reading-progress');
            progress.value = percent;
            progress.textContent = percent + '%';
            document.getElementById(prefix + '-reading-percent').textContent = percent + '%';
        });
        let current = headings[0];
        headings.forEach(heading => { if (heading.getBoundingClientRect().top <= top + 1) current = heading; });
        if (percent === 100) current = headings[headings.length - 1];
        if (current !== activeHeading) {
            activeHeading = current;
            links.forEach(({ heading, link }) => {
                const active = heading === current;
                link.classList.toggle('is-active', active);
                if (active) link.setAttribute('aria-current', 'location');
                else link.removeAttribute('aria-current');
            });
            revealCurrent();
        }
    }
    function revealCurrent() {
        lists.forEach(list => {
            const link = list.querySelector('.is-active');
            if (!link || !list.clientHeight) return;
            const item = link.getBoundingClientRect(), box = list.getBoundingClientRect();
            if (item.top < box.top) list.scrollTop -= box.top - item.top;
            else if (item.bottom > box.bottom) list.scrollTop += item.bottom - box.bottom;
        });
    }
    function schedule() {
        if (!queued) { queued = true; requestAnimationFrame(update); }
    }
    function restoreHash() {
        try {
            const id = decodeURIComponent(location.hash.slice(1));
            const heading = headings.find(h => h.id === id);
            if (heading) {
                offset();
                heading.scrollIntoView({ behavior: 'auto', block: 'start' });
            }
        } catch (_) {}
        schedule();
    }
    addEventListener('scroll', schedule, { passive: true });
    addEventListener('resize', schedule);
    addEventListener('load', restoreHash, { once: true });
    addEventListener('hashchange', restoreHash);
    mobileToc.addEventListener('toggle', revealCurrent);
    if (typeof ResizeObserver === 'function') {
        const observer = new ResizeObserver(schedule);
        observer.observe(content);
        if (header) observer.observe(header);
        observer.observe(mobile);
    }
    update();
    restoreHash();
})();
