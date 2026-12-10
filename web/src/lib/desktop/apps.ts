// PLAN 61: the programs of the desktop. Every page of TitanOS belongs to
// exactly one program; a program's window shows its pages in a frame and
// lists them in its own side bar.
import type { Role } from '../api.ts';
import type { IconName } from '../components/Icon.svelte';
import type { MessageKey } from '../i18n/index.svelte.ts';
import {
	settingsAreas,
	settingsGroupHref,
	settingsGroupIcons,
	settingsGroupLabel,
	settingsGroups,
} from '../settings-search.ts';
import { kyceVisible } from '../kyce/visible.ts';

export type SideItem =
	| { group: MessageKey }
	| {
			href: string;
			label: MessageKey;
			icon: IconName;
			match?: string[];
			/** PLAN 69: on this entry's pages the page draws the window's one side
			 * bar itself (the file manager's folder tree); the window shows none.
			 * 'exact': only the entry's own address; 'below' (1.51): the address
			 * and every page under it, whatever other entry stands for them. */
			page?: true | 'exact' | 'below';
			/** PLAN 74: a command of the program (e.g. "Neue Freigabe"), never the current page. */
			action?: true;
			/** PLAN 79-7: only these roles see the entry (the NVR's cameras, settings, diagnosis). */
			roles?: Role[];
	  }
	/** One thing of the program by name (a VM), with its state as a dot. */
	| { href: string; text: string; state: 'on' | 'off' };

export type Gradient =
	| 'blue'
	| 'teal'
	| 'green'
	| 'orange'
	| 'violet'
	| 'grey'
	| 'dark'
	| 'red'
	| 'yellow'
	| 'pink'
	| 'ember';

export type SystemApp = {
	id: string;
	label: MessageKey;
	/** Key of the filled symbol in DesktopIcon. */
	glyph: string;
	gradient: Gradient;
	/** The page a new window opens. */
	href: string;
	/** Paths that belong to this program (prefixes); the first match wins. */
	paths: string[];
	side: SideItem[];
	roles?: Role[];
	/** Needs this service in /services/state (false = switched off). */
	service?: string;
	/** Shown only when the NAS says so (KI-Agent). */
	optIn?: boolean;
	/** Several windows at once (terminal, VM screens). */
	multi?: boolean;
	/** Kind for sorting and the filters of the menu. */
	kind: 'system';
};

const ADMIN: Role[] = ['owner', 'admin'];

