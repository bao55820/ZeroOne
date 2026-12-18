/* static/js/admin/common.js */

const AdminCommon = window.AdminCommon = {
    // 1. 基础请求封装
    async request(url, method = 'GET', data = null) {
        const token = document.cookie.replace(/(?:(?:^|.*;\s*)admin_token\s*\=\s*([^;]*).*$)|^.*$/, "$1") 
                      || localStorage.getItem('admin_token');
        
        const headers = { 'Authorization': 'Bearer ' + token };
        if (data && !(data instanceof FormData)) {
            headers['Content-Type'] = 'application/json';
        }
        
        try {
            const opts = { method, headers };
            if (data) {
                opts.body = (data instanceof FormData) ? data : JSON.stringify(data);
            }

            const res = await fetch(url, opts);
            if (res.status === 401) {
                window.location.href = '/admin/login';
                return { code: 401 };
            }
            try {
                return await res.json();
            } catch (_) {
                if (res.status === 413) return { code: 413, msg: '请求超过反向代理允许的大小（HTTP 413），请缩小图片或检查 Nginx 请求体大小限制。' };
                return { code: res.ok ? 500 : res.status, msg: `服务器未返回有效响应（HTTP ${res.status}），请检查反向代理或应用日志。` };
            }
        } catch (e) {
            console.error("请求失败:", e);
            return { code: 500, msg: "网络请求失败" };
        }
    },

    // 2. 加载分类下拉框
    loadCategories(selectId, currentId = null) {
        const select = document.getElementById(selectId);
        if (!select) return;

        this.request('/admin/api/categories').then(res => {
            select.innerHTML = '<option value="0">请选择分类...</option>';
            const list = (res && res.data) ? res.data : (Array.isArray(res) ? res : []);
            
            if (!list || list.length === 0) {
                const opt = document.createElement('option');
                opt.text = "暂无分类 (请先去添加)";
                select.appendChild(opt);
                return;
            }

            list.forEach(cat => {
                const opt = document.createElement('option');
                opt.value = cat.ID || cat.id;
                opt.text = cat.Name || cat.name;
                if (currentId && (cat.ID == currentId)) opt.selected = true;
                select.appendChild(opt);
            });
        }).catch(err => {
            console.error("分类加载失败", err);
            select.innerHTML = '<option value="0">加载失败 (请刷新)</option>';
        });
    }
};
window.AdminCommon = AdminCommon;

document.getElementById('admin-about')?.addEventListener('click', () => {
    const text = document.getElementById('admin-release-info').textContent.trim();
    if (window.Swal) {
        window.Swal.fire({ icon: 'info', title: '关于零一手记', text, confirmButtonText: '关闭' });
    } else {
        window.alert(text);
    }
});

// Clear only this site's browser caches. Account state, editor drafts and
// verification deadlines are not disposable cache data.
(function () {
    const button = document.getElementById('admin-clear-cache');
    if (!button) return;
    const label = button.querySelector('span');
    let busy = false;

    async function notify(options) {
        if (window.Swal) return Swal.fire(options);
        window.alert(options.text || options.title);
        return { isConfirmed: false };
    }

    button.addEventListener('click', async function () {
        if (busy) return;
        if (!window.isSecureContext) {
            await notify({ icon: 'info', title: '暂时无法清理缓存', text: '请通过 HTTPS 或本机地址访问后台后重试。', confirmButtonText: '知道了' });
            return;
        }
        busy = true;
        button.disabled = true;
        button.setAttribute('aria-busy', 'true');
        label.textContent = '清理中…';
        try {
            const result = await AdminCommon.request('/admin/api/cache/clear', 'POST');
            if (result.code === 401) return;
            if (result.code !== 200) throw new Error(result.msg || '缓存清理失败，请稍后重试。');
            if (window.caches) {
                const names = await window.caches.keys();
                await Promise.all(names.map(name => window.caches.delete(name)));
            }
            const response = await notify({
                icon: 'success', title: '缓存已清理',
                text: '刷新页面可加载最新内容，登录状态已保留。',
                confirmButtonText: '刷新页面', showCancelButton: true,
                cancelButtonText: '暂不刷新'
            });
            if (response.isConfirmed) window.location.reload();
        } catch (error) {
            await notify({ icon: 'error', title: '缓存未完全清理', text: error.message || '请稍后重试。', confirmButtonText: '知道了' });
        } finally {
            busy = false;
            button.disabled = false;
            button.removeAttribute('aria-busy');
            label.textContent = '清理缓存';
        }
    });
})();

// 账号操作统一使用点击展开，兼容触屏与键盘。
(function () {
    const menu = document.querySelector('.admin-user-menu');
    if (!menu) return;
    const trigger = menu.querySelector('.admin-user-trigger');
    const dropdown = menu.querySelector('.admin-user-dropdown');
    if (!trigger || !dropdown) return;

    function setOpen(open) {
        dropdown.hidden = !open;
        trigger.setAttribute('aria-expanded', String(open));
    }

    trigger.addEventListener('click', function () {
        setOpen(dropdown.hidden);
    });
    trigger.addEventListener('keydown', function (event) {
        if (event.key === 'ArrowDown') {
            event.preventDefault();
            setOpen(true);
            dropdown.querySelector('a, button').focus();
        }
    });
    document.addEventListener('click', function (event) {
        if (!menu.contains(event.target)) setOpen(false);
    });
    menu.addEventListener('focusout', function (event) {
        if (!menu.contains(event.relatedTarget)) setOpen(false);
    });
    document.addEventListener('keydown', function (event) {
        if (event.key === 'Escape' && !dropdown.hidden) {
            setOpen(false);
            trigger.focus();
        }
    });
    dropdown.addEventListener('click', function (event) {
        if (event.target.closest('a, button')) setOpen(false);
    });
})();
