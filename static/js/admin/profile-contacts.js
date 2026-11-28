(() => {
    const list = document.getElementById('socialLinksList');
    const bookmarks = document.getElementById('bookmarkLinksList');
    const field = document.getElementById('socialLinksJson');
    if (!list || !bookmarks || !field) return;
    const platforms = { xiaohongshu: '小红书', bilibili: 'B站', wechat: '微信', qq: 'QQ', douyin: '抖音', weibo: '微博', zhihu: '知乎', juejin: '掘金', csdn: 'CSDN', github: 'GitHub', telegram: 'Telegram', x: 'X', email: '邮箱' };
    const mainSave = document.getElementById('aboutSave');
    let entries = [], serial = 0, parseError = false, initialized = false, saving = false, uploading = false, resolving = false;
    let editing = null, original = '', returnFocus = null, metadata = null, autoName = '';
    const dialog = document.createElement('dialog');
    dialog.className = 'contact-dialog';
    dialog.setAttribute('aria-labelledby', 'contactDialogTitle');
    dialog.innerHTML = `
        <form id="contactEntryForm">
            <div class="contact-dialog-heading"><h2 id="contactDialogTitle"></h2><button type="button" class="btn contact-close" data-cancel aria-label="关闭表单">×</button></div>
            <div class="contact-dialog-body">
                <div class="form-group" id="contactTypeField"><label class="form-label" for="contactType">平台</label><select class="form-control" id="contactType"></select></div>
                <div class="form-group"><label class="form-label" for="contactName" id="contactNameLabel">名称</label><input class="form-control" id="contactName" maxlength="80"></div>
                <div class="form-group" id="contactURLField"><label class="form-label" for="contactURL" id="contactURLLabel">平台链接</label><input class="form-control" id="contactURL" maxlength="2048" placeholder="https://..."></div>
                <div class="form-group" id="contactQRField" hidden>
                    <label class="form-label" for="contactQR">微信二维码</label>
                    <div class="contact-qr-controls"><input class="form-control" id="contactQR" maxlength="2048" placeholder="图片地址，或点击上传"><button type="button" class="btn btn-outline-primary" id="contactUpload">上传图片</button></div>
                    <input type="file" id="contactQRFile" accept="image/png,image/jpeg,image/gif,image/webp" hidden>
                    <img id="contactQRPreview" class="contact-qr-preview" alt="微信二维码预览" hidden>
                    <small class="contact-hint">支持 JPG / PNG / GIF / WebP，最大 5 MB。</small>
                </div>
                <label class="social-visibility contact-form-visibility"><input type="checkbox" id="contactVisible" role="switch" checked><span>在前台显示</span></label>
                <p class="contact-message" id="contactEntryStatus" role="status" hidden></p>
                <div class="contact-discard" id="contactDiscard" hidden><p>尚未保存，确定放弃本次修改？</p><button type="button" class="btn btn-secondary" id="contactKeep">继续填写</button><button type="button" class="btn social-delete" id="contactDiscardConfirm">放弃修改</button></div>
            </div>
            <div class="contact-dialog-footer"><button type="button" class="btn btn-secondary" data-cancel>取消</button><button type="submit" class="btn btn-primary" id="contactEntrySave">保存</button></div>
        </form>`;
    document.body.append(dialog);
    const $ = id => dialog.querySelector('#' + id);
    const form = $('contactEntryForm'), type = $('contactType'), name = $('contactName');
    const url = $('contactURL'), qr = $('contactQR'), visible = $('contactVisible');
    Object.entries(platforms).forEach(([value, label]) => type.add(new Option(label, value)));
    type.add(new Option('收藏链接', 'custom'));
    function status(message, inDialog = false) {
        const target = inDialog ? $('contactEntryStatus') : document.getElementById('socialLinksStatus');
        target.textContent = message || '';
        target.hidden = !message;
    }
    function inferType(raw) {
        try {
            const address = new URL(raw), host = address.hostname.toLowerCase();
            if (address.protocol === 'mailto:') return 'email';
            if (host === 'github.com' || host.endsWith('.github.com')) return 'github';
            if (host === 'bilibili.com' || host.endsWith('.bilibili.com') || host === 'b23.tv') return 'bilibili';
            if (host === 'xiaohongshu.com' || host.endsWith('.xiaohongshu.com') || host === 'xhslink.com') return 'xiaohongshu';
        } catch (_) {}
        return 'custom';
    }
    function normalize(link) {
        const text = (a, b) => typeof (link[a] ?? link[b]) === 'string' ? (link[a] ?? link[b]).trim() : '';
        const address = text('url', 'URL');
        const platform = text('type', 'Type').toLowerCase() || inferType(address);
        return { key: ++serial, type: platform, name: text('name', 'Name'), url: platform === 'email' ? address.replace(/^mailto:/i, '') : address, qr_code: text('qr_code', 'QRCode'), hidden: Boolean(link.hidden ?? link.Hidden) };
    }
    function encode(items) {
        return JSON.stringify(items.map(({type, name, url, qr_code, hidden}) => ({type, name, url, qr_code, hidden})));
    }
    function sync() { if (!parseError) field.value = encode(entries); }
    function busy() { return saving || uploading || resolving; }
    function locked() { return parseError || busy() || window.aboutSaving; }
    function controls() {
        [list, bookmarks].forEach(group => group.querySelectorAll('button,input').forEach(control => {
            control.disabled = Boolean(locked()) || control.dataset.edge === 'true';
        }));
        document.querySelectorAll('.about-contact-setting button[onclick]').forEach(button => { button.disabled = Boolean(locked()); });
        mainSave.disabled = Boolean(locked());
        form.querySelectorAll('button,input,select').forEach(control => { control.disabled = busy(); });
        url.disabled = busy() || type.value === 'wechat';
        qr.disabled = busy() || type.value !== 'wechat';
        $('contactEntrySave').textContent = saving ? '保存中…' : resolving ? '识别中…' : '保存';
        $('contactUpload').textContent = uploading ? '上传中…' : '上传图片';
        dialog.setAttribute('aria-busy', String(busy()));
    }
    function focusRow(key, action = 'edit') {
        const row = document.querySelector(`.social-link-row[data-key="${key}"]`);
        (row?.querySelector(`[data-action="${action}"]`) || returnFocus?.closest('section')?.querySelector('button[onclick]') || document.querySelector('.about-contact-setting button[onclick]'))?.focus();
    }
    function render() {
        [list, bookmarks].forEach((group, index) => {
            group.replaceChildren();
            const items = entries.filter(entry => (entry.type === 'custom') === Boolean(index));
            items.forEach((entry, position) => {
                const row = document.createElement('li');
                row.className = 'social-link-row' + (entry.hidden ? ' is-hidden' : '');
                row.dataset.key = entry.key;
                row.innerHTML = `<span class="social-entry-number" aria-hidden="true">${position + 1}.</span><div class="social-entry-summary"><div class="social-entry-label"><span class="social-entry-name"></span></div><span class="social-entry-address"></span></div>
                    <div class="social-row-actions"><label class="social-visibility"><input type="checkbox" role="switch" data-action="visible"><span class="social-visible-label"></span></label>
                    <button type="button" class="btn" data-action="up" title="上移">↑</button><button type="button" class="btn" data-action="down" title="下移">↓</button>
                    <button type="button" class="btn" data-action="edit">编辑</button><button type="button" class="btn social-delete" data-action="remove">删除</button></div>`;
                const label = entry.name || platforms[entry.type] || '收藏链接';
                const summary = row.querySelector('.social-entry-summary');
                row.querySelector('.social-entry-name').textContent = label;
                row.querySelector('.social-entry-name').title = label;
                const address = row.querySelector('.social-entry-address');
                address.textContent = entry.type === 'wechat' ? (entry.qr_code ? '微信二维码' : '未设置二维码') : (entry.url || '仅显示名称');
                address.title = entry.type === 'wechat' ? '微信二维码' : entry.url;
                if (entry.type !== 'custom' && label !== platforms[entry.type]) {
                    const badge = document.createElement('small');
                    badge.className = 'social-entry-platform';
                    badge.textContent = platforms[entry.type] || entry.type;
                    row.querySelector('.social-entry-label').append(badge);
                }
                if (entry.type === 'wechat' && /^(https?:\/\/|\/upload\/images\/)/i.test(entry.qr_code)) {
                    const image = document.createElement('img');
                    image.className = 'social-entry-qr';
                    image.alt = '微信二维码';
                    image.src = entry.qr_code;
                    image.addEventListener('error', () => image.remove());
                    summary.prepend(image);
                }
                const toggle = row.querySelector('input');
                toggle.checked = !entry.hidden;
                toggle.setAttribute('aria-label', '在前台显示' + label);
                row.querySelector('.social-visible-label').textContent = entry.hidden ? '隐藏' : '显示';
                ['up', 'down'].forEach(action => {
                    const button = row.querySelector(`[data-action="${action}"]`);
                    button.dataset.edge = String(action === 'up' ? position === 0 : position === items.length - 1);
                    button.setAttribute('aria-label', (action === 'up' ? '上移' : '下移') + label);
                });
                group.append(row);
            });
            document.getElementById(index ? 'bookmarkLinksEmpty' : 'socialLinksEmpty').hidden = items.length !== 0;
        });
        sync();
        controls();
    }
    async function persist(next, inDialog = false) {
        if (locked()) return false;
        saving = true;
        status('', inDialog);
        controls();
        try {
            const data = new FormData();
            data.set('id', document.querySelector('#aboutForm input[name="id"]').value);
            data.set('bilibili_url', encode(next));
            const response = await AdminCommon.request('/admin/api/settings', 'PUT', data);
            if (response.code !== 200) throw new Error(response.msg || '保存失败，请稍后重试。');
            entries = next;
            render();
            status('已保存');
            return true;
        } catch (error) {
            status(error.message || '网络请求失败，请稍后重试。', inDialog);
            return false;
        } finally {
            saving = false;
            controls();
        }
    }
    async function listAction(event) {
        const control = event.target.closest('[data-action]');
        const row = control?.closest('.social-link-row');
        if (!row || locked() || dialog.open) return;
        const entry = entries.find(item => item.key === Number(row.dataset.key));
        if (!entry) return;
        const action = control.dataset.action;
        if (action === 'edit') return open(entry, entry.type === 'custom', control);
        let next = entries.map(item => ({...item}));
        if (action === 'remove') next = next.filter(item => item.key !== entry.key);
        else if (action === 'visible') {
            // Keep the saved state on screen until the request succeeds.
            const checked = control.checked;
            control.checked = !entry.hidden;
            next.find(item => item.key === entry.key).hidden = !checked;
        } else {
            const items = next.filter(item => (item.type === 'custom') === (entry.type === 'custom'));
            const position = items.findIndex(item => item.key === entry.key);
            const neighbor = items[position + (action === 'up' ? -1 : 1)];
            if (!neighbor) return;
            const a = next.findIndex(item => item.key === entry.key), b = next.findIndex(item => item.key === neighbor.key);
            [next[a], next[b]] = [next[b], next[a]];
        }
        returnFocus = control;
        const fallback = row.nextElementSibling?.dataset.key || row.previousElementSibling?.dataset.key;
        if (await persist(next)) focusRow(action === 'remove' ? fallback : entry.key, action === 'visible' ? 'visible' : action);
    }
    [list, bookmarks].forEach(group => {
        group.addEventListener('click', event => { if (event.target.closest('button')) listAction(event); });
        group.addEventListener('change', listAction);
    });
    function draft() {
        return { key: editing?.key || serial + 1, type: type.value, name: name.value.trim(), url: url.value.trim().replace(type.value === 'email' ? /^mailto:/i : /$^/, ''), qr_code: qr.value.trim(), hidden: !visible.checked };
    }
    function updateFields() {
        const bookmark = type.value === 'custom', wechat = type.value === 'wechat', email = type.value === 'email';
        $('contactTypeField').hidden = bookmark;
        $('contactURLField').hidden = wechat;
        $('contactQRField').hidden = !wechat;
        $('contactNameLabel').textContent = bookmark ? '网站名称' : '名称（可选）';
        name.placeholder = bookmark ? '留空自动识别网站名称' : (platforms[type.value] || '平台') + '（名称可选）';
        $('contactURLLabel').textContent = bookmark ? '网站地址' : email ? '邮箱地址' : '平台链接（可选）';
        // Email is validated after stripping the legacy mailto: prefix.
        url.type = email ? 'text' : 'url';
        url.inputMode = email ? 'email' : 'url';
        url.required = (bookmark || email) && visible.checked;
        url.disabled = wechat;
        qr.required = wechat && visible.checked;
        qr.disabled = !wechat;
        const image = $('contactQRPreview');
        image.hidden = true;
        if (wechat && /^(https?:\/\/|\/upload\/images\/)/i.test(qr.value.trim())) {
            image.src = qr.value.trim();
            if (image.complete && image.naturalWidth > 0) image.hidden = false;
        } else image.removeAttribute('src');
    }
    function open(entry, bookmark, trigger) {
        if (locked() || dialog.open) return;
        if (!entry && entries.length >= 32) {
            status('联系方式和收藏链接最多共添加 32 项。');
            return;
        }
        editing = entry || null;
        returnFocus = trigger || document.activeElement;
        form.reset();
        type.value = entry?.type || (bookmark ? 'custom' : 'xiaohongshu');
        if (!type.value) {
            type.add(new Option(entry.type, entry.type));
            type.value = entry.type;
        }
        name.value = entry?.name || '';
        url.value = entry?.url || '';
        qr.value = entry?.qr_code || '';
        visible.checked = !entry?.hidden;
        autoName = '';
        status('', true);
        $('contactDiscard').hidden = true;
        $('contactDialogTitle').textContent = (entry ? '编辑' : '添加') + (bookmark ? '收藏链接' : '联系方式');
        controls();
        updateFields();
        original = encode([draft()]);
        dialog.showModal();
        (bookmark ? url : type).focus();
    }
    function close() {
        metadata?.abort();
        metadata = null;
        dialog.close();
        if (editing) focusRow(editing.key);
        else returnFocus?.focus();
    }
    function cancel() {
        if (busy()) return;
        if (encode([draft()]) !== original) {
            $('contactDiscard').hidden = false;
            $('contactKeep').focus();
        } else close();
    }
    dialog.querySelectorAll('[data-cancel]').forEach(button => button.addEventListener('click', cancel));
    dialog.addEventListener('cancel', event => { event.preventDefault(); cancel(); });
    let outside = false;
    const isOutside = event => {
        const rect = dialog.getBoundingClientRect();
        return event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom;
    };
    dialog.addEventListener('pointerdown', event => { outside = isOutside(event); });
    dialog.addEventListener('click', event => { if (event.target === dialog && outside && isOutside(event)) cancel(); outside = false; });
    $('contactKeep').addEventListener('click', () => { $('contactDiscard').hidden = true; name.focus(); });
    $('contactDiscardConfirm').addEventListener('click', close);
    $('contactQRPreview').addEventListener('load', () => { $('contactQRPreview').hidden = type.value !== 'wechat'; });
    $('contactQRPreview').addEventListener('error', () => { $('contactQRPreview').hidden = true; });
    form.addEventListener('input', () => { $('contactDiscard').hidden = true; });
    type.addEventListener('change', () => { metadata?.abort(); updateFields(); });
    visible.addEventListener('change', updateFields);
    qr.addEventListener('change', updateFields);
    async function identifyBookmark() {
        metadata?.abort();
        const raw = url.value.trim(), initialName = name.value.trim();
        if (type.value !== 'custom' || !/^https?:\/\//i.test(raw) || !url.checkValidity() || !['', '链接', '收藏链接', autoName].includes(initialName)) return;
        const request = new AbortController();
        metadata = request;
        const timeout = setTimeout(() => request.abort(), 4000);
        try {
            const response = await fetch('/admin/api/bookmarks/metadata?url=' + encodeURIComponent(raw), {signal: request.signal});
            if (!response.ok) return;
            const data = await response.json();
            if (metadata !== request || !dialog.open || saving || type.value !== 'custom' || url.value.trim() !== raw || name.value.trim() !== initialName) return;
            if (typeof data.name === 'string' && data.name) { name.value = Array.from(data.name).slice(0, 80).join(''); autoName = name.value; }
        } catch (_) { /* A manual name remains available when lookup fails. */ }
        finally { clearTimeout(timeout); }
    }
    url.addEventListener('input', () => metadata?.abort());
    name.addEventListener('input', () => metadata?.abort());
    url.addEventListener('change', identifyBookmark);
    $('contactUpload').addEventListener('click', () => $('contactQRFile').click());
    $('contactQRFile').addEventListener('change', async event => {
        const file = event.target.files?.[0];
        if (!file || locked()) return;
        if (!file.size || file.size > 5 * 1024 * 1024 || !/\.(png|jpe?g|gif|webp)$/i.test(file.name)) {
            status('请选择 5 MB 以内的 JPG、PNG、GIF 或 WebP 图片。', true);
            event.target.value = '';
            return;
        }
        uploading = true;
        controls();
        status('', true);
        try {
            const data = new FormData();
            data.set('file', file);
            const response = await AdminCommon.request('/admin/api/images/upload', 'POST', data);
            if (response.code !== 200 || !response.url) throw new Error(response.msg || '上传失败，请重试。');
            qr.value = response.url;
        } catch (error) { status(error.message || '上传失败，请重试。', true); }
        finally {
            uploading = false;
            event.target.value = '';
            controls();
            updateFields();
        }
    });
    form.addEventListener('submit', async event => {
        event.preventDefault();
        if (locked()) return;
        if (!form.reportValidity()) return;
        if (type.value === 'custom' && /^https?:\/\//i.test(url.value.trim()) && ['', '链接', '收藏链接'].includes(name.value.trim())) {
            resolving = true;
            controls();
            try { await identifyBookmark(); }
            finally { resolving = false; controls(); }
        }
        const item = draft();
        if (item.type === 'email' && !item.hidden && !/^[^\s<>@]+@[^\s<>@]+\.[^\s<>@]+$/.test(item.url)) {
            status('请输入有效的邮箱地址。', true); url.focus(); return;
        }
        if (!item.hidden && item.type !== 'wechat' && item.type !== 'email' && (item.url || item.type === 'custom')) {
            try {
                const address = new URL(item.url);
                if (!['http:', 'https:'].includes(address.protocol) || !address.hostname || address.username || address.password) throw new Error();
            } catch (_) { status('请输入有效的 HTTP / HTTPS 链接。', true); url.focus(); return; }
        }
        // Do not allow a late metadata response to change the saved form.
        metadata?.abort();
        const next = editing ? entries.map(entry => entry.key === editing.key ? item : {...entry}) : [...entries, item];
        if (await persist(next, true)) {
            if (!editing) serial = item.key;
            close();
            focusRow(item.key);
        }
    });
    window.renderSocialLinks = () => {
        if (initialized) return;
        initialized = true;
        const raw = field.value.trim();
        try {
            let parsed = raw ? JSON.parse(raw) : [];
            if (parsed === null) parsed = [];
            if (!Array.isArray(parsed) || parsed.some(link => !link || typeof link !== 'object' || Array.isArray(link))) throw new Error();
            entries = parsed.map(normalize);
        } catch (_) {
            try {
                const address = new URL(raw);
                if (!['http:', 'https:'].includes(address.protocol) || !address.hostname || address.username || address.password) throw new Error();
                entries = [normalize({type: 'bilibili', name: 'B站', url: raw})];
            } catch (_) {
                parseError = true;
                status('原有联系方式格式异常，请修复后保存，避免覆盖原有数据。');
                controls();
                return;
            }
        }
        render();
    };
    window.syncSocialLinks = sync;
    window.addSocialLink = () => open(null, false);
    window.addBookmarkLink = () => open(null, true);
    window.ProfileContactsEditor = { canSubmit: () => !parseError && !busy() && !dialog.open };
})();
