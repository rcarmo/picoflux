// Reeder Classic progressive enhancement. Existing server-rendered links and
// forms remain the fallback if any fetch, response, or Trusted Types step fails.
(() => {
    "use strict";

    const root = document.querySelector(".rc");
    if (!root || !window.picofluxHTMLPolicy) return;

    const policy = window.picofluxHTMLPolicy;
    const reederCsrf = () => document.body.dataset.csrfToken || "";
    const cacheLimit = 8;
    const paneCache = new Map();
    const scrollPrefix = "picoflux:reeder:scroll:";
    let navigationController = null;
    let mutationController = null;
    let sourceController = null;
    let renderedURL = location.pathname + location.search;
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

    function snapshot(url = renderedURL) {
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
        renderedURL = url;
        window.picofluxInitializeRoot?.(root);
        window.dispatchEvent(new CustomEvent("picoflux:reeder:after-swap"));
        restoreScroll(url);
    }

    function applyCache(entry, url) {
        if (!entry) return false;
        for (const name of paneNames) replacePane(name, entry.panes[name], true);
        root.dataset.view = entry.view;
        document.title = entry.title;
        renderedURL = url;
        window.picofluxInitializeRoot?.(root);
        window.dispatchEvent(new CustomEvent("picoflux:reeder:after-swap"));
        restoreScroll(url);
        return true;
    }

    async function fetchDocument(url, options = {}, channel = "navigation") {
        const holder = channel === "source" ? {get: () => sourceController, set: value => sourceController = value} : channel === "mutation" ? {get: () => mutationController, set: value => mutationController = value} : {get: () => navigationController, set: value => navigationController = value};
        holder.get()?.abort();
        holder.set(new AbortController());
        root.classList.add("rc-loading");
        try {
            const response = await fetch(url, {credentials: "same-origin", signal: holder.get().signal, ...options});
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
            const fragmentPath = document.querySelector(".rc")?.closest("body")?.dataset.serviceWorkerUrl?.replace(/\/js\/.+/, "") || "";
            const params = new URLSearchParams({filter: sourceList.dataset.filter || "unread", scope: sourceList.dataset.scope || "all"});
            try {
                const response = await fetchDocument(`${fragmentPath}/reeder/sources?${params}`, {headers: {"X-Requested-With": "XMLHttpRequest"}}, "source");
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
            const actionHeaders = isFetchOriginal ? {"X-Csrf-Token": reederCsrf()} : {"X-Csrf-Token": reederCsrf(), "Content-Type": "application/x-www-form-urlencoded"};
            const response = await fetchDocument(action.href, {
                method: (form.method || "POST").toUpperCase(),
                headers: actionHeaders,
                body: isFetchOriginal ? undefined : body
            }, "mutation");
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
                window.dispatchEvent(new CustomEvent("picoflux:reeder:mark-all-complete"));
                return;
            }
            if (response.redirected && isShare) await navigate(response.url);
            paneCache.clear();
            refreshSources();
        } catch (error) {
            if (error.name !== "AbortError") location.assign(form.action);
        }
    }

    document.addEventListener("click", (event) => {
        const anchor = event.target.closest(".rc a[href]");
        if (anchor?.getAttribute("href")?.startsWith("#")) return;
        if (!anchor || isModified(event) || anchor.target === "_blank" || anchor.hasAttribute("download") || anchor.dataset.originalLink) return;
        const url = new URL(anchor.href, location.href);
        if (url.origin !== location.origin) return;
        event.preventDefault();
        navigate(url.href);
    });

    document.addEventListener("submit", (event) => {
        const form = event.target.closest(".rc form[data-reeder-action]");
        if (!form) return;
        const method = (form.method || "GET").toUpperCase();
        const action = new URL(form.action, location.href);
        if (action.origin !== location.origin) return;
        event.preventDefault();
        if (method === "GET") navigate(action.href + (action.search ? "&" : "?") + formBody(form));
        else submitPaneAction(form);
    });

    window.addEventListener("popstate", () => {
        navigationController?.abort();
        const url = currentURL();
        if (!applyCache(paneCache.get(url), url)) navigate(url, "replace");
    });

    window.picofluxReederNavigate = navigate;
    window.addEventListener("picoflux:reeder:navigate", event => navigate(event.detail));
    window.addEventListener("picoflux:reeder:refresh-sources", refreshSources);
    history.replaceState({reeder: true}, "", currentURL());
    document.addEventListener("visibilitychange", () => { if (document.hidden) saveScroll(); });
    window.addEventListener("pagehide", () => saveScroll());
    restoreScroll();
})();

