(() => {
    const buttons = document.querySelectorAll('[data-field-help]');
    if (!buttons.length) return;
    const tooltip = document.createElement('div');
    tooltip.id = 'article-field-tooltip';
    tooltip.className = 'article-help-tooltip';
    tooltip.setAttribute('role', 'tooltip');
    tooltip.hidden = true;
    document.body.appendChild(tooltip);
    let active = null, pinned = false, timer;

    function position() {
        if (!active) return;
        const rect = active.getBoundingClientRect();
        const width = tooltip.offsetWidth, height = tooltip.offsetHeight;
        const left = Math.max(12, Math.min(rect.left, window.innerWidth - width - 12));
        const below = rect.bottom + 8;
        const top = below + height <= window.innerHeight - 12 ? below : Math.max(12, rect.top - height - 8);
        tooltip.style.left = left + 'px';
        tooltip.style.top = top + 'px';
    }
    function close() {
        clearTimeout(timer);
        if (active) active.removeAttribute('aria-describedby');
        active = null;
        pinned = false;
        tooltip.hidden = true;
    }
    function open(button, keepOpen = false) {
        clearTimeout(timer);
        if (active !== button) close();
        active = button;
        pinned = keepOpen;
        tooltip.textContent = button.dataset.fieldHelp;
        tooltip.hidden = false;
        button.setAttribute('aria-describedby', tooltip.id);
        position();
    }
    function scheduleClose() {
        if (!pinned) timer = setTimeout(close, 120);
    }
    buttons.forEach(button => {
        button.addEventListener('mouseenter', () => open(button));
        button.addEventListener('mouseleave', scheduleClose);
        button.addEventListener('focus', () => open(button));
        button.addEventListener('blur', close);
        button.addEventListener('click', () => {
            if (active === button && pinned) close();
            else open(button, true);
        });
    });
    tooltip.addEventListener('mouseenter', () => clearTimeout(timer));
    tooltip.addEventListener('mouseleave', scheduleClose);
    document.addEventListener('click', event => {
        if (active && !active.contains(event.target) && !tooltip.contains(event.target)) close();
    });
    document.addEventListener('keydown', event => {
        if (event.key === 'Escape' && active) {
            event.preventDefault();
            close();
        }
    });
    window.addEventListener('resize', position);
    window.addEventListener('scroll', close, true);
})();
