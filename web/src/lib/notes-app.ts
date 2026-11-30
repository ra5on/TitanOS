// 1.56 (PLAN §140): Notizen as a web app of its own, like the agent at
// /agent (agent-app.ts): installed from /notizen with its own manifest, it
// starts at /notizen?app=1 and shows the page alone, without the frame of
// TitanOS. Opened at /notizen in TitanOS it stays a normal program (a
// window on the desktop, a page on the phone).

import { MediaQuery } from 'svelte/reactivity';

function media(query: string) {
	return typeof matchMedia === 'function' ? new MediaQuery(query) : { current: false };
}

// Match both orientations of the same phone. The shell must keep its component
// mounted while the independent 900px desktop query changes during rotation.
export const notesHandheld = media(
	'(pointer: coarse) and (max-width: 540px), (pointer: coarse) and (max-width: 1100px) and (max-height: 540px)',
);
export const notesLandscape = media('(orientation: landscape)');

const KEY = 'titanos.notes.app';

/** Whether a path belongs to Notizen. */
export function isNotesPath(path: string): boolean {
	return path === '/notizen' || path.startsWith('/notizen/');
}

/**
 * Whether Notizen runs as its own app: started from the home screen with
 * ?app=1 (kept for the tab), or standalone where it was the notes' app
 * before (each home-screen app on iOS has storage of its own).
 */
export function notesAppMode(
	url: { pathname: string; searchParams: { get(name: string): string | null } },
	standalone: () => boolean = isStandalone,
): boolean {
	if (!isNotesPath(url.pathname)) return false;
	const flag = url.searchParams.get('app') === '1';
	try {
		if (flag) {
			sessionStorage.setItem(KEY, '1');
			if (standalone()) localStorage.setItem(KEY, '1');
		}
		if (sessionStorage.getItem(KEY) === '1') return true;
		return standalone() && localStorage.getItem(KEY) === '1';
	} catch {
		return flag;
	}
}

function isStandalone(): boolean {
	if (typeof window === 'undefined') return false;
	const nav = navigator as Navigator & { standalone?: boolean };
	return nav.standalone === true || matchMedia('(display-mode: standalone)').matches;
}
