// 1.51 (PLAN 141, owner 29.11.2026: "links die ganze Leiste will ich
// bearbeiten können, so dass ich mir meine Sachen anordne, wie ich das
// möchte"; "alles einzeln. Ich möchte das sehen oder das nicht sehen"):
// the side bar of Dateien in the account's order. Its sections and, inside
// "Freigaben" and "Volumes", each place can be moved and switched off under
// Einstellungen › Dateien. Kept with the other side bars in the preference
// kind "order" (keys files and filesHidden, side-order.svelte.ts); a
// section or place the order does not name yet (a new share) follows in
// its usual place, so nothing new ever goes missing.
import type { FileRoot } from './api.ts';
import { applyOrder } from './side-order.svelte.ts';

export const FILE_SECTIONS = [
	'recent',
	'favorites',
	'shares',
	'volumes',
	'usb',
	'stick',
	'trash',
] as const;
export type FileSection = (typeof FILE_SECTIONS)[number];

/** The kind of root a section lists (recent, favorites and trash list none). */
export const SECTION_KIND: Partial<Record<FileSection, FileRoot['kind']>> = {
	shares: 'share',
	volumes: 'volume',
	usb: 'usb',
	stick: 'stick',
};

/** Places that can be ordered and switched off one by one. */
export const placeKey = (root: Pick<FileRoot, 'id'>) => root.id;
export const orderable = (root: Pick<FileRoot, 'kind'>) =>
	root.kind === 'share' || root.kind === 'volume';

/** The sections in the account's order. */
export function sectionsInOrder(order: string[]): FileSection[] {
	return applyOrder([...FILE_SECTIONS], order, (s) => s);
}

/** The places of a section in the account's order, without the hidden ones. */
export function placesInOrder(roots: FileRoot[], order: string[], hidden: string[]): FileRoot[] {
	const off = new Set(hidden);
	return applyOrder(roots, order, placeKey).filter((r) => !orderable(r) || !off.has(placeKey(r)));
}

/** Whether a section is shown. */
export function sectionShown(section: FileSection, hidden: string[]): boolean {
	return !hidden.includes(section);
}

/**
 * The whole order after one entry moved by `step` among its neighbours
 * (sections among sections, places among the places of their section):
 * every section and the section's places are written, so the order stays
 * the same when something new turns up later.
 */
export function moveEntry(
	order: string[],
	neighbours: string[],
	key: string,
	step: number,
): string[] {
	const ordered = applyOrder(neighbours, order, (k) => k);
	const from = ordered.indexOf(key);
	const to = from + step;
	if (from < 0 || to < 0 || to >= ordered.length) return order;
	const next = [...ordered];
	[next[from], next[to]] = [next[to], next[from]];
	const group = new Set(neighbours);
	return [...next, ...order.filter((k) => !group.has(k))];
}
