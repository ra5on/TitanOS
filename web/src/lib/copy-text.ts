/**
 * Puts text on this device's clipboard and says whether it worked. Browsers
 * offer navigator.clipboard on https pages only; over plain http in the home
 * network an invisible field does it, within a gesture of the person.
 */
export async function copyText(text: string): Promise<boolean> {
	try {
		await navigator.clipboard.writeText(text);
		return true;
	} catch {
		const before = document.activeElement;
		const area = document.createElement('textarea');
		area.value = text;
		area.setAttribute('readonly', '');
		area.style.position = 'fixed';
		area.style.opacity = '0';
		document.body.append(area);
		area.select();
		let ok = false;
		try {
			ok = document.execCommand('copy');
		} catch {
			// Not allowed: the caller says so.
		}
		area.remove();
		if (before instanceof HTMLElement) before.focus({ preventScroll: true });
		return ok;
	}
}
