import { api, ApiError, type Preferences, type Session, type User } from './api.ts';
import { sound, resetSound } from './sound.svelte.ts';
import { resetMail } from './tmail/store.svelte.ts';
import { sanitizeSound } from './sounds.ts';
import { useAppearance } from './theme/appearance.svelte.ts';
import { sanitizeAppearance } from './theme/themes.ts';
import { bell } from './notifications.svelte.ts';
import { clearOffline } from './offline.svelte.ts';
import { sanitizeBell } from './notify-groups.ts';

export const session = $state<{
	status: 'loading' | 'ready' | 'unreachable';
	data: Session | null;
	/** The dashboard layout stored for the account, as sent by the NAS. */
	shares: Record<string, unknown> | null;
	dashboard: Record<string, unknown> | null;
	docker: Record<string, unknown> | null;
	vnc: Record<string, unknown> | null;
	/** Dismissed one-time hints of the account (storage/checks-hint.ts). */
	hints: Record<string, unknown> | null;
	/** The desktop of the account (PLAN 61, lib/desktop/prefs.ts). */
	desktop: Record<string, unknown> | null;
	/** PLAN 66: the standard app per file type ({"docx": "webapp:wordcraft"}). */
	fileapps: Record<string, unknown> | null;
	/** PLAN 72: the standard Docker app per file type ({"3mf": "docker:bambu-lab"}). */
	fileappsdocker: Record<string, unknown> | null;
	/** 1.13: the order of the side bars of Mail, Kontakte, Kalender (side-order.svelte.ts). */
	order: Record<string, unknown> | null;
	/** 1.15: Kontakte – the own card ("Meine Karte"), kept on the NAS. */
	/** Kontakte (kind "contacts"): the own card; 1.48 the order of the list. */
	contacts: { me?: string; sort?: 'first' | 'last' } | null;
	/** Settings › Services: docker, vms and lxc, false when switched off. */
	services: Record<string, boolean>;
	prefsLoaded: number;
}>({
	status: 'loading',
	data: null,
	shares: null,
	dashboard: null,
	docker: null,
	vnc: null,
	hints: null,
	desktop: null,
	fileapps: null,
	fileappsdocker: null,
	order: null,
	contacts: null,
	services: {},
	/** Counts loads of the account's preferences (the desktop applies them once they are there). */
	prefsLoaded: 0,
});

async function loadPreferences() {
	try {
		const prefs = await api.get<Preferences>('/preferences');
		session.shares = prefs.shares ?? null;
		session.dashboard = prefs.dashboard;
		session.docker = prefs.docker;
		session.vnc = prefs.vnc;
		session.hints = prefs.hints ?? null;
		session.desktop = prefs.desktop ?? null;
		session.fileapps = prefs.fileapps ?? null;
		session.fileappsdocker = prefs.fileappsdocker ?? null;
		session.order = prefs.order ?? null;
		session.contacts = prefs.contacts ?? null;
		session.prefsLoaded++;
		sound.settings = sanitizeSound(prefs.sound);
		bell.settings = sanitizeBell(prefs.bell);
		if (prefs.appearance)
			useAppearance(sanitizeAppearance(prefs.appearance, prefs.dashboard?.visual));
	} catch {
		// The UI works with defaults; saving will report the problem.
		session.shares = null;
		session.dashboard = null;
		session.docker = null;
		session.vnc = null;
		session.hints = null;
		session.desktop = null;
		session.fileapps = null;
		session.fileappsdocker = null;
		session.order = null;
		session.contacts = null;
	}
}

let servicesAt = 0;
/**
 * 1.58 (PLAN §146, owner: Notizen missing in the phone's list of apps after
 * installing it elsewhere): when the page comes back to the front, the
 * services are read again – at most every 30 seconds.
 */
export function refreshServicesSoon() {
	if (!session.data?.user || session.data.locked || Date.now() - servicesAt < 30_000) return;
	void loadServices();
}

/** Which services run; the tabs of switched-off ones are hidden. */
export async function loadServices() {
	servicesAt = Date.now();
	try {
		// Not longer than a few seconds: a managed node that is restarting
		// must not hold up the start of the web interface (node-restart.ts).
		const [services, mail] = await Promise.all([
			api.get<Record<string, boolean>>('/services/state', AbortSignal.timeout(5000)),
			mailAccess(),
		]);
		session.services = { ...services, mail };
	} catch {
		session.services = {};
	}
}

/**
 * 1.05: whether T-Mail is released for this account (GET /mail/access,
 * docs/TMAIL.md). A NAS without T-Mail answers 404: not shown.
 */
async function mailAccess(): Promise<boolean> {
	try {
		const answer = await api.get<{ enabled?: boolean }>('/mail/access', AbortSignal.timeout(5000));
		return answer?.enabled === true;
	} catch {
		return false;
	}
}

/** Asks the NAS who we are. Called at start and after anything that changes it. */
export async function refreshSession() {
	try {
		const data = await api.get<Session>('/session');
		if (data.user?.name !== session.data?.user?.name) {
			resetSound();
			// Another account: none of the previous one's mailboxes stay in memory.
			resetMail();
		}
		// A locked session answers nothing else (lock.svelte.ts); the
		// preferences follow once it is unlocked.
		if (data.user && !data.locked) await Promise.all([loadPreferences(), loadServices()]);
		session.data = data;
		session.status = 'ready';
	} catch {
		session.status = 'unreachable';
	}
}

export async function login(name: string, password: string, code = '') {
	await api.post<User>('/login', { name, password, code });
	await refreshSession();
}

export async function setupOwner(name: string, password: string) {
	await api.post<User>('/setup', { name, password });
	// The disclaimer was confirmed on the setup page. Should storing it
	// fail, the NAS asks once after the next login (DisclaimerAsk).
	await api.post('/system/disclaimer', { version: 1 }).catch(() => {});
	await refreshSession();
}

/**
 * PLAN 67: after logging out or when the session is gone, the whole page
 * loads anew at "/" (the top page, also from inside a window): only the one
 * new login page shows, never an old one kept by a page still running an
 * earlier version.
 */
function toLoginPage() {
	if (typeof window === 'undefined') return;
	try {
		(window.top ?? window).location.replace('/');
	} catch {
		location.replace('/');
	}
}

export async function logout() {
	try {
		await api.post('/logout');
	} catch (err) {
		if (!(err instanceof ApiError)) throw err;
	}
	resetSound();
	clearOffline();
	if (session.data) session.data = { ...session.data, user: null };
	toLoginPage();
}

/** Called when the NAS says the session is gone (restart, timeout). */
export function sessionExpired() {
	// Only once: a 401 while the login page already shows reloads nothing.
	const wasIn = !!session.data?.user;
	resetSound();
	// Nothing of the account stays for the view without the NAS.
	clearOffline();
	if (session.data) session.data = { ...session.data, user: null };
	if (wasIn) toLoginPage();
}
