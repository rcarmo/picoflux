// Reeder Classic progressive enhancement. Existing server-rendered links and
// forms remain the fallback if any fetch, response, or Trusted Types step fails.
(() => {
    "use strict";

    const root = document.querySelector(".rc");
    if (!root || !window.picofluxHTMLPolicy) return;

    const policy = window.picofluxHTMLPolicy;
    const configuredBasePath = (document.body.dataset.basePath || "/").replace(/\/+$/, "");
    const appBasePath = configuredBasePath === "/" ? "" : configuredBasePath;
    const withBasePath = rawPath => {
        if (typeof rawPath !== "string" || !rawPath.startsWith("/") || !appBasePath) return rawPath;
        return rawPath === appBasePath || rawPath.startsWith(`${appBasePath}/`) ? rawPath : appBasePath + rawPath;
    };
    const routePathForURL = rawURL => {
        const path = new URL(rawURL, location.href).pathname;
        if (appBasePath && (path === appBasePath || path.startsWith(`${appBasePath}/`))) return path.slice(appBasePath.length) || "/";
        return path;
    };
    const reederCsrf = () => document.body.dataset.csrfToken || "";
    const scrollPrefix = "picoflux:reeder:scroll:";
    let navigationController = null;
    let mutationController = null;
    let sourceController = null;
    let retainedListController = null;
    let sourceRefreshTimer = 0;
    let renderedURL = location.pathname + location.search;
    let committed = null;
    let retainedListURL = root.dataset.view === "list" ? renderedURL : "";
    let retainedListDirty = false;
    let retainedListValidatedAt = Date.now();
    const quotedValidator = value => value && !value.startsWith('"') ? `"${value}"` : value || "";
    let retainedListValidator = quotedValidator(root.dataset.listValidator);
    let retainedListMutationRevision = 0;
    let retainedListPendingWrites = 0;
    let retainedListReconcileAfterWrites = false;
    let retainedListReconcileAttempts = 1;
    let reconciliationTimer = 0;
    let loadingTimer = 0;
    let navigationGeneration = 0;

    const paneNames = ["sources", "list", "article"];
    let currentNavigationPanes = paneNames;
    const pane = (name, scope = document) => scope.querySelector(`[data-pane="${name}"]`);
    const scrollPane = (name) => pane(name)?.querySelector(".rc-scroll");
    const currentURL = () => location.pathname + location.search;
    const isModified = (event) => event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey;

    function parseDocument(html) {
        return new DOMParser().parseFromString(policy.createHTML(html), "text/html");
    }

    function saveScroll(url = renderedURL) {
        try {
            const positions = {};
            for (const name of paneNames) positions[name] = scrollPane(name)?.scrollTop || 0;
            sessionStorage.setItem(scrollPrefix + url, JSON.stringify(positions));
        } catch (_) { /* storage unavailable */ }
    }

    function restoreScroll(url = currentURL()) {
        try {
            const positions = JSON.parse(sessionStorage.getItem(scrollPrefix + url) || "{}");
            requestAnimationFrame(() => requestAnimationFrame(() => {
                for (const name of paneNames) {
                    const element = scrollPane(name);
                    if (element && Number.isFinite(positions[name])) element.scrollTop = positions[name];
                }
            }));
        } catch (_) { /* corrupt or unavailable */ }
    }

    function resolveLayout(preferred, width) {
        if (preferred === "single") return "single";
        if (preferred === "full") return width >= 1100 ? "full" : width >= 700 ? "regular" : "single";
        if (preferred === "regular") return width >= 700 ? "regular" : "single";
        return width >= 1100 ? "full" : width >= 700 ? "regular" : "single";
    }

    function effectiveLayout() {
        const layout = resolveLayout(document.documentElement.dataset.layoutPref || "auto", innerWidth);
        document.documentElement.dataset.effectiveLayout = layout;
        return layout;
    }

    function updatePaneActivation(view, animate = false) {
        const layout = effectiveLayout();
        const visible = view === "management" ? ["article"] : layout === "full" ? ["sources","list","article"] : layout === "regular" ? (view === "article" ? ["list","article"] : ["sources","list"]) : [view];
        root.dataset.effectiveLayout = layout;
        for (const name of paneNames) {
            const element = pane(name);
            if (!element) continue;
            const active = visible.includes(name);
            element.classList.remove("rc-view-sources", "rc-view-list", "rc-view-article", "rc-view-management");
            element.classList.add(`rc-view-${view}`);
            element.classList.toggle("rc-pane-active", active);
            if (animate && active) {
                element.classList.add("rc-pane-entering");
                const end = () => { element.classList.remove("rc-pane-entering"); element.removeEventListener("transitionend", end); };
                element.addEventListener("transitionend", end, {once:true});
                requestAnimationFrame(end);
            }
        }
    }

    function paneStateSignature(element) {
        const list = element.querySelector(".rc-source-list");
        return `${list?.dataset.filter || ""}:${list?.dataset.scope || ""}:${element.dataset.view || ""}`;
    }

    function syncAttributes(current, next) {
        for (const attr of [...current.attributes]) if (!next.hasAttribute(attr.name)) current.removeAttribute(attr.name);
        for (const attr of [...next.attributes]) if (current.getAttribute(attr.name) !== attr.value) current.setAttribute(attr.name, attr.value);
    }

    function syncListPane(current, next) {
        if (paneStateSignature(current) !== paneStateSignature(next)) return false;
        const currentContent = current.querySelector(".rc-pull-content");
        const nextContent = next.querySelector(".rc-pull-content");
        if (!currentContent || !nextContent) return false;
        const currentRows = [...currentContent.querySelectorAll(".rc-row")];
        const nextRows = [...nextContent.querySelectorAll(".rc-row")];
        if (currentRows.length !== nextRows.length || currentRows.some((row, i) => row.dataset.entryId !== nextRows[i].dataset.entryId)) return false;
        const readState = [];
        for (let i = 0; i < currentRows.length; i++) {
            const row = currentRows[i], incoming = nextRows[i];
            readState.push([row, incoming.className]);
            const currentLink = row.querySelector(".rc-row-inner"), incomingLink = incoming.querySelector(".rc-row-inner");
            if (!currentLink || !incomingLink) return false;
            syncAttributes(row, incoming);
            syncAttributes(currentLink, incomingLink);
            if (currentLink.innerHTML !== incomingLink.innerHTML) currentLink.replaceChildren(...[...incomingLink.childNodes].map(node => node.cloneNode(true)));
        }
        for (const [row, className] of readState) row.className = className;
        const stableParts = [".rc-top", ".rc-filter", ".rc-large-title", ".rc-bar", ".rc-pagination"];
        for (const selector of stableParts) {
            const oldPart = current.querySelector(selector), newPart = next.querySelector(selector);
            if (oldPart && newPart && oldPart.innerHTML !== newPart.innerHTML) oldPart.replaceWith(newPart.cloneNode(true));
        }
        return true;
    }

    function applyDocument(doc, url, mode = "push", state = sourceStateForURL(url), requestMutationRevision = retainedListMutationRevision) {
        const nextRoot = doc.querySelector(".rc[data-view]");
        if (!nextRoot) throw new Error("not a Reeder response");
        const responsePanes = nextRoot.dataset.panes === "all" ? paneNames : nextRoot.dataset.panes?.split(",").filter(name => paneNames.includes(name)) || paneNames;
        const requiredPanes = nextRoot.dataset.panes || "all";
        if (requiredPanes !== "all" && (currentNavigationPanes || []).some(name => !responsePanes.includes(name))) throw new Error("incomplete Reeder pane response");
        const preserveRetainedList = retainedListURL === url && (requestMutationRevision !== retainedListMutationRevision || retainedListPendingWrites > 0);
        const replacements = responsePanes.filter(name => name !== "list" || !preserveRetainedList).map(name => {
            const current = pane(name), next = pane(name, doc);
            if (!current || !next) throw new Error("missing pane");
            return {name, current, next};
        });
        saveScroll(renderedURL);
        for (const {name, current, next} of replacements) {
            if (name === "list" && syncListPane(current, next)) { continue; }
            if (current.innerHTML !== next.innerHTML) current.replaceWith(next);
        }
        if (nextRoot.dataset.rowEntryId) {
            const row = document.querySelector(`.rc-row[data-entry-id="${window.CSS.escape(nextRoot.dataset.rowEntryId)}"]`);
            if (row) {
                document.querySelectorAll(".rc-row.selected").forEach(item => item.classList.remove("selected"));
                row.classList.add("selected");
                if (requestMutationRevision === retainedListMutationRevision && retainedListPendingWrites === 0) {
                    row.classList.toggle("read", nextRoot.dataset.rowStatus === "read");
                    row.dataset.status = nextRoot.dataset.rowStatus;
                    row.dataset.starred = nextRoot.dataset.rowStarred;
                }
            }
        }
        root.dataset.view = nextRoot.dataset.view;
        if (root.dataset.view === "list") {
            retainedListURL = url;
            if (requestMutationRevision === retainedListMutationRevision && retainedListPendingWrites === 0) {
                retainedListDirty = false;
                retainedListValidatedAt = Date.now();
                retainedListValidator = quotedValidator(nextRoot.dataset.listValidator) || retainedListValidator;
                retainedListReconcileAfterWrites = false;
                retainedListReconcileAttempts = 1;
            } else {
                retainedListDirty = true;
            }
        }
        updatePaneActivation(root.dataset.view, true);
        document.title = doc.title;
        if (mode === "push" && currentURL() !== url) history.pushState({reeder: true}, "", url);
        if (mode === "replace") history.replaceState({reeder: true}, "", url);
        renderedURL = url;
        committed = {url, state, panes: responsePanes.slice()};
        if (root.dataset.view === "list" && retainedListDirty && retainedListPendingWrites === 0) {
            retainedListReconcileAfterWrites = true;
            scheduleRetainedReconciliation(navigationGeneration, retainedListURL || url);
        }
        window.picofluxInitializeRoot?.(root);
        window.dispatchEvent(new CustomEvent("picoflux:reeder:after-swap"));
        restoreScroll(url);
    }

    function finishLoading(generation) {
        if (generation !== navigationGeneration) return;
        clearTimeout(loadingTimer);
        loadingTimer = 0;
        requestAnimationFrame(() => { if (generation === navigationGeneration) root.classList.remove("rc-loading"); });
    }

    async function fetchDocument(url, options = {}, channel = "navigation") {
        const holder = channel === "source" ? {get: () => sourceController, set: value => sourceController = value} : channel === "mutation" ? {get: () => mutationController, set: value => mutationController = value} : {get: () => navigationController, set: value => navigationController = value};
        if (channel !== "mutation") holder.get()?.abort();
        holder.set(new AbortController());
        const generation = channel === "navigation" ? navigationGeneration : 0;
        if (channel === "navigation") loadingTimer = setTimeout(() => { if (generation === navigationGeneration) root.classList.add("rc-loading"); }, 120);
        const response = await fetch(url, {credentials: "same-origin", signal: holder.get().signal, ...options});
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        return response;
    }

    function markRetainedListDirty() {
        if (retainedListURL) retainedListDirty = true;
    }

    function sameSourceState(left, right) {
        return left.filter === right.filter && left.scope === right.scope;
    }

    function retainedRequestIsCurrent(generation, requestedURL, controller, mutationRevision) {
        return !controller.signal.aborted && generation === navigationGeneration && retainedListURL === requestedURL && sameSourceState(sourceStateForURL(renderedURL), sourceStateForURL(requestedURL)) && mutationRevision === retainedListMutationRevision && retainedListPendingWrites === 0;
    }

    function beginRetainedListWrite() {
        const write = {generation:navigationGeneration, renderedURL, unknown:false};
        retainedListMutationRevision++;
        retainedListPendingWrites++;
        retainedListDirty = true;
        return write;
    }

    function scheduleRetainedReconciliation(generation, targetURL, attempts = 1, delay = 0) {
        if (!targetURL || retainedListPendingWrites || generation !== navigationGeneration || root.dataset.view !== "list" || renderedURL !== targetURL || retainedListURL !== targetURL) return;
        clearTimeout(reconciliationTimer);
        reconciliationTimer = setTimeout(async () => {
            reconciliationTimer = 0;
            if (retainedListPendingWrites || generation !== navigationGeneration || root.dataset.view !== "list" || renderedURL !== targetURL || retainedListURL !== targetURL) return;
            if (attempts === 1) retainedListDirty = true;
            await revalidateRetainedList(generation);
            if (generation === navigationGeneration && renderedURL === targetURL && root.dataset.view === "list") refreshSources(targetURL);
            if (attempts > 1 && generation === navigationGeneration && renderedURL === targetURL) scheduleRetainedReconciliation(generation, targetURL, attempts - 1, attempts === 3 ? 150 : 750);
        }, delay);
    }

    function finishRetainedListWrite(write) {
        retainedListPendingWrites = Math.max(0, retainedListPendingWrites - 1);
        retainedListMutationRevision++;
        retainedListDirty = true;
        const navigated = write.generation !== navigationGeneration || write.renderedURL !== renderedURL;
        if (navigated) {
            retainedListReconcileAfterWrites = true;
            retainedListReconcileAttempts = Math.max(retainedListReconcileAttempts, write.unknown ? 3 : 1);
        }
        if (retainedListPendingWrites === 0 && retainedListReconcileAfterWrites && root.dataset.view === "list") {
            scheduleRetainedReconciliation(navigationGeneration, retainedListURL || renderedURL, retainedListReconcileAttempts);
        }
    }

    function patchRetainedList(doc, generation, requestedURL, controller, mutationRevision) {
        if (!retainedRequestIsCurrent(generation, requestedURL, controller, mutationRevision)) return false;
        const current = pane("list"), next = pane("list", doc), nextRoot = doc.querySelector(".rc[data-view]");
        if (!current || !next || !nextRoot) throw new Error("missing retained list");
        const scroll = scrollPane("list");
        const top = scroll?.scrollTop || 0;
        const selectedID = current.querySelector(".rc-row.selected")?.dataset.entryId;
        if (!syncListPane(current, next)) {
            const currentContent = current.querySelector(".rc-pull-content, .rc-empty");
            const nextContent = next.querySelector(".rc-pull-content, .rc-empty");
            if (currentContent && nextContent) currentContent.replaceWith(nextContent.cloneNode(true));
            else {
                current.querySelector(".rc-scroll")?.replaceChildren(...[...next.querySelector(".rc-scroll")?.childNodes || []].map(node => node.cloneNode(true)));
            }
            for (const selector of [".rc-top", ".rc-large-title", ".rc-bar", ".rc-pagination"]) {
                const oldPart = current.querySelector(selector), newPart = next.querySelector(selector);
                if (oldPart && newPart && oldPart.innerHTML !== newPart.innerHTML) oldPart.replaceWith(newPart.cloneNode(true));
            }
        }
        if (!retainedRequestIsCurrent(generation, requestedURL, controller, mutationRevision)) return false;
        if (selectedID) {
            const selected = document.querySelector(`.rc-row[data-entry-id="${window.CSS.escape(selectedID)}"]`);
            selected?.classList.add("selected");
        }
        retainedListDirty = false;
        retainedListValidatedAt = Date.now();
        retainedListValidator = quotedValidator(nextRoot.dataset.listValidator) || retainedListValidator;
        retainedListReconcileAfterWrites = false;
        retainedListReconcileAttempts = 1;
        window.picofluxInitializeRoot?.(root);
        window.dispatchEvent(new CustomEvent("picoflux:reeder:after-swap"));
        requestAnimationFrame(() => {
            if (!retainedRequestIsCurrent(generation, requestedURL, controller, mutationRevision)) return;
            const replacementScroll = scrollPane("list");
            if (replacementScroll) replacementScroll.scrollTop = top;
        });
        return true;
    }

    async function revalidateRetainedList(expectedGeneration = navigationGeneration) {
        if (!retainedListURL || expectedGeneration !== navigationGeneration) return;
        retainedListController?.abort();
        const controller = new AbortController();
        retainedListController = controller;
        const state = sourceStateForURL(retainedListURL);
        const requestedURL = retainedListURL;
        const mutationRevision = retainedListMutationRevision;
        if (retainedListPendingWrites) return;
        const isCurrent = () => retainedRequestIsCurrent(expectedGeneration, requestedURL, controller, mutationRevision);
        try {
            if (!retainedListDirty) {
                const params = new URLSearchParams(state);
                const headers = {"X-Requested-With":"XMLHttpRequest"};
                if (retainedListValidator) headers["If-None-Match"] = retainedListValidator;
                const check = await fetch(withBasePath(`/reeder/sources?${params}`), {credentials:"same-origin", headers, signal:controller.signal});
                if (!isCurrent()) return;
                if (check.status === 304) {
                    retainedListValidatedAt = Date.now();
                    return;
                }
                if (!check.ok) throw new Error(`HTTP ${check.status}`);
                const sourceHTML = await check.text();
                if (!isCurrent()) return;
                const sourceDoc = parseDocument(sourceHTML);
                const nextSources = sourceDoc.querySelector(".rc-source-list");
                const currentSources = pane("sources")?.querySelector(".rc-source-list");
                if (nextSources && currentSources?.isConnected && sameSourceState(sourceStateForURL(renderedURL), state)) currentSources.replaceWith(nextSources);
            }
            if (!isCurrent()) return;
            const response = await fetch(requestedURL, {credentials:"same-origin", headers:{"X-Reeder-Panes":"list"}, signal:controller.signal});
            if (!isCurrent() || !response.ok) {
                if (isCurrent()) throw new Error(`HTTP ${response.status}`);
                return;
            }
            const html = await response.text();
            if (!isCurrent()) return;
            patchRetainedList(parseDocument(html), expectedGeneration, requestedURL, controller, mutationRevision);
        } catch (error) {
            if (error.name !== "AbortError" && isCurrent()) {
                retainedListDirty = true;
                console.error("Unable to revalidate retained Reeder list", error);
            }
        }
    }

    async function navigate(url, mode = "push", historyRestore = false) {
        const generation = ++navigationGeneration;
        clearTimeout(sourceRefreshTimer);
        sourceRefreshTimer = 0;
        navigationController?.abort();
        sourceController?.abort();
        retainedListController?.abort();
        clearTimeout(loadingTimer);
        loadingTimer = 0;
        root.classList.remove("rc-loading");
        window.dispatchEvent(new CustomEvent("picoflux:reeder:before-navigate"));
        const target = new URL(withBasePath(url), location.href);
        if (target.origin !== location.origin) return location.assign(target.href);
        const targetURL = target.pathname + target.search;
        const targetPath = routePathForURL(target.href);
        if (historyRestore && root.dataset.view === "article" && targetURL === retainedListURL && pane("list")) {
            saveScroll(renderedURL);
            root.dataset.view = "list";
            updatePaneActivation("list", true);
            renderedURL = targetURL;
            committed = {url: retainedListURL, state: sourceStateForURL(retainedListURL), panes: paneNames.slice()};
            window.dispatchEvent(new CustomEvent("picoflux:reeder:after-swap"));
            restoreScroll(retainedListURL);
            finishLoading(generation);
            if (retainedListDirty || Date.now() - retainedListValidatedAt > 120000) {
                await revalidateRetainedList(generation);
            } else {
                requestAnimationFrame(() => requestAnimationFrame(() => {
                    if (generation === navigationGeneration && renderedURL === targetURL) void revalidateRetainedList(generation);
                }));
            }
            return;
        }
        try {
            const beforeState = committed?.state || sourceStateForURL(renderedURL);
            const targetState = sourceStateForURL(target.href);
            const targetSegments = targetPath.split("/").filter(Boolean);
            const targetIsEntry = targetSegments.at(-2) === "entry" && /^\d+$/.test(targetSegments.at(-1) || "");
            const currentIsEntry = root.dataset.view === "article";
            const panes = targetPath === "/sources" ? "all" : targetIsEntry && (mode === "push" || currentIsEntry) ? "article" : "list,article";
            currentNavigationPanes = panes === "all" ? paneNames : panes.split(",");
            const requestMutationRevision = retainedListMutationRevision;
            const response = await fetchDocument(target.href, {headers: {"X-Reeder-Panes": panes}});
            if (response.redirected && routePathForURL(response.url) === "/") throw new Error("authentication redirect");
            const doc = parseDocument(await response.text());
            await new Promise(requestAnimationFrame);
            if (generation !== navigationGeneration) return;
            applyDocument(doc, target.pathname + target.search, mode, targetState, requestMutationRevision);
            finishLoading(generation);
            if (panes !== "all" && !sameSourceState(beforeState, targetState)) refreshSources(target.href);
        } catch (error) {
            finishLoading(generation);
            if (error.name !== "AbortError" && generation === navigationGeneration) location.assign(target.href);
        }
    }

    function formBody(form) {
        const data = new FormData(form);
        const body = new URLSearchParams();
        for (const [key, value] of data) if (typeof value === "string") body.append(key, value);
        return body;
    }

    function sourceStateForURL(rawURL) {
        const url = new URL(withBasePath(rawURL), location.href);
        const path = routePathForURL(url.href);
        const feed = path.match(/^\/(?:unread\/|starred\/)?feed\/(\d+)\//)?.[1];
        const category = path.match(/^\/(?:unread\/|starred\/)?category\/(\d+)\//)?.[1];
        let filter = "all";
        if (/^\/history(?:\/|$)/.test(path)) filter = "history";
        else if (path === "/sources") filter = "unread";
        else if (/^\/(?:unread|starred)(?:\/|$)/.test(path)) filter = path.startsWith("/starred/") || path === "/starred" ? "starred" : "unread";
        else if (/^\/(?:feed|category)\/\d+\/entries$/.test(path)) filter = "unread";
        else if (/^\/(?:feed|category)\/\d+\/entries\/starred$/.test(path)) filter = "starred";
        else if (/^\/search(?:\/|$)/.test(path) && url.searchParams.get("unread") === "1") filter = "unread";
        return {filter, scope: feed ? `feed:${feed}` : category ? `category:${category}` : "all"};
    }

    async function refreshSources(rawURL = location.href) {
        clearTimeout(sourceRefreshTimer);
        const generation = navigationGeneration;
        const requestedState = sourceStateForURL(rawURL);
        sourceRefreshTimer = setTimeout(async () => {
            const isCurrent = () => generation === navigationGeneration && sameSourceState(sourceStateForURL(renderedURL), requestedState);
            if (!isCurrent()) return;
            const sourceList = pane("sources")?.querySelector(".rc-source-list");
            if (!sourceList) return;
            const params = new URLSearchParams(requestedState);
            try {
                const response = await fetchDocument(withBasePath(`/reeder/sources?${params}`), {headers: {"X-Requested-With": "XMLHttpRequest"}}, "source");
                if (!isCurrent()) return;
                const html = await response.text();
                if (!isCurrent()) return;
                const doc = parseDocument(html);
                const next = doc.querySelector(".rc-source-list");
                if (next && sourceList.isConnected && isCurrent()) {
                    applyFolderState(next);
                    sourceList.replaceWith(next);
                }
                const count = next?.querySelector(".rc-src.smart .rc-count")?.textContent.trim();
                const subtitle = pane("list")?.querySelector(".rc-large-title p");
                if (count && subtitle && isCurrent()) subtitle.textContent = count;
            } catch (error) {
                if (error.name !== "AbortError" && isCurrent()) console.error("Unable to refresh Reeder sources", error);
            }
        }, 120);
    }

    function setIconSymbol(use, name) {
        if (!use) return;
        const ref = `#icon-${name}`;
        use.setAttribute("href", ref);
        use.setAttributeNS("http://www.w3.org/1999/xlink", "xlink:href", ref);
    }

    function updateStarButton(button, starred) {
        if (!button) return;
        const label = starred ? (button.dataset.unstarLabel || "Unstar") : (button.dataset.starLabel || "Star");
        button.classList.toggle("is-starred", starred);
        setIconSymbol(button.querySelector("use"), starred ? "unstar" : "star");
        button.setAttribute("aria-label", label);
        button.title = label;
    }

    function applyEntryDelta(id, delta) {
        if (!id) return;
        const row = document.querySelector(`.rc-row[data-entry-id="${window.CSS.escape(String(id))}"]`);
        const state = sourceStateForURL(retainedListURL || renderedURL);
        if (!row) {
            if (state.filter === "starred" && delta.starred === true) markRetainedListDirty();
            if (state.filter === "unread" && delta.read === false) markRetainedListDirty();
            return;
        }
        if (typeof delta.read === "boolean") {
            row.classList.toggle("read", delta.read);
            row.dataset.status = delta.read ? "read" : "unread";
            // Unread is intentionally kept as a dimmed row on this retained page.
            // A reload or source change is what removes the entry from the page.
        }
        if (typeof delta.starred === "boolean") {
            row.dataset.starred = String(delta.starred);
            if (!delta.starred && state.filter === "starred") row.remove();
        }
        if (delta.saved) row.dataset.saved = "true";
    }

    function updateStatusInPlace(form) {
        const status = form.querySelector('[name="status"]')?.value;
        const id = form.querySelector('[name="entry_ids"]')?.value;
        if (status) applyEntryDelta(id, {read:status === "read"});
        form.querySelector('[name="status"]').value = status === "read" ? "unread" : "read";
        const button = form.querySelector("button");
        if (button) {
            const read = status === "read";
            setIconSymbol(button.querySelector("use"), read ? "unread" : "read");
            const label = read ? button.dataset.labelUnread : button.dataset.labelRead;
            if (label) button.setAttribute("aria-label", label);
        }
    }

    async function submitPaneAction(form) {
        const action = new URL(form.action, location.href);
        const actionPath = routePathForURL(action.href);
        const generation = navigationGeneration;
        const mutationURL = renderedURL;
        const mutationIsCurrent = () => generation === navigationGeneration && mutationURL === renderedURL;
        const isFetchOriginal = actionPath.startsWith("/entry/download/");
        const isToggleStar = actionPath.startsWith("/entry/star/");
        const isShare = actionPath.startsWith("/entry/share/");
        let listWrite = !isFetchOriginal && !isShare ? beginRetainedListWrite() : null;
        try {
            const body = formBody(form);
            const actionHeaders = isFetchOriginal ? {"X-Csrf-Token": reederCsrf()} : {"X-Csrf-Token": reederCsrf(), "Content-Type": isToggleStar ? "application/json" : "application/x-www-form-urlencoded"};
            const response = await fetchDocument(action.href, {
                method: (form.method || "POST").toUpperCase(),
                headers: actionHeaders,
                body: isFetchOriginal ? undefined : isToggleStar ? "{}" : body
            }, "mutation");
            if (!mutationIsCurrent()) return;
            if (isFetchOriginal) {
                const data = await response.json();
                if (!mutationIsCurrent()) return;
                const articleBody = pane("article")?.querySelector(".rc-doc .body");
                if (articleBody && data.content) articleBody.innerHTML = policy.createHTML(data.content);
                return;
            }
            if (actionPath === "/entry/status") updateStatusInPlace(form);
            if (actionPath.startsWith("/entry/star/")) {
                const data = await response.json();
                if (!mutationIsCurrent()) return;
                const starred = Boolean(data.starred);
                const button = form.querySelector("button");
                updateStarButton(button, starred);
                applyEntryDelta(actionPath.match(/\/entry\/star\/(\d+)/)?.[1], {starred});
            }
            if (actionPath.startsWith("/entry/save/")) applyEntryDelta(actionPath.match(/\/entry\/save\/(\d+)/)?.[1], {saved:true});
            if (actionPath.endsWith("/mark-all-as-read")) {
                const target = form.querySelector('[name="redirect_url"]')?.value || currentURL();
                if (listWrite) {
                    finishRetainedListWrite(listWrite);
                    listWrite = null;
                }
                await navigate(target, "replace");
                if (currentURL() === target && root.dataset.view === "list") refreshSources(target);
                window.dispatchEvent(new CustomEvent("picoflux:reeder:mark-all-complete"));
                return;
            }
            if (response.redirected && isShare) await navigate(response.url);
            if (mutationIsCurrent()) refreshSources();
        } catch (error) {
            if (listWrite) listWrite.unknown = true;
            if (error.name !== "AbortError" && mutationIsCurrent()) {
                console.error("Reeder action failed", error);
                window.dispatchEvent(new CustomEvent("picoflux:reeder:toast", {detail: error.message}));
            }
        } finally {
            if (listWrite) finishRetainedListWrite(listWrite);
            if (form.isConnected) form.querySelectorAll("button[type=submit]").forEach(button => button.disabled = false);
        }
    }

    document.addEventListener("click", (event) => {
        const anchor = event.target.closest(".rc a[href]");
        if (!anchor || isModified(event) || anchor.target === "_blank" || anchor.hasAttribute("download") || anchor.dataset.originalLink) return;
        if (anchor.matches(".rc-page-top")) {
            event.preventDefault();
            pane("list")?.querySelector("#reeder-list-top")?.focus({preventScroll: true});
            scrollPane("list")?.scrollTo(0, 0);
            return;
        }
        if (anchor.getAttribute("href").startsWith("#")) return;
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
        navigate(currentURL(), "none", true);
    });

    window.picofluxReederNavigate = navigate;
    window.addEventListener("picoflux:reeder:navigate", event => navigate(event.detail));
    window.addEventListener("picoflux:reeder:refresh-sources", () => refreshSources());
    window.addEventListener("picoflux:reeder:toast", event => console.error(event.detail));
    history.replaceState({reeder: true}, "", currentURL());
    committed = {url: renderedURL, state: sourceStateForURL(renderedURL), panes: paneNames.slice()};
    document.addEventListener("visibilitychange", () => { if (document.hidden) saveScroll(); });
    window.addEventListener("pagehide", () => saveScroll());
    if (!location.hash) restoreScroll();

    const settingsKey = "picoflux:reeder:settings";
    const defaults = {
        swipeRight: "read", swipeLeft: "star", pullMarkAll: true, pullNav: true,
        appearance: "auto", layout: "auto", selStyle: "modern", grayFav: false, systemSize: false, size: "L", scale: 1, thumbs: "medium", favicons: true, excerpt: true, dimRead: true, group: true, askBefore: true, openNext: true, markAllPos: "left", markOnScroll: false, focus: false, articleFont: "system", justify: false, coloredLinks: false,
        entryDirection: document.body.dataset.reederEntryDirection || "desc", markReadOnView: document.body.dataset.reederMarkReadOnView === "true",
    };
    let settings;
    try { settings = {...defaults, ...JSON.parse(localStorage.getItem(settingsKey) || "{}")}; }
    catch (_) { settings = {...defaults}; }
    const saveSettings = () => { const device={...settings}; delete device.entryDirection; delete device.markReadOnView; try { localStorage.setItem(settingsKey, JSON.stringify(device)); } catch (_) {} };
    const csrf = () => document.body.dataset.csrfToken || "";
    const rows = () => [...document.querySelectorAll(".rc-row")];
    const rowData = (row) => ({id: Number(row.dataset.entryId), url: row.querySelector(".rc-row-inner")?.href, originalUrl: row.dataset.originalUrl, title: row.querySelector(".rc-row-title")?.textContent.trim(), read: row.classList.contains("read"), starred: row.dataset.starred === "true"});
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
        const endpoint = withBasePath(url);
        const response = await fetch(endpoint, {method:"POST", credentials:"same-origin", headers:{"X-Csrf-Token":csrf(),"Content-Type":"application/json"}, body:JSON.stringify(body)});
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        return response.headers.get("content-type")?.includes("json") ? response.json() : null;
    }

    async function batchRead(ids, read = true, invalidate = false) {
        ids = ids.filter(Boolean);
        if (!ids.length) return;
        const generation = navigationGeneration, mutationURL = renderedURL;
        const listWrite = beginRetainedListWrite();
        try {
            await postJSON("/entry/status", {entry_ids:ids, status:read ? "read" : "unread"});
            if (generation !== navigationGeneration || mutationURL !== renderedURL) return;
            ids.forEach(id => applyEntryDelta(id, {read}));
            if (invalidate) markRetainedListDirty();
            refreshSourceCounts();
        } catch (error) {
            listWrite.unknown = true;
            throw error;
        } finally {
            finishRetainedListWrite(listWrite);
        }
    }

    async function toggleRead(row) {
        const data = rowData(row);
        await batchRead([data.id], !data.read);
        toast(data.read ? "Marked as unread" : "Marked as read"); haptic();
    }

    async function toggleStar(row) {
        const data = rowData(row);
        const generation = navigationGeneration, mutationURL = renderedURL;
        const listWrite = beginRetainedListWrite();
        try {
            const state = await postJSON(`/entry/star/${data.id}`);
            if (generation !== navigationGeneration || mutationURL !== renderedURL) return;
            const starred = typeof state?.starred === "boolean" ? state.starred : !data.starred;
            applyEntryDelta(data.id, {starred});
            const articleStar = document.querySelector(`form[action$="/entry/star/${data.id}"] button`);
            updateStarButton(articleStar, starred);
            toast(starred ? "Starred" : "Unstarred"); haptic(); refreshSourceCounts();
        } catch (error) {
            listWrite.unknown = true;
            throw error;
        } finally {
            finishRetainedListWrite(listWrite);
        }
    }

    async function saveLater(row) {
        const data = rowData(row);
        const generation = navigationGeneration, mutationURL = renderedURL;
        const listWrite = beginRetainedListWrite();
        try {
            await postJSON(`/entry/save/${data.id}`);
            if (generation !== navigationGeneration || mutationURL !== renderedURL) return;
            applyEntryDelta(data.id, {saved:true});
            toast("Saved for later"); haptic();
        } catch (error) {
            listWrite.unknown = true;
            throw error;
        } finally {
            finishRetainedListWrite(listWrite);
        }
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

    const sizes = {S:.88, M:.94, L:1, XL:1.06, XXL:1.14};
    const appearanceValues = new Set(["auto","light","dark","black"]);

    function applySettings() {
        const html = document.documentElement;
        const appearance = appearanceValues.has(settings.appearance) ? settings.appearance : "auto";
        if (appearance === "auto") delete html.dataset.appearance; else html.dataset.appearance = appearance;
        html.dataset.layoutPref = settings.layout || "auto";
        html.dataset.thumbs = settings.thumbs || "medium";
        html.dataset.selStyle = settings.selStyle || "modern";
        html.dataset.favicons = settings.favicons ? "on" : "off";
        html.dataset.grayscaleFavicons = settings.grayFav ? "on" : "off";
        html.dataset.excerpt = settings.excerpt ? "on" : "off";
        html.dataset.dimRead = settings.dimRead ? "on" : "off";
        html.dataset.group = settings.group ? "on" : "off";
        html.dataset.markallPos = settings.markAllPos || "left";
        html.dataset.reederArticleFont = settings.articleFont || "system";
        html.dataset.justify = settings.justify ? "on" : "off";
        html.dataset.coloredLinks = settings.coloredLinks ? "on" : "off";
        settings.scale = settings.systemSize ? 1 : (sizes[settings.size] || 1);
        html.style.setProperty("--rc-scale", String(settings.scale));
        const dark = appearance === "dark" || appearance === "black" || (appearance === "auto" && matchMedia("(prefers-color-scheme: dark)").matches);
        document.querySelectorAll('meta[name="theme-color"]').forEach(meta => { meta.content = dark ? (appearance === "black" ? "#000000" : "#1e1e1e") : "#f7f6f4"; });
        saveSettings();
        updatePaneActivation(root.dataset.view);
        applyFocus(); addFocusButton();
    }

    function control(label, content) {
        const row = document.createElement("label"); row.className = "rc-opt";
        const text = document.createElement("span"); text.textContent = label; row.append(text, content); return row;
    }
    function selectControl(label, key, options) {
        const select = document.createElement("select"); select.setAttribute("aria-label", label);
        for (const [value,name] of options) { const option = document.createElement("option"); option.value=value;option.textContent=name;select.append(option); }
        select.value = String(settings[key] ?? ""); select.addEventListener("change", () => { settings[key]=select.value; applySettings(); });
        return control(label, select);
    }
    function toggleControl(label, key) {
        const input=document.createElement("input");input.type="checkbox";input.checked=Boolean(settings[key]);input.setAttribute("aria-label",label);input.addEventListener("change",()=>{settings[key]=input.checked;applySettings();if(key==="markOnScroll")observeReadOnScroll();});
        return control(label,input);
    }

    async function updateServerPreferences(payload) {
        const body=new URLSearchParams({csrf:csrf(),...payload});
        const response=await fetch(withBasePath("/reeder/preferences"),{method:"POST",credentials:"same-origin",headers:{"Content-Type":"application/x-www-form-urlencoded","X-Csrf-Token":csrf()},body});
        if(!response.ok)throw Error(`HTTP ${response.status}`);
        const saved=await response.json();
        settings.entryDirection=saved.entry_direction;
        settings.markReadOnView=Boolean(saved.mark_read_on_view);
        document.body.dataset.reederEntryDirection=settings.entryDirection;
        document.body.dataset.reederMarkReadOnView=String(settings.markReadOnView);
        return saved;
    }

    function showListSettings() {
        settings.entryDirection = document.body.dataset.reederEntryDirection || settings.entryDirection;
        settings.markReadOnView = document.body.dataset.reederMarkReadOnView === "true";
        const sheet=openOverlay("dialog");sheet.classList.add("rc-settings-sheet");sheet.setAttribute("aria-modal","true");sheet.setAttribute("aria-label","Reeder settings");
        const heading=document.createElement("h2");heading.textContent="Display";sheet.append(heading);
        const fields=[
            selectControl("List selection style","selStyle",[["modern","Modern"],["classic","Classic"]]),
            selectControl("Preferred layout","layout",[["auto","Automatic"],["full","Full"],["regular","Regular"],["single","Single"]]),
            selectControl("Theme","appearance",[["auto","Automatic Light/Dark"],["light","Light"],["dark","Dark"],["black","Black"]]),
            toggleControl("Grayscale favicons","grayFav"),toggleControl("Use system font size","systemSize"),
            selectControl("Size","size",[["S","S"],["M","M"],["L","L"],["XL","XL"],["XXL","XXL"]]),
            selectControl("Image previews","thumbs",[["off","Off"],["small","Small"],["medium","Medium"],["large","Large"]]),
            toggleControl("Display favicons","favicons"),toggleControl("Text preview","excerpt"),toggleControl("Dim read articles","dimRead"),toggleControl("Group by date","group"),
        ];
        const group=document.createElement("div");group.className="rc-group";group.append(...fields);sheet.append(group);
        const gestures=document.createElement("h2");gestures.textContent="Gestures";sheet.append(gestures);
        const gestureGroup=document.createElement("div");gestureGroup.className="rc-group";gestureGroup.append(
            selectControl("Swipe right","swipeRight",[["read","Toggle read"],["star","Toggle star"],["save","Read later"],["open","Open in browser"],["none","None"]]),
            selectControl("Swipe left","swipeLeft",[["read","Toggle read"],["star","Toggle star"],["save","Read later"],["open","Open in browser"],["none","None"]]),
            toggleControl("Pull up to mark all as read","pullMarkAll"),toggleControl("Pull to next/previous","pullNav"),toggleControl("Mark as read on scroll","markOnScroll")
        );sheet.append(gestureGroup);
        const mark=document.createElement("h2");mark.textContent="Mark all as read";sheet.append(mark);
        const markGroup=document.createElement("div");markGroup.className="rc-group";markGroup.append(toggleControl("Ask before","askBefore"),toggleControl("Open next feed after read all","openNext"),selectControl("Button position","markAllPos",[["left","Left"],["right","Right"]]));sheet.append(markGroup);
        const server=document.createElement("h2");server.textContent="Server preferences";sheet.append(server);
        const sort=selectControl("Sort unread items","entryDirection",[["desc","Newest first"],["asc","Oldest first"]]);
        sort.querySelector("select").addEventListener("change",e=>updateServerPreferences({entry_direction:e.target.value}).then(saved=>{e.target.value=saved.entry_direction;toast("Sort saved");},err=>toast(err.message)));
        const markView=toggleControl("Mark article as read on open","markReadOnView");markView.querySelector("input").addEventListener("change",e=>updateServerPreferences({mark_read_on_view:e.target.checked?"on":"off"}).then(saved=>{e.target.checked=Boolean(saved.mark_read_on_view);toast("Reading saved");},err=>toast(err.message)));
        const serverGroup=document.createElement("div");serverGroup.className="rc-group";serverGroup.append(sort,markView);sheet.append(serverGroup);
        const more=document.createElement("a");more.href=withBasePath("/settings");more.className="rc-more";more.textContent="More…";sheet.append(more);
        sheet.addEventListener("keydown",e=>trapSheetKey(e,sheet));sheet.querySelector("select,input,a")?.focus();
    }

    async function shareEntryLink(sheet) {
        const title=document.querySelector(".rc-doc h1")?.textContent?.trim()||document.title;
        const url=location.href;
        if(navigator.share) await navigator.share({title,url}); else await navigator.clipboard.writeText(url);
        closeOverlay();toast("Shared");
    }

    function showArticleSettings() {
        const sheet=openOverlay("dialog");sheet.classList.add("rc-settings-sheet");sheet.setAttribute("aria-modal","true");sheet.setAttribute("aria-label","Reeder settings");
        const heading=document.createElement("h2");heading.textContent="Article";sheet.append(heading);
        const group=document.createElement("div");group.className="rc-group";group.append(
            selectControl("Font","articleFont",[["system","System"],["serif","Serif"],["rounded","Rounded"],["mono","Monospace"]]),
            selectControl("Size","size",[["S","S"],["M","M"],["L","L"],["XL","XL"],["XXL","XXL"]]),
            toggleControl("Justify text","justify"),toggleControl("Coloured links","coloredLinks")
        );sheet.append(group);
        for(const [label,fn] of [["Open in Browser",()=>open(document.querySelector(".rc-doc")?.dataset.originalUrl||location.href,"_blank","noopener")],["Copy Link",async()=>{await navigator.clipboard.writeText(location.href);toast("Link copied");}],["Fetch Original Content",()=>document.querySelector("form[action*='/entry/download/']")?.requestSubmit()],["Share…",shareEntryLink]]){const b=document.createElement("button");b.type="button";b.className="rc-more";b.textContent=label;b.onclick=async()=>{closeOverlay();await fn(sheet)};sheet.append(b)}
        sheet.addEventListener("keydown",e=>trapSheetKey(e,sheet));sheet.querySelector("select,input,button")?.focus();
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
        const items = [...sheet.querySelectorAll('[role="menuitem"],button,a,input,select,textarea')].filter(el => !el.disabled);
        if (!items.length) return;
        if (event.key === "Escape") { event.preventDefault(); closeOverlay(); return; }
        if (["ArrowDown", "ArrowRight", "ArrowUp", "ArrowLeft"].includes(event.key) && event.target.closest("select,input,textarea,[contenteditable]:not([contenteditable=false])")) return;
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
        lastFocus = row.querySelector(".rc-row-inner") || row;
        const data = rowData(row);
        const canSave = Boolean(document.body.dataset.hasSaveEntry === "true" || document.querySelector('[action*="/entry/save/"]'));
        const defs = [
            [data.read ? "Mark as Unread" : "Mark as Read", () => batchRead([data.id], !data.read).then(() => toast(data.read ? "Marked as unread" : "Marked as read"))],
            [data.starred ? "Unstar" : "Star", () => toggleStar(row)],
            ["Mark Above as Read", () => row.isConnected && batchRead(rows().slice(0, rows().indexOf(row)).map(r => rowData(r).id), true, true).then(() => toast("Marked above as read"))],
            ["Mark Below as Read", () => row.isConnected && batchRead(rows().slice(rows().indexOf(row) + 1).map(r => rowData(r).id), true, true).then(() => toast("Marked below as read"))],
            ...(canSave ? [["Read Later", () => saveLater(row)]] : []),
            ["Open in Browser", () => window.open(row.dataset.originalUrl || data.url, "_blank", "noopener,noreferrer")],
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
        const focusMenuItem = () => document.querySelector(".rc-sheet [role=menuitem]")?.focus();
        setTimeout(focusMenuItem, 0);
        row.addEventListener("touchend", () => setTimeout(focusMenuItem, 50), {once:true});
    }

    function confirmMarkAll(form) {
        const sheet = openOverlay("dialog"); sheet.classList.add("rc-actionsheet"); sheet.setAttribute("aria-modal", "true");
        const text = document.createElement("p"); text.textContent = "Mark all items in this scope as read?"; sheet.append(text);
        for (const [label, fn] of [["Mark All as Read", () => { closeOverlay(); form.dataset.confirmed = "1"; form.requestSubmit(); }], ["Cancel", closeOverlay]]) {
            const button = document.createElement("button"); button.type = "button"; button.textContent = label; button.className = label.startsWith("Mark") ? "primary" : ""; button.onclick = fn; sheet.append(button);
        }
        sheet.addEventListener("keydown",event=>trapSheetKey(event,sheet));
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
        box.append(close, clone); box.addEventListener("keydown",event=>trapSheetKey(event,box)); document.querySelector(".rc").append(box); close.focus();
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

    function createSwipeAction(side, action) {
        const icons = { read: "read", star: "star", save: "later", open: "external" };
        if (!Object.hasOwn(icons, action)) return null;
        const behind = document.createElement("span");
        behind.className = `rc-swipe ${side}`;
        behind.dataset.action = action;
        behind.setAttribute("aria-hidden", "true");
        const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
        svg.setAttribute("class", "icon");
        const use = document.createElementNS(svg.namespaceURI, "use");
        setIconSymbol(use, icons[action]);
        svg.append(use);
        behind.append(svg);
        return behind;
    }

    function attachRows(scope = document) {
        scope.querySelectorAll(".rc-row").forEach(row => {
            if (document.body.dataset.entrySwipe === "false" || boundRows.has(row)) return;
            boundRows.add(row);
            const left = createSwipeAction("left", settings.swipeRight);
            const right = createSwipeAction("right", settings.swipeLeft);
            if (left) row.prepend(left);
            if (right) row.append(right);

            let gesture = null, longPress, swipeFrame = 0, pendingSwipe = null;
            row.addEventListener("pointerdown", event => {
                if (event.pointerType === "mouse" || event.button !== 0 || event.target.closest("input,button,select")) return;
                const fromEdge = event.clientX - root.getBoundingClientRect().left < 20;
                gesture = {x:event.clientX,y:event.clientY,fromEdge,dx:0,moved:false,pointerId:event.pointerId};
                longPress = setTimeout(() => { if (gesture && !gesture.moved) { gesture.menu = true; haptic(); showRowMenu(row,{x:event.clientX,y:event.clientY}); } }, 450);
            });
            row.addEventListener("pointermove", event => {
                if (!gesture || gesture.pointerId !== event.pointerId || gesture.menu) return;
                const dx = event.clientX - gesture.x, dy = event.clientY - gesture.y;
                if (!gesture.moved && Math.max(Math.abs(dx),Math.abs(dy)) > 8) {
                    gesture.moved = true;
                    clearTimeout(longPress);
                    try { row.setPointerCapture(event.pointerId); } catch (_) {}
                }
                if (gesture.fromEdge || Math.abs(dy) > Math.abs(dx)) return;
                event.preventDefault(); gesture.dx = dx;
                pendingSwipe = {dx, pointer: event.pointerType};
                if (swipeFrame) return;
                swipeFrame = requestAnimationFrame(() => {
                    swipeFrame = 0;
                    const move = pendingSwipe;
                    pendingSwipe = null;
                    if (!move || !gesture) return;
                    const side = move.dx > 0 ? "left" : "right";
                    const background = row.querySelector(`.rc-swipe.${side}`);
                    const signed = background ? Math.sign(move.dx) * (Math.abs(move.dx) > 120 ? 120 + (Math.abs(move.dx)-120)*.3 : Math.abs(move.dx)) : move.dx*.15;
                    row.querySelector(".rc-row-inner").style.transform = `translateX(${signed}px)`;
                    row.classList.toggle("swiping-right",move.dx>0);
                    row.classList.toggle("swiping-left",move.dx<0);
                    const armed = Boolean(background) && Math.abs(move.dx) >= 80;
                    if (armed && !row.classList.contains("armed")) haptic();
                    row.classList.toggle("armed", armed);
                });
            });
            const finish = event => {
                clearTimeout(longPress);
                window.cancelAnimationFrame(swipeFrame); swipeFrame = 0; pendingSwipe = null;
                if (!gesture || gesture.pointerId !== event.pointerId) return;
                const background = row.querySelector(`.rc-swipe.${gesture.dx > 0 ? "left" : "right"}`);
                const armed = Boolean(background) && Math.abs(gesture.dx) >= 80; row.querySelector(".rc-row-inner").style.transform = "";
                row.classList.remove("armed","swiping-right","swiping-left");
                if (gesture.moved || gesture.menu) suppressClickUntil = Date.now() + 350;
                if (armed && background) action(background.dataset.action,row).catch(e => toast(e.message));
                if (gesture.menu) setTimeout(() => document.querySelector(".rc-sheet [role=menuitem]")?.focus(), 50);
                gesture = null;
            };
            row.addEventListener("pointerup", finish); row.addEventListener("pointercancel", event => { clearTimeout(longPress); window.cancelAnimationFrame(swipeFrame); pendingSwipe=null; if(gesture?.pointerId===event.pointerId){row.querySelector(".rc-row-inner").style.transform="";row.classList.remove("armed","swiping-right","swiping-left");gesture=null;} });
            row.addEventListener("dragstart", event => { if (gesture?.moved) event.preventDefault(); });
            row.addEventListener("contextmenu", event => { event.preventDefault(); showRowMenu(row,{x:event.clientX,y:event.clientY}); });
        });
    }

    function attachPull(scroll, kind) {
        if (!scroll || boundPulls.has(scroll)) return;
        boundPulls.add(scroll);
        let gesture = null, pullFrame = 0, lastPullLabel = "";
        const paintPull = dy => {
            const armed = Math.min(100, Math.abs(dy)*.5) >= 64;
            const label = armed ? (dy > 0 ? "Release to refresh / previous" : "Release to continue") : (dy > 0 ? "Pull to refresh / previous" : "Pull to continue");
            if (pullFrame) return;
            pullFrame = requestAnimationFrame(() => {
                pullFrame = 0;
                let indicator = scroll.querySelector(".rc-pull-indicator");
                if (!indicator) { indicator=document.createElement("div");indicator.className="rc-pull-indicator";scroll.prepend(indicator); }
                indicator.classList.toggle("armed", armed);
                if (lastPullLabel !== label) indicator.textContent = label;
                lastPullLabel = label;
            });
        };
        scroll.addEventListener("touchstart", event => {
            if (event.touches.length !== 1 || event.target.closest("button,input,select")) return;
            gesture = {x:event.touches[0].clientX,y:event.touches[0].clientY,top:scroll.scrollTop<=1,bottom:scroll.scrollTop+scroll.clientHeight>=scroll.scrollHeight-2,dy:0,startScroll:scroll.scrollTop,cancelled:false};
        }, {passive:true});
        scroll.addEventListener("pointerdown", event => {
            if (gesture || event.pointerType !== "touch" || event.target.closest("button,input,select")) return;
            gesture = {x:event.clientX,y:event.clientY,top:scroll.scrollTop<=1,bottom:scroll.scrollTop+scroll.clientHeight>=scroll.scrollHeight-2,dy:0,startScroll:scroll.scrollTop,cancelled:false,pointerId:event.pointerId};
        });
        scroll.addEventListener("touchmove", event => {
            if (!gesture) return;
            const y = event.touches[0]?.clientY ?? event.clientY;
            const dy = y - gesture.y;
            const outward = (gesture.top && dy > 0) || (gesture.bottom && dy < 0);
            if (!outward) { gesture.cancelled=true; return; }
            gesture.cancelled=false; gesture.dy = dy;
            const valid = (gesture.top && dy > 24) || (gesture.bottom && dy < -24);
            if (!valid) return;
            event.preventDefault();
            paintPull(dy);
        }, {passive:false});
        scroll.addEventListener("pointermove", event => {
            if (!gesture || event.pointerType !== "touch" || (gesture.pointerId != null && gesture.pointerId !== event.pointerId)) return;
            const y = event.clientY;
            const dy = y - gesture.y;
            const outward = (gesture.top && dy > 0) || (gesture.bottom && dy < 0);
            if (!outward) { gesture.cancelled=true; return; }
            gesture.cancelled=false; gesture.dy = dy;
            const valid = (gesture.top && dy > 24) || (gesture.bottom && dy < -24);
            if (!valid) return;
            if (event.pointerType === "touch") { event.preventDefault(); }
            paintPull(dy);
        }, {passive:false});
        scroll.addEventListener("pointerup", event => {
            if (!gesture || event.pointerType !== "touch" || (gesture.pointerId != null && gesture.pointerId !== event.pointerId)) return;
            const state = gesture;
            gesture = null;
            const dy=state.dy, armed=Math.min(100,Math.abs(dy)*.5)>=64;
            scroll.querySelector(".rc-pull-indicator")?.remove();
            if (!armed || state.cancelled) return;
            if (kind === "list" && dy > 0) refreshCurrentList(true);
            else if (kind === "list" && dy < 0 && settings.pullMarkAll && document.querySelector(".rc-list form[action$='mark-all-as-read']")) requestMarkAll();
            else if (kind === "article" && settings.pullNav) navigateNeighbour(dy > 0 ? "previous" : "next");
        }, {passive:true});
        const commitPull = () => {
            if (!gesture) return;
            const state = gesture;
            gesture = null;
            const dy=state.dy, armed=Math.min(100,Math.abs(dy)*.5)>=64;
            scroll.querySelector(".rc-pull-indicator")?.remove();
            if (!armed || state.cancelled) return;
            if (kind === "list" && dy > 0) refreshCurrentList(true);
            else if (kind === "list" && dy < 0 && settings.pullMarkAll && document.querySelector(".rc-list form[action$='mark-all-as-read']")) requestMarkAll();
            else if (kind === "article" && settings.pullNav) navigateNeighbour(dy > 0 ? "previous" : "next");
        };
        scroll.addEventListener("touchend", commitPull, {passive:true});
    }

    function refreshCurrentList(scopeOnly = false) {
        markRetainedListDirty();
        const generation = navigationGeneration;
        const requestedURL = renderedURL;
        const isCurrent = () => generation === navigationGeneration && requestedURL === renderedURL;
        if (!scopeOnly) {
            fetch(withBasePath("/feeds/refresh"), {method:"POST", headers:{"X-Csrf-Token":csrf()}})
                .then(r => { if (!r.ok) throw Error(`HTTP ${r.status}`); if (isCurrent()) return navigate(location.href, "replace"); })
                .then(() => { if (isCurrent()) toast("Up to date"); }, e => { if (isCurrent()) toast(e.message); });
            return;
        }
        const state = sourceStateForURL(renderedURL);
        let url = "/feeds/refresh";
        if (state.scope.startsWith("feed:")) url=`/feed/${state.scope.slice(5)}/refresh`;
        else if (state.scope.startsWith("category:")) url=`/category/${state.scope.slice(9)}/entries/refresh`;
        fetch(withBasePath(url),{method:"POST",headers:{"X-Csrf-Token":csrf()}}).then(r=>{if(!r.ok)throw Error(`HTTP ${r.status}`);if(isCurrent())return window.picofluxReederNavigate(location.href,"replace")}).then(()=>{if(isCurrent())toast("Up to date")},e=>{if(isCurrent())toast(e.message)});
    }

    function navigateNeighbour(direction) {
        const link = document.querySelector(`[data-pane=article] .rc-top [data-nav="${direction === "previous" ? "prev" : "next"}"]`);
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

    const folderStorageKey = "picoflux:reeder:collapsed-folders";
    const collapsedFolders = new Set();
    try {
        const folders = JSON.parse(localStorage.getItem(folderStorageKey) || "[]");
        if (Array.isArray(folders)) folders.filter(id => typeof id === "string").forEach(id => collapsedFolders.add(id));
    } catch (_) {}

    function setFolderExpanded(folder, expanded) {
        folder.querySelector(".rc-disclose")?.setAttribute("aria-expanded", String(expanded));
        const children = folder.querySelector(".rc-children");
        if (children) children.hidden = !expanded;
    }

    function applyFolderState(scope) {
        scope.querySelectorAll("[data-reeder-folder]").forEach(folder =>
            setFolderExpanded(folder, !collapsedFolders.has(folder.dataset.reederFolder)));
    }

    function initializeS5(scope = document) {
        applySettings(); applyFolderState(scope); attachRows(scope); addFocusButton(); applyFocus();
        attachPull(document.querySelector("[data-pane=list] .rc-scroll"),"list");
        attachPull(document.querySelector(".rc-article-pane .rc-scroll"),"article");
        const initObserver = () => observeReadOnScroll();
        if (window.requestIdleCallback && settings.markOnScroll) window.requestIdleCallback(initObserver, {timeout:500});
        else initObserver();
    }

    document.addEventListener("click", event => {
        const listSettingsButton=event.target.closest("[data-reeder-list-settings]");if(listSettingsButton){event.preventDefault();showListSettings();return;}
        const articleSettingsButton=event.target.closest("[data-reeder-article-settings]");if(articleSettingsButton){event.preventDefault();showArticleSettings();return;}
        const disclosure = event.target.closest(".rc-disclose");
        const folder = disclosure?.closest("[data-reeder-folder]");
        if (folder) {
            const id = folder.dataset.reederFolder;
            const expanded = disclosure.getAttribute("aria-expanded") !== "true";
            if (expanded) collapsedFolders.delete(id);
            else collapsedFolders.add(id);
            setFolderExpanded(folder, expanded);
            try { localStorage.setItem(folderStorageKey, JSON.stringify([...collapsedFolders])); } catch (_) {}
            return;
        }
        if (Date.now() < suppressClickUntil) { event.preventDefault(); event.stopImmediatePropagation(); return; }
        const image=event.target.closest("[data-pane=article] .body img,.rc-hero");if(image){event.preventDefault();lightbox(image);return;}
        const mark=event.target.closest(".rc-list form[action$='mark-all-as-read'] button");if(mark&&settings.askBefore&&!mark.closest("form").dataset.confirmed){event.preventDefault();event.stopImmediatePropagation();confirmMarkAll(mark.closest("form"));return;}
    },true);

    document.addEventListener("keydown", event => {
        const overlay=document.querySelector(".rc-sheet,.rc-lightbox");
        if (event.key === "Escape" && overlay) { event.preventDefault(); closeOverlay(); }
        if ((event.key === "Enter" || event.key === " ") && event.target.matches(".rc-hero")) { event.preventDefault(); lightbox(event.target); }
    });
    document.addEventListener("submit",event=>{const form=event.target;if(form.closest(".rc-list")&&form.action.endsWith("mark-all-as-read")){if(settings.askBefore&&!form.dataset.confirmed){event.preventDefault();event.stopImmediatePropagation();confirmMarkAll(form);}}},true);
    window.addEventListener("picoflux:reeder:toast",event=>toast(event.detail));
    window.addEventListener("picoflux:reeder:before-navigate",closeOverlay);
    window.addEventListener("popstate",closeOverlay);
    window.addEventListener("picoflux:reeder:after-swap",()=>initializeS5(root));
    window.addEventListener("picoflux:reeder:mark-all-complete", openNextSource);
    function clickSelector(selector) { const el=document.querySelector(selector); if(el) el.click(); }
    function openKeyboardOverlay() {
        const sheet=openOverlay("dialog");sheet.classList.add("rc-keys","rc-settings-sheet");sheet.setAttribute("aria-modal","true");
        sheet.setAttribute("aria-label","Reeder keyboard shortcuts");const h=document.createElement("h2");h.textContent="Reeder keyboard shortcuts";sheet.append(h);const close=document.createElement("button");close.type="button";close.className="rc-btn rc-sheet-close";close.textContent="×";close.setAttribute("aria-label","Close keyboard shortcuts");close.onclick=closeOverlay;sheet.prepend(close);
        const list=document.createElement("dl");
        const keys=["J / K / ↑ / ↓ — previous / next item","M — toggle read","S — star","L — read later","A — mark all","G / D — Reader View","I / O / Enter — open article","B / V — original","← / Esc / . — back","→ — forward","Space — scroll article","1 / 2 / 3 or Mod+1..3 — filters","N / P — next / previous source","R / ⇧R — refresh all / scope","U — sources","/ — search","+ — add subscription","? — shortcuts"];
        for(const label of keys){const div=document.createElement("div");div.textContent=label;list.append(div)}sheet.append(list);sheet.addEventListener("keydown",e=>trapSheetKey(e,sheet));sheet.querySelector("button")?.focus();
    }
    function navigateFilter(filter) {
        const target = document.querySelector(`.rc-filter [data-filter="${filter}"]`);
        if (target) target.click();
    }
    function selectedRow() { return document.querySelector(".rc-row.selected"); }
    function selectRow(row) { if (!row) return; rows().forEach(r => r.classList.remove("selected")); row.classList.add("selected"); row.scrollIntoView({block:"nearest"}); }
    function articleEntryAction(action) {
        const forms = [...document.querySelectorAll("[data-pane=article] form[data-reeder-action]")];
        const form = forms.find(candidate => {
            const path = routePathForURL(candidate.action);
            if (action === "read") return path === "/entry/status";
            if (action === "star") return path.startsWith("/entry/star/");
            return path.startsWith("/entry/save/");
        });
        const button = form?.querySelector("button[type=submit]");
        if (!form || !button || button.disabled) return false;
        form.requestSubmit(button);
        return true;
    }
    function currentEntryAction(action) {
        if (root.dataset.view === "article") { articleEntryAction(action); return; }
        const row = selectedRow() || document.querySelector(".rc-row");
        if (row) action === "read" ? toggleRead(row) : action === "star" ? toggleStar(row) : saveLater(row);
    }
    function moveSource(delta) {
        const sources = [...document.querySelectorAll(".rc-source-list .rc-src")].filter(source => !source.closest("[hidden]"));
        const index = sources.findIndex(source => source.classList.contains("selected"));
        const target = sources[(index + delta + sources.length) % sources.length];
        if (target) navigate(target.href);
    }
    function readerToggle(){const form=document.querySelector("form[action*='/entry/download/']");if(form)submitPaneAction(form)}
    function articleNeighbour(direction) { const link=document.querySelector(`[data-pane=article] [data-nav="${direction}"]`);if(link)navigate(link.href); }
    function listMove(delta) { const list=rows(); if(!list.length)return;const current=selectedRow();const index=current?list.indexOf(current):-1;selectRow(list[Math.max(0,Math.min(list.length-1,index+delta))]); }
    function openSelected() { const link=selectedRow()?.querySelector(".rc-row-inner")||document.querySelector(".rc-row-inner");if(link)navigate(link.href); }
    function isTyping(event){return event.target.closest("input,textarea,select,[contenteditable]:not([contenteditable=false])")}
    function isOverlayOpen(){return Boolean(document.querySelector(".rc-sheet,.rc-lightbox"))}
    document.addEventListener("keydown",event=>{
        if(document.body.dataset.disableKeyboardShortcuts==="true" || isTyping(event) || isOverlayOpen()) {
            if(event.key==="Escape" && isOverlayOpen()) closeOverlay();
            return;
        }
        if (root.dataset.view === "management") return;
        const key=event.key,mod=event.metaKey||event.ctrlKey;let handled=true;
        if (key === "Enter" && event.target.closest("a[href],button,summary")) return;
        if (key === " " && event.target.closest(".rc-disclose")) return;
        if(mod&&/^[123]$/.test(key)){navigateFilter({1:"starred",2:"unread",3:"all"}[key]);event.preventDefault();return;}
        if(mod||event.altKey)return;
        const article=root.dataset.view==="article";
        switch(key){
        case"j":case"ArrowDown": article?articleNeighbour("next"):listMove(1);break;
        case"k":case"ArrowUp": article?articleNeighbour("prev"):listMove(-1);break;
        case"m":currentEntryAction("read");break;case"s":currentEntryAction("star");break;case"l":currentEntryAction("save");break;
        case"a":requestMarkAll();break;case"g":case"d":readerToggle();break;
        case"i":case"o":case"Enter":openSelected();break;
        case"b":case"v":{const href=document.querySelector(".rc-doc [data-original-url]")?.dataset.originalUrl||document.querySelector(".rc-doc h1 a")?.href;if(href)window.open(href,"_blank","noopener");break;}
        case"Escape":case".":case"ArrowLeft":if(article)clickSelector("[data-pane=article] .rc-top [data-nav=close]");else navigate(withBasePath("/sources"));break;case"ArrowRight":window.history.forward();break;
        case" ":if(article){document.querySelector("[data-pane=article] .rc-scroll")?.scrollBy({top:(event.shiftKey?-1:1)*innerHeight*.85,behavior:matchMedia("(prefers-reduced-motion: reduce)").matches?"auto":"smooth"});}else handled=false;break;
        case"1":navigateFilter("starred");break;case"2":navigateFilter("unread");break;case"3":navigateFilter("all");break;
        case"n":moveSource(1);break;case"p":moveSource(-1);break;case"r":refreshCurrentList(false);break;case"R":refreshCurrentList(true);break;
        case"u":navigate(withBasePath("/sources"));break;case"/":document.querySelector(".rc-search-inline input")?.focus();break;case"+":navigate(withBasePath("/subscribe"));break;case"?":openKeyboardOverlay();break;default:handled=false;}
        if(handled)event.preventDefault();
    });


    root.classList.add("rc-enhanced");
    updatePaneActivation(root.dataset.view);
    window.addEventListener("resize", () => updatePaneActivation(root.dataset.view));
    initializeS5(root);
})();
