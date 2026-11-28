(() => {
    const host = document.getElementById('articleEditor');
    if (!host) return;
    const content = document.getElementById('articleContent');
    const modeSelect = document.getElementById('articleEditorMode');
    const status = document.getElementById('articleEditorStatus');
    const modes = ['wysiwyg', 'ir', 'sv'];
    const modeKey = 'admin_article_editor_mode';
    const original = content.value;
    let editor, ready = false, changed = false, uploads = 0;
    let preferred = 'wysiwyg';
    try {
        const saved = localStorage.getItem(modeKey);
        if (modes.includes(saved)) preferred = saved;
    } catch (_) {}
    modeSelect.value = preferred;
    function message(text) {
        status.textContent = text;
        status.hidden = !text;
    }
    // Avoid rewriting historic Markdown merely by opening an article.
    function getValue() {
        if (!ready || !changed) return content.value;
        return editor.getValue();
    }
    function syncMode() {
        if (!ready) return;
        modeSelect.value = editor.getCurrentMode();
        try { localStorage.setItem(modeKey, modeSelect.value); } catch (_) {}
    }
    window.ArticleEditor = {
        getValue,
        canSubmit() {
            if (!ready) { message('编辑器尚未加载完成，请稍候；加载失败时请刷新页面重试。'); return false; }
            if (uploads || editor.isUploading()) { message('图片正在上传，请等待完成后再保存。'); return false; }
            content.value = getValue();
            return true;
        }
    };
    const loadTimeout = setTimeout(() => {
        if (!ready) message('编辑器加载失败，请刷新页面重试。当前文章内容未更改。');
    }, 15000);
    if (typeof window.Vditor !== 'function') {
        clearTimeout(loadTimeout);
        message('编辑器加载失败，请刷新页面重试。当前文章内容未更改。');
        return;
    }
    async function upload(files) {
        uploads++;
        modeSelect.disabled = true;
        try {
            for (const file of files) {
                if (!['image/png', 'image/jpeg', 'image/gif', 'image/webp'].includes(file.type)) throw new Error('仅支持 PNG/JPG/GIF/WebP 图片。');
                if (file.size > 5 * 1024 * 1024) throw new Error('图片不能超过 5 MB。');
                const data = new FormData();
                data.append('file', file);
                const result = await AdminCommon.request('/admin/api/images/upload', 'POST', data);
                if (result.code !== 200 || !result.url) throw new Error(result.msg || '图片上传失败，请重试。');
                const url = new URL(result.url, window.location.origin);
                if (!['http:', 'https:'].includes(url.protocol)) throw new Error('图片地址无效。');
                const alt = file.name.replace(/\.[^.]+$/, '').replace(/[\[\]\\\r\n]/g, '');
                const dest = result.url.replace(/[<>\s()]/g, char => '%' + char.charCodeAt(0).toString(16).toUpperCase());
                editor.insertMD('![' + alt + '](' + dest + ')\n');
                changed = true;
                content.value = editor.getValue();
            }
            message('');
            return null;
        } catch (error) {
            message(error.message || '图片上传失败，请重试。');
            // Vditor interprets handler return text as HTML; render our message
            // through textContent and return only a fixed, safe error string.
            return '图片上传失败';
        } finally {
            uploads--;
            modeSelect.disabled = !ready || uploads > 0;
        }
    }
    try {
        editor = new Vditor(host, {
            cdn: host.dataset.assets, lang: 'zh_CN', mode: preferred,
            value: original, cache: { enable: false },
            height: Math.max(420, window.innerHeight - 230),
            minHeight: 420, placeholder: '开始编写正文…',
            toolbar: ['headings', 'bold', 'italic', 'strike', '|', 'list', 'ordered-list', 'check',
                '|', 'quote', 'code', 'inline-code', 'link', 'upload', 'table', 'line',
                '|', 'undo', 'redo', '|', 'both', 'fullscreen', 'edit-mode'],
            counter: { enable: true, type: 'text' },
            preview: {
                mode: 'both', actions: [],
                theme: { current: 'light', path: host.dataset.assets + '/dist/css/content-theme' },
                markdown: { autoSpace: false, fixTermTypo: false, sanitize: true },
                hljs: { enable: true, style: 'github' }
            },
            upload: { accept: 'image/png,image/jpeg,image/gif,image/webp', max: 5 * 1024 * 1024, handler: upload },
            input(value) { changed = true; content.value = value; syncMode(); },
            after() {
                ready = true;
                clearTimeout(loadTimeout);
                modeSelect.disabled = false;
                message('');
                const baseline = editor.getValue();
                // Native switches/shortcuts may normalize Markdown. Remember
                // mode changes without treating format normalization as edits.
                host.addEventListener('keyup', syncMode);
                host.addEventListener('click', () => queueMicrotask(syncMode));
                host.addEventListener('input', () => {
                    if (editor.getValue() !== baseline) changed = true;
                });
            }
        });
    } catch (_) {
        clearTimeout(loadTimeout);
        message('编辑器加载失败，请刷新页面重试。当前文章内容未更改。');
    }
    modeSelect.addEventListener('change', () => {
        if (!ready || uploads) return;
        const target = modeSelect.value;
        if (!modes.includes(target)) return;
        // Vditor 4.0.1 exposes switching through its native toolbar buttons.
        // Reuse their conversion and undo handling instead of recreating editors.
        const button = host.querySelector('button[data-mode="' + target + '"]');
        if (!button) { syncMode(); message('切换模式失败，请刷新后重试。'); return; }
        const eventName = navigator.userAgent.includes('iPhone') ? 'touchstart' : 'click';
        button.dispatchEvent(new Event(eventName, { bubbles: true, cancelable: true }));
        syncMode();
    });
    window.addEventListener('resize', () => {
        if (ready && !host.classList.contains('vditor--fullscreen')) {
            host.style.height = Math.max(420, window.innerHeight - 230) + 'px';
        }
    });
})();
