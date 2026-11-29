// 1.51 (PLAN 141): order and switches of the side bar of Dateien.
import { expect, test } from 'vitest';
import {
	moveEntry,
	placesInOrder,
	sectionsInOrder,
	sectionShown,
} from '../../src/lib/file-side.ts';
import type { FileRoot } from '../../src/lib/api.ts';

const root = (id: string, kind: FileRoot['kind']): FileRoot =>
	({
		id,
		name: id.split('/')[1],
		kind,
		writable: true,
		recycle: true,
		totalBytes: 0,
		freeBytes: 0,
	}) as FileRoot;

test('sections follow the saved order; ones it does not name keep their place after them', () => {
	expect(sectionsInOrder([])).toEqual([
		'recent',
		'favorites',
		'shares',
		'volumes',
		'usb',
		'stick',
		'trash',
	]);
	expect(sectionsInOrder(['shares', 'recent'])).toEqual([
		'shares',
		'recent',
		'favorites',
		'volumes',
		'usb',
		'stick',
		'trash',
	]);
	expect(sectionShown('recent', ['recent'])).toBe(false);
	expect(sectionShown('favorites', ['recent'])).toBe(true);
});

test('places in order without the hidden ones; a new share stays visible', () => {
	const roots = [
		root('share/A', 'share'),
		root('share/B', 'share'),
		root('share/C', 'share'),
		root('usb/x', 'usb'),
	];
	const out = placesInOrder(roots, ['share/C', 'share/A'], ['share/A']).map((r) => r.id);
	expect(out).toEqual(['share/C', 'share/B', 'usb/x']);
});

test('moving swaps among the neighbours only and writes the whole group', () => {
	const shares = ['share/A', 'share/B', 'share/C'];
	const order = moveEntry(['recent', 'shares'], shares, 'share/B', -1);
	expect(order.slice(0, 3)).toEqual(['share/B', 'share/A', 'share/C']);
	expect(order).toContain('recent');
	expect(moveEntry(order, shares, 'share/B', -1)).toBe(order);
});
