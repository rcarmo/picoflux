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
            let key = KeyboardHandler.getKey(event);
            const modifierKey = event.ctrlKey || event.metaKey;
            if (modifierKey && !event.altKey && /^[1-3]$/.test(key) && this.shortcuts.has(`Mod+${key}`)) {
                key = `Mod+${key}`;
            } else if (KeyboardHandler.isModifierKeyDown(event)) {
                return;
            }
            if (this.isEventIgnored(event, key)) return;

            if (key !== "Enter") {
                event.preventDefault();
            }

            this.queue.push(key);

            for (const [combination, { keys, callback }] of this.shortcuts.entries()) {
                if (keys.every((value, index) => value === this.queue[index])) {
                    this.queue = [];
                    callback(event);
                    return;
                }

                if (keys.length === 1 && key === keys[0]) {
                    this.queue = [];
                    callback(event);
                    return;
                }
            }

            if (this.queue.length >= 2) {
                this.queue = [];
            }
        };
    }

    isEventIgnored(event, key) {
        return event.target.isContentEditable ||
            event.target.tagName === "INPUT" ||
            event.target.tagName === "TEXTAREA" ||
            event.target.tagName === "SELECT" ||
            (this.queue.length < 1 && !this.triggers.has(key));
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
