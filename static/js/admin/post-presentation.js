(() => {
    const get = id => document.getElementById(id);
    const input = get("coverFile");
    const preview = get("coverPreview");
    const remove = get("coverRemove");
    const original = preview.getAttribute("src") || "";
    let objectURL = "";

    function show(url) {
        if (objectURL) URL.revokeObjectURL(objectURL);
        objectURL = url.startsWith("blob:") ? url : "";
        preview.hidden = !url;
        if (url) preview.src = url;
        else preview.removeAttribute("src");
    }

    function reset(value) {
        input.value = "";
        remove.value = value;
        show(value === "1" ? "" : original);
    }

    input.addEventListener("change", () => {
        const file = input.files[0];
        if (!file) {
            show(remove.value === "1" ? "" : original);
            return;
        }
        if (!["image/jpeg", "image/png", "image/webp"].includes(file.type) || !file.size || file.size > 5 * 1024 * 1024) {
            reset(remove.value);
            Swal.fire("封面无法使用", "请选择 5 MB 以内的 JPG、PNG 或 WebP 图片。", "error");
            return;
        }
        remove.value = "0";
        show(URL.createObjectURL(file));
    });
    get("coverClear").addEventListener("click", () => reset("1"));
    get("coverReset").addEventListener("click", () => reset("0"));
})();
