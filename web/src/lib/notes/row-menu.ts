// Keep scrolling, text selection and secondary mouse clicks distinct from a touch hold.
type Open = (row: HTMLElement, x: number, y: number) => void;
export function rowMenu(node: HTMLElement, open: Open) {
	let timer: ReturnType<typeof setTimeout> | undefined;
	let finger: number | undefined;
	let held = false;
	let x = 0,
		y = 0;
	function target(e: Event) {
		return e.target instanceof Element ? e.target.closest<HTMLElement>('[data-object]') : null;
	}
	function cancel() {
		clearTimeout(timer);
		finger = undefined;
	}
	function down(e: PointerEvent) {
		cancel();
		held = false;
		const row = target(e);
		if (!row || e.pointerType !== 'touch' || !e.isPrimary) return;
		x = e.clientX;
		y = e.clientY;
		finger = e.pointerId;
		timer = setTimeout(() => {
			held = true;
			open(row, x, y);
		}, 530);
	}
	function move(e: PointerEvent) {
		if (finger === e.pointerId && Math.hypot(e.clientX - x, e.clientY - y) > 8) cancel();
	}
	function context(e: MouseEvent) {
		const row = target(e);
		if (!row || e.shiftKey) return;
		e.preventDefault();
		cancel();
		if (!held) open(row, e.clientX, e.clientY);
	}
	function click(e: MouseEvent) {
		if (held) {
			e.preventDefault();
			e.stopImmediatePropagation();
			held = false;
		}
	}
	function key(e: KeyboardEvent) {
		const row = target(e);
		if (row && (e.key === 'ContextMenu' || (e.key === 'F10' && e.shiftKey))) {
			e.preventDefault();
			const r = row.getBoundingClientRect();
			open(row, r.left + 16, r.top + 16);
		}
	}
	node.addEventListener('pointerdown', down);
	node.addEventListener('pointermove', move);
	node.addEventListener('pointerup', cancel);
	node.addEventListener('pointercancel', cancel);
	node.addEventListener('pointerleave', cancel);
	node.addEventListener('contextmenu', context, true);
	node.addEventListener('click', click, true);
	node.addEventListener('keydown', key);
	return {
		destroy() {
			cancel();
			node.removeEventListener('pointerdown', down);
			node.removeEventListener('pointermove', move);
			node.removeEventListener('pointerup', cancel);
			node.removeEventListener('pointercancel', cancel);
			node.removeEventListener('pointerleave', cancel);
			node.removeEventListener('contextmenu', context, true);
			node.removeEventListener('click', click, true);
			node.removeEventListener('keydown', key);
		},
	};
}
