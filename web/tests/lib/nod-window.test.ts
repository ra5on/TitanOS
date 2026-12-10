// 1.80: the window of an account's Nod follows its Nod (closes when it is no
// longer listed, waits while it starts or is updated), the enter page's
// "not answering yet" keeps the window waiting instead of the remote view,
// and the list is asked more often while a window waits.
import { expect, test } from 'vitest';
import { comingUp, directAnswer, isNodApp, nodGone } from '#lib/desktop/direct.ts';
import { sourcesDue } from '#lib/desktop/sources.svelte.ts';
import { nodPageURL } from '#lib/desktop/programs.svelte.ts';

const NOD = 'nod-ab12cd34ef';

test('a Nod is an app named nod- and ten hex digits', () => {
	expect(isNodApp(NOD)).toBe(true);
	expect(isNodApp('nod-ab12')).toBe(false);
	expect(isNodApp('immich')).toBe(false);
	expect(isNodApp('nod-AB12CD34EF')).toBe(false);
});

test('the window of a Nod closes only when a loaded list lacks it', () => {
	const listed = [{ app: NOD, stream: 'nod', running: true }];
	expect(nodGone(NOD, listed, true)).toBe(false);
	expect(nodGone(NOD, [], true)).toBe(true);
	// A restored window (after a reload) is known by its name.
	expect(nodGone(NOD, [], false)).toBe(true);
	// A failed request never closes it.
	expect(nodGone(NOD, null, true)).toBe(false);
	// Other Docker apps stay as they are.
	expect(nodGone('immich', [], false)).toBe(false);
	// An app once seen as Nod (another name) closes too.
	expect(nodGone('nod-x', [], true)).toBe(true);
});

test('starting, updating and installing are coming up; running and others not', () => {
	expect(comingUp({ app: NOD, state: 'starting' })).toBe('starting');
	expect(comingUp({ app: NOD, state: 'updating' })).toBe('updating');
	expect(comingUp({ app: NOD, state: 'installing' })).toBe('installing');
	expect(comingUp({ app: NOD, running: true })).toBe('');
	expect(comingUp({ app: NOD, state: 'failed' })).toBe('');
	expect(comingUp(undefined)).toBe('');
});

test('the enter page says reached or not answering yet', () => {
	expect(directAnswer({ type: 'titanos-direct', ok: true })).toBe('ok');
	// NAS before 1.80 send no ok at all: reached.
	expect(directAnswer({ type: 'titanos-direct' })).toBe('ok');
	expect(directAnswer({ type: 'titanos-direct', ok: false, reason: 'no_answer' })).toBe('waiting');
	expect(directAnswer({ type: 'other', ok: true })).toBe(null);
	expect(directAnswer('titanos-direct')).toBe(null);
});

test('the list is asked every 20 s, every 4 s while a window waits', () => {
	expect(sourcesDue(10_000, 0, false)).toBe(false);
	expect(sourcesDue(20_000, 0, false)).toBe(true);
	expect(sourcesDue(4_000, 0, true)).toBe(true);
	expect(sourcesDue(2_000, 0, true)).toBe(false);
});

test('a Nod in a tab is its own page, never its bare name', () => {
	expect(nodPageURL()).toBe('/nod');
	expect(nodPageURL(true)).toBe('/nod?view=remote');
});
