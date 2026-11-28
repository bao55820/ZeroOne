(() => {
    "use strict";
    const $ = id => document.getElementById(id);
    const form = $("homeSettingForm");
    if (!form) return;
    const input = $("heroBackgroundFile"), url = $("heroBackground"), save = $("homeSettingSave");
    const status = $("heroBackgroundStatus"), preview = $("heroBackgroundPreview"), motion = $("heroMotion");
    const dialog = $("heroGallery"), grid = $("heroGalleryGrid"), galleryStatus = $("heroGalleryStatus");
    let localPreview = "", pendingFile = null, defaultMotion = motion.checked, busy = false;
    let selected = "", page = 1, pages = 1, requestID = 0;

    function message(text = "") {
        status.hidden = !text;
        status.textContent = text;
    }
    function showPreview(value, custom) {
        if (localPreview && localPreview !== value) URL.revokeObjectURL(localPreview);
        localPreview = value.startsWith("blob:") ? value : "";
        preview.hidden = !value;
        if (value) preview.src = value;
        else preview.removeAttribute("src");
        $("heroBackgroundKind").textContent = custom ? "自定义 · 静态" : "默认背景";
        if (custom && !motion.disabled) defaultMotion = motion.checked;
        motion.disabled = custom || busy;
        motion.checked = custom ? false : defaultMotion;
        $("heroMotionHint").textContent = custom ? "自定义背景静态展示" : "仅用于默认背景";
    }
    function chooseURL(value) {
        pendingFile = null;
        input.value = "";
        url.value = value;
        showPreview(value, !!value);
        message();
    }
    preview.addEventListener("error", () => message("图片预览加载失败，请检查地址或重新选择图片。"));
    $("heroBackgroundUpload").addEventListener("click", () => input.click());
    input.addEventListener("change", () => {
        const file = input.files[0];
        if (!file) return;
        if (!["image/jpeg", "image/png", "image/webp"].includes(file.type) || !file.size || file.size > 5 * 1024 * 1024) {
            input.value = "";
            message("请选择 5 MB 以内的 JPG、PNG 或 WebP 图片。");
            return;
        }
        pendingFile = file;
        showPreview(URL.createObjectURL(file), true);
        message();
    });
    url.addEventListener("input", () => chooseURL(url.value.trim()));
    $("heroBackgroundReset").addEventListener("click", () => chooseURL(""));
    motion.addEventListener("change", () => { if (!motion.disabled) defaultMotion = motion.checked; });
    showPreview(url.value.trim(), !!url.value.trim());

    function syncSelection() {
        grid.querySelectorAll("button").forEach(item => item.setAttribute("aria-pressed", String(item.dataset.url === selected)));
        $("heroGalleryApply").disabled = !selected;
    }
    async function loadGallery(target) {
        const currentRequest = ++requestID;
        grid.replaceChildren();
        galleryStatus.textContent = "正在加载图库…";
        $("heroGalleryRetry").hidden = true;
        $("heroGalleryPrev").disabled = $("heroGalleryNext").disabled = true;
        $("heroGalleryPage").textContent = "";
        try {
            const result = await AdminCommon.request(`/admin/api/images?page=${target}&page_size=12`, "GET");
            if (currentRequest !== requestID || !dialog.open) return;
            if (result.code !== 200 || !result.data || !Array.isArray(result.data.items)) throw new Error(result.msg || "图库加载失败");
            const data = result.data;
            page = data.page; pages = data.total_pages;
            galleryStatus.textContent = data.items.length ? `共 ${data.total} 张图片` : "图库暂无图片，请先上传背景图片。";
            data.items.forEach(item => {
                const card = document.createElement("button");
                card.type = "button"; card.className = "home-gallery-image"; card.dataset.url = item.url;
                card.title = item.name; card.setAttribute("aria-label", `选择 ${item.name}`);
                const image = document.createElement("img");
                image.src = item.url; image.alt = ""; image.loading = "lazy";
                const caption = document.createElement("span");
                caption.textContent = item.name;
                card.append(image, caption);
                card.addEventListener("click", () => { selected = item.url; syncSelection(); });
                grid.append(card);
            });
            $("heroGalleryPage").textContent = `${page} / ${pages}`;
            $("heroGalleryPrev").disabled = page <= 1;
            $("heroGalleryNext").disabled = page >= pages;
            syncSelection();
        } catch (error) {
            if (currentRequest !== requestID || !dialog.open) return;
            galleryStatus.textContent = error.message || "图库加载失败，请重试";
            $("heroGalleryRetry").hidden = false;
        }
    }
    $("heroGalleryOpen").addEventListener("click", () => {
        selected = pendingFile ? "" : url.value.trim();
        syncSelection();
        dialog.showModal();
        loadGallery(1);
    });
    function closeGallery() { dialog.close(); }
    ["heroGalleryClose", "heroGalleryCancel"].forEach(id => $(id).addEventListener("click", closeGallery));
    dialog.addEventListener("click", event => {
        const rect = dialog.getBoundingClientRect();
        if (event.target === dialog && (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom)) closeGallery();
    });
    dialog.addEventListener("close", () => { ++requestID; $("heroGalleryOpen").focus(); });
    $("heroGalleryPrev").addEventListener("click", () => loadGallery(page - 1));
    $("heroGalleryNext").addEventListener("click", () => loadGallery(page + 1));
    $("heroGalleryRetry").addEventListener("click", () => loadGallery(page));
    $("heroGalleryApply").addEventListener("click", () => {
        if (selected) { chooseURL(selected); closeGallery(); }
    });

    // Upload only on Save; retain a completed upload if saving settings needs a retry.
    form.addEventListener("submit", async event => {
        event.preventDefault();
        if (busy || !form.reportValidity()) return;
        const data = new FormData(form);
        const controls = [...form.querySelectorAll("button, input, textarea, summary")];
        const disabledStates = controls.map(control => control.disabled);
        busy = true;
        controls.forEach(control => { control.disabled = true; });
        save.textContent = "保存中…";
        message();
        try {
            if (pendingFile) {
                const upload = new FormData(); upload.set("file", pendingFile);
                const result = await AdminCommon.request("/admin/api/images/upload", "POST", upload);
                if (result.code !== 200 || !result.url) throw new Error(result.msg || "背景上传失败");
                url.value = result.url;
                pendingFile = null; input.value = "";
                showPreview(result.url, true);
                data.set("hero_background", result.url);
            }
            if (data.get("hero_background")) data.delete("hero_motion");
            const result = await AdminCommon.request("/admin/api/settings", "PUT", data);
            if (result.code !== 200) throw new Error(result.msg || "保存失败");
            Swal.fire({ title: "保存成功", icon: "success", timer: 1500, showConfirmButton: false });
        } catch (error) {
            message(error.message || "保存失败，请重试。");
        } finally {
            busy = false;
            controls.forEach((control, index) => { control.disabled = disabledStates[index]; });
            motion.disabled = !!pendingFile || !!url.value.trim();
            save.textContent = "保存";
        }
    });
    window.addEventListener("pagehide", () => { if (localPreview) URL.revokeObjectURL(localPreview); });
})();
