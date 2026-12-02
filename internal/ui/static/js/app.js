// Sentinel values for specific list navigation.
const TOP = 9999;
const BOTTOM = -9999;

// Simple Polyfill for browsers that don't support Trusted Types
// See https://caniuse.com/?search=trusted%20types
if (!window.trustedTypes || !trustedTypes.createPolicy) {
    window.trustedTypes = {
        createPolicy: (name, policy) => ({
            createScriptURL: src => src,
            createHTML: html => html,
        })
    };
}

const articleHTMLPolicy = trustedTypes.createPolicy('html', {createHTML: html => html});
window.picofluxHTMLPolicy = articleHTMLPolicy;
window.picofluxInitializeRoot = (root = document) => {
    initializeClickHandlers(root);
    initializeMediaPlayerHandlers(root);
    initializeEInkImageAdaptationToggle(root);
};

/**
 * Send a POST request to the specified URL with the given body.
 *
 * @param {string} url - The URL to send the request to.
 * @param {Object} [body] - The body of the request (optional).
 * @returns {Promise<Response>} The response from the fetch request.
 */
async function sendPOSTRequest(url, body = null, {expectRedirect = false, expectedRedirectURL = ""} = {}) {
    const options = {
        method: "POST",
        headers: {
            "X-Csrf-Token": document.body.dataset.csrfToken || ""
        }
    };

    if (body !== null) {
        options.headers["Content-Type"] = "application/json";
        options.body = JSON.stringify(body);
    }

    let response;
    try {
        response = await fetch(url, options);
    } catch (error) {
        throw new Error(document.body.dataset.requestError || error.message);
    }

    if (expectRedirect) {
        const finalURL = new URL(response.url, window.location.href);
        const loginURL = new URL(document.body.dataset.loginUrl || "/login", window.location.href);
        const redirectedToLogin = response.redirected && finalURL.origin === loginURL.origin && finalURL.pathname === loginURL.pathname;
        const contentType = response.headers.get("Content-Type") || "";
        const expectedURL = expectedRedirectURL
            ? new URL(expectedRedirectURL, window.location.href)
            : null;
        const unexpectedRedirect = expectedURL && (!response.redirected ||
            finalURL.origin !== expectedURL.origin || finalURL.pathname !== expectedURL.pathname);
        if (!response.redirected || redirectedToLogin ||
            unexpectedRedirect || !contentType.toLowerCase().startsWith("text/html")) {
            throw new Error(document.body.dataset.requestError || response.statusText);
        }
    } else if (response.redirected) {
        throw new Error(document.body.dataset.requestError || response.statusText);
    }

    if (!response.ok) {
        let message = document.body.dataset.requestError || response.statusText;
        try {
            const data = await response.clone().json();
            if (typeof data?.error_message === "string" && data.error_message) {
                message = data.error_message;
            }
        } catch (_) {
            // Keep the localized fallback for empty or non-JSON error bodies.
        }
        const error = new Error(message);
        error.status = response.status;
        throw error;
    }

    return response;
}

/**
 * Parse and validate a successful JSON POST response before mutating the page.
 *
 * @param {Response} response
 * @param {(data: any) => boolean} validator
 * @returns {Promise<any>}
 */
async function parsePOSTResponse(response, validator) {
    const contentType = response.headers.get("Content-Type") || "";
    if (!contentType.toLowerCase().startsWith("application/json")) {
        throw new Error(document.body.dataset.requestError);
    }

    let data;
    try {
        data = await response.json();
    } catch (_) {
        throw new Error(document.body.dataset.requestError);
    }
    if (!validator(data)) {
        throw new Error(document.body.dataset.requestError);
    }
    return data;
}

/**
 * Open a new tab with the given URL.
 *
 * @param {string} url
 */
function openNewTab(url) {
    const win = window.open(url, "_blank", "noreferrer");
    if (win) win.focus();
}

/**
 * Scroll the page to the given element.
 *
 * @param {Element} element
 * @param {boolean} evenIfOnScreen
 */
function scrollPageTo(element, evenIfOnScreen) {
    const windowScrollPosition = window.scrollY;
    const windowHeight = document.documentElement.clientHeight;
    const viewportPosition = windowScrollPosition + windowHeight;
    const itemBottomPosition = element.offsetTop + element.offsetHeight;

    if (evenIfOnScreen || viewportPosition - itemBottomPosition < 0 || viewportPosition - element.offsetTop > windowHeight) {
        window.scrollTo(0, element.offsetTop - 10);
    }
}

/**
 * Attach a click event listener to elements matching the selector.
 *
 * @param {string} selector
 * @param {function} callback
 * @param {boolean} noPreventDefault
 */
function onClick(selector, callback, noPreventDefault, root = document) {
    root.querySelectorAll(selector).forEach((element) => {
        element.onclick = (event) => {
            if (!noPreventDefault) {
                event.preventDefault();
            }
            callback(event);
        };
    });
}

/**
 * Attach an auxiliary click event listener to elements matching the selector.
 *
 * @param {string} selector
 * @param {function} callback
 * @param {boolean} noPreventDefault
 */
function onAuxClick(selector, callback, noPreventDefault, root = document) {
    root.querySelectorAll(selector).forEach((element) => {
        element.onauxclick = (event) => {
            if (!noPreventDefault) {
                event.preventDefault();
            }
            callback(event);
        };
    });
}

/**
 * Filter visible elements based on the selector.
 *
 * @param {string} selector
 * @returns {Array<Element>}
 */
function getVisibleElements(selector) {
    const elements = document.querySelectorAll(selector);
    return [...elements].filter((element) => element.offsetParent !== null);
}

/**
 * Get all visible entries on the current page.
 *
 * @return {Array<Element>}
 */
function getVisibleEntries() {
    return getVisibleElements(".items .item");
}

/**
 * Check if the current view is a list view.
 *
 * @returns {boolean}
 */
function isListView() {
    return document.querySelector(".items") !== null;
}

/**
 * Check if the current view is an entry view.
 *
 * @return {boolean}
 */
function isEntryView() {
    return document.querySelector("section.entry") !== null;
}

/**
 * Find the entry element for the given element.
 *
 * @returns {Element|null}
 */
function findEntry(element) {
    if (isListView()) {
        if (element) {
            return element.closest(".item");
        }
        return document.querySelector(".current-item");
    }
    return document.querySelector(".entry");
}

/**
 * Create an icon label element with the given text.
 *
 * @param {string} labelText - The text to display in the icon label.
 * @returns {Element} The created icon label element.
 */
function createIconLabelElement(labelText) {
    const labelElement = document.createElement("span");
    labelElement.classList.add("icon-label");
    labelElement.textContent = labelText;
    return labelElement;
}

/**
 * Set the icon and label element in the parent element.
 *
 * @param {Element} parentElement - The parent element to insert the icon and label into.
 * @param {string} iconName - The name of the icon to display.
 * @param {string} labelText - The text to display in the label.
 */
