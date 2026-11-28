(() => {
    const rules = value => {
        if ([...value].length < 12) return '新密码至少需要 12 个字符。';
        if (new TextEncoder().encode(value).length > 72) return '新密码最多 72 字节，中文或表情会占用多个字节。';
        if (!value.trim()) return '新密码不能全部为空白字符。';
        return '';
    };
    window.passwordFeedback = { validate: rules };
    [['newPassword', 'passwordStrength'], ['recoveryPassword', 'recoveryStrength']].forEach(([inputID, hintID]) => {
        const input = document.getElementById(inputID), hint = document.getElementById(hintID);
        if (!input || !hint) return;
        function update() {
            const value = input.value, invalid = value ? rules(value) : '';
            input.setCustomValidity(invalid);
            hint.dataset.level = '';
            if (!value) { hint.textContent = ''; return; }
            if (invalid) { hint.textContent = invalid; hint.dataset.level = 'weak'; return; }
            const prefix = value.slice(0, 6);
            const sequence = /^[0-9]{6}$/.test(prefix) && [...prefix].every((digit, i) => Number(digit) === Number(prefix[0]) + i);
            const common = sequence || /^(.)\1+$/.test(value) || /^(?:password|qwerty|abcdef|111111|000000)/i.test(value);
            const varied = [/[a-z]/, /[A-Z]/, /[0-9]/, /[^a-zA-Z0-9]/].filter(pattern => pattern.test(value)).length;
            const good = !common && ([...value].length >= 16 || varied >= 3);
            hint.textContent = good ? '长度和字符组合较好，请确保不与其他网站重复使用。' : '长度符合要求，建议再加长并避免常见词或重复字符。';
            hint.dataset.level = good ? 'good' : 'weak';
        }
        input.addEventListener('input', update);
        input.form.addEventListener('reset', () => { input.setCustomValidity(''); hint.textContent = ''; hint.dataset.level = ''; });
        update();
    });
})();
