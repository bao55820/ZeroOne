(() => {
    "use strict";
    const hero = document.querySelector(".welcome");
    const reading = document.getElementById("reading");
    const canvas = document.querySelector(".welcome-sky");
    if (!hero || !reading || !canvas) return;
    if (hero.classList.contains("welcome-custom")) {
        reading.classList.add("reading-visible");
        return;
    }
    const reduced = matchMedia("(prefers-reduced-motion: reduce)");
    const animated = hero.classList.contains("welcome-motion");
    const title = document.getElementById("welcome-title");
    // Keep the heading's complete text accessible and reserve its full layout.
    if (animated && title) {
        const text = title.textContent;
        const letters = typeof Intl.Segmenter === "function"
            ? [...new Intl.Segmenter("zh", { granularity: "grapheme" }).segment(text)].map(item => item.segment)
            : Array.from(text);
        const visual = document.createElement("span");
        visual.setAttribute("aria-hidden", "true");
        letters.forEach((letter, index) => {
            const span = document.createElement("span");
            span.className = "welcome-title-char";
            span.textContent = letter;
            span.style.setProperty("--letter-delay", `${index * Math.min(.09, 1.8 / Math.max(letters.length, 1))}s`);
            visual.append(span);
        });
        title.setAttribute("aria-label", text);
        title.replaceChildren(visual);
    }
    const context = canvas.getContext("2d");
    let width = 0, height = 0, stars = [], skyFrame = 0, lastSkyTime = 0;
    let skyTime = 0, nextMeteor = 3, meteor = null, visible = true;
    let transitionFrame = 0, scrollFrame = 0, scrollTarget = scrollY, lastScrollTime = 0;
    const clamp = (n, min, max) => Math.max(min, Math.min(max, n));

    function resize() {
        const box = hero.getBoundingClientRect();
        width = box.width; height = box.height;
        const dpr = Math.min(devicePixelRatio || 1, 1.5);
        canvas.width = Math.round(width * dpr);
        canvas.height = Math.round(height * dpr);
        if (!context) return;
        context.setTransform(dpr, 0, 0, dpr, 0, 0);
        const count = clamp(Math.round(width * height / 12000), 45, 125);
        stars = Array.from({ length: count }, () => ({
            x: Math.random() * width, y: Math.random() * height,
            radius: .55 + Math.random() * 1.15,
            speed: 3 + Math.random() * 6,
            phase: Math.random() * Math.PI * 2,
            pulse: .5 + Math.random()
        }));
        paintSky(0);
    }
    function paintSky(delta) {
        if (!context) return;
        skyTime += delta;
        context.clearRect(0, 0, width, height);
        stars.forEach(star => {
            star.x = (star.x + star.speed * delta) % width;
            const alpha = .35 + .55 * (1 + Math.sin(skyTime * star.pulse + star.phase)) / 2;
            context.fillStyle = `rgba(220,237,249,${alpha})`;
            context.beginPath();
            context.arc(star.x, star.y, star.radius, 0, Math.PI * 2);
            context.fill();
        });
        if (!animated || reduced.matches) return;
        if (!meteor && skyTime >= nextMeteor) {
            meteor = { x: width * (.2 + Math.random() * .55), y: height * (.08 + Math.random() * .25), age: 0 };
        }
        if (meteor) {
            meteor.age += delta;
            const x = meteor.x + meteor.age * 230, y = meteor.y + meteor.age * 105;
            const tail = context.createLinearGradient(x - 100, y - 46, x, y);
            tail.addColorStop(0, "rgba(218,238,255,0)");
            tail.addColorStop(1, `rgba(218,238,255,${Math.sin(Math.PI * clamp(meteor.age / 1.2, 0, 1)) * .75})`);
            context.strokeStyle = tail; context.lineWidth = 1.25;
            context.beginPath(); context.moveTo(x - 100, y - 46); context.lineTo(x, y); context.stroke();
            if (meteor.age >= 1.2) { meteor = null; nextMeteor = skyTime + 5 + Math.random() * 6; }
        }
    }
    function animateSky(time) {
        const delta = lastSkyTime ? Math.min((time - lastSkyTime) / 1000, .05) : 0;
        lastSkyTime = time;
        paintSky(delta);
        skyFrame = requestAnimationFrame(animateSky);
    }
    function syncSky() {
        const shouldRun = animated && !reduced.matches && visible && !document.hidden;
        // Photograph layouts hide the star canvas; avoid rendering invisible frames.
        const paint = shouldRun && context && getComputedStyle(canvas).display !== "none";
        if (paint && !skyFrame) { lastSkyTime = 0; skyFrame = requestAnimationFrame(animateSky); }
        if (!paint && skyFrame) { cancelAnimationFrame(skyFrame); skyFrame = 0; lastSkyTime = 0; }
        hero.classList.toggle("paused", !shouldRun);
    }
    function transition() {
        transitionFrame = 0;
        const box = hero.getBoundingClientRect();
        visible = box.bottom > 0 && box.top < innerHeight;
        const progress = clamp(-box.top / Math.max(box.height, 1), 0, 1);
        const smooth = progress * progress * (3 - 2 * progress);
        hero.style.setProperty("--welcome-copy-shift", `${smooth * 75}px`);
        hero.style.setProperty("--welcome-copy-opacity", String(1 - clamp(progress / .65, 0, 1)));
        hero.style.setProperty("--welcome-depth", `${smooth * 38}px`);
        hero.style.setProperty("--welcome-blend", String(clamp((progress - .22) / .65, 0, 1)));
        if (!reading.classList.contains("reading-visible")) {
            const approach = clamp((innerHeight - reading.getBoundingClientRect().top) / (innerHeight * .35), 0, 1);
            reading.style.setProperty("--reading-shift", `${(1 - approach) * 22}px`);
            reading.style.setProperty("--reading-opacity", String(.6 + approach * .4));
            if (approach >= .98) reading.classList.add("reading-visible");
        }
        syncSky();
    }
    function scheduleTransition() {
        if (!transitionFrame) transitionFrame = requestAnimationFrame(transition);
    }
    function stopScroll() {
        if (scrollFrame) cancelAnimationFrame(scrollFrame);
        scrollFrame = 0; lastScrollTime = 0; scrollTarget = scrollY;
    }
    function easeScroll(time) {
        const delta = lastScrollTime ? Math.min(time - lastScrollTime, 40) : 16;
        lastScrollTime = time;
        const distance = scrollTarget - scrollY;
        if (Math.abs(distance) <= 2) {
            window.scrollTo({ top: scrollTarget, behavior: "instant" });
            scrollFrame = 0; lastScrollTime = 0; return;
        }
        window.scrollTo({ top: scrollY + distance * (1 - Math.exp(-delta / 85)), behavior: "instant" });
        scrollFrame = requestAnimationFrame(easeScroll);
    }
    function onWheel(event) {
        // Only ease the welcome-to-reading crossing; reading, touch and zoom remain native.
        if (reduced.matches || event.ctrlKey || event.defaultPrevented || !event.deltaY || document.hidden) return;
        if (event.target.closest("input, textarea, select, [contenteditable], .nav-dropdown-menu")) return;
        const boundary = hero.offsetHeight + Math.min(innerHeight * .25, 220);
        if (scrollY >= boundary && !scrollFrame) return;
        const mode = event.deltaMode === 1 ? 18 : event.deltaMode === 2 ? innerHeight : 1;
        if (!scrollFrame) scrollTarget = scrollY;
        const maxScroll = document.documentElement.scrollHeight - innerHeight;
        const next = clamp(scrollTarget + event.deltaY * mode, 0, maxScroll);
        if (next === scrollTarget && !scrollFrame) return;
        event.preventDefault();
        scrollTarget = next;
        if (!scrollFrame) scrollFrame = requestAnimationFrame(easeScroll);
    }
    window.addEventListener("wheel", onWheel, { passive: false });
    window.addEventListener("scroll", scheduleTransition, { passive: true });
    window.addEventListener("touchstart", stopScroll, { passive: true });
    window.addEventListener("pointerdown", stopScroll, { passive: true });
    window.addEventListener("keydown", stopScroll);
    window.addEventListener("resize", () => { stopScroll(); resize(); scheduleTransition(); });
    document.addEventListener("visibilitychange", () => { if (document.hidden) stopScroll(); syncSky(); });
    reduced.addEventListener("change", () => { stopScroll(); syncSky(); scheduleTransition(); });
    window.addEventListener("pageshow", () => { stopScroll(); scheduleTransition(); });
    window.addEventListener("pagehide", () => {
        stopScroll();
        if (skyFrame) cancelAnimationFrame(skyFrame);
        skyFrame = 0;
    });
    resize();
    if (context) hero.classList.add("sky-ready");
    transition();
})();