function setIconAndLabelElement(parentElement, iconName, labelText) {
    const iconElement = document.getElementById(`icon-template-${iconName}`);
    if (iconElement) {
        const iconClone = iconElement.content.cloneNode(true);
        parentElement.textContent = ""; // Clear existing content
        parentElement.appendChild(iconClone);
    }

    if (labelText) {
        const labelElement = createIconLabelElement(labelText);
        parentElement.appendChild(labelElement);
    }
}

/**
 * Set the button to a loading state and return its original child nodes.
 *
 * @param {Element} buttonElement - The button element to set to loading state.
 * @return {Node[]} The child nodes of the button before modification.
 */
function setButtonToLoadingState(buttonElement) {
    const originalChildNodes = Array.from(buttonElement.childNodes);

    buttonElement.dataset.loading = "true";
    buttonElement.setAttribute("aria-busy", "true");
    if ("disabled" in buttonElement) buttonElement.disabled = true;
    buttonElement.replaceChildren(createIconLabelElement(buttonElement.dataset.labelLoading));

    return originalChildNodes;
}

/**
 * Restore the button to its original state.
 *
 * @param {Element} buttonElement The button element to restore.
 * @param {Node[]} originalChildNodes The child nodes returned by setButtonToLoadingState.
 * @returns {void}
 */
function restoreButtonState(buttonElement, originalChildNodes) {
    buttonElement.replaceChildren(...originalChildNodes);
    delete buttonElement.dataset.loading;
    buttonElement.removeAttribute("aria-busy");
    if ("disabled" in buttonElement) buttonElement.disabled = false;
}

/**
 * Set the button to a saved state.
 *
 * @param {Element} buttonElement The button element to set to saved state.
 */
function setButtonToSavedState(buttonElement) {
    buttonElement.dataset.completed = "true";
    delete buttonElement.dataset.loading;
    buttonElement.removeAttribute("aria-busy");
    if ("disabled" in buttonElement) buttonElement.disabled = false;
    setIconAndLabelElement(buttonElement, "save", buttonElement.dataset.labelDone);
}

/**
 * Set the star button state.
 *
 * @param {Element} buttonElement - The button element to update.
 * @param {string} newState - The new state to set ("star" or "unstar").
 */
function setStarredButtonState(buttonElement, newState) {
    buttonElement.dataset.value = newState;
    delete buttonElement.dataset.loading;
    buttonElement.removeAttribute("aria-busy");
    if ("disabled" in buttonElement) buttonElement.disabled = false;
    const iconType = newState === "star" ? "unstar" : "star";
    setIconAndLabelElement(buttonElement, iconType, buttonElement.dataset[newState === "star" ? "labelUnstar" : "labelStar"]);
}

/**
 * Set the read status button state.
 *
 * @param {Element} buttonElement - The button element to update.
 * @param {string} newState - The new state to set ("read" or "unread").
 */
function setReadStatusButtonState(buttonElement, newState) {
    buttonElement.dataset.value = newState;
    delete buttonElement.dataset.loading;
    buttonElement.removeAttribute("aria-busy");
    if ("disabled" in buttonElement) buttonElement.disabled = false;
    const iconType = newState === "read" ? "unread" : "read";
    setIconAndLabelElement(buttonElement, iconType, buttonElement.dataset[newState === "read" ? "labelUnread" : "labelRead"]);
}

/**
 * Show a toast notification.
 *
 * @param {string} iconType - The type of icon to display.
 * @param {string} notificationMessage - The message to display in the toast.
 * @returns {void}
 */
function showToastNotification(iconType, notificationMessage) {
    const toastMsgElement = document.createElement("span");
    toastMsgElement.id = "toast-msg";

    setIconAndLabelElement(toastMsgElement, iconType, notificationMessage);

    const toastElementWrapper = document.createElement("div");
    toastElementWrapper.id = "toast-wrapper";
    toastElementWrapper.setAttribute("role", "alert");
    toastElementWrapper.setAttribute("aria-live", "assertive");
    toastElementWrapper.setAttribute("aria-atomic", "true");
    toastElementWrapper.appendChild(toastMsgElement);
    toastElementWrapper.addEventListener("animationend", () => {
        toastElementWrapper.remove();
    });

    document.body.appendChild(toastElementWrapper);

    setTimeout(() => toastElementWrapper.classList.add("toast-animate"), 100);
}

/**
 * Navigate to the current page from the top without preserving scroll position.
 *
 * Unlike location.reload(), location.replace() does not restore the previous
 * scroll position. We also clear the hash so the browser fetches the page
 * instead of treating location.replace() as an in-page jump.
 */
function reloadPageAtTop() {
    const url = new URL(window.location.href);
    url.hash = "";
    window.location.replace(url.href);
}

/**
 * Navigate to a specific page.
 *
 * @param {string} page - The page to navigate to.
 * @param {boolean} reloadOnFail - If true, reload the current page if the target page is not found.
 */
/**
 * Client-side reading history ("grace period" navigation).
 *
 * In the entry view, the server-rendered previous/next links are computed from
 * the current list filter (e.g. unread). Once an entry is marked read it leaves
 * that set, so the server "previous" link skips it and you can no longer step
 * back to an entry you just read -- annoying when you overshoot with n/j.
 *
 * To fix this without any server change we keep a small per-tab stack of the
 * entry URLs actually visited, in order, in sessionStorage. Previous/next then
 * walk that stack first (immune to read-status filtering) and only fall back to
 * the server links at the edges of the stack (new territory).
 */
const READING_HISTORY_KEY = "picoflux:reading-history";
const READING_HISTORY_MAX = 100;

function readingHistoryLoad() {
    try {
        const raw = sessionStorage.getItem(READING_HISTORY_KEY);
        if (raw) {
            const parsed = JSON.parse(raw);
            if (parsed && Array.isArray(parsed.urls)) return parsed;
        }
    } catch (e) { /* sessionStorage unavailable or corrupt */ }
    return { urls: [], index: -1 };
}

function readingHistorySave(state) {
    try {
        sessionStorage.setItem(READING_HISTORY_KEY, JSON.stringify(state));
    } catch (e) { /* ignore quota/availability errors */ }
}

/**
 * Record the current entry page in the reading history. No-op outside the
 * entry view. Detects back/forward moves within the existing stack and only
 * grows the stack when navigating to genuinely new entries.
 */
function recordReadingHistory() {
    if (!isEntryView()) return;

    const url = window.location.pathname + window.location.search;
    const state = readingHistoryLoad();
    const { urls, index } = state;

    if (index >= 0 && urls[index] === url) {
        return; // reload of the current entry
    } else if (index > 0 && urls[index - 1] === url) {
        state.index = index - 1; // stepped back within the stack
    } else if (index >= 0 && index < urls.length - 1 && urls[index + 1] === url) {
        state.index = index + 1; // stepped forward within the stack
    } else {
        // New entry: drop any forward history and push it on top.
        const trimmed = urls.slice(0, index + 1);
        trimmed.push(url);
        while (trimmed.length > READING_HISTORY_MAX) trimmed.shift();
        state.urls = trimmed;
        state.index = trimmed.length - 1;
    }

    readingHistorySave(state);
}

