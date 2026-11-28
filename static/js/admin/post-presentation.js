(() => {
    const input = document.getElementById("coverFile");
    const preview = document.getElementById("coverPreview");
    const remove = document.getElementById("coverRemove");
    const original = preview.getAttribute("src") || "";
    let local = "";
    function show(url) {
        if (local) URL.revokeObjectURL(local);
        local = url.startsWith("blob:") ? url : "";
        preview.hidden = !url;
        if (url) preview.src = url; else preview.removeAttribute("src");
    }
    input.addEventListener("change", () => {
        const file = input.files[0];
        if (!file) return;
        if (!["image/jpeg","image/png","image/webp"].includes(file.type) || file.size > 5*1024*1024 || !file.size) {
            input.value = "";
            Swal.fire("封面无法使用", "请选择 5MB 以内的 JPG、PNG 或 WebP 图片。", "error");
            return;
        }
        remove.value = "0"; show(URL.createObjectURL(file));
    });
    document.getElementById("coverClear").addEventListener("click", () => { input.value = ""; remove.value = "1"; show(""); });
    document.getElementById("coverReset").addEventListener("click", () => { input.value = ""; remove.value = "0"; show(original); });
})();
