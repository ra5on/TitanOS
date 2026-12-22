// Like app-state.ts, but the address can change while a page is mounted:
// vi.mock('$app/state', () => import('./stubs/live-page.svelte.ts')).
export const page = $state({
	url: new URL('http://nas.test/'),
	params: {},
	route: { id: null },
	state: {},
});
export const navigating = { from: null, to: null, type: null };
export const updated = { current: false, check: async () => false };
