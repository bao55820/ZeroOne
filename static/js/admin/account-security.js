(() => {
    const emailForm = document.getElementById('emailForm');
    const passwordForm = document.getElementById('passwordForm');
    const verification = document.getElementById('bindVerification');
    const send = document.getElementById('bindSend');
    const resend = document.getElementById('bindResend');
    const save = document.getElementById('bindSave');
    const saveLabel = save.textContent;
    const mailReady = emailForm.dataset.mailReady === 'true';
    const direct = !mailReady && emailForm.dataset.verified !== 'true';
    let busy = false, verifiedTarget = '';
    const cooldown = window.emailCooldown('bind', '/admin/api/account/email/cooldown', updateCooldown);
    function message(form, text, success = false) {
        const element = form.querySelector('.security-message');
        element.textContent = text;
        element.hidden = !text;
        element.classList.toggle('success', success);
    }
    function resetVerification() {
        verifiedTarget = '';
        verification.hidden = true;
        verification.disabled = true;
        send.hidden = !mailReady;
        save.hidden = !direct;
        save.disabled = !direct;
        document.getElementById('bindCode').value = '';
    }
    function closePanels() {
        document.querySelectorAll('[data-open]').forEach(button => {
            const panel = document.getElementById(button.dataset.open);
            panel.hidden = true;
            button.setAttribute('aria-expanded', 'false');
            panel.querySelector('form').reset();
            message(panel.querySelector('form'), '');
        });
        // 邮件服务关闭时已验证邮箱不提供降级入口，但仍清空可能残留的表单。
        if (!document.querySelector('[data-open="emailPanel"]')) { emailForm.reset(); message(emailForm, ''); }
        document.querySelectorAll('[data-password]').forEach(button => {
            document.getElementById(button.dataset.password).type = 'password';
            button.textContent = '显示';
            button.setAttribute('aria-pressed', 'false');
            button.setAttribute('aria-label', '显示' + document.getElementById(button.dataset.password).labels[0].textContent);
        });
        resetVerification();
    }
    document.querySelectorAll('[data-open]').forEach(button => {
        button.addEventListener('click', () => {
            if (busy) return;
            const panel = document.getElementById(button.dataset.open);
            const opening = panel.hidden;
            closePanels();
            if (opening) {
                panel.hidden = false;
                button.setAttribute('aria-expanded', 'true');
                panel.querySelector('input').focus();
            }
        });
    });
    document.querySelectorAll('[data-cancel]').forEach(button => {
        button.addEventListener('click', () => {
            if (busy) return;
            closePanels();
            document.querySelector('[data-open="' + button.dataset.cancel + '"]').focus();
        });
    });
    document.getElementById('recoverySetup')?.addEventListener('click', () => {
        const button = document.querySelector('[data-open="emailPanel"]');
        if (document.getElementById('emailPanel').hidden) button.click();
        document.getElementById('bindPassword').focus();
    });
    document.querySelectorAll('[data-password]').forEach(button => {
        button.addEventListener('click', () => {
            const input = document.getElementById(button.dataset.password);
            const visible = input.type === 'password';
            input.type = visible ? 'text' : 'password';
            button.textContent = visible ? '隐藏' : '显示';
            button.setAttribute('aria-pressed', String(visible));
            button.setAttribute('aria-label', (visible ? '隐藏' : '显示') + input.labels[0].textContent);
        });
    });
    function clearLogin() {
        localStorage.removeItem('admin_token');
        localStorage.removeItem('admin_remember_login');
        document.cookie = 'admin_token=; path=/; max-age=0';
        document.cookie = 'jwt_token=; path=/; max-age=0';
    }
    async function request(endpoint, data) {
        const headers = { 'Content-Type': 'application/json' };
        const token = localStorage.getItem('admin_token');
        if (token) headers.Authorization = 'Bearer ' + token;
        const response = await fetch(endpoint, { method: 'POST', headers, body: JSON.stringify(data) });
        const result = await response.json();
        if (response.status === 401) {
            clearLogin();
            window.location.href = '/admin/login';
            throw new Error('登录已失效，请重新登录。');
        }
        if (!response.ok || result.code !== 200) {
            if (endpoint.includes('/account/email/')) {
                cooldown.apply(result.retry_after, result.retry_scope);
                if (result.code_invalid) resetVerification();
            }
            throw new Error(result.msg || '操作失败，请稍后重试。');
        }
        return result;
    }
    function updateCooldown() {
        const remaining = cooldown.remaining('send');
        resend.disabled = busy || remaining > 0;
        send.disabled = busy || remaining > 0;
        if (!busy) {
            resend.textContent = remaining ? remaining + ' 秒后重发' : '重新发送';
            send.textContent = remaining ? remaining + ' 秒后可发送' : '发送验证码';
            const verifySeconds = cooldown.remaining('verify');
            save.disabled = verifySeconds > 0 || (!direct && verification.hidden);
            save.textContent = verifySeconds ? verifySeconds + ' 秒后可重试' : saveLabel;
        }
    }
    async function perform(form, button, action) {
        if (busy) return;
        busy = true;
        const label = button.textContent;
        button.disabled = true;
        button.textContent = '处理中…';
        message(form, '');
        form.querySelectorAll('input').forEach(input => { input.readOnly = true; });
        try { await action(); }
        catch (error) { message(form, error.message || '请求未完成，请检查网络后重试。'); }
        finally {
            busy = false;
            button.disabled = false;
            button.textContent = label;
            form.querySelectorAll('input').forEach(input => { input.readOnly = false; });
            updateCooldown();
        }
    }
    async function sendCode() {
        if (busy || cooldown.remaining('send')) return;
        if (!mailReady) {
            message(emailForm, '请先在全局设置中配置邮件服务。');
            return;
        }
        // 重发时无需填写尚未收到的验证码。
        verification.disabled = true;
        const valid = emailForm.reportValidity();
        verification.disabled = verification.hidden;
        if (!valid) return;
        const email = document.getElementById('bindEmail').value.trim();
        const password = document.getElementById('bindPassword').value;
        await perform(emailForm, verification.hidden ? send : resend, async () => {
            await request('/admin/api/account/email/code', { email, current_password: password });
            verifiedTarget = email + '\n' + password;
            cooldown.apply(60);
            verification.hidden = false;
            verification.disabled = false;
            send.hidden = true;
            save.hidden = false;
            save.disabled = false;
            document.getElementById('bindCode').value = '';
            message(emailForm, '验证码已发送，请检查收件箱和垃圾邮件。', true);
            document.getElementById('bindCode').focus();
        });
    }
    send.addEventListener('click', sendCode);
    resend.addEventListener('click', sendCode);
    ['bindEmail', 'bindPassword'].forEach(id => {
        document.getElementById(id).addEventListener('input', () => { resetVerification(); message(emailForm, ''); updateCooldown(); });
    });
    async function reLogin(form, text, result = {}) {
        if (result.notification === 'sent') text += ' 账号变更通知已发送，请检查邮箱。';
        if (result.notification === 'failed' || result.notification === 'unavailable') text += ' 账号已更新，但变更通知未能发送，请检查邮件服务。';
        clearLogin();
        closePanels();
        message(form, text, true);
        try {
            if (window.Swal) await Swal.fire({ title: '修改成功', text, icon: 'success', confirmButtonText: '重新登录', allowOutsideClick: false });
        } finally { window.location.href = '/admin/login'; }
    }
    emailForm.addEventListener('submit', async event => {
        event.preventDefault();
        if (busy || cooldown.remaining('verify')) return;
        const email = document.getElementById('bindEmail').value.trim();
        const password = document.getElementById('bindPassword').value;
        if (direct) {
            const confirmEmail = document.getElementById('bindConfirmEmail').value.trim();
            if (email.toLowerCase() !== confirmEmail.toLowerCase()) { message(emailForm, '两次输入的邮箱不一致。'); return; }
            await perform(emailForm, save, async () => {
                await request('/admin/api/account/email/set', { email, confirm_email: confirmEmail, current_password: password });
                await reLogin(emailForm, '登录邮箱已设置，请使用邮箱和当前密码重新登录。');
            });
            return;
        }
        if (verification.hidden || verifiedTarget !== email + '\n' + password) { message(emailForm, '请先发送并填写邮件验证码。'); return; }
        await perform(emailForm, save, async () => {
            const result = await request('/admin/api/account/email/bind', { email, current_password: password, code: document.getElementById('bindCode').value.trim() });
            await reLogin(emailForm, '请使用邮箱和当前密码重新登录。', result);
        });
    });
    passwordForm.addEventListener('submit', async event => {
        event.preventDefault();
        const password = document.getElementById('newPassword').value;
        const invalid = window.passwordFeedback.validate(password);
        if (invalid) { message(passwordForm, invalid); return; }
        if (password !== document.getElementById('confirmPassword').value) { message(passwordForm, '两次输入的新密码不一致。'); return; }
        await perform(passwordForm, passwordForm.querySelector('[type="submit"]'), async () => {
            const result = await request('/admin/api/change_password', { old_password: document.getElementById('oldPassword').value, new_password: password });
            await reLogin(passwordForm, '请使用新密码重新登录。', result);
        });
    });
    const activityToggle = document.getElementById('activityToggle');
    const activityPanel = document.getElementById('activityPanel');
    const activityList = document.getElementById('activityList');
    const activityMessage = document.getElementById('activityMessage');
    const activityMore = document.getElementById('activityMore');
    const activityRefresh = document.getElementById('activityRefresh');
    let activityBusy = false, activityOffset = 0;
    async function loadActivity(append = false) {
        if (activityBusy) return;
        activityBusy = true;
        activityRefresh.disabled = activityMore.disabled = true;
        activityMessage.hidden = false;
        activityMessage.classList.remove('success');
        activityMessage.textContent = '正在加载登录记录…';
        try {
            const token = localStorage.getItem('admin_token');
            const response = await fetch('/admin/api/account/login-activity?offset=' + (append ? activityOffset : 0),
                { headers: token ? { Authorization: 'Bearer ' + token } : {}, cache: 'no-store' });
            const result = await response.json();
            if (response.status === 401) { clearLogin(); window.location.href = '/admin/login'; return; }
            if (!response.ok || result.code !== 200) throw new Error(result.msg || '加载失败，请重试。');
            if (!append) { activityList.replaceChildren(); activityOffset = 0; }
            for (const item of result.data.items) {
                const row = document.createElement('li');
                row.className = 'security-activity-item';
                const time = document.createElement('time');
                time.dateTime = item.created_at;
                time.textContent = new Date(item.created_at).toLocaleString('zh-CN', { hour12: false });
                const ip = document.createElement('span'); ip.textContent = item.ip;
                const browser = document.createElement('span'); browser.className = 'activity-browser'; browser.textContent = item.browser;
                const resultCell = document.createElement('div'); resultCell.className = 'activity-result';
                const badge = document.createElement('span'); badge.className = 'security-status ' + (item.success ? 'verified' : 'failed');
                badge.textContent = item.current ? '当前登录' : (item.success ? '登录成功' : '登录失败');
                resultCell.append(badge);
                if (!item.success) { const reason = document.createElement('small'); reason.textContent = item.reason; resultCell.append(reason); }
                row.append(time, ip, browser, resultCell); activityList.append(row);
            }
            activityOffset += result.data.items.length;
            activityMore.hidden = !result.data.has_more;
            activityMessage.textContent = activityOffset ? '' : '暂无登录记录，下次登录后会在这里显示。';
            activityMessage.hidden = activityOffset > 0;
        } catch (error) { activityMessage.textContent = error.message || '加载失败，请重试。'; }
        finally { activityBusy = false; activityRefresh.disabled = activityMore.disabled = false; }
    }
    activityToggle.addEventListener('click', () => {
        activityPanel.hidden = !activityPanel.hidden;
        activityToggle.setAttribute('aria-expanded', String(!activityPanel.hidden));
        activityToggle.textContent = activityPanel.hidden ? '查看记录' : '收起记录';
        if (!activityPanel.hidden) loadActivity();
    });
    activityRefresh.addEventListener('click', () => loadActivity());
    activityMore.addEventListener('click', () => loadActivity(true));
    document.getElementById('logoutAll').addEventListener('click', async event => {
        if (busy) return;
        const button = event.currentTarget, status = document.getElementById('logoutMessage');
        busy = true;
        button.disabled = true;
        try {
            const confirmed = window.Swal
                ? (await Swal.fire({ title: '退出全部登录？', text: '当前浏览器与其他浏览器都会退出，需要重新登录。', icon: 'warning', showCancelButton: true, confirmButtonText: '退出全部登录', cancelButtonText: '取消' })).isConfirmed
                : window.confirm('当前浏览器与其他浏览器都会退出，需要重新登录。确定退出全部登录？');
            if (!confirmed) return;
            button.textContent = '正在退出…';
            status.hidden = true;
            await request('/admin/api/account/logout-all', {});
            clearLogin();
            window.location.href = '/admin/login';
        } catch (error) { status.textContent = error.message || '退出失败，请重试。'; status.hidden = false; }
        finally { busy = false; button.disabled = false; button.textContent = '退出全部登录'; }
    });
    updateCooldown();
    cooldown.sync();
    setInterval(updateCooldown, 1000);
})();
