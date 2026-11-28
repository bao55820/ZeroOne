/* Classification and column pages share forms and APIs. */
(() => {
    const field = id => document.getElementById(id);
    const root = field('treeRoot'), tabs = field('taxTabs'), drawer = field('taxDrawer'), form = field('taxForm');
    const management = document.querySelector('.tax-page').dataset.taxonomyMode === 'classifications';
    const params = new URLSearchParams(location.search);
    let selectedID = params.has('classification_id') ? Number(params.get('classification_id')) : null;
    let groups = [], loose = [], editing, initial = '', returnFocus, busy = false, closing = false;
    const pendingVisibility = new Set();
    const esc = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
    const allColumns = () => groups.flatMap(g => g.columns).concat(loose);
    const find = (type,id) => (type === 'classification' ? groups : allColumns()).find(x => Number(x.id) === Number(id));
    const choices = () => groups.concat(loose.length ? [{id:0,name:'未分类',columns:loose}] : []);
    const current = () => choices().find(g => Number(g.id) === selectedID);
    const notify = message => { field('taxNotice').textContent = message; };
    const createButton = () => root.querySelector('.tax-add-button');
    const addRow = (type,id = 0) => {
        const label = type === 'classification' ? '分类' : '专栏';
        return `<div class="tax-add-row"><button type="button" class="tax-add-button tax-create-${type}" data-action="create-${type}" data-id="${id}" title="新建${label}" aria-label="新建${label}"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14"/></svg></button></div>`;
    };
    async function request(url,method,data) {
        const result = await AdminCommon.request(url,method,data);
        if (result.code !== 200) throw new Error(result.msg || '操作失败，请稍后重试。');
        return result.data;
    }
    function restoreFocus() {
        const replacement = [...document.querySelectorAll('[data-action]')].find(el => el.dataset.action === returnFocus?.dataset.action && el.dataset.type === returnFocus?.dataset.type && el.dataset.id === returnFocus?.dataset.id);
        (returnFocus?.isConnected ? returnFocus : replacement || createButton() || tabs?.querySelector('[aria-selected="true"]') || root).focus();
    }
    function rowActions(type, item) {
        const classification = type === 'classification';
        const label = classification ? '分类' : '专栏';
        const edit = !classification && (item.orphaned || !Number(item.classification_id ?? item.nav_id)) ? '选择分类' : `编辑${label}`;
        const button = (action, text, icon) => {
            const name = esc(`${text}「${item.name}」`);
            return `<button type="button" class="tax-action tax-action-${action}" data-action="${action}" data-type="${type}" data-id="${item.id}" title="${name}" aria-label="${name}"><i class="fas ${icon}" aria-hidden="true"></i></button>`;
        };
        return button('edit', edit, 'fa-pen') + button('delete', `删除${label}`, 'fa-trash-alt');
    }
    function visibilitySwitch(type, item) {
        return `<input type="checkbox" role="switch" class="tax-switch" data-action="visibility" data-type="${type}" data-id="${item.id}" aria-label="${esc(item.name)}在前台展示" ${item.show ? 'checked' : ''} ${pendingVisibility.has(`${type}:${item.id}`) ? 'disabled' : ''}>`;
    }
    function renderManagement() {
        root.innerHTML = `<section class="tax-detail">${groups.length ? `<div role="table" aria-label="分类管理"><div class="tax-table-heading" role="row"><span role="columnheader">分类名称</span><span role="columnheader">专栏数量</span><span role="columnheader">前台展示</span><span role="columnheader">操作</span></div>${groups.map(g => `<div class="tax-column" data-classification="${g.id}" role="row"><div class="tax-identity" role="cell"><span class="tax-name" title="${esc(g.name)}">${esc(g.name)}</span></div><div role="cell"><a class="tax-articles" href="/admin/tree?classification_id=${g.id}" aria-label="管理${esc(g.name)}的专栏">${g.columns.length} 个专栏</a></div><div role="cell">${visibilitySwitch('classification',g)}</div><div class="tax-actions" role="cell">${rowActions('classification',g)}</div></div>`).join('')}</div>` : '<div class="tax-empty"><h2>还没有分类</h2><p>点击上方「新建分类」，开始整理专栏。</p></div>'}</section>`;
        if (!groups.length) root.querySelector('.tax-empty p').textContent = '点击下方「＋」，添加分类。';
        root.querySelector('.tax-detail').insertAdjacentHTML('beforeend',addRow('classification'));
    }
    function renderColumns() {
        const group = current();
        root.setAttribute('role','tabpanel'); root.tabIndex = 0;
        if (group) { root.setAttribute('aria-labelledby','taxTab-' + group.id); root.removeAttribute('aria-label'); }
        else { root.removeAttribute('aria-labelledby'); root.setAttribute('aria-label','专栏'); }
        if (!group) { root.innerHTML = '<div class="tax-empty"><h2>还没有分类</h2><p>先创建分类，再在对应的 tab 中添加专栏。</p><a class="tax-link" href="/admin/classifications?create=classification">新建分类</a></div>'; return; }
        root.innerHTML = `<section class="tax-detail">${group.columns.length ? `<div role="table" aria-label="${esc(group.name)}的专栏"><div class="tax-table-heading" role="row"><span role="columnheader">专栏名称</span><span role="columnheader">文章数</span><span role="columnheader">前台展示</span><span role="columnheader">操作</span></div>${group.columns.map(c => `<div class="tax-column" data-column="${c.id}" role="row"><div class="tax-identity" role="cell"><span class="tax-name" title="${esc(c.name)}">${esc(c.name)}</span>${c.orphaned ? '<span class="tax-orphan">分类缺失</span>' : ''}</div><div role="cell"><a class="tax-articles" href="/admin/post/list?cid=${c.id}">${c.article_count || 0} 篇文章</a></div><div role="cell">${visibilitySwitch('column',c)}</div><div class="tax-actions" role="cell">${rowActions('column',c)}</div></div>`).join('')}</div>` : '<div class="tax-empty"><h2>暂无专栏</h2><p>在当前分类下新建专栏，开始整理内容。</p></div>'}</section>`;
        if (!group.columns.length) root.querySelector('.tax-empty p').textContent = '点击下方「＋」，为当前分类添加专栏。';
        root.querySelector('.tax-detail').insertAdjacentHTML('beforeend',addRow('column',group.id));
    }
    function render() {
        if (management) { renderManagement(); return; }
        if (!current()) selectedID = Number(choices()[0]?.id ?? 0);
        tabs.innerHTML = choices().map(g => `<button type="button" class="post-tab ${Number(g.id) === selectedID ? 'active' : ''}" id="taxTab-${g.id}" title="${esc(g.name)}" role="tab" aria-controls="treeRoot" aria-selected="${Number(g.id) === selectedID}" tabindex="${Number(g.id) === selectedID ? 0 : -1}" data-action="select-classification" data-id="${g.id}"><span class="tax-tab-name">${esc(g.name)}</span><span class="tab-count" aria-label="${g.columns.length} 个专栏">${g.columns.length}</span></button>`).join('');
        tabs.hidden = !choices().length;
        renderColumns();
    }
    function select(id,focus = false) {
        selectedID = Number(id); notify(''); render();
        const url = new URL(location.href); url.searchParams.set('classification_id',selectedID);
        url.searchParams.delete('create'); url.searchParams.delete('edit'); url.searchParams.delete('id');
        history.replaceState({},'',url.pathname + url.search);
        const tab = field('taxTab-' + selectedID);
        if (focus) tab?.focus();
        tab?.scrollIntoView({block:'nearest',inline:'nearest'});
    }
    async function load() {
        root.setAttribute('aria-busy','true');
        try {
            const data = await request('/admin/api/tree');
            groups = data.categoryGroups || data.navs || []; groups.forEach(g => { g.columns ||= []; });
            loose = data.unclassifiedColumns || data.unmountedColumns || [];
            render(); return true;
        } catch (error) { root.innerHTML = `<div class="tax-empty"><p>${esc(error.message)}</p><button class="tax-link" data-action="reload">重新加载</button></div>`; notify('加载失败，可重新加载。'); return false; }
        finally { root.setAttribute('aria-busy','false'); }
    }
    const snapshot = () => JSON.stringify({name:field('taxName').value,classification:field('taxClassification').value,show:field('taxShow').checked});
    function open(type,item = null,membership = selectedID) {
        returnFocus = document.activeElement; editing = {type,id:item?.id}; form.reset();
        const label = type === 'classification' ? '分类' : '专栏';
        field('taxDrawerKind').textContent = label; field('taxDrawerTitle').textContent = (item ? '编辑' : '新建') + label;
        field('taxNameLabel').textContent = label + '名称'; field('taxName').value = item?.name || '';
        field('taxShow').checked = item ? !!item.show : true;
        field('taxClassification').innerHTML = '<option value="0">暂不分类</option>' + groups.map(g => `<option value="${g.id}">${esc(g.name)}</option>`).join('');
        field('taxClassification').value = String(item ? item.classification_id ?? item.nav_id ?? 0 : membership ?? 0);
        if (!field('taxClassification').value) field('taxClassification').value = '0';
        field('taxClassificationField').hidden = type !== 'column';
        field('taxShowField').hidden = type !== 'classification'; field('taxFormError').textContent = '';
        initial = snapshot(); drawer.showModal(); field('taxName').focus();
    }
    function confirm(title,text,label = '确认删除',danger = false) {
        return new Promise(resolve => {
            const dialog = document.createElement('dialog'); dialog.className = 'tax-confirm'; dialog.setAttribute('aria-labelledby','taxConfirmTitle');
            dialog.innerHTML = `<form method="dialog"><h2 id="taxConfirmTitle">${esc(title)}</h2><p>${esc(text)}</p><div class="tax-confirm-actions"><button class="btn btn-secondary" value="cancel">取消</button><button class="btn ${danger ? 'btn-danger' : 'btn-primary'}" value="confirm">${esc(label)}</button></div></form>`;
            document.body.append(dialog); dialog.addEventListener('close',() => { const ok = dialog.returnValue === 'confirm'; dialog.remove(); resolve(ok); },{once:true});
            dialog.showModal(); dialog.querySelector('[value="cancel"]').focus();
        });
    }
    async function close() {
        if (busy || closing) return; closing = true;
        try { if (snapshot() !== initial && !await confirm('放弃未保存的修改？','关闭后，本次输入不会保存。','放弃修改')) return; drawer.close(); restoreFocus(); }
        finally { closing = false; }
    }
    form.addEventListener('submit',async event => {
        event.preventDefault(); if (busy) return;
        const name = field('taxName').value.trim(); if (!name) { field('taxFormError').textContent = '请填写名称。'; field('taxName').focus(); return; }
        busy = true; field('taxSave').disabled = true; field('taxSave').textContent = '保存中…';
        const creating = !editing.id, endpoint = editing.type === 'classification' ? 'nav' : 'category';
        const oldIDs = new Set(groups.map(g => g.id)), membership = Number(field('taxClassification').value);
        try {
            const payload = {name,classification_id:membership,show:field('taxShow').checked};
            // Older clients still use the description field; retain stored values when editing.
            if (editing.type === 'column' && !creating) payload.desc = find('column',editing.id)?.desc || '';
            const result = await request(`/admin/api/${endpoint}/${editing.id || 'create'}`,creating ? 'POST' : 'PUT',payload);
            drawer.close();
            const refreshed = await load();
            if (refreshed && creating && editing.type === 'classification') {
                const newID = result?.id ?? groups.find(g => !oldIDs.has(g.id) && g.name === name)?.id;
                if (newID) {
                    restoreFocus(); notify('分类已创建。');
                    const link = document.createElement('a');
                    link.className = 'tax-link'; link.href = '/admin/tree?classification_id=' + newID; link.textContent = '管理专栏';
                    field('taxNotice').append(' ',link);
                    return;
                }
            } else if (refreshed && editing.type === 'column' && (creating || membership !== selectedID)) {
                select(membership,true);
            }
            restoreFocus(); notify(refreshed ? '保存成功。' : '已保存，列表刷新失败，请重新加载。');
        } catch (error) { field('taxFormError').textContent = error.message; }
        finally { busy = false; field('taxSave').disabled = false; field('taxSave').textContent = '保存'; }
    });
    drawer.addEventListener('cancel',event => { event.preventDefault(); close(); });
    document.addEventListener('click',async event => {
        const button = event.target.closest('[data-action]'); if (!button || button.disabled) return;
        const {action,type} = button.dataset, id = Number(button.dataset.id), item = find(type,id);
        if (action === 'select-classification') select(id,true);
        if (action === 'create-classification') open('classification');
        if (action === 'create-column') open('column',null,id);
        if (action === 'edit' && item) open(type,item);
        if (action === 'close-drawer') close();
        if (action === 'reload') load();
        if (action === 'delete' && item) {
            if (type === 'classification' && item.columns.length) {
                if (await confirm('请先转移专栏',`「${item.name}」下仍有 ${item.columns.length} 个专栏，请先更换它们的所属分类。`,'转移专栏')) location.href = `/admin/tree?classification_id=${id}&edit=column&id=${item.columns[0].id}`;
                return;
            }
            if (type === 'column' && item.article_count > 0) {
                if (await confirm('请先转移文章',`「${item.name}」下仍有 ${item.article_count} 篇文章，请先调整文章的所属专栏。`,'查看文章')) location.href = `/admin/post/list?cid=${id}`;
                return;
            }
            if (!await confirm(`删除「${item.name}」？`,type === 'column' && item.tags?.length ? '此专栏的标签将转为全局标签。删除后无法恢复。' : '删除后无法恢复。','确认删除',true)) return;
            button.disabled = true;
            try { await request(`/admin/api/${type === 'classification' ? 'nav' : 'category'}/${id}`,'DELETE'); const refreshed = await load(); if (refreshed && !management) select(selectedID,true); notify(refreshed ? '删除成功。' : '已删除，列表刷新失败，请重新加载。'); (createButton() || root).focus(); }
            catch (error) { notify(error.message); button.disabled = false; }
        }
    });
    root.addEventListener('change',async event => {
        const toggle = event.target; if (toggle.dataset.action !== 'visibility') return;
        const {type,id} = toggle.dataset, item = find(type,id), key = `${type}:${id}`;
        if (!item || pendingVisibility.has(key)) return;
        const show = toggle.checked, classification = type === 'classification';
        pendingVisibility.add(key);
        toggle.disabled = true;
        try {
            await request(classification ? `/admin/api/nav/${id}` : `/admin/api/category/${id}/visibility`,'PUT',classification ? {name:item.name,show} : {show});
            item.show = show;
            const currentItem = find(type,id);
            if (currentItem) currentItem.show = show;
            notify('前台展示设置已更新。');
        } catch (error) { notify(error.message); }
        finally {
            pendingVisibility.delete(key);
            const currentToggle = root.querySelector(`[data-action="visibility"][data-type="${type}"][data-id="${id}"]`);
            if (currentToggle) {
                currentToggle.checked = find(type,id)?.show ?? item.show;
                currentToggle.disabled = false;
            }
        }
    });
    tabs?.addEventListener('keydown',event => {
        const list = [...tabs.querySelectorAll('[role="tab"]')], i = list.indexOf(event.target); if (i < 0) return;
        const next = {ArrowRight:(i + 1) % list.length,ArrowLeft:(i + list.length - 1) % list.length,Home:0,End:list.length - 1}[event.key];
        if (next !== undefined) { event.preventDefault(); select(list[next].dataset.id,true); }
    });
    load().then(ok => {
        if (!ok) return;
        const type = params.get('edit') || params.get('create'); if (!['classification','column'].includes(type)) return;
        const item = params.has('edit') ? find(type,params.get('id')) : null;
        if (params.has('edit') && !item) { notify('分类或专栏不存在。'); return; }
        if (management && type === 'column') { location.href = '/admin/tree?' + params.toString(); return; }
        if (type === 'column' && item) select(item.classification_id ?? item.nav_id ?? 0);
        open(type,item);
    });
})();