/**
 * Navigate within the reading history.
 *
 * @param {number} direction -1 for previous, +1 for next.
 * @returns {boolean} true if it navigated, false if at the edge of the stack.
 */
function readingHistoryTarget(direction) {
    const state = readingHistoryLoad();
    const target = state.index + direction;
    if (target >= 0 && target < state.urls.length) return state.urls[target];
    return null;
}

function readingHistoryGo(direction) {
    const url = readingHistoryTarget(direction);
    if (url) {
        document.location.href = url;
        return true;
    }
    return false;
}

function readingHistoryDirectionFromPage(page) {
    if (page === "previous") return -1;
    if (page === "next") return 1;
    return 0;
}

function initializeEInkImageAdaptationToggle(root = document) {
    root.querySelectorAll(".entry-content img, .entry-enclosures img").forEach((image) => {
        if (image._picofluxEinkBound === true) return;
        const picture = image.closest("picture");
        const pictureSources = picture ? Array.from(picture.querySelectorAll("source[data-original-srcset]")) : [];
        if (!image.dataset.originalSrc && !image.dataset.originalSrcset && pictureSources.length === 0) return;

        image._picofluxEinkBound = true;
        image.dataset.adaptedSrc = image.getAttribute("src") || "";
        image.dataset.adaptedSrcset = image.getAttribute("srcset") || "";
        const adaptedSources = pictureSources.map((source) => ({
            source,
            srcset: source.getAttribute("srcset") || ""
        }));

        image.title = image.title || "Click to toggle the original image";
        image.addEventListener("click", (event) => {
            if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;

            const showOriginal = image.classList.toggle("image-adaptation-off");
            const src = showOriginal ? image.dataset.originalSrc : image.dataset.adaptedSrc;
            const srcset = showOriginal ? image.dataset.originalSrcset : image.dataset.adaptedSrcset;
            if (src) image.setAttribute("src", src);
            else image.removeAttribute("src");
            if (srcset) image.setAttribute("srcset", srcset);
            else image.removeAttribute("srcset");

            for (const adaptedSource of adaptedSources) {
                const sourceSrcset = showOriginal
                    ? adaptedSource.source.dataset.originalSrcset
                    : adaptedSource.srcset;
                if (sourceSrcset) adaptedSource.source.setAttribute("srcset", sourceSrcset);
                else adaptedSource.source.removeAttribute("srcset");
            }
        });
    });
}

function updateReadingHistoryPaginationLinks() {
    if (!isEntryView()) return;

    for (const [page, direction, selector, rel] of [
        ["previous", -1, ".pagination-prev", "prev"],
        ["next", 1, ".pagination-next", "next"],
    ]) {
        const url = readingHistoryTarget(direction);
        if (!url) continue;

        const container = document.querySelector(selector);
        if (!container) continue;

        let link = container.querySelector(`a[data-page=${page}]`);
        if (!link) {
            const label = container.textContent.trim();
            container.textContent = "";
            link = document.createElement("a");
            link.dataset.page = page;
            link.rel = rel;
            link.textContent = label;
            container.appendChild(link);
        }

        link.href = url;
        container.classList.remove("disabled");
    }
}

function goToPage(page, reloadOnFail = false) {
    if (isEntryView()) {
        const direction = readingHistoryDirectionFromPage(page);
        if (direction !== 0 && readingHistoryGo(direction)) return true;
    }

    const element = document.querySelector(`:is(a, button)[data-page=${page}]`);

    if (element) {
        if (typeof element.click === "function") element.click();
        else document.location.href = element.href;
        return true;
    }
    if (reloadOnFail) {
        reloadPageAtTop();
        return true;
    }
    return false;
}

/**
 * Navigate to the previous page.
 *
 * If the offset is a KeyboardEvent, it will navigate to the previous item in the list.
 * If the offset is a number, it will jump that many items in the list.
 * If the offset is TOP, it will jump to the first item in the list.
 * If the offset is BOTTOM, it will jump to the last item in the list.
 * If the current view is an entry view, it will redirect to the previous page.
 *
 * @param {number|KeyboardEvent} offset - How many items to jump for focus.
 */
function goToPreviousPage(offset) {
    if (offset instanceof KeyboardEvent) offset = -1;
    if (isListView()) return goToListItem(offset);
    if (!isEntryView()) return false;
    return readingHistoryGo(-1) || goToPage("previous");
}

/**
 * Navigate to the next page.
 *
 * If the offset is a KeyboardEvent, it will navigate to the next item in the list.
 * If the offset is a number, it will jump that many items in the list.
 * If the offset is TOP, it will jump to the first item in the list.
 * If the offset is BOTTOM, it will jump to the last item in the list.
 * If the current view is an entry view, it will redirect to the next page.
 *
 * @param {number|KeyboardEvent} offset - How many items to jump for focus.
 */
function goToNextPage(offset) {
    if (offset instanceof KeyboardEvent) offset = 1;
    if (isListView()) return goToListItem(offset);
    if (!isEntryView()) return false;
    return readingHistoryGo(1) || goToPage("next");
}

/**
 * Navigate to the individual feed or feeds page.
 *
 * If the current view is an entry view, it will redirect to the feed link of the entry.
 * If the current view is a list view, it will redirect to the feeds page.
 */
function goToFeedOrFeedsPage() {
    if (isEntryView()) {
        goToFeedPage();
    } else {
        goToPage("feeds");
    }
}

/**
 * Navigate to the feed page of the current entry.
 *
 * If the current view is an entry view, it will redirect to the feed link of the entry.
 * If the current view is a list view, it will redirect to the feed link of the currently selected item.
 * If no feed link is available, it will do nothing.
 */
function goToFeedPage() {
    if (isEntryView()) {
        const feedAnchor = document.querySelector("span.entry-website a");
        if (feedAnchor !== null) {
            window.location.href = feedAnchor.href;
        }
    } else {
        const currentItemFeed = document.querySelector(".current-item :is(a, button)[data-feed-link]");
        if (currentItemFeed !== null) {
            window.location.href = currentItemFeed.getAttribute("href");
        }
    }
}

/**
 * Navigate to the add subscription page.
 *
 * @returns {void}
 */
function goToAddSubscriptionPage() {
    window.location.href = document.body.dataset.addSubscriptionUrl;
}

/**
 * Navigate to the next or previous item in the list.
 *
 * If the offset is TOP, it will jump to the first item in the list.
 * If the offset is BOTTOM, it will jump to the last item in the list.
 * If the offset is a number, it will jump that many items in the list.
 * If the current view is an entry view, it will redirect to the next or previous page.
 *
 * @param {number} offset - How many items to jump for focus.
 * @return {void}
 */
