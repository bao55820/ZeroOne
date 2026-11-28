(() => {
    const tabs = Array.from(document.querySelectorAll('[data-setting-tab]'));
    if (!tabs.length) return;
    function select(tab, focus = false) {
        tabs.forEach(item => {
            const selected = item === tab;
            item.setAttribute('aria-selected', String(selected));
            item.tabIndex = selected ? 0 : -1;
            document.getElementById(item.getAttribute('aria-controls')).hidden = !selected;
        });
        // Dismiss any help belonging to a panel that has just been hidden.
        document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
        if (focus) tab.focus();
        const hash = '#' + tab.getAttribute('aria-controls');
        if (window.location.hash !== hash) history.replaceState(null, '', hash);
        document.dispatchEvent(new CustomEvent('settings:tabchange', { detail: { tab: tab.dataset.settingTab } }));
    }
    tabs.forEach((tab, index) => {
        tab.addEventListener('click', () => select(tab));
        tab.addEventListener('keydown', event => {
            let next;
            if (event.key === 'ArrowRight') next = (index + 1) % tabs.length;
            else if (event.key === 'ArrowLeft') next = (index + tabs.length - 1) % tabs.length;
            else if (event.key === 'Home') next = 0;
            else if (event.key === 'End') next = tabs.length - 1;
            else return;
            event.preventDefault();
            select(tabs[next], true);
        });
    });
    function selectFromHash() {
        if (window.location.hash === '#setting-panel-runtime') {
            window.location.replace('/admin/system/runtime');
            return;
        }
        const target = tabs.find(tab => '#' + tab.getAttribute('aria-controls') === window.location.hash);
        if (target) select(target);
    }
    window.addEventListener('hashchange', selectFromHash);
    selectFromHash();
    document.querySelectorAll('a[href="/admin/system/basic#mailSettings"]').forEach(link => {
        link.addEventListener('click', event => {
            event.preventDefault();
            select(tabs.find(tab => tab.dataset.settingTab === 'mail'), true);
        });
    });
})();
