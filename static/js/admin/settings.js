(function () {
    "use strict";
    var form = document.getElementById("settingForm");
    var seoForm = document.getElementById("seoForm");
    var saveButtons = [document.getElementById("setting_save"), document.getElementById("seo_save")];
    var startMarker = "<!-- BLOG_EXT_SETTINGS_START -->";
    var endMarker = "<!-- BLOG_EXT_SETTINGS_END -->";
    var raw = document.getElementById("aboutContentRaw").value || "";
    var start = raw.indexOf(startMarker);
    var end = raw.indexOf(endMarker);
    var config = {};
    var announcement = raw;
    if (start !== -1 && end > start) {
        try {
            config = JSON.parse(raw.slice(start + startMarker.length, end).trim());
            if (!config || typeof config !== "object" || Array.isArray(config)) throw new Error("invalid config");
            announcement = raw.slice(0, start) + raw.slice(end + endMarker.length);
        } catch (error) {
            saveButtons.forEach(function (button) { button.disabled = true; });
            Swal.fire("设置读取失败", "原有扩展设置格式异常，请修复后再保存。", "error");
            return;
        }
    }
    delete config.logo_url;
    document.getElementById("announcementContent").value = announcement.trim();
    document.getElementById("meta_keywords").value = (config.meta_keywords || "").replace(/[\n，]+/g, ",");
    document.getElementById("meta_description").value = config.meta_description || "";
    document.getElementById("analytics_code").value = config.analytics_code || "";
    document.getElementById("page_size").value = config.page_size > 0 ? config.page_size : 10;
    document.getElementById("show_read_count").checked = config.show_read_count === true;

    var preview = document.getElementById("favicon_preview");
    var placeholder = document.getElementById("favicon_placeholder");
    var status = document.getElementById("favicon_status");
    var input = document.getElementById("favicon_file");
    var uploadButton = document.getElementById("favicon_upload");
    var saving = false;
    var uploading = false;
    var savedAnnouncement = announcement.trim();
    function updateSaveButtons() {
        saveButtons.forEach(function (button) { button.disabled = saving || uploading; });
    }
    function setPreview(url) {
        url = (url || "").trim();
        document.getElementById("favicon_url").value = url;
        document.getElementById("favicon_link_input").value = url;
        preview.hidden = true;
        placeholder.hidden = false;
        status.textContent = url ? "正在加载图标预览…" : "";
        status.hidden = !url;
        preview.onload = function () {
            preview.hidden = false;
            placeholder.hidden = true;
            status.textContent = "";
            status.hidden = true;
        };
        preview.onerror = function () {
            preview.hidden = true;
            placeholder.hidden = false;
            status.textContent = "图标无法加载，请检查链接或重新上传。";
            status.hidden = false;
        };
        if (url) preview.src = url;
        else preview.removeAttribute("src");
    }
    setPreview(config.favicon_url || "");
    uploadButton.addEventListener("click", function () { input.click(); });
    document.getElementById("favicon_clear").addEventListener("click", function () {
        input.value = "";
        setPreview("");
    });
    document.getElementById("favicon_link_toggle").addEventListener("click", function () {
        var panel = document.getElementById("favicon_link_panel");
        panel.hidden = !panel.hidden;
        this.setAttribute("aria-expanded", String(!panel.hidden));
        if (!panel.hidden) document.getElementById("favicon_link_input").focus();
    });
    document.getElementById("favicon_link_input").addEventListener("input", function () { setPreview(this.value); });
    input.addEventListener("change", function () {
        var file = input.files && input.files[0];
        if (!file) return;
        if (file.size <= 0 || file.size > 5 * 1024 * 1024) {
            Swal.fire("无法上传", "请选择 5 MB 以内的图片。", "error");
            input.value = "";
            return;
        }
        uploading = true;
        uploadButton.disabled = true;
        updateSaveButtons();
        status.textContent = "上传中…";
        status.hidden = false;
        var data = new FormData();
        data.append("file", file);
        AdminCommon.request("/admin/api/images/upload", "POST", data).then(function (result) {
            if (result.code !== 200 || !result.url) throw new Error(result.msg || "上传失败");
            setPreview(result.url);
        }).catch(function (error) {
            status.textContent = "上传失败，请重试。";
            status.hidden = false;
            Swal.fire("上传失败", error.message || "请稍后重试。", "error");
        }).finally(function () {
            uploading = false;
            uploadButton.disabled = false;
            updateSaveButtons();
            input.value = "";
        });
    });
    function saveSettings(event) {
        event.preventDefault();
        var activeForm = event.currentTarget;
        if (saving || uploading || !activeForm.reportValidity()) return;
        // Both panels share one stored JSON block; merge only this panel's changes
        // into the last successfully saved configuration, preserving other drafts.
        var nextConfig = Object.assign({}, config);
        var text = savedAnnouncement;
        var isBasic = activeForm === form;
        if (isBasic) {
            nextConfig.favicon_url = document.getElementById("favicon_url").value.trim();
            nextConfig.page_size = Number(document.getElementById("page_size").value);
            nextConfig.show_read_count = document.getElementById("show_read_count").checked;
            text = document.getElementById("announcementContent").value.trim();
        } else {
            nextConfig.meta_keywords = document.getElementById("meta_keywords").value.split(/[,\n，]+/).map(function (s) { return s.trim(); }).filter(Boolean).join(",");
            nextConfig.meta_description = document.getElementById("meta_description").value.trim();
            nextConfig.analytics_code = document.getElementById("analytics_code").value;
        }
        delete nextConfig.logo_url;
        var serialized = (text ? text + "\n\n" : "") + startMarker + "\n" + JSON.stringify(nextConfig, null, 2) + "\n" + endMarker;
        var data = new FormData(activeForm);
        data.set("about_content", serialized);
        var saveButton = document.getElementById(isBasic ? "setting_save" : "seo_save");
        saving = true;
        updateSaveButtons();
        saveButton.textContent = "保存中…";
        AdminCommon.request("/admin/api/settings", "PUT", data).then(function (result) {
            if (result.code !== 200) throw new Error(result.msg || "保存失败");
            config = nextConfig;
            savedAnnouncement = text;
            return Swal.fire({ title: "保存成功", text: "设置已更新", icon: "success", timer: 1500, showConfirmButton: false });
        }).catch(function (error) {
            Swal.fire("保存失败", error.message || "请稍后重试。", "error");
        }).finally(function () {
            saving = false;
            updateSaveButtons();
            saveButton.textContent = "保存";
        });
    }
    form.addEventListener("submit", saveSettings);
    seoForm.addEventListener("submit", saveSettings);
})();