export const SYSTEM_APPS: SystemApp[] = [
	{
		id: 'files',
		label: 'desktop.app.files',
		glyph: 'files',
		gradient: 'orange',
		href: '/files',
		paths: ['/files', '/settings/files'],
		side: [
			{ href: '/files', label: 'desktop.side.browse', icon: 'folder', page: true },
			{ group: 'desktop.side.settings' },
			{ href: '/settings/files', label: 'desktop.side.filesSettings', icon: 'gear' },
		],
		kind: 'system',
	},
	{
		id: 'shares',
		label: 'desktop.app.shares',
		glyph: 'shares',
		gradient: 'yellow',
		href: '/shares',
		paths: ['/shares', '/settings/services'],
		side: [
			{ href: '/shares', label: 'desktop.side.shares', icon: 'globe' },
			{ href: '/shares?new=1', label: 'shares.new', icon: 'plus', action: true },
			{ group: 'desktop.side.settings' },
			{ href: '/settings/services', label: 'desktop.side.services', icon: 'gear' },
		],
		roles: ADMIN,
		kind: 'system',
	},
	{
		id: 'storage',
		label: 'desktop.app.storage',
		glyph: 'storage',
		gradient: 'dark',
		href: '/storage',
		paths: ['/storage', '/tools/disks', '/settings/memory'],
		side: [
			// 1.44 (§127): the areas of Speicher; the former pages stay under the
			// entry they belong to (SMART under Platten, Plattenwerkzeuge under
			// Prüfungen und Wartung, Verwalten under Volumes).
			{ href: '/storage', label: 'desktop.side.overview', icon: 'disk', match: ['/storage'] },
			{
				href: '/storage/volumes',
				label: 'desktop.side.volumes',
				icon: 'layers',
				match: ['/storage/volumes', '/storage/manage'],
			},
			{
				href: '/storage/disks',
				label: 'desktop.side.disks',
				icon: 'drives',
				match: ['/storage/disks', '/storage/smart'],
			},
			{ href: '/storage/sleep', label: 'desktop.side.sleep', icon: 'moon' },
			{
				href: '/storage/checks',
				label: 'desktop.side.checks',
				icon: 'heartbeat',
				match: ['/storage/checks', '/tools/disks'],
			},
			{ href: '/storage/cache', label: 'desktop.side.cache', icon: 'zap' },
			{
				href: '/storage/import',
				label: 'desktop.side.adoptReplace',
				icon: 'restart',
				match: ['/storage/import', '/storage/replace'],
			},
			{ group: 'desktop.side.settings' },
			{ href: '/settings/memory', label: 'memoryPolicy.title', icon: 'chip' },
		],
		roles: ADMIN,
		kind: 'system',
	},
	{
		id: 'docker',
		label: 'desktop.app.docker',
		glyph: 'docker',
		gradient: 'blue',
		href: '/docker',
		paths: ['/docker', '/settings/viewer'],
		side: [
			{
				href: '/docker',
				label: 'desktop.side.containers',
				icon: 'box',
				match: ['/docker', '/docker/apps'],
			},
			// PLAN 67: the areas of Docker in the side bar.
			{ href: '/docker/images', label: 'desktop.side.images', icon: 'archive' },
			{ href: '/docker/volumes', label: 'desktop.side.volumes', icon: 'disk' },
			{ href: '/docker/networks', label: 'desktop.side.networks', icon: 'globe' },
			{ href: '/docker/cleanup', label: 'desktop.side.dockerCleanup', icon: 'trash' },
			{ group: 'desktop.side.settings' },
			{ href: '/settings/proxy', label: 'desktop.side.httpsNames', icon: 'lock' },
			{ href: '/settings/viewer', label: 'settingshome.area.viewer', icon: 'monitor' },
		],
		roles: ADMIN,
		service: 'docker',
		kind: 'system',
	},
	{
		id: 'vms',
		label: 'desktop.app.vms',
		glyph: 'vm',
		gradient: 'violet',
		href: '/vms',
		paths: ['/vms'],
		side: [
			{
				href: '/vms',
				label: 'desktop.side.machines',
				icon: 'monitor',
				match: ['/vms', '/vms/edit'],
			},
			{ href: '/vms/new', label: 'desktop.side.newVm', icon: 'plus' },
			{ href: '/vms/media', label: 'desktop.side.media', icon: 'disc' },
			{ href: '/vms?adopt=1', label: 'desktop.side.adoptVm', icon: 'download', match: [] },
		],
		roles: ADMIN,
		service: 'vms',
		kind: 'system',
	},
	{
		id: 'lxc',
		label: 'desktop.app.lxc',
		glyph: 'lxc',
		gradient: 'teal',
		href: '/lxc',
		paths: ['/lxc'],
		side: [{ href: '/lxc', label: 'desktop.side.lxc', icon: 'chip' }],
		roles: ADMIN,
		service: 'lxc',
		kind: 'system',
	},
	{
		id: 'appcenter',
		label: 'desktop.app.appcenter',
		glyph: 'store',
		gradient: 'pink',
		href: '/apps',
		paths: ['/apps', '/plugins'],
		side: [
			{
				href: '/apps',
				label: 'desktop.side.catalog',
				icon: 'grid',
				match: ['/apps', '/apps/install'],
			},
			{ href: '/apps/new', label: 'desktop.side.ownApp', icon: 'plus' },
			{ group: 'desktop.side.plugins' },
			{ href: '/plugins', label: 'desktop.side.plugins', icon: 'zap', match: ['/plugins'] },
			{ href: '/plugins/cleanup', label: 'desktop.side.cleanup', icon: 'trash' },
		],
		roles: ADMIN,
		kind: 'system',
	},
	{
		id: 'backup',
		label: 'desktop.app.backup',
		glyph: 'backup',
		gradient: 'green',
		href: '/settings/backups',
		paths: ['/settings/backups'],
		side: [
			{
				href: '/settings/backups',
				label: 'desktop.side.overview',
				icon: 'home',
				match: ['/settings/backups'],
			},
			{ href: '/settings/backups/data', label: 'desktop.side.data', icon: 'folder' },
			{ href: '/settings/backups/applications', label: 'desktop.side.applications', icon: 'box' },
			{
				href: '/settings/backups/configuration',
				label: 'stick.title',
				icon: 'gear',
			},
			{ href: '/settings/backups/coverage', label: 'desktop.side.coverage', icon: 'shield' },
			{ href: '/settings/backups/restore', label: 'desktop.side.restore', icon: 'undo' },
		],
		roles: ADMIN,
		kind: 'system',
	},
	{
		// PLAN 79-7: cameras, recordings and detection. Every account sees the
		// program; which cameras it shows is set per account (Benutzer › Kameras).
		id: 'nvr',
		label: 'desktop.app.nvr',
		glyph: 'nvr',
		gradient: 'red',
		href: '/nvr',
		paths: ['/nvr'],
		side: [
			{ href: '/nvr', label: 'nvr.menu.live', icon: 'grid', match: ['/nvr'] },
			{ href: '/nvr/recordings', label: 'nvr.menu.recordings', icon: 'play' },
			{ href: '/nvr/events', label: 'nvr.menu.events', icon: 'clock' },
			{ href: '/nvr/cameras', label: 'nvr.menu.cameras', icon: 'camera', roles: ADMIN },
			{ href: '/nvr/settings', label: 'nvr.menu.settings', icon: 'gear', roles: ADMIN },
			{ href: '/nvr/diagnosis', label: 'nvr.menu.diagnosis', icon: 'activity', roles: ADMIN },
		],
		kind: 'system',
	},
	{
		// 1.05 (docs/TMAIL.md): T-Mail, the account's own mailboxes. Hidden
		// until the account's app release says so (/services/state "mail");
		// off for every role from the start.
		id: 'mail',
		label: 'desktop.app.mail',
		glyph: 'mail',
		gradient: 'blue',
		href: '/mail',
		paths: ['/mail'],
		side: [
			// The page draws its own column of mailboxes and folders.
			{ href: '/mail', label: 'mail.side.mail', icon: 'mail', page: true, match: ['/mail'] },
			{ group: 'desktop.side.settings' },
			{ href: '/mail/setup', label: 'mail.side.add', icon: 'plus' },
			{ href: '/mail/settings', label: 'mail.side.settings', icon: 'gear' },
		],
		optIn: true,
		kind: 'system',
	},
	{
		// 1.11 (docs/KALENDER.md, TECHNIK 7.5): T-Kalender and Kontakte, every
		// account's own calendars and address book, also on the iPhone over
		// CalDAV/CardDAV. Shown when /services/state says so (every account
		// that is not locked); the key lets them be switched off later.
		id: 'calendar',
		label: 'desktop.app.calendar',
		glyph: 'calendar',
		gradient: 'violet',
		href: '/calendar',
		paths: ['/calendar'],
		side: [
			// The page draws its own column (the mini month, its calendars).
			{
				href: '/calendar',
				label: 'calendar.side.calendar',
				icon: 'calendar',
				page: true,
				match: ['/calendar'],
			},
			{ href: '/calendar?view=list', label: 'calendar.side.list', icon: 'list', match: [] },
			{ href: '/calendar/iphone', label: 'calendar.side.iphone', icon: 'device' },
		],
		optIn: true,
		kind: 'system',
	},
	{
		id: 'contacts',
		label: 'desktop.app.contacts',
		glyph: 'contacts',
		gradient: 'green',
		href: '/contacts',
		paths: ['/contacts'],
		side: [
			// The page draws its own column (the address books).
			{
				href: '/contacts',
				label: 'contacts.side.contacts',
				icon: 'person',
				page: true,
				match: ['/contacts'],
			},
			{
				href: '/contacts?view=suggestions',
				label: 'contacts.side.suggestions',
				icon: 'mail',
				match: [],
			},
			{ href: '/contacts/iphone', label: 'calendar.side.iphone', icon: 'device' },
		],
		optIn: true,
		kind: 'system',
	},
	{
		// 1.56 (PLAN §140, docs/NOTIZEN.md): Notizen, once installed in the
		// App-Center (/services/state "notes"); /notizen is also its web app
		// of its own for the home screen (notes-app.ts).
		id: 'notes',
		label: 'desktop.app.notes',
		glyph: 'notes',
		gradient: 'yellow',
		href: '/notizen',
		paths: ['/notizen'],
		side: [
			// The page draws its own column (the folders).
			{ href: '/notizen', label: 'notes.side.all', icon: 'note', page: true, match: ['/notizen'] },
		],
		optIn: true,
		kind: 'system',
	},
	{
		// 1.94: Kyce, built into titand (docs/KYCE.md). The id stays "agent"
		// so docks and icon places of the old KI-Agent keep it. The page
		// draws its own column (the chats; settings at its foot); the NAS-wide
		// settings of administrators stay under /settings/kyce.
		id: 'agent',
		label: 'desktop.app.kyce',
		glyph: 'agent',
		gradient: 'ember',
		href: '/kyce',
		paths: ['/kyce', '/settings/kyce'],
		side: [
			{ href: '/kyce', label: 'kyce.side.chats', icon: 'chat', page: true, match: ['/kyce'] },
			{ group: 'desktop.side.settings' },
			{ href: '/kyce?settings=home', label: 'kyce.settings.title', icon: 'gear', match: [] },
			{ href: '/settings/kyce', label: 'kyce.settings.nas', icon: 'gear', roles: ADMIN },
		],
		// Shown also while stopped or switched off: the page says why
		// ("kyce" itself is false then and hides the panels in other apps).
		service: 'kyceApp',
		kind: 'system',
	},
	{
		id: 'monitor',
		label: 'desktop.app.monitor',
		glyph: 'monitor',
		gradient: 'dark',
		href: '/tools/taskmanager',
		paths: [
			'/tools/taskmanager',
			'/tools/monitoring',
			'/tools/tasks',
			'/tools/hardware',
			'/settings/temperatures',
			'/settings/hardware',
		],
		side: [
			{ href: '/tools/taskmanager', label: 'desktop.side.taskManager', icon: 'activity' },
			{ href: '/tools/monitoring', label: 'desktop.side.history', icon: 'clock' },
			{ href: '/tools/tasks', label: 'desktop.side.tasks', icon: 'list' },
			{ href: '/tools/hardware', label: 'desktop.side.hardwareCheck', icon: 'chip' },
			{ group: 'desktop.side.settings' },
			{ href: '/settings/hardware', label: 'desktop.side.hardware', icon: 'gpu' },
			{ href: '/settings/temperatures', label: 'desktop.side.temperatures', icon: 'zap' },
		],
		roles: ADMIN,
		kind: 'system',
	},
	{
		id: 'logs',
		label: 'desktop.app.logs',
		glyph: 'logs',
		gradient: 'grey',
		href: '/tools/logs',
		paths: ['/tools/logs', '/tools/activity', '/tools/bundle'],
		side: [
			{ href: '/tools/logs', label: 'desktop.side.logs', icon: 'fileText' },
			{ href: '/tools/activity', label: 'desktop.side.activity', icon: 'list' },
			{ href: '/tools/bundle', label: 'desktop.side.bundle', icon: 'archive' },
		],
		roles: ADMIN,
		kind: 'system',
	},
	{
		id: 'planner',
		label: 'desktop.app.planner',
		glyph: 'planner',
		gradient: 'teal',
		href: '/tools/scripts',
		paths: ['/tools/scripts', '/tools/maintenance', '/tools'],
		side: [
			{ href: '/tools/scripts', label: 'desktop.side.scripts', icon: 'terminal' },
			{ href: '/tools/maintenance', label: 'desktop.side.maintenance', icon: 'tool' },
			{ href: '/settings/energy', label: 'desktop.side.energySchedule', icon: 'clock' },
		],
		roles: ADMIN,
		kind: 'system',
	},
	{
		id: 'terminal',
		label: 'desktop.app.terminal',
		glyph: 'terminal',
		gradient: 'dark',
		href: '/terminal',
		paths: ['/terminal'],
		side: [],
		roles: ADMIN,
		multi: true,
		kind: 'system',
	},
	{
		id: 'users',
		label: 'desktop.app.users',
		glyph: 'users',
		gradient: 'blue',
		href: '/users',
		paths: ['/users', '/settings/users', '/settings/access', '/settings/programs'],
		side: [
			{ href: '/users', label: 'desktop.side.accounts', icon: 'users' },
			{ href: '/settings/access', label: 'desktop.side.access', icon: 'key' },
		],
		roles: ADMIN,
		kind: 'system',
	},
	{
		id: 'security',
		label: 'desktop.app.security',
		glyph: 'shield',
		gradient: 'green',
		href: '/settings/firewall',
		paths: ['/settings/firewall'],
		side: [
			{ href: '/settings/firewall', label: 'desktop.side.firewall', icon: 'shield' },
			{ href: '/settings/wireguard', label: 'wg.title', icon: 'key' },
			{ href: '/settings/access', label: 'access.title', icon: 'lock' },
		],
		roles: ADMIN,
		kind: 'system',
	},
	{
		id: 'account',
		label: 'desktop.app.account',
		glyph: 'account',
		gradient: 'grey',
		href: '/account',
		paths: ['/account', '/notifications'],
		side: [],
		kind: 'system',
	},
	{
		id: 'settings',
		label: 'desktop.app.settings',
		glyph: 'settings',
		gradient: 'grey',
		href: '/settings',
		paths: ['/settings'],
		// PLAN 78/86: the areas. The window draws its own menu (an area opens
		// its pages in the column, WindowSide); these entries serve the phone's
		// ⋯ menu and the search of the menu, and like the window they show an
		// account only the areas with a page it may open.
		side: [
			// 1.47 (§127): the start page draws its own column (the NAS and its values).
			// 1.51 (§138-4, owner 29.11.2026 "wie am Handy"): every page below it
			// has no side bar either – a round back button, a large title and the
			// grouped rows (PageHead); the entries stay for the phone's ⋯ menu
			// and the menu bar.
			{
				href: '/settings',
				label: 'desktop.side.allSettings',
				icon: 'home',
				match: ['/settings'],
				page: 'below',
			},
			...settingsGroups.map((group) => ({
				href: settingsGroupHref(group),
				label: settingsGroupLabel(group),
				icon: settingsGroupIcons[group],
				match: settingsAreas
					.filter((area) => area.group === group)
					.map((area) => `/settings/${area.id}`),
				roles: settingsAreas.some((area) => area.group === group && !area.admin)
					? undefined
					: ADMIN,
			})),
		],
		kind: 'system',
	},
];