function goToListItem(offset) {
    const items = getVisibleEntries();
    if (items.length === 0) {
        return false;
    }

    const currentItem = document.querySelector(".current-item");

    // If no current item exists, select the first item
    if (!currentItem) {
        items[0].classList.add("current-item");
        items[0].focus();
        scrollPageTo(items[0]);
        return true;
    }

    // Find the index of the current item
    const currentIndex = items.indexOf(currentItem);
    if (currentIndex === -1) {
        // Current item not found in visible items, select first item
        currentItem.classList.remove("current-item");
        items[0].classList.add("current-item");
        items[0].focus();
        scrollPageTo(items[0]);
        return true;
    }

    // Calculate the new item index
    let newIndex;
    if (offset === TOP) {
        newIndex = 0;
    } else if (offset === BOTTOM) {
        newIndex = items.length - 1;
    } else {
        newIndex = (currentIndex + offset + items.length) % items.length;
    }

    // Update selection if moving to a different item
    if (newIndex !== currentIndex) {
        const newItem = items[newIndex];

        currentItem.classList.remove("current-item");
        newItem.classList.add("current-item");
        newItem.focus();
        scrollPageTo(newItem);
        return true;
    }
    return false;
}

/**
 * Handle the share action for the entry.
 *
 * If the share status is "shared", it will trigger the Web Share API.
 * If the share status is "share", it will send an Ajax request to fetch the share URL and then trigger the Web Share API.
 * If the Web Share API is not supported, it will redirect to the entry URL.
 */
async function handleEntryShareAction() {
    const link = document.querySelector(':is(a, button)[data-share-status]');
    if (link.dataset.shareStatus === "shared") {
        const title = document.querySelector(".entry-header > h1 > a");
        const url = link.href;

        if (!navigator.canShare) {
            console.error("Your browser doesn't support the Web Share API.");
            window.location = url;
            return;
        }
        try {
            await navigator.share({
                title: title ? title.textContent : url,
                url: url
            });
        } catch (err) {
            console.error(err);
        }
    }
}

/**
 * Toggle the ARIA attributes on the main menu based on the viewport width.
 */
function toggleAriaAttributesOnMainMenu() {
    const logoElement = document.querySelector(".logo");
    const homePageLinkElement = document.querySelector(".logo > a");

    if (!logoElement || !homePageLinkElement) return;

    const isMobile = document.documentElement.clientWidth < 650;

    if (isMobile) {
        const navMenuElement = document.getElementById("header-menu");
        const isExpanded = navMenuElement?.classList.contains("js-menu-show") ?? false;
        const toggleButtonLabel = logoElement.getAttribute("data-toggle-button-label");

        // Set mobile menu button attributes
        Object.assign(logoElement, {
            role: "button",
            tabIndex: 0,
            ariaLabel: toggleButtonLabel,
            ariaExpanded: isExpanded.toString()
        });
        homePageLinkElement.tabIndex = -1;
    } else {
        // Remove mobile menu button attributes
        ["role", "tabindex", "aria-expanded", "aria-label"].forEach(attr => {
            logoElement.removeAttribute(attr);
        });
        homePageLinkElement.removeAttribute("tabindex");
    }
}

/**
 * Toggle the main menu dropdown.
 *
 * @param {Event} event - The event object.
 */
function toggleMainMenuDropdown(event) {
    // Only handle Enter, Space, or click events
    if (event.type === "keydown" && !["Enter", " "].includes(event.key)) {
        return;
    }

    // Prevent default only if element has role attribute (mobile menu button)
    if (event.currentTarget.getAttribute("role")) {
        event.preventDefault();
    }

    const navigationMenu = document.querySelector(".header nav ul");
    const menuToggleButton = document.querySelector(".logo");

    if (!navigationMenu || !menuToggleButton) {
        return;
    }

    const isShowing = navigationMenu.classList.toggle("js-menu-show");
    menuToggleButton.setAttribute("aria-expanded", isShowing.toString());
}

/**
 * Initialize the main menu handlers.
 */
function initializeMainMenuHandlers() {
    toggleAriaAttributesOnMainMenu();
    window.addEventListener("resize", toggleAriaAttributesOnMainMenu, { passive: true });

    const logoElement = document.querySelector(".logo");
    if (logoElement) {
        logoElement.addEventListener("click", toggleMainMenuDropdown);
        logoElement.addEventListener("keydown", toggleMainMenuDropdown);
    }

    onClick(".header nav li", (event) => {
        const linkElement = event.target.closest("a") || event.target.querySelector("a");
        if (linkElement && !event.ctrlKey && !event.shiftKey && !event.metaKey) {
            event.preventDefault();
            window.location.href = linkElement.getAttribute("href");
        }
    }, true);
}

/**
 * This function changes the button label to the loading state and disables the button.
 *
 * @returns {void}
 */
function initializeFormHandlers() {
    document.querySelectorAll("form").forEach((element) => {
        element.onsubmit = () => {
            const buttons = element.querySelectorAll("button[type=submit]");
            buttons.forEach((button) => {
                if (button.dataset.labelLoading) {
                    button.textContent = button.dataset.labelLoading;
                }
                button.disabled = true;
            });
        };
    });
}

/**
 * Show the keyboard shortcuts modal.
 */
function showKeyboardShortcutsAction() {
    document.getElementById("keyboard-shortcuts-modal").showModal();
}

/**
 * Mark all visible entries on the current page as read.
 */
function markPageAsReadAction() {
    const actionElement = document.querySelector(":is(a, button)[data-action=markPageAsRead]");
    const items = getVisibleEntries();
    if (items.length === 0 || actionElement?.dataset.loading) return;
    if (actionElement) actionElement.dataset.loading = "true";

    const entryIDs = items.map((element) => parseInt(element.dataset.id, 10));

    return updateEntriesStatus(entryIDs, "read", () => {
        items.forEach((element) => element.classList.add("item-status-read"));
        const element = document.querySelector(":is(a, button)[data-action=markPageAsRead]");
        const showOnlyUnread = element?.dataset.showOnlyUnread || false;

        if (showOnlyUnread) {
            reloadPageAtTop();
        } else {
            goToPage("next", true);
        }
    }).finally(() => {
        if (actionElement) delete actionElement.dataset.loading;
    });
}

/**
 * Handle entry status changes from the list view and entry view.
 * Focus the next or the previous entry if it exists.
 *
 * @param {string} navigationDirection Navigation direction: "previous" or "next".
 * @param {Element} element Element that triggered the action.
 * @param {boolean} setToRead If true, set the entry to read instead of toggling the status.
 * @returns {void}
 */
function handleEntryStatus(navigationDirection, element, setToRead) {
    const currentEntry = findEntry(element);
    if (!currentEntry) return;

    const buttonElement = currentEntry.querySelector(":is(a, button)[data-toggle-status]");
    const needsUpdate = !setToRead || buttonElement?.dataset.value === "unread";
    const statusUpdate = needsUpdate ? toggleEntryStatus(currentEntry, isEntryView()) : null;
    if (!isListView() || !currentEntry.classList.contains("current-item")) return statusUpdate;

    const navigate = () => {
        switch (navigationDirection) {
        case "previous":
            goToListItem(-1);
            break;
        case "next":
            goToListItem(1);
            break;
        }
    };
    if (statusUpdate) return statusUpdate.then(navigate).catch(() => {});
    navigate();
}