(() => {
    const root = document.querySelector(".rc");
    if (!root || !window.picofluxHTMLPolicy) return;

    const settingsKey = "picoflux:reeder:settings";
    const defaults = {
        swipeRight: "read", swipeLeft: "star", pullMarkAll: true, pullNav: true,
        askBefore: true, openNext: true, markOnScroll: false, focus: false,
    };
    let settings;
    try { settings = {...defaults, ...JSON.parse(localStorage.getItem(settingsKey) || "{}")}; }
    catch (_) { settings = {...defaults}; }
    const saveSettings = () => { try { localStorage.setItem(settingsKey, JSON.stringify(settings)); } catch (_) {} };
    const policy = window.picofluxHTMLPolicy;
    const csrf = () => document.body.dataset.csrfToken || "";
    const rows = () => [...document.querySelectorAll(".rc-row")];
    const rowData = (row) => ({id: Number(row.dataset.entryId), url: row.querySelector(".rc-row-inner")?.href, title: row.querySelector(".rc-row-title")?.textContent.trim(), read: row.classList.contains("read"), starred: row.querySelector(".rc-row-time")?.textContent.includes("★")});
    const boundRows = new WeakSet();
    const boundPulls = new WeakSet();
    const haptic = () => navigator.vibrate?.(8);
    let toastTimer;
    let suppressClickUntil = 0;
    let lastFocus = null;
    let observer = null;
    let scrollQueue = new Set();
    let scrollTimer;

    function toast(message) {
        let hud = document.querySelector(".rc-toast");
        if (!hud) {
            hud = document.createElement("div"); hud.className = "rc-toast"; hud.setAttribute("role", "status");
            document.body.append(hud);
        }
        hud.textContent = message; hud.classList.add("show");
        clearTimeout(toastTimer); toastTimer = setTimeout(() => hud.classList.remove("show"), 1300);
    }

    async function postJSON(url, body) {
        const response = await fetch(url, {method:"POST", credentials:"same-origin", headers:{"X-Csrf-Token":csrf(),"Content-Type":"application/json"}, body:JSON.stringify(body)});
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        return response.headers.get("content-type")?.includes("json") ? response.json() : null;
    }

    function setRead(row, read) {
        if (!row) return;
        row.classList.toggle("read", read);
        row.dataset.status = read ? "read" : "unread";
    }

    async function batchRead(ids, read = true) {
        ids = ids.filter(Boolean);
        if (!ids.length) return;
        await postJSON("/entry/status", {entry_ids:ids, status:read ? "read" : "unread"});
        ids.forEach(id => setRead(document.querySelector(`.rc-row[data-entry-id="${id}"]`), read));
        refreshSourceCounts();
    }

    async function toggleRead(row) {
        const data = rowData(row);
        await batchRead([data.id], !data.read);
        toast(data.read ? "Marked as unread" : "Marked as read"); haptic();
    }

    async function toggleStar(row) {
        const data = rowData(row);
        await postJSON(`/entry/star/${data.id}`);
        const time = row.querySelector(".rc-row-time");
        if (time) {
            if (data.starred) time.textContent = time.textContent.replace(/^\s*★\s*/, "");
            else time.prepend(document.createTextNode("★ "));
        }
        toast(data.starred ? "Unstarred" : "Starred"); haptic(); refreshSourceCounts();
    }

    async function saveLater(row) {
        const data = rowData(row);
        await postJSON(`/entry/save/${data.id}`);
        toast("Saved for later"); haptic();
    }

    function refreshSourceCounts() {
        const source = document.querySelector(".rc-source-list");
        if (!source) return;
        window.dispatchEvent(new CustomEvent("picoflux:reeder:refresh-sources"));
    }

    async function action(name, row) {
        if (name === "read") return toggleRead(row);
        if (name === "star") return toggleStar(row);
        if (name === "save") return saveLater(row);
        if (name === "open") {
            const url = rowData(row).url;
            if (url) open(url, "_blank", "noopener,noreferrer");
        }
    }

    function openOverlay(role = "menu") {
        closeOverlay();
        lastFocus = document.activeElement;
        const scrim = document.createElement("div"); scrim.className = "rc-scrim show";
        const sheet = document.createElement("div"); sheet.className = "rc-sheet show rc-menu";
        sheet.setAttribute("role", role); sheet.tabIndex = -1;
        if (matchMedia("(max-width: 699px)").matches) sheet.classList.add("bottom");
        document.querySelector(".rc").append(scrim, sheet);
        scrim.addEventListener("click", closeOverlay);
        return sheet;
    }

    function closeOverlay() {
        document.querySelectorAll(".rc-scrim,.rc-sheet,.rc-lightbox").forEach(el => el.remove());
        if (lastFocus?.isConnected) lastFocus.focus();
        lastFocus = null;
    }

    function trapSheetKey(event, sheet) {
        const items = [...sheet.querySelectorAll('[role="menuitem"],button,a')].filter(el => !el.disabled);
        if (!items.length) return;
        if (event.key === "Escape") { event.preventDefault(); closeOverlay(); return; }
        let index = items.indexOf(document.activeElement);
        if (["ArrowDown", "ArrowRight"].includes(event.key)) { event.preventDefault(); items[(index + 1 + items.length) % items.length].focus(); }
        if (["ArrowUp", "ArrowLeft"].includes(event.key)) { event.preventDefault(); items[(index - 1 + items.length) % items.length].focus(); }
        if (event.key === "Tab") {
            if (event.shiftKey && index <= 0) { event.preventDefault(); items.at(-1).focus(); }
            else if (!event.shiftKey && index === items.length - 1) { event.preventDefault(); items[0].focus(); }
        }
    }

    function showRowMenu(row, position) {
        const sheet = openOverlay();
        const data = rowData(row);
        const canSave = Boolean(document.body.dataset.hasSaveEntry === "true" || document.querySelector('[action*="/entry/save/"]'));
        const defs = [
            [data.read ? "Mark as Unread" : "Mark as Read", () => batchRead([data.id], !data.read).then(() => toast(data.read ? "Marked as unread" : "Marked as read"))],
            [data.starred ? "Unstar" : "Star", () => toggleStar(row)],
            ["Mark Above as Read", () => batchRead(rows().slice(0, rows().indexOf(row)).map(r => rowData(r).id)).then(() => toast("Marked above as read"))],
            ["Mark Below as Read", () => batchRead(rows().slice(rows().indexOf(row) + 1).map(r => rowData(r).id)).then(() => toast("Marked below as read"))],
            ...(canSave ? [["Read Later", () => saveLater(row)]] : []),
            ["Open in Browser", () => window.open(data.url, "_blank", "noopener,noreferrer")],
            ["Copy Link", async () => { await navigator.clipboard.writeText(data.url); toast("Link copied"); }],
            ["Share…", async () => { if (navigator.share) await navigator.share({title:data.title, url:data.url}); else { await navigator.clipboard.writeText(data.url); toast("Link copied"); } }],
        ];
        for (const [label, fn] of defs) {
            const button = document.createElement("button"); button.type = "button"; button.role = "menuitem"; button.textContent = label;
            button.addEventListener("click", async () => { closeOverlay(); try { await fn(); } catch (e) { toast(e.message); } }); sheet.append(button);
        }
        sheet.addEventListener("keydown", e => trapSheetKey(e, sheet));
        if (position && !matchMedia("(max-width: 699px)").matches) {
            sheet.style.left = `${Math.max(12, Math.min(position.x, innerWidth - 290))}px`;
            sheet.style.top = `${Math.max(12, Math.min(position.y, innerHeight - sheet.offsetHeight - 12))}px`;
        }
        requestAnimationFrame(() => sheet.querySelector("button")?.focus());
    }

    function confirmMarkAll(form) {
        const sheet = openOverlay("dialog"); sheet.classList.add("rc-actionsheet"); sheet.setAttribute("aria-modal", "true");
        const text = document.createElement("p"); text.textContent = "Mark all items in this scope as read?"; sheet.append(text);
        for (const [label, fn] of [["Mark All as Read", () => { closeOverlay(); form.dataset.confirmed = "1"; form.requestSubmit(); }], ["Cancel", closeOverlay]]) {
            const button = document.createElement("button"); button.type = "button"; button.textContent = label; button.className = label.startsWith("Mark") ? "primary" : ""; button.onclick = fn; sheet.append(button);
        }
        sheet.querySelector("button")?.focus();
    }

    async function openNextSource() {
        if (!settings.openNext) return;
        const links = [...document.querySelectorAll(".rc-source-list .rc-src")];
        const selected = links.findIndex(el => el.classList.contains("selected"));
        const next = links.slice(selected + 1).find(el => Number(el.querySelector(".rc-count")?.textContent.trim()) > 0);
        if (next) window.dispatchEvent(new CustomEvent("picoflux:reeder:navigate", {detail: next.href}));
    }

    function lightbox(image) {
        lastFocus = document.activeElement;
        const box = document.createElement("div"); box.className = "rc-lightbox show"; box.setAttribute("role", "dialog"); box.setAttribute("aria-modal", "true");
        const close = document.createElement("button"); close.type = "button"; close.textContent = "×"; close.setAttribute("aria-label", "Close image"); close.onclick = closeOverlay;
        const clone = image.cloneNode(); clone.className = "rc-lightbox-image"; clone.removeAttribute("loading");
        box.append(close, clone); document.querySelector(".rc").append(box); close.focus();
    }

    function applyFocus() {
        const body = document.querySelector("[data-pane=article] .body");
        if (!body) return;
        body.querySelectorAll("b.rc-focus-word").forEach(el => el.replaceWith(...el.childNodes));
        if (!settings.focus) return;
        const walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT, {acceptNode(node) {
            if (!node.nodeValue.trim() || node.parentElement?.closest("code,pre,kbd,samp,script,style")) return NodeFilter.FILTER_REJECT;
            return NodeFilter.FILTER_ACCEPT;
        }});
        const nodes = []; while (walker.nextNode()) nodes.push(walker.currentNode);
        for (const node of nodes) {
            const parts = node.nodeValue.split(/(\s+)/); const frag = document.createDocumentFragment();
            for (const part of parts) {
                const match = part.match(/^([\p{L}\p{N}]+)(.*)$/u);
                if (!match) { frag.append(part); continue; }
                const boldLength = Math.max(1, Math.ceil(match[1].length * .45));
                const bold = document.createElement("b"); bold.className = "rc-focus-word"; bold.textContent = match[1].slice(0,boldLength);
                frag.append(bold, match[1].slice(boldLength) + match[2]);
            }
            node.replaceWith(frag);
        }
    }

    function addFocusButton() {
        const toolbar = document.querySelector("[data-pane=article] .rc-bar");
        if (!toolbar || toolbar.querySelector(".rc-focus-toggle")) return;
        const button = document.createElement("button"); button.type = "button"; button.className = "rc-btn rc-focus-toggle"; button.textContent = "Focus"; button.setAttribute("aria-pressed", String(settings.focus));
        button.addEventListener("click", () => { settings.focus = !settings.focus; saveSettings(); button.setAttribute("aria-pressed", String(settings.focus)); applyFocus(); toast(settings.focus ? "Focus on" : "Focus off"); });
        toolbar.insertBefore(button, toolbar.firstChild);
        applyFocus();
    }

    function attachRows(scope = document) {
        scope.querySelectorAll(".rc-row").forEach(row => {
            if (boundRows.has(row)) return;
            boundRows.add(row);
            const right = settings.swipeRight, left = settings.swipeLeft;
            if (right !== "none") { const behind = document.createElement("span"); behind.className = "rc-swipe left"; behind.dataset.action = right; behind.textContent = right === "read" ? "Read" : right === "star" ? "Star" : right === "save" ? "Later" : "Open"; row.prepend(behind); }
            if (left !== "none") { const behind = document.createElement("span"); behind.className = "rc-swipe right"; behind.dataset.action = left; behind.textContent = left === "read" ? "Read" : left === "star" ? "Star" : left === "save" ? "Later" : "Open"; row.append(behind); }

            let gesture = null, longPress;
            row.addEventListener("pointerdown", event => {
                if (event.button !== 0 || event.target.closest("input,button,select")) return;
                const fromEdge = event.clientX - root.getBoundingClientRect().left < 20;
                gesture = {x:event.clientX,y:event.clientY,fromEdge,dx:0,moved:false,pointerId:event.pointerId};
                longPress = setTimeout(() => { if (gesture && !gesture.moved) { gesture.menu = true; haptic(); showRowMenu(row,{x:event.clientX,y:event.clientY}); } }, 450);
                try { row.setPointerCapture(event.pointerId); } catch (_) {}
            });
            row.addEventListener("pointermove", event => {
                if (!gesture || gesture.pointerId !== event.pointerId || gesture.menu) return;
                const dx = event.clientX - gesture.x, dy = event.clientY - gesture.y;
                if (!gesture.moved && Math.max(Math.abs(dx),Math.abs(dy)) > 8) { gesture.moved = true; clearTimeout(longPress); }
                if (gesture.fromEdge || Math.abs(dy) > Math.abs(dx)) return;
                event.preventDefault(); gesture.dx = dx;
                const side = dx > 0 ? "left" : "right"; const background = row.querySelector(`.rc-swipe.${side}`);
                const signed = background ? Math.sign(dx) * (Math.abs(dx) > 120 ? 120 + (Math.abs(dx)-120)*.3 : Math.abs(dx)) : dx*.15;
                row.querySelector(".rc-row-inner").style.transform = `translateX(${signed}px)`;
                row.classList.toggle("swiping-right",dx>0); row.classList.toggle("swiping-left",dx<0);
                const armed = Boolean(background) && Math.abs(dx) >= 80;
                if (armed && !row.classList.contains("armed")) haptic(); row.classList.toggle("armed", armed);
            });
            const finish = event => {
                clearTimeout(longPress);
                if (!gesture || gesture.pointerId !== event.pointerId) return;
                const background = row.querySelector(`.rc-swipe.${gesture.dx > 0 ? "left" : "right"}`);
                const armed = row.classList.contains("armed"); row.querySelector(".rc-row-inner").style.transform = "";
                row.classList.remove("armed","swiping-right","swiping-left");
                if (gesture.moved || gesture.menu) suppressClickUntil = Date.now() + 350;
                if (armed && background) action(background.dataset.action,row).catch(e => toast(e.message));
                gesture = null;
            };
            row.addEventListener("pointerup", finish); row.addEventListener("pointercancel", finish);
            row.addEventListener("contextmenu", event => { event.preventDefault(); showRowMenu(row,{x:event.clientX,y:event.clientY}); });
        });
    }

    function attachPull(scroll, kind) {
        if (!scroll || boundPulls.has(scroll)) return;
        boundPulls.add(scroll);
        let gesture = null;
        scroll.addEventListener("touchstart", event => {
            if (event.touches.length !== 1 || event.target.closest("button,input,select")) return;
            gesture = {x:event.touches[0].clientX,y:event.touches[0].clientY,top:scroll.scrollTop<=1,bottom:scroll.scrollTop+scroll.clientHeight>=scroll.scrollHeight-2,dy:0};
        }, {passive:true});
        scroll.addEventListener("touchmove", event => {
            if (!gesture) return;
            const dy = event.touches[0].clientY - gesture.y;
            gesture.dy = dy;
            const valid = (gesture.top && dy > 0) || (gesture.bottom && dy < 0);
            if (!valid) return;
            event.preventDefault();
            const distance = Math.min(100, Math.abs(dy)*.5);
            let indicator = scroll.querySelector(".rc-pull-indicator");
            if (!indicator) { indicator=document.createElement("div");indicator.className="rc-pull-indicator";scroll.prepend(indicator); }
            indicator.classList.toggle("armed",distance>=64);indicator.textContent = distance>=64 ? (dy>0 ? "Release to refresh / previous" : "Release to continue") : (dy>0 ? "Pull to refresh / previous" : "Pull to continue");
        }, {passive:false});
        scroll.addEventListener("touchend", () => {
            if (!gesture) return;
            const dy=gesture.dy, armed=Math.min(100,Math.abs(dy)*.5)>=64, top=gesture.top;scroll.querySelector(".rc-pull-indicator")?.remove();gesture=null;
            if (!armed) return;
            if (kind === "list" && top) refreshCurrentList();
            else if (kind === "list" && settings.pullMarkAll && document.querySelector(".rc-list form[action$='mark-all-as-read']")) requestMarkAll();
            else if (kind === "article" && settings.pullNav) navigateNeighbour(top ? "previous" : "next");
        }, {passive:true});
    }

    function refreshCurrentList() {
        const current = document.querySelector(".rc-source-list .selected");
        let url = "/feeds/refresh";
        if (current?.href.includes("/feed/")) { const id=current.href.match(/\/feed\/(\d+)/)?.[1]; if(id) url=`/feed/${id}/refresh`; }
        else if (current?.href.includes("/category/")) { const id=current.href.match(/\/category\/(\d+)/)?.[1]; if(id) url=`/category/${id}/refresh`; }
        fetch(url,{method:"POST",headers:{"X-Csrf-Token":csrf()}}).then(r=>{if(!r.ok)throw Error(`HTTP ${r.status}`);return window.picofluxReederNavigate(location.href,"replace")}).then(()=>toast("Up to date"),e=>toast(e.message));
    }

    function navigateNeighbour(direction) {
        const selector = direction === "previous" ? "[aria-label*='Previous']" : "[aria-label*='Next']";
        const link = document.querySelector(`[data-pane=article] .rc-top ${selector}`);
        if (link) window.picofluxReederNavigate(link.href);
    }

    function requestMarkAll() {
        const form=document.querySelector(".rc-list form[action$='mark-all-as-read']");
        if(!form)return;if(settings.askBefore)confirmMarkAll(form);else{form.dataset.confirmed="1";form.requestSubmit();}
    }

    function observeReadOnScroll() {
        observer?.disconnect(); if (!settings.markOnScroll) return;
        observer = new IntersectionObserver(entries => {
            for (const item of entries) if (!item.isIntersecting && item.boundingClientRect.top < item.rootBounds.top && !item.target.classList.contains("read")) scrollQueue.add(rowData(item.target).id);
            clearTimeout(scrollTimer); scrollTimer=setTimeout(()=>{if(scrollQueue.size){batchRead([...scrollQueue],true).catch(e=>toast(e.message));scrollQueue.clear();}},1500);
        },{root:document.querySelector("[data-pane=list] .rc-scroll"),rootMargin:"-44px 0px 0px 0px"});
        rows().forEach(row=>observer.observe(row));
    }

    function initializeS5(scope = document) {
        attachRows(scope); addFocusButton(); applyFocus();
        attachPull(document.querySelector("[data-pane=list] .rc-scroll"),"list");
        attachPull(document.querySelector("[data-pane=article] .rc-scroll"),"article");
        observeReadOnScroll();
    }

    document.addEventListener("click", event => {
        if (Date.now() < suppressClickUntil) { event.preventDefault(); event.stopImmediatePropagation(); return; }
        const image=event.target.closest("[data-pane=article] .body img,.rc-hero");if(image){event.preventDefault();lightbox(image);return;}
        const mark=event.target.closest(".rc-list form[action$='mark-all-as-read'] button");if(mark&&settings.askBefore&&!mark.closest("form").dataset.confirmed){event.preventDefault();event.stopImmediatePropagation();confirmMarkAll(mark.closest("form"));return;}
    },true);

    document.addEventListener("keydown", event => {
        const overlay=document.querySelector(".rc-sheet,.rc-lightbox");
        if (event.key === "Escape" && overlay) { event.preventDefault(); closeOverlay(); }
    });
    document.addEventListener("submit",event=>{const form=event.target;if(form.closest(".rc-list")&&form.action.endsWith("mark-all-as-read")){if(settings.askBefore&&!form.dataset.confirmed){event.preventDefault();event.stopImmediatePropagation();confirmMarkAll(form);}}},true);
    window.addEventListener("picoflux:reeder:after-swap",()=>initializeS5(root));
    window.addEventListener("picoflux:reeder:mark-all-complete", openNextSource);
    initializeS5(root);
})();
