(() => {
    const sidebar = document.querySelector(".admin-sidebar");
    if (!sidebar) return;
    const groups = [...sidebar.querySelectorAll(".admin-menu-group")];
    function setOpen(group, open) {
        const button = group.querySelector(".admin-nav-group-title");
        const submenu = group.querySelector(".admin-submenu");
        if (!open && submenu.contains(document.activeElement)) button.focus();
        group.classList.toggle("open", open);
        button.setAttribute("aria-expanded", String(open));
        submenu.inert = !open;
    }
    function expand(group) {
        groups.forEach(item => setOpen(item, item === group));
    }
    groups.forEach(group => {
        const button = group.querySelector(".admin-nav-group-title");
        button.addEventListener("click", () => {
            if (group.classList.contains("open")) setOpen(group, false);
            else expand(group);
        });
        button.addEventListener("keydown", event => {
            if (event.key === "ArrowRight") {
                event.preventDefault();
                expand(group);
            } else if (event.key === "ArrowLeft") {
                event.preventDefault();
                setOpen(group, false);
            }
        });
    });
    const toggle = sidebar.querySelector(".admin-nav-toggle");
    function setNavigation(open) {
        sidebar.classList.toggle("nav-open", open);
        toggle.setAttribute("aria-expanded", String(open));
        toggle.setAttribute("aria-label", open ? "收起导航" : "展开导航");
    }
    toggle.addEventListener("click", () => setNavigation(!sidebar.classList.contains("nav-open")));
    sidebar.addEventListener("keydown", event => {
        if (event.key === "Escape" && sidebar.classList.contains("nav-open")) {
            setNavigation(false);
            toggle.focus();
        }
    });
    const mobile = window.matchMedia("(max-width: 900px)");
    mobile.addEventListener("change", () => {
        if (mobile.matches && sidebar.querySelector("nav").contains(document.activeElement)) toggle.focus();
        setNavigation(false);
    });
})();