/**
 * Toggle the entry status between "read" and "unread".
 *
 * @param {Element} element The entry element to toggle the status for.
 * @param {boolean} toasting If true, show a toast notification after toggling the status.
 */
function toggleEntryStatus(element, toasting) {
    const entryID = parseInt(element.dataset.id, 10);
    const buttonElement = element.querySelector(":is(a, button)[data-toggle-status]");
    if (!buttonElement || buttonElement.dataset.loading) return;

    const currentStatus = buttonElement.dataset.value;
    const newStatus = currentStatus === "read" ? "unread" : "read";
    const originalChildNodes = setButtonToLoadingState(buttonElement);

    return updateEntriesStatus([entryID], newStatus, () => {
        setReadStatusButtonState(buttonElement, newStatus);

        if (toasting) {
            showToastNotification(newStatus, currentStatus === "read" ? buttonElement.dataset.toastUnread : buttonElement.dataset.toastRead);
        }

        element.classList.replace(`item-status-${currentStatus}`, `item-status-${newStatus}`);

        if (isListView() && getVisibleEntries().length === 0) {
            window.location.reload();
        }
    }).catch((error) => {
        console.error("Unable to update entry status:", error);
        restoreButtonState(buttonElement, originalChildNodes);
        showToastNotification("", error.message || document.body.dataset.requestError);
        throw error;
    });
}

/**
 * Handle the refresh of all feeds.
 *
 * This submits a real form POST to the URL specified in the data-refresh-all-feeds-url
 * attribute of the body element, so the browser follows the redirect once and renders the
 * server-side flash message, matching the behavior of the menu button.
 */
function handleRefreshAllFeedsAction() {
    const refreshAllFeedsUrl = document.body.dataset.refreshAllFeedsUrl;
    if (!refreshAllFeedsUrl) {
        return;
    }

    const form = document.createElement("form");
    form.method = "post";
    form.action = refreshAllFeedsUrl;

    const csrfField = document.createElement("input");
    csrfField.type = "hidden";
    csrfField.name = "csrf";
    csrfField.value = document.body.dataset.csrfToken || "";
    form.appendChild(csrfField);

    document.body.appendChild(form);
    form.submit();
}

/**
 * Update the status of multiple entries.
 *
 * @param {Array<number>} entryIDs - The IDs of the entries to update.
 * @param {string} status - The new status to set for the entries (e.g., "read", "unread").
 */
function updateEntriesStatus(entryIDs, status, callback) {
    const url = document.body.dataset.entriesStatusUrl;
    return sendPOSTRequest(url, { entry_ids: entryIDs, status: status })
        .then((response) => parsePOSTResponse(response, (count) => Number.isSafeInteger(count) && count >= 0))
        .then((count) => {
            if (callback) callback(count);
            updateUnreadCounterValue(status === "read" ? -count : count);
            return count;
        });
}

/**
 * Handle save entry from list view and entry view.
 *
 * @param {Element|null} element - The element that triggered the save action (optional).
 */
function handleSaveEntryAction(element = null) {
    const currentEntry = findEntry(element);
    if (!currentEntry) return;

    const buttonElement = currentEntry.querySelector(":is(a, button)[data-save-entry]");
    if (!buttonElement || buttonElement.dataset.completed || buttonElement.dataset.loading) return;

    const originalChildNodes = setButtonToLoadingState(buttonElement);
    sendPOSTRequest(buttonElement.dataset.saveUrl)
        .then((response) => parsePOSTResponse(response, (data) => typeof data?.message === "string" && data.message.length > 0))
        .then(() => {
            setButtonToSavedState(buttonElement);
            if (isEntryView()) {
                showToastNotification("save", buttonElement.dataset.toastDone);
            }
        })
        .catch((error) => {
            console.error("Unable to save entry:", error);
            restoreButtonState(buttonElement, originalChildNodes);
            showToastNotification("", error.message || document.body.dataset.requestError);
        });
}

/**
 * Handle starring an entry.
 *
 * @param {Element} element - The element that triggered the star action.
 */
function handleStarAction(element) {
    const currentEntry = findEntry(element);
    if (!currentEntry) return;

    const buttonElement = currentEntry.querySelector(":is(a, button)[data-toggle-starred]");
    if (!buttonElement || buttonElement.dataset.loading) return;

    const originalChildNodes = setButtonToLoadingState(buttonElement);
    sendPOSTRequest(buttonElement.dataset.starUrl)
        .then((response) => parsePOSTResponse(response, (data) => typeof data?.starred === "boolean"))
        .then(({ starred }) => {
            const newState = starred ? "star" : "unstar";
            setStarredButtonState(buttonElement, newState);

            if (isEntryView()) {
                showToastNotification(newState, buttonElement.dataset[starred ? "toastStar" : "toastUnstar"]);
            }
        })
        .catch((error) => {
            console.error("Unable to change starred state:", error);
            restoreButtonState(buttonElement, originalChildNodes);
            showToastNotification("", error.message || document.body.dataset.requestError);
        });
}

/**
 * Handle fetching the original content of an entry.
 *
 * @returns {void}
 */
function handleFetchOriginalContentAction() {
    if (isListView()) return;

    const buttonElement = document.querySelector(":is(a, button)[data-fetch-content-entry]");
    if (!buttonElement || buttonElement.dataset.loading) return;

    const originalChildNodes = setButtonToLoadingState(buttonElement);

    sendPOSTRequest(buttonElement.dataset.fetchContentUrl)
        .then((response) => parsePOSTResponse(response, (data) =>
            typeof data?.content === "string" && data.content.length > 0 && typeof data?.reading_time === "string"))
        .then((data) => {
            document.querySelector(".entry-content").innerHTML = articleHTMLPolicy.createHTML(data.content);
            const entryReadingtimeElement = document.querySelector(".entry-reading-time");
            if (entryReadingtimeElement) {
                entryReadingtimeElement.textContent = data.reading_time;
            }
            initializeEInkImageAdaptationToggle();
        })
        .catch((error) => {
            console.error("Unable to fetch original content:", error);
            showToastNotification("", error.message || document.body.dataset.requestError);
        })
        .finally(() => {
            restoreButtonState(buttonElement, originalChildNodes);
        });
}

/**
 * Open the original link of an entry.
 *
 * @param {boolean} openLinkInCurrentTab - Whether to open the link in the current tab.
 * @returns {void}
 */
function openOriginalLinkAction(openLinkInCurrentTab) {
    if (isEntryView()) {
        openOriginalLinkFromEntryView(openLinkInCurrentTab);
    } else if (isListView()) {
        openOriginalLinkFromListView();
    }
}

/**
 * Open the original link from entry view.
 *
 * @param {boolean} openLinkInCurrentTab - Whether to open the link in the current tab.
 * @returns {void}
 */
function openOriginalLinkFromEntryView(openLinkInCurrentTab) {
    const entryLink = document.querySelector(".entry h1 a");
    if (!entryLink) return;

    const url = entryLink.getAttribute("href");
    if (openLinkInCurrentTab) {
        window.location.href = url;
    } else {
        openNewTab(url);
    }
}

