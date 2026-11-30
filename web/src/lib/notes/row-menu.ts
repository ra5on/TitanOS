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
	function endContact(e: PointerEvent) {
		if (e.pointerId === finger) cancel();
	}
	// Lifting the finger after showModal() can target the new backdrop.
	// Capture that generated click, even when its target is outside the row.
	function disarm() {
		document.removeEventListener('click', releaseClick, true);
		document.removeEventListener('pointerdown', disarm, true);
	}
	function releaseClick(e: MouseEvent) {
		disarm();
		if (!e.detail) return;
		e.preventDefault();
		e.stopImmediatePropagation();
	}
	function arm() {
		disarm();
		document.addEventListener('click', releaseClick, true);
		document.addEventListener('pointerdown', disarm, true);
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
			arm();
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
		if (finger !== undefined) arm();
		cancel();
		if (!held) open(row, e.clientX, e.clientY);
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
	node.addEventListener('pointerup', endContact);
	node.addEventListener('pointercancel', endContact);
	node.addEventListener('pointerleave', endContact);
	node.addEventListener('contextmenu', context, true);
	node.addEventListener('keydown', key);
	return {
		destroy() {
			cancel();
			node.removeEventListener('pointerdown', down);
			node.removeEventListener('pointermove', move);
			node.removeEventListener('pointerup', endContact);
			node.removeEventListener('pointercancel', endContact);
			node.removeEventListener('pointerleave', endContact);
			node.removeEventListener('contextmenu', context, true);
			disarm();
			node.removeEventListener('keydown', key);
		},
	};
}
