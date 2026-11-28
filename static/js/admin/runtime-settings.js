(() => {
    const panel = document.getElementById('runtimePage');
    if (!panel) return;
    const el = id => document.getElementById(id);
    let loaded = false, busy = false, generated = '';
    const connection = c => `${c.user}@${c.host}:${c.port} / ${c.dbname}`;
    function message(id, text, success = false) {
        const node = el(id);
        node.textContent = text;
        node.hidden = !text;
        node.dataset.success = String(success);
    }
    function testState(state, text) {
        el('mysqlTestState').dataset.state = state;
        el('mysqlTestStateText').textContent = text;
        el('mysqlTestState').removeAttribute('title');
    }
    ['runtimeHost', 'runtimePort', 'runtimeUser', 'runtimeDBName', 'runtimePassword'].forEach(id => {
        el(id).addEventListener('input', () => {
            testState('idle', '配置已修改，请重新测试');
            message('runtimeMySQLMessage', '');
        });
    });
    async function request(path, method = 'GET', data) {
        const headers = {};
        const token = localStorage.getItem('admin_token');
        if (token) headers.Authorization = 'Bearer ' + token;
        if (data) headers['Content-Type'] = 'application/json';
        const response = await fetch('/admin/api/runtime/' + path, {
            method, headers, body: data ? JSON.stringify(data) : undefined
        });
        if (response.status === 401) {
            window.location.href = '/admin/login';
            throw new Error('请重新登录');
        }
        if (response.status === 404) {
            throw new Error('运行环境接口不存在，请重新编译并重启应用，再刷新此页面。');
        }
        if (!response.headers.get('content-type')?.includes('application/json')) {
            throw new Error('运行环境接口返回了页面内容，请确认应用已更新并重启。');
        }
        let result;
        try { result = await response.json(); }
        catch (_) { throw new Error('运行环境接口返回的数据格式不正确，请刷新重试。'); }
        if (!response.ok || result.code !== 200) throw new Error(result.msg || '操作失败，请重试');
        return result;
    }
    function lock(value) {
        busy = value;
        el('runtimeRefresh').disabled = value;
        el('runtimeMySQLFields').disabled = value || !loaded;
        el('runtimeNginxFields').disabled = value || !loaded;
        panel.setAttribute('aria-busy', String(value));
    }
    async function load() {
        const { data } = await request('settings');
        if (!data?.active || !data?.saved || !data?.nginx) {
            throw new Error('运行环境配置数据不完整，请确认应用版本后重试。');
        }
        el('runtimeState').textContent = `应用运行中 · ${data.platform} · ${data.go_version} · 端口 ${data.app_port} · 已运行 ${Math.floor(data.uptime_seconds / 60)} 分钟 · MySQL ${data.database_ok ? '连接正常' : '连接异常'}`;
        el('runtimeActive').textContent = connection(data.active);
        el('runtimeSource').textContent = data.source;
        el('runtimePath').textContent = data.path + '（保存时权限 600）';
        el('runtimeNext').textContent = connection(data.saved) + '；' + data.next_source;
        el('runtimePending').textContent = data.pending ? '已保存配置与当前连接不同，重启应用后生效：./start.sh restart（systemd 部署请重启对应服务）。' : '已保存配置与当前连接一致。';
        if (!loaded) {
            ['Host', 'Port', 'User', 'DBName'].forEach(name => {
                el('runtime' + name).value = data.saved[name.toLowerCase()];
            });
            el('runtimePassword').value = '';
            el('runtimePasswordHint').textContent = data.saved.has_password ? '已保存' : '未设置';
            if (data.mysql_verified_at) {
                const time = new Date(data.mysql_verified_at);
                if (!Number.isNaN(time.getTime())) {
                    testState('success', '上次连接测试通过');
                    el('mysqlTestState').title = '验证时间：' + time.toLocaleString();
                }
            }
            el('nginxDomain').value = data.nginx.domain || '';
            el('nginxPort').value = data.nginx.port;
            el('nginxUploadMB').value = data.nginx.upload_mb;
        }
        loaded = true;
        message('runtimeLoadError', '');
    }
    async function perform(button, messageID, action) {
        if (busy) return;
        const label = button.textContent;
        lock(true);
        button.textContent = '处理中…';
        message(messageID, '');
        try { await action(); }
        catch (error) { message(messageID, error.message || '请求失败，请重试'); }
        finally { lock(false); button.textContent = label; }
    }
    async function refresh() {
        await perform(el('runtimeRefresh'), 'runtimeLoadError', async () => {
            el('runtimeState').textContent = '正在读取运行状态…';
            try { await load(); }
            catch (error) {
                el('runtimeState').textContent = loaded ? '刷新失败，当前显示上次读取的配置。' : '运行状态读取失败，请按下方提示处理后点击刷新。';
                throw error;
            }
        });
    }
    el('runtimeRefresh').addEventListener('click', refresh);
    function mysqlInput() {
        return {
            host: el('runtimeHost').value, port: Number(el('runtimePort').value),
            user: el('runtimeUser').value, dbname: el('runtimeDBName').value,
            password: el('runtimePassword').value,
            current_password: el('runtimeCurrentPassword').value
        };
    }
    el('runtimeTest').addEventListener('click', async () => {
        if (!el('runtimeMySQLForm').reportValidity() || !loaded) return;
        const data = mysqlInput();
        await perform(el('runtimeTest'), 'runtimeMySQLMessage', async () => {
            testState('testing', '测试中…');
            try {
                const result = await request('mysql/test', 'POST', data);
                testState('success', '连接测试通过');
                message('runtimeMySQLMessage', result.msg, true);
            } catch (error) {
                testState('error', '测试未通过');
                throw error;
            }
        });
    });
    el('runtimeMySQLForm').addEventListener('submit', async event => {
        event.preventDefault();
        if (!el('runtimeMySQLForm').reportValidity() || !loaded) return;
        const data = mysqlInput();
        await perform(el('runtimeSave'), 'runtimeMySQLMessage', async () => {
            const result = await request('mysql', 'PUT', data);
            testState('success', '连接测试通过');
            el('runtimePassword').value = '';
            el('runtimeCurrentPassword').value = '';
            el('runtimePasswordHint').textContent = '已保存';
            message('runtimeMySQLMessage', result.msg, true);
            // A failed status refresh must not turn a completed save into a
            // misleading "save failed" message or overwrite unsaved Nginx fields.
            try { await load(); }
            catch (error) { message('runtimeLoadError', '配置已保存，但状态刷新失败：' + error.message); }
        });
    });
    function invalidateNginx() {
        generated = '';
        el('nginxDownload').disabled = true;
        el('nginxPreviewWrap').hidden = true;
        el('nginxPreview').value = '';
        message('runtimeNginxMessage', '');
    }
    ['nginxDomain', 'nginxPort', 'nginxUploadMB'].forEach(id => el(id).addEventListener('input', invalidateNginx));
    el('runtimeNginxForm').addEventListener('submit', async event => {
        event.preventDefault();
        if (!el('runtimeNginxForm').reportValidity() || !loaded) return;
        const data = {
            domain: el('nginxDomain').value, port: Number(el('nginxPort').value),
            upload_mb: Number(el('nginxUploadMB').value)
        };
        await perform(el('nginxGenerate'), 'runtimeNginxMessage', async () => {
            const result = await request('nginx', 'POST', data);
            generated = result.data;
            el('nginxPreview').value = generated.content;
            el('nginxPreviewWrap').hidden = false;
            el('nginxDownload').disabled = false;
            message('runtimeNginxMessage', '配置已生成，参数已保存在本地；下载并部署后才能生效。', true);
        });
    });
    el('nginxDownload').addEventListener('click', () => {
        if (!generated) return;
        const url = URL.createObjectURL(new Blob([generated.content], { type: 'text/plain;charset=utf-8' }));
        const link = document.createElement('a');
        link.href = url;
        link.download = generated.filename || 'zeroone.conf';
        document.body.appendChild(link);
        link.click();
        link.remove();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
    });
    refresh();
})();
