// Coordinates are local to the frame containing this note.
export type NoteSelection = { text: string; x: number; y: number };

function inputRect(el: HTMLTextAreaElement | HTMLInputElement): DOMRect {
	const box = el.getBoundingClientRect();
	const css = getComputedStyle(el);
	const mirror = document.createElement('div');
	for (const prop of [
		'font',
		'line-height',
		'letter-spacing',
		'word-spacing',
		'padding',
		'border',
		'box-sizing',
		'white-space',
		'overflow-wrap',
		'tab-size',
		'text-align',
		'direction',
		'text-indent',
	])
		mirror.style.setProperty(prop, css.getPropertyValue(prop));
	Object.assign(mirror.style, {
		position: 'fixed',
		top: box.top - el.scrollTop + 'px',
		left: box.left + 'px',
		width: box.width + 'px',
		visibility: 'hidden',
		pointerEvents: 'none',
		margin: '0',
	});
	mirror.append(el.value.slice(0, el.selectionStart ?? 0));
	const mark = document.createElement('span');
	mark.textContent = el.value.slice(el.selectionStart ?? 0, el.selectionEnd ?? 0);
	mirror.append(mark, el.value.slice(el.selectionEnd ?? 0).split('\n', 1)[0]);
	document.body.append(mirror);
	const rect = mark.getClientRects()[0] ?? box;
	mirror.remove();
	return rect;
}
export function readSelection(node: HTMLElement): NoteSelection | null {
	let text: string, rect: DOMRect;
	if (
		node instanceof HTMLTextAreaElement ||
		(node instanceof HTMLInputElement && node.type === 'text')
	) {
		if (document.activeElement !== node || node.selectionStart === node.selectionEnd) return null;
		text = node.value.slice(node.selectionStart ?? 0, node.selectionEnd ?? 0);
		rect = inputRect(node);
	} else {
		const sel = window.getSelection();
		if (
			!sel ||
			!sel.rangeCount ||
			sel.isCollapsed ||
			!node.contains(sel.anchorNode) ||
			!node.contains(sel.focusNode)
		)
			return null;
		const range = sel.getRangeAt(0);
		text = sel.toString();
		rect = range.getClientRects()[0] ?? range.getBoundingClientRect();
	}
	if (!text.trim() || !rect.height) return null;
	const v = window.visualViewport;
	const left = v?.offsetLeft ?? 0,
		top = v?.offsetTop ?? 0,
		right = left + (v?.width ?? innerWidth),
		bottom = top + (v?.height ?? innerHeight);
	if (rect.bottom < top || rect.top > bottom || rect.right < left || rect.left > right) return null;
	return {
		text,
		x: Math.max(left + 8, Math.min(rect.left + rect.width / 2 - 53, right - 116)),
		y: rect.top >= top + 55 ? rect.top - 51 : Math.min(bottom - 48, rect.bottom + 6),
	};
}
export function watchSelection(node: HTMLElement, set: (s: NoteSelection | null) => void) {
	let frame = 0;
	function schedule() {
		cancelAnimationFrame(frame);
		frame = requestAnimationFrame(() => set(readSelection(node)));
	}
	document.addEventListener('selectionchange', schedule);
	node.addEventListener('select', schedule);
	node.addEventListener('pointerup', schedule);
	document.addEventListener('scroll', schedule, true);
	window.addEventListener('resize', schedule);
	window.visualViewport?.addEventListener('resize', schedule);
	return () => {
		cancelAnimationFrame(frame);
		document.removeEventListener('selectionchange', schedule);
		node.removeEventListener('select', schedule);
		node.removeEventListener('pointerup', schedule);
		document.removeEventListener('scroll', schedule, true);
		window.removeEventListener('resize', schedule);
		window.visualViewport?.removeEventListener('resize', schedule);
		set(null);
	};
}
