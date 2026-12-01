// Reeder Classic progressive enhancement. Existing server-rendered links and
// forms remain the fallback if any fetch, response, or Trusted Types step fails.
(() => {
    "use strict";

    const root = document.querySelector(".rc");
    if (!root || !window.picofluxHTMLPolicy) return;

    const policy = window.picofluxHTMLPolicy;
    const cacheLimit = 8;
    const paneCache = new Map();
    const scrollPrefix = "picoflux:reeder:scroll:";
    let controller = null;
    let sourceRefreshTimer = 0;

    const paneNames = ["sources", "list", "article"];
    const pane = (name, scope = document) => scope.querySelector(`[data-pane="${name}"]`);
    const scrollPane = (name) => pane(name)?.querySelector(".rc-scroll");
    const currentURL = () => location.pathname + location.search;
    const isModified = (event) => event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey;

    function parseDocument(html) {
        return new DOMParser().parseFromString(policy.createHTML(html), "text/html");
    }

    function saveScroll(url = currentURL()) {
        try {
            const positions = {};
            for (const name of paneNames) positions[name] = scrollPane(name)?.scrollTop || 0;
            sessionStorage.setItem(scrollPrefix + url, JSON.stringify(positions));
        } catch (_) { /* storage unavailable */ }
    }

    function restoreScroll(url = currentURL()) {
        try {
            const positions = JSON.parse(sessionStorage.getItem(scrollPrefix + url) || "{}");
            requestAnimationFrame(() => {
                for (const name of paneNames) {
                    const element = scrollPane(name);
                    if (element && Number.isFinite(positions[name])) element.scrollTop = positions[name];
                }
            });
        } catch (_) { /* corrupt or unavailable */ }
    }

    function snapshot(url = currentURL()) {
        saveScroll(url);
        const panes = {};
        for (const name of paneNames) panes[name] = pane(name)?.outerHTML || "";
        paneCache.set(url, {title: document.title, view: root.dataset.view, panes});
        paneCache.delete(url);
        paneCache.set(url, {title: document.title, view: root.dataset.view, panes});
        if (paneCache.size > cacheLimit) paneCache.delete(paneCache.keys().next().value);
    }

    function replacePane(name, html, force = false) {
        const current = pane(name);
        const nextDocument = parseDocument(`<div>${html}</div>`);
        const next = pane(name, nextDocument);
        if (!current || !next || (!force && current.innerHTML === next.innerHTML)) return;
        current.replaceWith(next);
        window.picofluxInitializeRoot?.(next);
    }

    function applyDocument(doc, url, mode = "push") {
        if (!doc.querySelector(".rc[data-view]")) throw new Error("not a Reeder response");
        const nextRoot = doc.querySelector(".rc[data-view]");
        snapshot();
        for (const name of paneNames) {
            const current = pane(name);
            const next = pane(name, doc);
            if (!current || !next) throw new Error("missing pane");
            if (current.innerHTML !== next.innerHTML) current.replaceWith(next);
        }
        root.dataset.view = nextRoot.dataset.view;
        root.dataset.layout = nextRoot.dataset.layout || "auto";
        document.title = doc.title;
        if (mode === "push" && currentURL() !== url) history.pushState({reeder: true}, "", url);
        if (mode === "replace") history.replaceState({reeder: true}, "", url);
        window.picofluxInitializeRoot?.(root);
        restoreScroll(url);
    }

    function applyCache(entry, url) {
        if (!entry) return false;
        for (const name of paneNames) replacePane(name, entry.panes[name], true);
        root.dataset.view = entry.view;
        document.title = entry.title;
        window.picofluxInitializeRoot?.(root);
        restoreScroll(url);
        return true;
    }

    async function fetchDocument(url, options = {}) {
        controller?.abort();
        controller = new AbortController();
        root.classList.add("rc-loading");
        try {
            const response = await fetch(url, {credentials: "same-origin", signal: controller.signal, ...options});
            if (!response.ok) throw new Error(`HTTP ${response.status}`);
            return response;
        } finally {
            root.classList.remove("rc-loading");
        }
    }

    async function navigate(url, mode = "push") {
        const target = new URL(url, location.href);
        if (target.origin !== location.origin) return location.assign(target.href);
        try {
            const response = await fetchDocument(target.href);
            if (response.redirected && new URL(response.url).pathname === "/") throw new Error("authentication redirect");
            applyDocument(parseDocument(await response.text()), target.pathname + target.search, mode);
        } catch (error) {
            if (error.name !== "AbortError") location.assign(target.href);
        }
    }

    function formBody(form) {
        const data = new FormData(form);
        const body = new URLSearchParams();
        for (const [key, value] of data) if (typeof value === "string") body.append(key, value);
        return body;
    }

    async function refreshSources() {
        clearTimeout(sourceRefreshTimer);
        sourceRefreshTimer = setTimeout(async () => {
            const sourceList = pane("sources")?.querySelector(".rc-source-list");
            if (!sourceList) return;
            const params = new URLSearchParams({filter: sourceList.dataset.filter || "unread", scope: sourceList.dataset.scope || "all"});
            try {
                const response = await fetchDocument(`/reeder/sources?${params}`, {headers: {"X-Requested-With": "XMLHttpRequest"}});
                const doc = parseDocument(await response.text());
                const next = doc.querySelector(".rc-source-list");
                if (next) sourceList.replaceWith(next);
                const scroll = pane("list")?.querySelector(".rc-large-title p");
                if (scroll && next?.querySelector(".rc-src.smart .rc-count")) scroll.textContent = next.querySelector(".rc-src.smart .rc-count").textContent.trim();
            } catch (error) {
                if (error.name !== "AbortError") console.error("Unable to refresh Reeder sources", error);
            }
        }, 120);
    }

    function updateStatusInPlace(form) {
        const status = form.querySelector('[name="status"]')?.value;
        const row = document.querySelector(`.rc-row[data-entry-id="${form.querySelector('[name="entry_ids"]')?.value}"]`);
        if (row && status) row.classList.toggle("read", status === "read");
        form.querySelector('[name="status"]').value = status === "read" ? "unread" : "read";
        const button = form.querySelector("button");
        if (button) button.classList.toggle("on", status !== "read");
    }

    async function submitPaneAction(form) {
        const action = new URL(form.action, location.href);
        const isFetchOriginal = action.pathname.startsWith("/entry/download/");
        const isShare = action.pathname.startsWith("/entry/share/");
        try {
            const body = formBody(form);
            const response = await fetchDocument(action.href, {
                method: (form.method || "POST").toUpperCase(),
                headers: {"X-Csrf-Token": document.body.dataset.csrfToken || "", "Content-Type": "application/x-www-form-urlencoded"},
                body
            });
            if (isFetchOriginal) {
                const data = await response.json();
                const articleBody = pane("article")?.querySelector(".rc-doc .body");
                if (articleBody && data.content) articleBody.innerHTML = policy.createHTML(data.content);
                return;
            }
            if (action.pathname.includes("/entry/status")) updateStatusInPlace(form);
            if (action.pathname.startsWith("/entry/star/")) form.querySelector("button")?.classList.toggle("is-starred");
            if (action.pathname.endsWith("mark-all-as-read")) {
                const target = form.querySelector('[name="redirect_url"]')?.value || currentURL();
                await navigate(target, "replace");
                return;
            }
            if (response.redirected && isShare) await navigate(response.url);
            refreshSources();
        } catch (error) {
            if (error.name !== "AbortError") location.assign(form.action);
        }
    }

    document.addEventListener("click", (event) => {
        const anchor = event.target.closest(".rc a[href]");
        if (!anchor || isModified(event) || anchor.target === "_blank" || anchor.hasAttribute("download") || anchor.dataset.originalLink) return;
        const url = new URL(anchor.href, location.href);
        if (url.origin !== location.origin) return;
        event.preventDefault();
        navigate(url.href);
    });

    document.addEventListener("submit", (event) => {
        const form = event.target.closest(".rc form");
        if (!form) return;
        const method = (form.method || "GET").toUpperCase();
        const action = new URL(form.action, location.href);
        if (action.origin !== location.origin) return;
        event.preventDefault();
        if (method === "GET") navigate(action.href + (action.search ? "&" : "?") + formBody(form));
        else submitPaneAction(form);
    });

    window.addEventListener("popstate", () => {
        controller?.abort();
        const url = currentURL();
        if (!applyCache(paneCache.get(url), url)) navigate(url, "replace");
    });

    history.replaceState({reeder: true}, "", currentURL());
    document.addEventListener("visibilitychange", () => { if (document.hidden) saveScroll(); });
    window.addEventListener("pagehide", () => saveScroll());
    restoreScroll();
})();
