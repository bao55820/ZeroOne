(() => {
    "use strict";
    const hero = document.querySelector(".welcome");
    const header = document.querySelector(".site-header");
    const reading = document.getElementById("reading");
    if (!hero || !header || !reading) return;
    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)");
    function updateHero() {
        document.body.classList.toggle("is-reading", hero.getBoundingClientRect().bottom <= header.offsetHeight + 1);
    }
    function sizeNavigation() {
        reading.style.scrollMarginTop = header.offsetHeight + "px";
        reading.style.setProperty("--home-sidebar-top", header.offsetHeight + 24 + "px");
        updateHero();
    }
    window.addEventListener("scroll", updateHero, { passive: true });
    window.addEventListener("resize", sizeNavigation);
    window.addEventListener("load", sizeNavigation);
    window.addEventListener("pageshow", sizeNavigation);
    document.addEventListener("visibilitychange", updateHero);
    reduced.addEventListener("change", updateHero);
    document.querySelectorAll('a[href="#reading"]').forEach(link => link.addEventListener("click", event => {
        event.preventDefault();
        history.replaceState(null, "", "#reading");
        reading.scrollIntoView({ behavior: reduced.matches ? "instant" : "smooth" });
    }));
    sizeNavigation();
    if (new URLSearchParams(location.search).has("page") && !location.hash) reading.scrollIntoView();
})();