/**
 * Open the original link from list view.
 *
 * @returns {void}
 */
function openOriginalLinkFromListView() {
    const currentItem = document.querySelector(".current-item");
    const originalLink = currentItem?.querySelector(":is(a, button)[data-original-link]");

    if (!currentItem || !originalLink) return;

    // Open the link
    openNewTab(originalLink.getAttribute("href"));

    // Don't navigate or mark as read on starred page
    const isStarredPage = document.location.href === document.querySelector(':is(a, button)[data-page=starred]').href;
    if (isStarredPage) return;

    if (currentItem.classList.contains("item-status-unread")) {
        const entryID = parseInt(currentItem.dataset.id, 10);
        updateEntriesStatus([entryID], "read", () => {
            currentItem.classList.replace("item-status-unread", "item-status-read");
            goToListItem(1);
        }).catch((error) => {
            showToastNotification("", error.message || document.body.dataset.requestError);
        });
    } else {
        goToListItem(1);
    }
}

/**
 * Open the comments link of an entry.
 *
 * @param {boolean} openLinkInCurrentTab - Whether to open the link in the current tab.
 * @returns {void}
 */
function openCommentLinkAction(openLinkInCurrentTab) {
    const entryLink = document.querySelector(isListView() ? ".current-item :is(a, button)[data-comments-link]" : ":is(a, button)[data-comments-link]");

    if (entryLink) {
        if (openLinkInCurrentTab) {
            window.location.href = entryLink.getAttribute("href");
        } else {
            openNewTab(entryLink.getAttribute("href"));
        }
    }
}

/**
 * Open the selected item in the current view.
 *
 * If the current view is a list view, it will navigate to the link of the currently selected item.
 * If the current view is an entry view, it will navigate to the link of the entry.
 */
function openSelectedItemAction() {
    const currentItemLink = document.querySelector(".current-item .item-title a");
    if (currentItemLink) {
        window.location.href = currentItemLink.getAttribute("href");
    }
}

/**
 * Unsubscribe from the feed of the currently selected item.
 */
function handleRemoveFeedAction() {
    const unsubscribeLink = document.querySelector("[data-action=remove-feed]");
    if (unsubscribeLink && !unsubscribeLink.dataset.loading) {
        unsubscribeLink.dataset.loading = "true";
        sendPOSTRequest(unsubscribeLink.dataset.url, null, {
            expectRedirect: true,
            expectedRedirectURL: unsubscribeLink.dataset.redirectUrl || ""
        }).then(() => {
            window.location.href = unsubscribeLink.dataset.redirectUrl || window.location.href;
        }).catch((error) => {
            delete unsubscribeLink.dataset.loading;
            showToastNotification("", error.message || document.body.dataset.requestError);
        });
    }
}

/**
 * Scroll the page to the currently selected item.
 */
function scrollToCurrentItemAction() {
    const currentItem = document.querySelector(".current-item");
    if (currentItem) {
        scrollPageTo(currentItem, true);
    }
}

/**
 * Update the unread counter value.
 *
 * @param {number} delta - The amount to change the counter by.
 */
function updateUnreadCounterValue(delta) {
    document.querySelectorAll("span.unread-counter").forEach((element) => {
        const oldValue = parseInt(element.textContent, 10);
        element.textContent = oldValue + delta;
    });

    if (window.location.href.endsWith('/unread')) {
        const oldValue = parseInt(document.title.split('(')[1], 10);
        const newValue = oldValue + delta;
        document.title = document.title.replace(/\(\d+\)/, `(${newValue})`);
    }
}

/**
 * Handle confirmation messages for actions that require user confirmation.
 *
 * This function modifies the link element to show a confirmation question with "Yes" and "No" buttons.
 * If the user clicks "Yes", it calls the provided callback with the URL and redirect URL.
 * If the user clicks "No", it either redirects to a no-action URL or restores the link element.
 *
 * @param {Element} linkElement - The link or button element that triggered the confirmation.
 * @param {function} callback - The callback function to execute if the user confirms the action.
 * @returns {void}
 */
function handleConfirmationMessage(linkElement, callback) {
    if (linkElement.tagName !== 'A' && linkElement.tagName !== "BUTTON") {
        linkElement = linkElement.parentNode;
    }

    linkElement.style.display = "none";

    const containerElement = linkElement.parentNode;
    const questionElement = document.createElement("span");

    function createLoadingElement() {
        const loadingElement = document.createElement("span");
        loadingElement.className = "loading";
        loadingElement.appendChild(document.createTextNode(linkElement.dataset.labelLoading));

        questionElement.remove();
        containerElement.appendChild(loadingElement);
        return loadingElement;
    }

    function runConfirmedAction(loadingElement, action) {
        const recover = (error) => {
            loadingElement.remove();
            linkElement.style.display = "inline";
            showToastNotification("", error?.message || document.body.dataset.requestError);
        };
        try {
            const result = action();
            if (result && typeof result.catch === "function") result.catch(recover);
        } catch (error) {
            recover(error);
        }
    }

    const yesElement = document.createElement("button");
    yesElement.appendChild(document.createTextNode(linkElement.dataset.labelYes));
    yesElement.onclick = (event) => {
        event.preventDefault();

        const loadingElement = createLoadingElement();
        runConfirmedAction(loadingElement, () => callback(linkElement.dataset.url, linkElement.dataset.redirectUrl));
    };

    const noElement = document.createElement("button");
    noElement.appendChild(document.createTextNode(linkElement.dataset.labelNo));
    noElement.onclick = (event) => {
        event.preventDefault();

        const noActionUrl = linkElement.dataset.noActionUrl;
        if (noActionUrl) {
            const loadingElement = createLoadingElement();
            runConfirmedAction(loadingElement, () => callback(noActionUrl, linkElement.dataset.redirectUrl));
        } else {
            linkElement.style.display = "inline";
            questionElement.remove();
        }
    };

    questionElement.className = "confirm";
    questionElement.appendChild(document.createTextNode(`${linkElement.dataset.labelQuestion} `));
    questionElement.appendChild(yesElement);
    questionElement.appendChild(document.createTextNode(", "));
    questionElement.appendChild(noElement);

    containerElement.appendChild(questionElement);
}

/**
 * Check if the player is actually playing a media
 *
 * @param mediaElement the player element itself
 * @returns {boolean}
 */
function isPlayerPlaying(mediaElement) {
    return mediaElement &&
        mediaElement.currentTime > 0 &&
        !mediaElement.paused &&
        !mediaElement.ended &&
        mediaElement.readyState > 2; // https://developer.mozilla.org/en-US/docs/Web/API/HTMLMediaElement/readyState
}

/**
 * Handle player progression save and mark as read on completion.
 *
 * This function is triggered on the `timeupdate` event of the media player.
 * It saves the current playback position and marks the entry as read if the completion percentage is reached.
 *
 * @param {Element} playerElement The media player element (audio or video).
 */
