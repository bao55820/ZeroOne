(() => {
    const form = document.getElementById('recoveryForm');
    if (!form) return;
    const identity = document.getElementById('recoveryIdentity');
    const verification = document.getElementById('recoveryVerification');
    const email = document.getElementById('recoveryEmail');
    const captcha = document.getElementById('recoveryCaptcha');
    const image = document.getElementById('recoveryCaptchaImage');
    const submit = document.getElementById('recoverySubmit');
    const change = document.getElementById('recoveryChangeEmail');
    const status = document.getElementById('recoveryMessage');
    let busy = false, target = '';
    const cooldown = window.emailCooldown('reset', '/admin/api/account/recovery/cooldown', updateCooldown);
    function message(text, success = false) {
        status.textContent = text;
        status.hidden = !text;
        status.classList.toggle('success', success);
    }
    function loadCaptcha() { captcha.value = ''; image.src = '/admin/captcha?t=' + Date.now(); }
    image.addEventListener('error', () => message('图形验证码加载失败，请点击图片重试。'));
    document.getElementById('recoveryCaptchaRefresh').addEventListener('click', loadCaptcha);
    function updateCooldown() {
        const seconds = cooldown.remaining(identity.hidden ? 'verify' : 'send');
        submit.disabled = busy || seconds > 0;
        if (!busy) submit.textContent = seconds ? seconds + ' 秒后可' + (identity.hidden ? '重试' : '发送') : (identity.hidden ? '重置密码' : '发送验证码');
    }
    change.addEventListener('click', () => {
        if (busy) return;
        verification.hidden = true;
        verification.disabled = true;
        verification.querySelectorAll('input').forEach(input => { input.value = ''; });
        identity.hidden = false;
        identity.disabled = false;
        target = '';
        message('');
        loadCaptcha();
        updateCooldown();
        email.focus();
    });
    async function request(endpoint, data) {
        const response = await fetch(endpoint, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) });
        const result = await response.json();
        if (!response.ok || result.code !== 200) {
            cooldown.apply(result.retry_after, result.retry_scope);
            const error = new Error(result.msg || '请求失败，请稍后重试。');
            error.codeInvalid = result.code_invalid;
            throw error;
        }
        return result;
    }
    form.addEventListener('submit', async event => {
        event.preventDefault();
        if (busy || cooldown.remaining(identity.hidden ? 'verify' : 'send')) return;
        const sending = !identity.hidden;
        const password = document.getElementById('recoveryPassword').value;
        if (!sending) {
            const invalid = window.passwordFeedback.validate(password);
            if (invalid) { message(invalid); return; }
        }
        if (!sending && password !== document.getElementById('recoveryConfirm').value) { message('两次输入的新密码不一致。'); return; }
        busy = true;
        submit.disabled = true;
        change.disabled = true;
        submit.textContent = sending ? '发送中…' : '重置中…';
        form.querySelectorAll('input').forEach(input => { input.readOnly = true; });
        message('');
        try {
            if (sending) {
                const sentTo = email.value.trim();
                await request('/admin/api/account/recovery/code', { email: sentTo, captcha: captcha.value.trim() });
                target = sentTo;
                cooldown.apply(60);
                identity.hidden = true;
                identity.disabled = true;
                verification.hidden = false;
                verification.disabled = false;
                document.getElementById('recoveryTarget').textContent = '验证码发送至：' + target;
                message('验证码已发送至登录邮箱，请检查收件箱和垃圾邮件。', true);
                document.getElementById('recoveryCode').focus();
            } else {
                const result = await request('/admin/api/account/recovery/reset', { email: target, code: document.getElementById('recoveryCode').value.trim(), new_password: password });
                let successText = '请使用邮箱和新密码登录。';
                if (result.notification === 'sent') successText += ' 账号变更通知已发送，请检查邮箱。';
                if (result.notification === 'failed' || result.notification === 'unavailable') successText += ' 密码已重置，但变更通知未能发送，请检查邮件服务。';
                cooldown.clear();
                localStorage.removeItem('admin_token');
                localStorage.removeItem('admin_remember_login');
                document.cookie = 'admin_token=; path=/; max-age=0';
                document.cookie = 'jwt_token=; path=/; max-age=0';
                form.reset();
                message('密码已重置，' + successText, true);
                try {
                    if (window.Swal) await Swal.fire({ title: '密码已重置', text: successText, icon: 'success', confirmButtonText: '返回登录' });
                } finally { window.location.href = '/admin/login'; }
            }
        } catch (error) {
            if (error.codeInvalid) {
                verification.hidden = true;
                verification.disabled = true;
                verification.querySelectorAll('input').forEach(input => { input.value = ''; });
                identity.hidden = false;
                identity.disabled = false;
                target = '';
                loadCaptcha();
            }
            message(error.message || '请求未完成，请检查网络后重试。');
            if (sending) loadCaptcha();
        } finally {
            busy = false;
            change.disabled = false;
            form.querySelectorAll('input').forEach(input => { input.readOnly = false; });
            updateCooldown();
        }
    });
    loadCaptcha();
    updateCooldown();
    cooldown.sync();
    setInterval(updateCooldown, 1000);
})();
