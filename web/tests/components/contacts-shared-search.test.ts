// The search in an address book another account shared looks in that book,
// not in the own one, and hits do not stay when the book changes.
import { afterEach, expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { i18n } from '#lib/i18n/index.svelte.ts';
import { searchContacts, useBook } from '#lib/pim/contacts-api.ts';
import { reply } from './fetch.ts';
import { page } from './stubs/live-page.svelte.ts';
import Contacts from '../../src/routes/contacts/+page.svelte';

vi.mock('$app/state', () => import('./stubs/live-page.svelte.ts'));

i18n.locale = 'de';

const row = (book: string, id: string, name: string) => ({
	id,
	book,
	name,
	sortKey: name.toLowerCase(),
	org: '',
	initials: 'X',
	email: '',
	hasPhoto: false,
	etag: 'e1',
});
const own = [row('kontakte', 'o1.vcf', 'Olga Eigen'), row('kontakte', 'o2.vcf', 'Otto Eigen')];
const shared = [row('s1', 'g1.vcf', 'Gerd Geteilt'), row('s1', 'g2.vcf', 'Gisela Geteilt')];

/** `late`: what the list of a book waits for before it is answered. */
function stub(late: Record<string, Promise<void> | undefined> = {}) {
	const asked: string[] = [];
	vi.stubGlobal(
		'ResizeObserver',
		class {
			observe() {}
			unobserve() {}
			disconnect() {}
		},
	);
	const found = (list: typeof own, q: string) =>
		list.filter((i) => i.name.toLowerCase().includes(q.toLowerCase()));
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string) => {
			const u = new URL(url, 'http://nas.test');
			const path = u.pathname.replace('/api/v1', '');
			const q = u.searchParams.get('q') ?? '';
			if (path === '/contacts/search' || q) asked.push(path + u.search);
			if (path === '/contacts/search')
				return Promise.resolve(reply(200, { contacts: found(own, q), suggestions: [] }));
			if (path === '/contacts') {
				const book = u.searchParams.get('book') ?? 'kontakte';
				const list = reply(200, found(book === 's1' ? shared : own, q));
				return (late[book] ?? Promise.resolve()).then(() => list);
			}
			if (path === '/contacts/overview')
				return Promise.resolve(
					reply(200, {
						books: [
							{ id: 'kontakte', name: 'Kontakte', count: 2 },
							{ id: 's1', name: 'Familie', count: 2, sharedBy: 'bea', readOnly: true },
						],
						groups: [],
						duplicates: 0,
					}),
				);
			// The live stream stays open.
			return new Promise<Response>(() => {});
		}),
	);
	return asked;
}

afterEach(() => {
	vi.unstubAllGlobals();
	useBook('');
	page.url = new URL('http://nas.test/');
});

const names = () => [...document.querySelectorAll('.crow')].map((r) => r.textContent ?? '');
const shows = (...want: string[]) =>
	waitFor(() => {
		const got = names();
		expect(got).toHaveLength(want.length);
		want.forEach((w, i) => expect(got[i]).toContain(w));
	});

test('searches the shared book and starts over when the book changes', async () => {
	const asked = stub();
	page.url = new URL('http://nas.test/contacts?b=s1');
	render(Contacts);
	await shows('Gerd', 'Gisela');
	const field = screen.getByRole('searchbox');
	await fireEvent.input(field, { target: { value: 'g' } });
	await waitFor(() => expect(asked).toEqual(['/contacts?book=s1&q=g']));
	await fireEvent.input(field, { target: { value: 'gerd' } });
	await shows('Gerd');

	// Back to the own book: the hit of the shared one is gone, the text still
	// in the field is searched there.
	page.url = new URL('http://nas.test/contacts');
	await waitFor(() => expect(asked.at(-1)).toBe('/contacts/search?q=gerd'));
	await waitFor(() => expect(names()).toEqual([]));
	await fireEvent.input(field, { target: { value: '' } });
	await shows('Olga', 'Otto');
});

test('without a book named the own one is searched, whatever the page shows', async () => {
	const asked = stub();
	useBook('s1');
	const { contacts } = await searchContacts('otto');
	expect(contacts.map((c) => c.name)).toEqual(['Otto Eigen']);
	expect(asked).toEqual(['/contacts/search?q=otto']);
});

test.each([
	['when the page opens', 'kontakte', '', '?b=s1', ['Gerd', 'Gisela']],
	['after going there and back', 's1', '?b=s1', '', ['Olga', 'Otto']],
])('a late list of the book before stays away: %s', async (_, slow, first, then, want) => {
	let answer = () => {};
	const late = { [slow]: new Promise<void>((done) => (answer = done)) };
	stub(late);
	page.url = new URL('http://nas.test/contacts');
	render(Contacts);
	if (first) {
		await shows('Olga', 'Otto');
		page.url = new URL('http://nas.test/contacts' + first);
		await waitFor(() => expect(names()).toEqual([]));
	}
	page.url = new URL('http://nas.test/contacts' + then);
	await shows(...want);
	answer();
	await new Promise((r) => setTimeout(r, 30));
	await shows(...want);
});
