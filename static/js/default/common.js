(function (window, document) {
    "use strict";

    if (!window || !document) {
        return;
    }

    window.DefaultCommon = window.DefaultCommon || {
        ready: function (callback) {
            if (typeof callback !== "function") {
                return;
            }
            if (document.readyState === "loading") {
                document.addEventListener("DOMContentLoaded", callback, { once: true });
                return;
            }
            callback();
        },
        safeHighlight: function () {
            if (window.hljs && typeof window.hljs.highlightAll === "function") {
                window.hljs.highlightAll();
                return true;
            }
            return false;
        }
    };
})(window, document);
