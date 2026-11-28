// Persist only deadlines, never addresses, passwords or verification codes.
window.emailCooldown = function (purpose, endpoint, onChange) {
    const key = 'admin_email_cooldown_' + purpose;
    let deadlines = { send: 0, verify: 0 };
    try {
        const saved = JSON.parse(localStorage.getItem(key));
        if (saved) ['send', 'verify'].forEach(scope => {
            if (Number.isFinite(saved[scope])) deadlines[scope] = saved[scope];
        });
    } catch (_) {}
    function persist() {
        try { localStorage.setItem(key, JSON.stringify(deadlines)); } catch (_) {}
        onChange();
    }
    function apply(seconds, scope = 'send') {
        if (!Number.isFinite(Number(seconds)) || Number(seconds) <= 0) return;
        const until = Date.now() + Number(seconds) * 1000;
        if (scope === 'all' || scope === 'send') deadlines.send = Math.max(deadlines.send, until);
        if (scope === 'all' || scope === 'verify') deadlines.verify = Math.max(deadlines.verify, until);
        persist();
    }
    async function sync() {
        try {
            const headers = {};
            const token = localStorage.getItem('admin_token');
            if (purpose === 'bind' && token) headers.Authorization = 'Bearer ' + token;
            const response = await fetch(endpoint, { headers, cache: 'no-store' });
            const result = await response.json();
            if (!response.ok || result.code !== 200 || !result.data) return;
            apply(result.data.send_retry_after, 'send');
            apply(result.data.verify_retry_after, 'verify');
        } catch (_) {}
    }
    window.addEventListener('storage', event => {
        if (event.key !== key) return;
        try {
            const saved = JSON.parse(event.newValue);
            if (saved) ['send', 'verify'].forEach(scope => {
                if (Number.isFinite(saved[scope])) deadlines[scope] = Math.max(deadlines[scope], saved[scope]);
            });
            onChange();
        } catch (_) {}
    });
    return {
        remaining: scope => Math.max(0, Math.ceil((deadlines[scope] - Date.now()) / 1000)),
        apply, sync,
        clear: () => { deadlines = { send: 0, verify: 0 }; persist(); }
    };
};
