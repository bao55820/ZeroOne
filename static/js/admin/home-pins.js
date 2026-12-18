(() => {
    const get = id => document.getElementById(id);
    const open = get('openHomePins'), dialog = get('homePinsDialog'), close = get('closeHomePins');
    const list = get('homePinsList'), status = get('homePinsStatus'), retry = get('retryHomePins');
    const endpoint = '/admin/api/articles/home-pins';
    let busy = false, items = [];

    function render(focusID, direction) {
        list.replaceChildren();
        for (const [index, item] of items.entries()) {
            const row = document.createElement('li'), title = document.createElement('span');
            const controls = document.createElement('div');
            title.textContent = item.title || '（无标题）';
            controls.className = 'home-pins-controls';
            for (const [action, label, offset] of [['up', '上移', -1], ['down', '下移', 1]]) {
                const button = document.createElement('button');
                button.type = 'button';
                button.className = 'btn btn-secondary btn-sm';
                button.textContent = label;
                button.setAttribute('aria-label', label + '：' + title.textContent);
                const neighbor = items[index + offset];
                button.disabled = !neighbor;
                if (neighbor) button.addEventListener('click', () => move(item.id, neighbor.id, action));
                if (item.id === focusID && !button.disabled) button.dataset.focus = action;
                controls.append(button);
            }
            row.append(title, controls);
            list.append(row);
        }
        if (focusID && dialog.open) {
            (list.querySelector(`[data-focus="${direction}"]`) || list.querySelector('[data-focus]') || close).focus();
        }
    }

    async function load(note = '', focusID, direction) {
        if (busy) return;
        busy = true;
        retry.hidden = true;
        list.setAttribute('aria-busy', 'true');
        list.replaceChildren();
        status.textContent = '正在读取置顶文章…';
        try {
            const result = await AdminCommon.request(endpoint);
            if (result.code !== 200 || !Array.isArray(result.data)) throw new Error(result.msg || '读取置顶列表失败');
            items = result.data;
            render(focusID, direction);
            status.textContent = note || (items.length ? `${items.length} 篇置顶文章` : '还没有置顶文章。可在文章列表中开启置顶。');
        } catch (error) {
            items = [];
            status.textContent = error.message;
            retry.hidden = false;
        } finally {
            list.removeAttribute('aria-busy');
            busy = false;
        }
    }

    async function move(id, neighbor, direction) {
        if (busy) return;
        busy = true;
        list.setAttribute('aria-busy', 'true');
        status.textContent = '正在保存顺序…';
        let failure = '';
        try {
            const result = await AdminCommon.request(endpoint + '/move', 'POST', {id, neighbor_id: neighbor, direction});
            if (result.code !== 200 || !Array.isArray(result.data)) throw new Error(result.msg || '保存排序失败');
            items = result.data;
            render(id, direction);
            status.textContent = '置顶顺序已保存';
        } catch (error) {
            failure = error.message;
        } finally {
            busy = false;
            list.removeAttribute('aria-busy');
        }
        if (failure) load(failure, id, direction);
    }

    open.addEventListener('click', () => { dialog.showModal(); load(); });
    close.addEventListener('click', () => dialog.close());
    retry.addEventListener('click', () => load());
})();
