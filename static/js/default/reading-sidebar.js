(() => {
    const sidebar = document.querySelector('.journal-sidebar');
    const header = document.querySelector('.site-header');
    if (!sidebar || !header) return;
    const slot = document.createElement('div');
    slot.className = 'reading-sidebar-slot';
    sidebar.before(slot);
    slot.append(sidebar);
    let queued = false;
    function update() {
        queued = false;
        const top = header.offsetHeight + 24;
        document.body.style.setProperty('--reading-sidebar-top', top + 'px');
        const desktop = window.innerWidth > 768;
        const bounds = slot.getBoundingClientRect();
        sidebar.style.setProperty('--reading-sidebar-left', bounds.left + 'px');
        sidebar.style.setProperty('--reading-sidebar-width', bounds.width + 'px');
        sidebar.classList.toggle('is-pinned', desktop && bounds.top <= top);
        slot.style.height = desktop ? sidebar.offsetHeight + 'px' : '';
    }
    function schedule() {
        if (!queued) {
            queued = true;
            requestAnimationFrame(update);
        }
    }
    update();
    window.addEventListener('scroll', schedule, { passive: true });
    window.addEventListener('resize', schedule);
    window.addEventListener('load', schedule);
    if (typeof ResizeObserver === 'function') {
        const observer = new ResizeObserver(schedule);
        observer.observe(header);
        [...sidebar.children].forEach(section => observer.observe(section));
    }
})();
