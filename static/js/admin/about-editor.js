(() => {
    const host = document.getElementById('aboutBodyEditor');
    if (!host) return;
    const source = document.getElementById('aboutBodySource');
    const status = document.getElementById('aboutBodyStatus');
    let editor, loading = false, ready = false, changed = false, started = false;
    function message(value) {
        status.textContent = value;
        status.hidden = !value;
    }
    window.AboutBodyEditor = {
        canSubmit() {
            if (loading) {
                message('编辑器正在加载，请稍候再保存。');
                return false;
            }
            // Keep the exact saved Markdown until the user edits it.
            if (ready && changed) source.value = editor.getValue();
            return true;
        }
    };
    async function initialize() {
        if (started || host.closest('[hidden]') !== host || !source.getClientRects().length) return;
        started = true;
        loading = true;
        message('正在加载 Markdown 编辑器…');
        let timer;
        function fallback() {
            clearTimeout(timer);
            loading = false;
            ready = false;
            host.hidden = true;
            source.hidden = false;
            message('预览编辑器暂时无法加载，可以继续在文本框中编辑 Markdown 并保存。');
        }
        timer = setTimeout(fallback, 15000);
        try {
            const assets = host.dataset.assets;
            if (typeof window.Vditor !== 'function') {
                const css = document.createElement('link');
                css.rel = 'stylesheet';
                css.href = assets + '/dist/index.css';
                document.head.append(css);
                await new Promise((resolve, reject) => {
                    const script = document.createElement('script');
                    script.src = assets + '/dist/index.min.js';
                    script.onload = resolve;
                    script.onerror = reject;
                    document.head.append(script);
                });
            }
            // A timeout leaves the plain-text editor active.
            if (!loading) return;
            host.hidden = false;
            editor = new Vditor(host, {
                cdn: assets, lang: 'zh_CN', mode: 'sv',
                value: source.value, cache: { enable: false },
                height: 440, minHeight: 320,
                placeholder: '## 关于我\n\n写下你的经历、技术方向和兴趣爱好…',
                toolbar: ['headings', 'bold', 'italic', '|', 'list', 'ordered-list', 'check',
                    '|', 'quote', 'code', 'inline-code', 'link', 'table', 'line',
                    '|', 'undo', 'redo', '|', 'both', 'fullscreen'],
                preview: {
                    mode: 'both', actions: [],
                    theme: { current: 'light', path: assets + '/dist/css/content-theme' },
                    markdown: { autoSpace: false, fixTermTypo: false, sanitize: true },
                    hljs: { enable: false }
                },
                input(value) {
                    if (!ready) return;
                    changed = true;
                    source.value = value;
                },
                after() {
                    if (!loading) return;
                    clearTimeout(timer);
                    ready = true;
                    loading = false;
                    source.hidden = true;
                    const input = host.querySelector('.vditor-sv');
                    if (input) input.setAttribute('aria-label', '关于页 Markdown 正文');
                    message('');
                }
            });
        } catch (_) {
            fallback();
        }
    }
    // Global settings hide the profile panel initially; initialize at its real width.
    document.addEventListener('settings:tabchange', initialize);
    initialize();
})();
