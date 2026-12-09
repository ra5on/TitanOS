// 1.94: the places of the Kyce window in the address – /kyce (the chats;
// in a wide window with the start of a new chat beside them),
// /kyce?new=1 (a new chat), /kyce?chat=<id>, /kyce?settings=home (the
// settings' list), /kyce?settings=<section>. /kyce?ctx=… opens a new chat
// with what another program handed over. On the phone and in a narrow
// window one level shows at a time; the arrow of the phone's bar, the back
// buttons and the browser's back go one level up.
import type { Address } from '../tmail/levels.ts';

export const SECTIONS = [
	'general',
	'memory',
	'skills',
	'schedules',
	'rights',
	'approvals',
	// 1.95: ready schedules and the manual (docs/KYCE.md).
	'presets',
	'manual',
] as const;
export type Section = (typeof SECTIONS)[number];

export type KycePlace =
	| { view: 'list' }
	| { view: 'new' }
	| { view: 'chat'; chat: string }
	| { view: 'settings'; section: Section | 'home' };

export function kycePlace(url: Address): KycePlace {
	const settings = url.searchParams.get('settings');
	if (settings !== null)
		return {
			view: 'settings',
			section: (SECTIONS as readonly string[]).includes(settings) ? (settings as Section) : 'home',
		};
	const chat = url.searchParams.get('chat');
	if (chat) return { view: 'chat', chat };
	if (url.searchParams.get('new') || url.searchParams.get('ctx')) return { view: 'new' };
	return { view: 'list' };
}

export function kyceHref(place: KycePlace): string {
	switch (place.view) {
		case 'list':
			return '/kyce';
		case 'new':
			return '/kyce?new=1';
		case 'chat':
			return '/kyce?chat=' + encodeURIComponent(place.chat);
		case 'settings':
			return '/kyce?settings=' + place.section;
	}
}

/** One level up: a settings section → the settings' list → the chats → the home screen. */
export function kyceUp(url: Address): string {
	const place = kycePlace(url);
	if (place.view === 'settings' && place.section !== 'home') return '/kyce?settings=home';
	if (place.view === 'list') return '/';
	return '/kyce';
}
