// 1.13: opens a page of a program from the agent's panel or chat – a draft
// in its editor ("Öffnen und bearbeiten"), a mail. In a window of the
// desktop the desktop opens it in the right window: an editor that is a
// task of its own (taskPage: the mail editor, the event window) with
// titanos-open-task, any other page of a program with titanos-open-app
// (checked there against the account's own programs). Outside the desktop
// the page goes there itself.
import { goto } from '$app/navigation';
import { inWindow, ownPath } from '../desktop/frame.ts';
import { appAllowed, appForPath, canonicalSettingsLink, taskPage } from '../desktop/apps.ts';
import { session } from '../session.svelte.ts';

export function openInProgram(href: string) {
	if (!ownPath(href)) return;
	if (inWindow) {
		const target = canonicalSettingsLink(
			href,
			session.data?.user?.role ?? 'user',
			session.services,
		);
		href = target?.href ?? href;
		const type = taskPage(href) ? 'titanos-open-task' : 'titanos-open-app';
		window.parent.postMessage({ type, href }, location.origin);
		return;
	}
	void goto(href);
}

/**
 * 1.47: whether a link of the settings in a window leads to another program
 * the account has (Mein Konto, Speicher, the logs of a container) – then it
 * opens there. Any other link (a page of the settings, /welcome, a program
 * the account cannot open) stays in the window, as before.
 */
export function opensElsewhere(href: string): boolean {
	if (!inWindow || !ownPath(href)) return false;
	const path = href.split(/[?#]/)[0];
	if (path === '/settings' || path.startsWith('/settings/')) {
		const link = canonicalSettingsLink(href, session.data?.user?.role ?? 'user', session.services);
		return !!link && link.app !== 'app:settings';
	}
	const app = appForPath(path);
	if (!app || app.id === 'settings') return false;
	return appAllowed(app, session.data?.user?.role ?? 'user', session.services);
}
