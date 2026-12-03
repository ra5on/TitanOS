// 1.81 (mobile review): with the phone's keyboard open the bar at the
// bottom (tab bar or dock) stayed and could cover the field being typed
// into; only the Agent and Notizen took the keyboard into account. The
// phone's frame now does it for every page, the way the Agent does
// (personal-agent/Workspace.svelte): the keyboard is open while a field has
// the focus and clearly less than the full height can be seen
// (visualViewport). Then
// - :root gets data-keyboard (the bar at the bottom hides, a sheet stands
//   above the keyboard) and --phone-keyboard, the part of the window the
//   keyboard covers (room below the page to scroll the last field up);
// - the field with the focus is moved into what can be seen, below the bar
//   at the top and above the keyboard.
// iOS keeps the window's height and pans what can be seen instead, so the
// sums are against visualViewport, never the window.

/** Fields that bring up the keyboard. */
const FIELD =
	'input:not([type=checkbox], [type=radio], [type=range], [type=button], [type=submit], [type=reset], [type=color], [type=file], [type=image], [type=hidden]), textarea, [contenteditable="true"], [contenteditable=""]';

/** Less than this much height missing is a browser bar, not the keyboard. */
const KEYBOARD_MIN = 120;

/** Room kept between the field and the edges of what can be seen. */
const MARGIN = 12;

export const phoneKeyboard = $state({ open: false, inset: 0 });

function field(el: Element | null): HTMLElement | null {
	return el instanceof HTMLElement && el.matches(FIELD) && !el.matches(':disabled, [readonly]')
		? el
		: null;
}

/** The nearest box around el that scrolls, or null for the page itself. */
function scroller(el: HTMLElement): HTMLElement | null {
	for (let box = el.parentElement; box && box !== document.body; box = box.parentElement) {
		const cs = getComputedStyle(box);
		if (/(auto|scroll)/.test(cs.overflowY) && box.scrollHeight > box.clientHeight + 1) return box;
		// A window above the page (dialog, fixed sheet) does not move with it.
		if (cs.position === 'fixed' || box instanceof HTMLDialogElement) return null;
	}
	return null;
}

/**
 * Moves the field with the focus into what can be seen: below the bar at
 * the top and above the keyboard. A field higher than that room shows its
 * top, where the typing starts.
 */
export function keepFieldInSight(vv: VisualViewport = window.visualViewport!) {
	const el = field(document.activeElement);
	// Notizen and the VM screen's hidden keyboard field look after themselves.
	if (!el || !vv || el.closest('[data-note-content], [data-vnc-keyboard]')) return;
	const bar = document.querySelector('.phone-bar')?.getBoundingClientRect();
	const top = Math.max(vv.offsetTop, bar && bar.height ? bar.bottom : 0) + MARGIN;
	const bottom = vv.offsetTop + vv.height - MARGIN;
	const r = el.getBoundingClientRect();
	let delta = 0;
	if (r.bottom > bottom) delta = Math.min(r.bottom - bottom, r.top - top);
	else if (r.top < top) delta = r.top - top;
	if (Math.abs(delta) < 1) return;
	const box = scroller(el);
	if (box) {
		const before = box.scrollTop;
		box.scrollTop += delta;
		delta -= box.scrollTop - before;
	}
	if (Math.abs(delta) >= 1 && !el.closest('dialog, [data-keyboard-fixed]'))
		window.scrollBy(0, delta);
}

/** Follows the keyboard while the phone's frame is shown; returns the cleanup. */
export function watchKeyboard(): () => void {
	const vv = window.visualViewport;
	if (!vv) return () => {};
	const root = document.documentElement;
	// The height seen while no field has the focus is the full one (newer
	// iOS makes the window itself lower while the keyboard is open).
	let full = 0;
	let frame = 0;
	// The keyboard's own height when the field was last moved into sight.
	let shown = 0;
	const later = () => {
		cancelAnimationFrame(frame);
		frame = requestAnimationFrame(() => keepFieldInSight(vv));
	};
	const update = () => {
		// Pinch zoom also makes what is seen smaller: then nothing changes.
		if (Math.abs(vv.scale - 1) > 0.01) return;
		const typing = !!field(document.activeElement);
		if (!typing) full = Math.max(vv.height, window.innerHeight);
		const tallest = Math.max(full, window.innerHeight);
		const open = typing && vv.height < tallest - KEYBOARD_MIN;
		const inset = open ? Math.max(0, Math.round(window.innerHeight - vv.height - vv.offsetTop)) : 0;
		if (inset !== phoneKeyboard.inset) {
			phoneKeyboard.inset = inset;
			root.style.setProperty('--phone-keyboard', inset + 'px');
		}
		if (open !== phoneKeyboard.open) {
			phoneKeyboard.open = open;
			root.toggleAttribute('data-keyboard', open);
		}
		// Only when the keyboard opens or changes its height, never while
		// someone scrolls with it open (iOS pans what is seen then, which
		// also fires these events): the page must not jump back to the field.
		const height = open ? Math.round(tallest - vv.height) : 0;
		if (open && Math.abs(height - shown) > 1) later();
		shown = height;
	};
	// Another field while the keyboard stays open: that one into sight.
	const focused = () => {
		update();
		if (phoneKeyboard.open) later();
	};
	// Leaving a field: the keyboard goes (the viewport follows a moment later).
	const left = () => queueMicrotask(update);
	// Turning the phone gives a new full height.
	const turned = () => {
		full = 0;
		update();
	};
	update();
	vv.addEventListener('resize', update);
	vv.addEventListener('scroll', update);
	window.addEventListener('focusin', focused);
	window.addEventListener('focusout', left);
	window.addEventListener('orientationchange', turned);
	return () => {
		cancelAnimationFrame(frame);
		vv.removeEventListener('resize', update);
		vv.removeEventListener('scroll', update);
		window.removeEventListener('focusin', focused);
		window.removeEventListener('focusout', left);
		window.removeEventListener('orientationchange', turned);
		root.removeAttribute('data-keyboard');
		root.style.removeProperty('--phone-keyboard');
		phoneKeyboard.open = false;
		phoneKeyboard.inset = 0;
	};
}