/** Whether an account and the NAS's services allow a program. */
export function appAllowed(app: SystemApp, role: Role, services: Record<string, boolean>): boolean {
	// 1.98: Kyce is hidden in TitanOS (kyce/visible.ts).
	if (app.id === 'agent' && !kyceVisible) return false;
	if (app.roles && !app.roles.includes(role)) return false;
	if (app.optIn) return services[app.id] === true;
	return !app.service || services[app.service] !== false;
}

/** The entries of a side bar an account sees (entries with `roles` only for those roles). */
export function sideFor(side: SideItem[], role: Role): SideItem[] {
	return side.filter((item) => !('roles' in item) || !item.roles || item.roles.includes(role));
}

/** Direct links to a service's controls must also work when the service is off. */
export function launchAppForPath(path: string, role: Role, services: Record<string, boolean>) {
	const app = appForPath(path);
	if (app && appAllowed(app, role, services)) return app;
	const setting = settingsAreas.find((area) => path.replace(/\/$/, '') === '/settings/' + area.id);
	if (setting && (!setting.admin || role === 'owner' || role === 'admin'))
		return SYSTEM_APPS.find((program) => program.id === 'settings');
	return undefined;
}

/**
 * Settings pages which appear in more than one place. Keep their old URLs
 * working; the navigation opens the canonical program without duplicating
 * its UI in another window. If that optional app is off, the settings page
 * remains accessible in Systemsteuerung under the existing permissions.
 */
