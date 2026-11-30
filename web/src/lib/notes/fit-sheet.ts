/** The iOS keyboard shortens the visual viewport while the layout viewport
 * and its fixed-position sheet can stay full-height. */
export function fitSheet(node: HTMLElement) {
	const sheet = node.closest('dialog'),
		view = window.visualViewport;
	if (!sheet || !view || !sheet.classList.contains('sheet')) return;
	function fit() {
		if (!sheet || !view || !sheet.classList.contains('sheet')) return;
		const inset = view.scale === 1 ? Math.max(0, innerHeight - view.offsetTop - view.height) : 0;
		sheet.style.marginBottom = inset + 'px';
		sheet.style.setProperty('--notes-visual-height', view.height + 'px');
		sheet.style.maxHeight = view.scale === 1 ? Math.max(0, view.height - 12) + 'px' : '';
	}
	fit();
	view.addEventListener('resize', fit);
	view.addEventListener('scroll', fit);
	return {
		destroy() {
			view.removeEventListener('resize', fit);
			view.removeEventListener('scroll', fit);
		},
	};
}
