(() => {
    const content = document.querySelector('.about-body');
    const card = document.querySelector('.about-toc');
    if (!content || !card) return;
    const list = document.getElementById('about-toc-links');
    const progress = document.getElementById('about-reading-progress');
    const percentLabel = document.getElementById('about-reading-percent');
    const header = document.querySelector('.site-header');
    const reduced = window.matchMedia('(prefers-reduced-motion: reduce)');
    const headings = [...content.querySelectorAll('h1,h2,h3,h4,h5,h6')];
    const idCounts = new Map();
    document.querySelectorAll('[id]').forEach(node => idCounts.set(node.id, (idCounts.get(node.id) || 0) + 1));
    const used = new Set(idCounts.keys());
    const minLevel = headings.length ? Math.min(...headings.map(h => Number(h.tagName.slice(1)))) : 1;
    const links = headings.map((heading, index) => {
        if (!heading.id || idCounts.get(heading.id) > 1) {
            let id = 'about-section-' + (index + 1);
            while (used.has(id)) id += '-section';
            heading.id = id;
            used.add(id);
        }
        const link = document.createElement('a');
        link.href = '#' + encodeURIComponent(heading.id);
        link.textContent = heading.textContent.trim() || '未命名小节';
        link.className = 'about-toc-link';
        link.style.setProperty('--toc-indent', Math.min(Number(heading.tagName.slice(1)) - minLevel, 4) * 12 + 'px');
        link.addEventListener('click', event => {
            event.preventDefault();
            history.replaceState(null, '', link.getAttribute('href'));
            heading.scrollIntoView({ behavior: reduced.matches ? 'instant' : 'smooth', block: 'start' });
            heading.setAttribute('tabindex', '-1');
            heading.focus({ preventScroll: true });
        });
        list.append(link);
        return link;
    });
    if (!headings.length) list.hidden = true;
    card.hidden = false;
    let queued = false, activeIndex = -1;
    function update() {
        queued = false;
        const offset = (header ? header.offsetHeight : 64) + 36;
        content.style.setProperty('--about-reading-offset', offset + 'px');
        const box = content.getBoundingClientRect();
        const visibleHeight = Math.max(1, window.innerHeight - offset - 24);
        const distance = Math.max(1, box.height - visibleHeight);
        const percent = Math.round(Math.min(1, Math.max(0, (offset - box.top) / distance)) * 100);
        progress.value = percent;
        progress.textContent = percent + '%';
        percentLabel.textContent = percent + '%';
        let next = headings.length ? 0 : -1;
        headings.forEach((heading, index) => {
            if (heading.getBoundingClientRect().top <= offset + 1) next = index;
        });
        if (percent === 100 && headings.length) next = headings.length - 1;
        if (next !== activeIndex) {
            activeIndex = next;
            links.forEach((link, index) => {
                link.classList.toggle('is-active', index === next);
                if (index === next) link.setAttribute('aria-current', 'location');
                else link.removeAttribute('aria-current');
            });
            const current = links[next];
            if (current) {
                const item = current.getBoundingClientRect(), bounds = list.getBoundingClientRect();
                if (item.top < bounds.top) list.scrollTop -= bounds.top - item.top;
                else if (item.bottom > bounds.bottom) list.scrollTop += item.bottom - bounds.bottom;
            }
        }
    }
    function schedule() {
        if (!queued) { queued = true; requestAnimationFrame(update); }
    }
    window.addEventListener('scroll', schedule, { passive: true });
    window.addEventListener('resize', schedule);
    window.addEventListener('load', schedule);
    if (typeof ResizeObserver === 'function') new ResizeObserver(schedule).observe(content);
    update();
    try {
        const id = decodeURIComponent(location.hash.slice(1));
        const target = headings.find(heading => heading.id === id);
        if (target) target.scrollIntoView({ block: 'start' });
    } catch (_) {}
})();