const sharedSettings = [
	'/settings/backups',
	'/settings/users',
	'/settings/access',
	'/settings/firewall',
	'/settings/energy',
	'/settings/hardware',
	'/settings/temperatures',
	'/settings/proxy',
	'/settings/wireguard',
	'/settings/viewer',
] as const;

export function canonicalSettingsLink(
	href: string,
	role: Role,
	services: Record<string, boolean>,
): { app: string; href: string } | null {
	const path = href.split(/[?#]/, 1)[0].replace(/\/$/, '');
	if (!sharedSettings.some((prefix) => path === prefix || path.startsWith(prefix + '/')))
		return null;
	const target = appForPath(path);
	if (!target || !appAllowed(target, role, services)) return null;
	const area = settingsAreas.find(
		(a) => path === '/settings/' + a.id || path.startsWith('/settings/' + a.id + '/'),
	);
	if (area?.admin && role === 'user') return null;
	return {
		app: 'app:' + target.id,
		href:
			path === '/settings/users' ? '/users' + href.slice(href.split(/[?#]/, 1)[0].length) : href,
	};
}

/** The program a page belongs to: the longest matching path prefix. */
export function appForPath(path: string, apps: SystemApp[] = SYSTEM_APPS): SystemApp | undefined {
	let best: SystemApp | undefined;
	let length = -1;
	for (const app of apps)
		for (const prefix of app.paths) {
			const hit = path === prefix || path.startsWith(prefix + '/');
			if (hit && prefix.length > length) {
				best = app;
				length = prefix.length;
			}
		}
	return best;
}

/** Whether a side bar entry stands for the page shown. */
export function sideActive(item: SideItem, path: string, items: SideItem[]): boolean {
	if (!('href' in item) || 'text' in item || item.action) return false;
	const prefixes = item.match ?? [item.href];
	if (prefixes.some((p) => path === p)) return true;
	// The most specific entry wins when several prefixes match.
	const own = prefixes
		.filter((p) => path.startsWith(p + '/'))
		.sort((a, b) => b.length - a.length)[0];
	if (!own) return false;
	return !items.some(
		(other) =>
			'href' in other &&
			!('text' in other) &&
			!other.action &&
			other !== item &&
			(other.match ?? [other.href]).some(
				(p) => (path === p || path.startsWith(p + '/')) && p.length > own.length,
			),
	);
}

/** PLAN 69: the page at this path draws the window's side bar itself. */
export function pageDrawsSide(items: SideItem[], path: string): boolean {
	return items.some(
		(item) =>
			'page' in item &&
			item.page &&
			// 'exact': only the entry's own address, never a page below it;
			// 'below': the address and every page under it.
			(item.page === 'exact'
				? path.replace(/\/$/, '') === item.href
				: item.page === 'below'
					? path.replace(/\/$/, '') === item.href || path.startsWith(item.href + '/')
					: sideActive(item, path, items)),
	);
}

/**
 * 1.05: pages that do one task in a window of their own (writing an e-mail,
 * 1.11: an event of T-Kalender).
 * Opening the program never takes such a window over, and a page may ask the
 * desktop for one (titanos-open-task).
 */
export function taskPage(href: string): boolean {
	// 1.11: a new or changed event of T-Kalender, too.
	return /^\/(mail\/compose|calendar\/event)(\?|$)/.test(href);
}