function handlePlayerProgressionSaveAndMarkAsReadOnCompletion(playerElement) {
    if (!isPlayerPlaying(playerElement)) {
        return;
    }

    const currentPositionInSeconds = Math.floor(playerElement.currentTime);
    const lastKnownPositionInSeconds = parseInt(playerElement.dataset.lastPosition, 10);
    const markAsReadOnCompletion = parseFloat(playerElement.dataset.markReadOnCompletion);
    const recordInterval = 10;

    // We limit the number of update to only one by interval. Otherwise, we would have multiple update per seconds
    if (currentPositionInSeconds >= (lastKnownPositionInSeconds + recordInterval) ||
        currentPositionInSeconds <= (lastKnownPositionInSeconds - recordInterval)
    ) {
        playerElement.dataset.lastPosition = currentPositionInSeconds.toString();

        sendPOSTRequest(playerElement.dataset.saveUrl, { progression: currentPositionInSeconds })
            .catch(() => {
                // A later media event will retry. Do not let a background save
                // become an unhandled promise rejection or alter playback state.
            });

        // Handle the mark as read on completion
        if (markAsReadOnCompletion >= 0 && playerElement.duration > 0) {
            const completion =  currentPositionInSeconds / playerElement.duration;
            if (completion >= markAsReadOnCompletion) {
                handleEntryStatus("none", document.querySelector(":is(a, button)[data-toggle-status]"), true);
            }
        }
    }
}

/**
 * Handle media control actions like seeking and changing playback speed.
 *
 * This function is triggered by clicking on media control buttons.
 * It adjusts the playback position or speed of media elements with the same enclosure ID.
 *
 * @param {Element} mediaPlayerButtonElement
 */
function handleMediaControlButtonClick(mediaPlayerButtonElement) {
    const actionType = mediaPlayerButtonElement.dataset.enclosureAction;
    const actionValue = parseFloat(mediaPlayerButtonElement.dataset.actionValue);
    const enclosureID = mediaPlayerButtonElement.dataset.enclosureId;
    const mediaElements = document.querySelectorAll(`audio[data-enclosure-id="${enclosureID}"],video[data-enclosure-id="${enclosureID}"]`);
    const speedIndicatorElements = document.querySelectorAll(`span.speed-indicator[data-enclosure-id="${enclosureID}"]`);
    mediaElements.forEach((mediaElement) => {
        switch (actionType) {
        case "seek":
            mediaElement.currentTime = Math.max(mediaElement.currentTime + actionValue, 0);
            break;
        case "speed":
            // 0.25 was chosen because it will allow to get back to 1x in two "faster" clicks.
            // A lower value would result in a playback rate of 0, effectively pausing playback.
            mediaElement.playbackRate = Math.max(0.25, mediaElement.playbackRate + actionValue);
            speedIndicatorElements.forEach((speedIndicatorElement) => {
                speedIndicatorElement.innerText = `${mediaElement.playbackRate.toFixed(2)}x`;
            });
            break;
        case "speed-reset":
            mediaElement.playbackRate = actionValue ;
            speedIndicatorElements.forEach((speedIndicatorElement) => {
                // Two digit precision to ensure we always have the same number of characters (4) to avoid controls moving when clicking buttons because of more or less characters.
                // The trick only works on rates less than 10, but it feels an acceptable trade-off considering the feature
                speedIndicatorElement.innerText = `${mediaElement.playbackRate.toFixed(2)}x`;
            });
            break;
        }
    });
}

/**
 * Initialize media player event handlers.
 */
function initializeMediaPlayerHandlers(root = document) {
    root.querySelectorAll("button[data-enclosure-action]").forEach((element) => {
        if (element._picofluxMediaBound === true) return;
        element._picofluxMediaBound = true;
        element.addEventListener("click", () => handleMediaControlButtonClick(element));
    });

    // Set playback from the last position if available
    root.querySelectorAll("audio[data-last-position],video[data-last-position]").forEach((element) => {
        if (element.dataset.lastPosition) {
            element.currentTime = element.dataset.lastPosition;
        }
        element.ontimeupdate = () => handlePlayerProgressionSaveAndMarkAsReadOnCompletion(element);
    });

    // Set playback speed from the data attribute if available
    root.querySelectorAll("audio[data-playback-rate],video[data-playback-rate]").forEach((element) => {
        if (element.dataset.playbackRate) {
            element.playbackRate = element.dataset.playbackRate;
            if (element.dataset.enclosureId) {
                document.querySelectorAll(`span.speed-indicator[data-enclosure-id="${element.dataset.enclosureId}"]`).forEach((speedIndicatorElement) => {
                    speedIndicatorElement.innerText = `${parseFloat(element.dataset.playbackRate).toFixed(2)}x`;
                });
            }
        }
    });
}

/**
 * Initialize the service worker and PWA installation prompt.
 */
function initializeServiceWorker() {
    // Register service worker if supported
    if ("serviceWorker" in navigator) {
        const serviceWorkerURL = document.body.dataset.serviceWorkerUrl;
        if (serviceWorkerURL) {
            const ttpolicy = trustedTypes.createPolicy('url', {createScriptURL: src => src});
            navigator.serviceWorker.register(ttpolicy.createScriptURL(serviceWorkerURL), {
                type: "module",
                scope: serviceWorkerURL.slice(0, serviceWorkerURL.indexOf("/js/")) + "/"
            }).then(async () => {
                const registration = await navigator.serviceWorker.ready;
                if (registration.active && navigator.onLine) {
                    const channel = new MessageChannel();
                    channel.port1.onmessage = () => { document.body.dataset.offlineCacheReady = "true"; };
                    registration.active.postMessage({type: "REFRESH_OFFLINE"}, [channel.port2]);
                }
            }).catch((error) => {
                console.error("Service Worker registration failed:", error);
            });
        }
    }

    // PWA installation prompt handling
    window.addEventListener("beforeinstallprompt", (event) => {
        let deferredPrompt = event;
        const promptHomeScreen = document.getElementById("prompt-home-screen");
        const btnAddToHomeScreen = document.getElementById("btn-add-to-home-screen");

        if (!promptHomeScreen || !btnAddToHomeScreen) return;

        promptHomeScreen.style.display = "block";

        btnAddToHomeScreen.addEventListener("click", (event) => {
            event.preventDefault();
            deferredPrompt.prompt();
            deferredPrompt.userChoice.then(() => {
                deferredPrompt = null;
                promptHomeScreen.style.display = "none";
            });
        });
    });
}

/**
 * Initialize WebAuthn handlers if supported.
 */
