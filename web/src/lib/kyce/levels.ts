// 1.94: the places of the Kyce window in the address – /kyce (the chats;
// in a wide window with the start of a new chat beside them),
// /kyce?new=1 (a new chat), /kyce?chat=<id>, /kyce?settings=home (the
// settings' list), /kyce?settings=<section>. /kyce?ctx=… opens a new chat
// with what another program handed over. On the phone and in a narrow
// window one level shows at a time; the arrow of the phone's bar, the back
// buttons and the browser's back go one level up.
//
// 1.95 (owner 09.12.2026): projects and schedules as own places of the side
// column – /kyce?projects=1 (the list), /kyce?projects=new, /kyce?project=<id>
// (&edit=1), /kyce?new=1&project=<id> (a new chat of the project),
// /kyce?schedules=1 (all), /kyce?schedule=new|<id> (&project=<id> where it was
// opened from a project, &edit=1). The old /kyce?settings=schedules leads to
// the schedules.
import type { Address } from '../tmail/levels.ts';

export const SECTIONS = [
	'general',
	'memory',
	'skills',
	'rights',
	'approvals',
	// 1.95: ready schedules and the manual (docs/KYCE.md).
	'presets',
	'manual',
] as const;
export type Section = (typeof SECTIONS)[number];

export type KycePlace =
	| { view: 'list' }
	| { view: 'new'; project?: string }
	| { view: 'chat'; chat: string }
	| { view: 'settings'; section: Section | 'home' }
	| { view: 'projects' }
	| { view: 'project'; project: string; edit?: boolean }
	| { view: 'schedules' }
	| { view: 'schedule'; schedule: string; project?: string; edit?: boolean };

export function kycePlace(url: Address): KycePlace {
	const q = url.searchParams;
	const settings = q.get('settings');
	if (settings === 'schedules') return { view: 'schedules' };
	if (settings !== null)
		return {
			view: 'settings',
			section: (SECTIONS as readonly string[]).includes(settings) ? (settings as Section) : 'home',
		};
	const project = q.get('project') ?? '';
	const edit = q.get('edit') === '1';
	const schedule = q.get('schedule');
	if (schedule)
		return {
			view: 'schedule',
			schedule,
			...(project ? { project } : {}),
			...(edit && schedule !== 'new' ? { edit } : {}),
		};
	if (q.get('schedules') !== null) return { view: 'schedules' };
	const chat = q.get('chat');
	if (chat) return { view: 'chat', chat };
	if (q.get('new') || q.get('ctx')) return project ? { view: 'new', project } : { view: 'new' };
	if (q.get('projects') === 'new') return { view: 'project', project: '', edit: true };
	if (project) return edit ? { view: 'project', project, edit } : { view: 'project', project };
	if (q.get('projects') !== null) return { view: 'projects' };
	return { view: 'list' };
}

const enc = encodeURIComponent;

export function kyceHref(place: KycePlace): string {
	switch (place.view) {
		case 'list':
			return '/kyce';
		case 'new':
			return place.project ? '/kyce?new=1&project=' + enc(place.project) : '/kyce?new=1';
		case 'chat':
			return '/kyce?chat=' + enc(place.chat);
		case 'settings':
			return '/kyce?settings=' + place.section;
		case 'projects':
			return '/kyce?projects=1';
		case 'project':
			if (!place.project) return '/kyce?projects=new';
			return '/kyce?project=' + enc(place.project) + (place.edit ? '&edit=1' : '');
		case 'schedules':
			return '/kyce?schedules=1';
		case 'schedule':
			return (
				'/kyce?schedule=' +
				enc(place.schedule) +
				(place.project ? '&project=' + enc(place.project) : '') +
				(place.edit ? '&edit=1' : '')
			);
	}
}

/** Where a schedule's page goes back to: its project, else all schedules. */
export function scheduleBack(place: { project?: string }): string {
	return place.project
		? kyceHref({ view: 'project', project: place.project })
		: '/kyce?schedules=1';
}

/**
 * One level up: a settings section → the settings' list → the chats → the
 * home screen; a schedule's form → the schedule → its project or all
 * schedules; a project's form → the project → the projects → the chats.
 */
export function kyceUp(url: Address): string {
	const place = kycePlace(url);
	switch (place.view) {
		case 'settings':
			return place.section !== 'home' ? '/kyce?settings=home' : '/kyce';
		case 'list':
			return '/';
		case 'schedule':
			if (place.edit) return kyceHref({ ...place, edit: false });
			return scheduleBack(place);
		case 'project':
			if (place.edit && place.project) return kyceHref({ view: 'project', project: place.project });
			return '/kyce?projects=1';
		case 'new':
			if (place.project) return kyceHref({ view: 'project', project: place.project });
			return '/kyce';
	}
	return '/kyce';
}
