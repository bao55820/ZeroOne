(() => {
    document.querySelectorAll('.profile-bookmark').forEach(link => {
        try {
            const domain = new URL(link.href).hostname.replace(/^www\./, '');
            const destination = link.getAttribute('href');
            const name = link.querySelector('.profile-bookmark-name');
            const originalName = name.textContent.trim();
            link.querySelector('.profile-bookmark-domain').textContent = domain;
            link.title = originalName + '\n' + domain;
            const icon = link.querySelector('.profile-bookmark-icon img');
            fetch('/site/bookmark?url=' + encodeURIComponent(destination)).then(response => {
                if (!response.ok) throw new Error('Website metadata unavailable');
                return response.json();
            }).then(data => {
                if (data.name && ['', '链接', '收藏链接'].includes(originalName)) {
                    name.textContent = data.name;
                    link.title = data.name + '\n' + domain;
                }
                if (data.has_icon && icon) {
                    icon.addEventListener('load', () => {
                        icon.hidden = false;
                        icon.previousElementSibling.setAttribute('hidden', '');
                    });
                    icon.src = '/site/bookmark/icon?url=' + encodeURIComponent(destination);
                }
            }).catch(() => {});
        } catch (_) {}
    });
    const contacts = document.querySelector('.profile-contacts');
    const dialog = document.getElementById('profile-contact-dialog');
    const status = document.getElementById('profile-contact-status');
    const image = document.getElementById('profile-wechat-qr');
    let opener;
    if (contacts && dialog && typeof dialog.showModal === 'function') {
        contacts.addEventListener('click', event => {
            const link = event.target.closest('[data-contact-type]');
            if (!link || !['email', 'wechat'].includes(link.dataset.contactType) ||
                event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
            event.preventDefault();
            opener = link;
            const email = link.dataset.contactType === 'email';
            document.getElementById('profile-contact-title').textContent = link.dataset.contactName;
            document.getElementById('profile-email-panel').hidden = !email;
            document.getElementById('profile-wechat-panel').hidden = email;
            status.textContent = '';
            image.hidden = true;
            image.removeAttribute('src');
            if (email) {
                document.getElementById('profile-email-address').textContent = link.dataset.email;
                document.getElementById('profile-send-email').href = link.href;
            } else {
                status.textContent = '正在加载二维码…';
                image.alt = link.dataset.contactName + '二维码';
                image.src = link.dataset.qrCode;
            }
            dialog.showModal();
        });
        image.addEventListener('load', () => {
            image.hidden = false;
            status.textContent = '';
        });
        image.addEventListener('error', () => {
            image.hidden = true;
            status.textContent = '二维码暂时无法加载，请稍后重试。';
        });
        dialog.querySelector('.profile-dialog-close').addEventListener('click', () => dialog.close());
        dialog.addEventListener('close', () => opener?.focus({ preventScroll: true }));
        dialog.addEventListener('click', event => {
            if (event.target !== dialog) return;
            const box = dialog.getBoundingClientRect();
            if (event.clientX < box.left || event.clientX > box.right ||
                event.clientY < box.top || event.clientY > box.bottom) dialog.close();
        });
        document.getElementById('profile-copy-email').addEventListener('click', async () => {
            const address = document.getElementById('profile-email-address');
            try {
                if (!navigator.clipboard?.writeText) throw new Error('Clipboard unavailable');
                await navigator.clipboard.writeText(address.textContent);
                status.textContent = '邮箱已复制。';
            } catch (_) {
                const selection = window.getSelection();
                const range = document.createRange();
                range.selectNodeContents(address);
                selection.removeAllRanges();
                selection.addRange(range);
                status.textContent = '请复制已选中的邮箱地址。';
            }
        });
    }
    const counter = document.getElementById('profile-visit-count');
    if (counter) {
        fetch('/site/stats', { cache: 'no-store' }).then(response => {
            if (!response.ok) throw new Error('Statistics unavailable');
            return response.json();
        }).then(data => {
            if (Number.isSafeInteger(data.visits) && data.visits >= 0) counter.textContent = data.visits.toLocaleString('zh-CN');
        }).catch(() => {});
    }
})();
