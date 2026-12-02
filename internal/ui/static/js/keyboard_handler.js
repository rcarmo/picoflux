class KeyboardHandler {
    constructor() {
        this.queue = [];
        this.shortcuts = new Map();
        this.triggers = new Set();
    }

    on(combination, callback) {
        const keys = combination.split(" ");
        this.shortcuts.set(combination, { keys, callback });
        this.triggers.add(keys[0]);
    }

    listen() {
        document.onkeydown = (event) => {
            if (event.defaultPrevented || event.isComposing) return;

            let key = KeyboardHandler.getKey(event);
            const modifierKey = event.ctrlKey || event.metaKey;
            if (modifierKey && !event.altKey && /^[1-3]$/.test(key) && this.shortcuts.has(`Mod+${key}`)) {
                key = `Mod+${key}`;
            } else if (KeyboardHandler.isModifierKeyDown(event)) {
                this.queue = [];
                return;
            }
            if (this.isEventIgnored(event, key)) {
                this.queue = [];
                return;
            }

            let candidate = [...this.queue, key];
            let match = [...this.shortcuts.values()].find(({ keys }) =>
                keys.length === candidate.length && keys.every((value, index) => value === candidate[index]));

            if (!match && this.queue.length) {
                this.queue = [];
                candidate = [key];
                match = [...this.shortcuts.values()].find(({ keys }) =>
                    keys.length === 1 && keys[0] === key);
            }

            if (match) {
                this.queue = [];
                const handled = match.callback(event);
                if (handled !== false) event.preventDefault();
                return;
            }

            const hasContinuation = [...this.shortcuts.values()].some(({ keys }) =>
                keys.length > candidate.length && keys.every((value, index) => value === candidate[index]));
            this.queue = hasContinuation ? candidate : [];
            if (hasContinuation) event.preventDefault();
        };
    }

    isEventIgnored(event, key) {
        if (key === "Tab") return true;
        const target = event.target instanceof Element ? event.target : null;
        const interactive = target?.closest([
            "input", "textarea", "select", "button", "a[href]", "summary",
            "[contenteditable]:not([contenteditable=false])",
            "[role=button]", "[role=link]", "[role=menuitem]", "[role=option]",
            "[role=tab]", "dialog[open]", "audio[controls]", "video[controls]"
        ].join(","));
        return Boolean(interactive) || (this.queue.length < 1 && !this.triggers.has(key));
    }

    static isModifierKeyDown(event) {
        return event.getModifierState("Control") || event.getModifierState("Alt") || event.getModifierState("Meta");
    }

    static getKey(event) {
        switch (event.key) {
        case 'Esc': return 'Escape';
        case 'Up': return 'ArrowUp';
        case 'Down': return 'ArrowDown';
        case 'Left': return 'ArrowLeft';
        case 'Right': return 'ArrowRight';
        default: return event.key;
        }
    }
}