function initializeWebAuthn() {
    if (typeof WebAuthnHandler !== 'function') return;
    if (!WebAuthnHandler.isWebAuthnSupported()) return;

    const webauthnHandler = new WebAuthnHandler();

    // Setup delete credentials handler
    onClick("#webauthn-delete", () => { webauthnHandler.removeAllCredentials(); });

    // Setup registration
    const registerButton = document.getElementById("webauthn-register");
    if (registerButton) {
        registerButton.disabled = false;
        onClick("#webauthn-register", () => {
            webauthnHandler.register().catch((err) => WebAuthnHandler.showErrorMessage(err));
        });
    }

    // Setup login
    const loginButton = document.getElementById("webauthn-login");
    const usernameField = document.getElementById("form-username");

    if (loginButton && usernameField) {
        const abortController = new AbortController();
        loginButton.disabled = false;

        onClick("#webauthn-login", () => {
            abortController.abort();
            webauthnHandler.login().catch(err => WebAuthnHandler.showErrorMessage(err));
        });

        webauthnHandler.conditionalLogin(abortController).catch(err => WebAuthnHandler.showErrorMessage(err));
    }
}

/**
 * Initialize keyboard shortcuts for navigation and actions.
 */
function initializeKeyboardShortcuts() {
    if (document.querySelector(".rc")) return;
    if (document.querySelector("body[data-disable-keyboard-shortcuts=true]")) return;

    const keyboardHandler = new KeyboardHandler();

    // Navigation shortcuts
    keyboardHandler.on("g u", () => goToPage("unread"));
    keyboardHandler.on("g b", () => goToPage("starred"));
    keyboardHandler.on("g h", () => goToPage("history"));
    keyboardHandler.on("g f", goToFeedOrFeedsPage);
    keyboardHandler.on("g c", () => goToPage("categories"));
    keyboardHandler.on("g s", () => goToPage("settings"));
    keyboardHandler.on("g g", () => goToPreviousPage(TOP));
    keyboardHandler.on("G", () => goToNextPage(BOTTOM));
    keyboardHandler.on("/", () => goToPage("search"));

    // Item navigation
    keyboardHandler.on("ArrowUp", goToPreviousPage);
    keyboardHandler.on("ArrowDown", goToNextPage);
    keyboardHandler.on("ArrowLeft", () => goToPage("previous"));
    keyboardHandler.on("ArrowRight", () => goToPage("next"));
    keyboardHandler.on("k", goToPreviousPage);
    keyboardHandler.on("p", goToPreviousPage);
    keyboardHandler.on("j", goToNextPage);
    keyboardHandler.on("n", goToNextPage);
    keyboardHandler.on("h", () => goToPage("previous"));
    keyboardHandler.on("l", () => goToPage("next"));
    keyboardHandler.on("z t", scrollToCurrentItemAction);

    // Item actions
    keyboardHandler.on("o", openSelectedItemAction);
    keyboardHandler.on("Enter", () => openSelectedItemAction());
    keyboardHandler.on("v", () => openOriginalLinkAction(false));
    keyboardHandler.on("V", () => openOriginalLinkAction(true));
    keyboardHandler.on("c", () => openCommentLinkAction(false));
    keyboardHandler.on("C", () => openCommentLinkAction(true));

    // Entry management
    keyboardHandler.on("m", () => handleEntryStatus("next"));
    keyboardHandler.on("M", () => handleEntryStatus("previous"));
    keyboardHandler.on("A", () => {
        markPageAsReadAction()?.catch((error) => {
            showToastNotification("", error.message || document.body.dataset.requestError);
        });
    });
    keyboardHandler.on("s", () => handleSaveEntryAction());
    keyboardHandler.on("d", handleFetchOriginalContentAction);
    keyboardHandler.on("f", () => handleStarAction());

    // Feed actions
    keyboardHandler.on("F", goToFeedPage);
    keyboardHandler.on("R", handleRefreshAllFeedsAction);
    keyboardHandler.on("+", goToAddSubscriptionPage);
    keyboardHandler.on("#", handleRemoveFeedAction);

    // UI actions
    keyboardHandler.on("?", showKeyboardShortcutsAction);
    keyboardHandler.on("a", () => {
        const enclosureElement = document.querySelector('.entry-enclosures');
        if (enclosureElement) {
            enclosureElement.toggleAttribute('open');
        }
    });

    keyboardHandler.listen();
}

/**
 * Initialize touch handler for mobile devices.
 */
function initializeTouchHandler() {
    if (document.querySelector(".rc")) return;
    if ( "ontouchstart" in window || navigator.maxTouchPoints > 0) {
        const touchHandler = new TouchHandler();
        touchHandler.listen();
    }
}

/**
 * Initialize click handlers for various UI elements.
 */
function initializeClickHandlers(root = document) {
    // Entry actions
    onClick(":is(a, button)[data-save-entry]", (event) => handleSaveEntryAction(event.target), false, root);
    onClick(":is(a, button)[data-toggle-starred]", (event) => handleStarAction(event.target), false, root);
    onClick(":is(a, button)[data-toggle-status]", (event) => handleEntryStatus("next", event.target), false, root);
    onClick(":is(a, button)[data-fetch-content-entry]", handleFetchOriginalContentAction, false, root);
    onClick(":is(a, button)[data-share-status]", handleEntryShareAction, false, root);

    // Page actions with confirmation
    onClick(":is(a, button)[data-action=markPageAsRead]", (event) => handleConfirmationMessage(event.target, markPageAsReadAction), false, root);

    // Generic confirmation handler
    onClick(":is(a, button)[data-confirm]", (event) => {
        handleConfirmationMessage(event.target, (url, redirectURL) => {
            return sendPOSTRequest(url, null, {
                expectRedirect: true,
                expectedRedirectURL: redirectURL || ""
            }).then((response) => {
                if (redirectURL) {
                    window.location.href = redirectURL;
                } else if (response?.redirected && response.url) {
                    window.location.href = response.url;
                } else {
                    window.location.reload();
                }
            });
        });
    }, false, root);

    // Entry-view previous/next links should use the same client-side
    // reading-history grace period as keyboard and touch navigation. Leave
    // modifier clicks and non-left clicks alone so users can still open links
    // in a new tab/window through the browser's native behavior.
    onClick(":is(a, button)[data-page=previous], :is(a, button)[data-page=next]", (event) => {
        if (!isEntryView()) return;
        if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;

        const direction = readingHistoryDirectionFromPage(event.currentTarget.dataset.page);
        if (direction !== 0 && readingHistoryGo(direction)) {
            event.preventDefault();
        }
    }, true, root);

    // Original link handlers (both click and middle-click)
    const handleOriginalLink = (event) => handleEntryStatus("next", event.target, true);

    onClick("a[data-original-link='true']", handleOriginalLink, true, root);
    onAuxClick("a[data-original-link='true']", (event) => {
        if (event.button === 1) {
            handleOriginalLink(event);
        }
    }, true, root);
}

// Initialize application handlers
initializeMainMenuHandlers();
initializeFormHandlers();
initializeMediaPlayerHandlers();
initializeWebAuthn();
initializeKeyboardShortcuts();
initializeTouchHandler();
recordReadingHistory();
updateReadingHistoryPaginationLinks();
initializeEInkImageAdaptationToggle();
initializeClickHandlers();
initializeServiceWorker();

// Reload the page if it was restored from the back-forward cache and mark entries as read is enabled.
window.addEventListener("pageshow", (event) => {
    if (event.persisted && document.body.dataset.markAsReadOnView === "true") {
        location.reload();
    }
});
