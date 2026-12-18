(() => {
    const form = document.getElementById('smtpForm');
    const fields = document.getElementById('smtpFields');
    const state = document.getElementById('smtpState');
    const status = document.getElementById('smtpMessage');
    const save = document.getElementById('smtpSave');
    const test = document.getElementById('smtpTest');
    let busy = false, loaded = false, loading = false;
    function message(text, success = false) {
        status.textContent = text;
        status.hidden = !text;
        status.style.color = success ? '#15803d' : '#b91c1c';
    }
    async function request(path, method, data) {
        const headers = {};
        const token = localStorage.getItem('admin_token');
        if (token) headers.Authorization = 'Bearer ' + token;
        if (data) headers['Content-Type'] = 'application/json';
        const response = await fetch(path, { method, headers, body: data ? JSON.stringify(data) : undefined });
        const result = await response.json();
        if (response.status === 401) { window.location.href = '/admin/login'; throw new Error('请重新登录'); }
        if (!response.ok || result.code !== 200) throw new Error(result.msg || '操作失败，请稍后重试。');
        return result;
    }
    async function load() {
        const result = await request('/admin/api/mail/settings', 'GET');
        const data = result.data;
        document.getElementById('smtpEnabled').checked = data.enabled;
        ['Host', 'Port', 'Username', 'From', 'Mode'].forEach(name => { document.getElementById('smtp' + name).value = data[name.toLowerCase()] || ''; });
        document.getElementById('smtpPassword').value = '';
        document.getElementById('smtpPasswordHint').textContent = data.password_unreadable ? '无法解密' : data.has_password ? '已保存，留空沿用' : '未设置';
        state.textContent = data.password_unreadable ? '授权码无法解密' : data.ready ? '已启用' : data.enabled ? '配置不完整' : '未启用';
        if (data.password_unreadable) message('授权码密文仍在。请先恢复升级前的应用密钥；只有找不到原密钥时才需要重新填写授权码。');
        loaded = true;
        fields.disabled = false;
        return data;
    }
    async function perform(button, action) {
        if (busy || !loaded) return;
        busy = true;
        const label = button.textContent;
        fields.disabled = true;
        button.textContent = '处理中…';
        message('');
        try { await action(); }
        catch (error) { message(error.message || '请求失败，请稍后重试。'); }
        finally { busy = false; fields.disabled = false; button.textContent = label; }
    }
    function currentConfig() {
        const data = { enabled: document.getElementById('smtpEnabled').checked };
        ['Host', 'Port', 'Username', 'From', 'Mode', 'Password'].forEach(name => { data[name.toLowerCase()] = document.getElementById('smtp' + name).value; });
        return data;
    }
    form.addEventListener('submit', async event => {
        event.preventDefault();
        if (!form.reportValidity()) return;
        const data = currentConfig();
        data.current_password = document.getElementById('smtpCurrentPassword').value;
        await perform(save, async () => {
            await request('/admin/api/mail/settings', 'PUT', data);
            document.getElementById('smtpCurrentPassword').value = '';
            document.getElementById('smtpPassword').value = '';
            const saved = await load();
            if (!saved.password_unreadable) message('邮件配置已保存，立即生效。可发送测试邮件检查投递。', true);
        });
    });
    test.addEventListener('click', async () => {
        const email = document.getElementById('smtpTestEmail');
        const password = document.getElementById('smtpCurrentPassword');
        if (!email.value.trim()) { email.focus(); message('请填写测试收件邮箱。'); return; }
        if (!form.reportValidity()) return;
        const config = currentConfig();
        await perform(test, async () => {
            await request('/admin/api/mail/test', 'POST', { email: email.value.trim(), current_password: password.value, config });
            message('测试邮件已发送，请检查收件箱和垃圾邮件。当前配置尚未通过此测试保存，确认后点击「保存邮件配置」。', true);
        });
    });
    async function ensureLoaded() {
        if (loaded || loading) return;
        loading = true;
        state.textContent = '读取中…';
        message('');
        try { await load(); }
        catch (error) { state.textContent = '读取失败，请重新打开此标签重试'; message(error.message); }
        finally { loading = false; }
    }
    document.addEventListener('settings:tabchange', event => {
        if (event.detail.tab === 'mail') ensureLoaded();
    });
    if (!document.getElementById('mailSettings').hidden) ensureLoaded();
})();
