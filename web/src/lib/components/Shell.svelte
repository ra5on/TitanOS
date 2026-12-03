<script lang="ts">
	// The frame around every page once someone is logged in.
	import type { Snippet } from 'svelte';
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import ConnectionBanner from './ConnectionBanner.svelte';
	import OfflineBanner from './OfflineBanner.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { shell } from '#lib/shell.svelte.ts';
	import { watchStorage } from '#lib/storage.svelte.ts';
	import { api } from '#lib/api.ts';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { system, watchSystem } from '#lib/system.svelte.ts';
	import { terminal, toggleTerminal } from '#lib/terminal.svelte.ts';
	import TasksPanel from './TasksPanel.svelte';
	import CommandPalette from './CommandPalette.svelte';
	import { palette, togglePalette } from '#lib/palette.svelte.ts';
	import ClusterBanner from './ClusterBanner.svelte';
	import { loadClusterNodes } from '#lib/cluster.svelte.ts';
	import TerminalPanel from './TerminalPanel.svelte';
	import Toasts from './Toasts.svelte';
	import { watchReminders } from '#lib/pim/reminders.svelte.ts';
	import ShortcutsDialog from './ShortcutsDialog.svelte';
	import { appearance } from '#lib/theme/appearance.svelte.ts';
	import { effectOn } from '#lib/theme/themes.ts';
	import { afterNavigate, goto } from '$app/navigation';
	import { jumpToSetting } from '#lib/settings-jump.ts';
	import { agentAppMode } from '#lib/agent-app.ts';
	import { isNotesPath, notesAppMode, notesHandheld } from '#lib/notes-app.ts';
	import { agentFull } from '#lib/agent-full.svelte.ts';
	// PLAN 61: the desktop mode, the phone's home grid and pages in windows.
	// The desktop and the phone's home load only where they are shown, not
	// in every window's frame (PLAN 65-6).
	import type Desktop from '#lib/desktop/Desktop.svelte';
	import type PhoneHome from '#lib/desktop/NordlichtHome.svelte';
	import PhoneDock from '#lib/desktop/PhoneDock.svelte';
	import PhoneTabBar from '#lib/desktop/PhoneTabBar.svelte';
	import { phoneBottom } from '#lib/desktop/phone-home.ts';
	import { desktop } from '#lib/desktop/wm.svelte.ts';
	import { phoneChrome } from '#lib/desktop/immersive-phone.svelte.ts';
	import PhoneBar from '#lib/desktop/PhoneBar.svelte';
	import { watchKeyboard } from '#lib/desktop/keyboard.svelte.ts';
	// PLAN 87: gestures (edge = back, pull = refresh) and the notifications pulled down.
	import PhoneGestures from '#lib/desktop/PhoneGestures.svelte';

	import { loadNotifications } from '#lib/notifications.svelte.ts';
	import { watchAppBadge } from '#lib/app-badge.svelte.ts';
	import { appForPath } from '#lib/desktop/apps.ts';
	import { announcePage, frameMessage, inWindow, ownPath } from '#lib/desktop/frame.ts';
	import { frameFor, mode } from '#lib/desktop/mode.svelte.ts';
	import { deskKey } from '#lib/desktop/menubar/keys.ts';
	import { pagePath, pageTitle } from '#lib/page-title.svelte.ts';

	let { children }: { children: Snippet } = $props();
	// PLAN 66: once a web app was full screen on the phone it stays mounted (it guards unsaved work on Back).
	let phoneApp = $state(false);
	// A program full screen (remote view, web app, VM screen) has neither dock nor bar.
	const phoneFull = $derived(
		!!page.state.remote ||
			!!page.state.webapp ||
			phoneApp ||
			page.url.pathname.startsWith('/vms/screen'),
	);
	$effect(() => {
		if (page.state.webapp) phoneApp = true;
	});

	// A shell is a way into the system: administrators only.
	const dockerPage = $derived(
		page.url.pathname === '/docker' || page.url.pathname.startsWith('/docker/'),
	);
	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));

	let shortcutsOpen = $state(false);
	// Phones up to 760 px: the agent is an app of its own there.
	let phone = $state(matchMedia('(max-width: 760px)').matches);
	$effect(() => {
		const query = matchMedia('(max-width: 760px)');
		const change = () => (phone = query.matches);
		query.addEventListener('change', change);
		return () => query.removeEventListener('change', change);
	});
	// The KI-Agent installed as an app of its own shows no TitanOS frame,
	// nor does the agent switched to full screen (PLAN 47). On the phone it
	// is always an app of its own with its own menu (PLAN 48).
	const agentApp = $derived(
		agentAppMode(page.url) || (page.url.pathname.startsWith('/agent') && (agentFull.on || phone)),
	);
	// PLAN 61/65: a page in a window, the desktop, the phone, or the page
	// alone (pages of no program such as /welcome, the agent app, test scripts).
	const known = $derived(page.url.pathname === '/' || !!appForPath(page.url.pathname));
	// 1.56: Notizen started from the home screen (/notizen?app=1) is the page alone, too.
	const notesApp = $derived(notesAppMode(page.url));
	const keepNotesOnPhone = $derived(
		!inWindow && !mode.bare && isNotesPath(page.url.pathname) && notesHandheld.current,
	);
	const frame = $derived(
		keepNotesOnPhone
			? notesApp
				? 'bare'
				: 'phone'
			: frameFor({
					known,
					agentApp: agentApp || notesApp,
					agentAppMode: agentAppMode(page.url) || notesApp,
				}),
	);
	let DesktopView = $state<typeof Desktop | null>(null);
	let PhoneHomeView = $state<typeof PhoneHome | null>(null);
	// Durchsicht 102: after an app update the old file names are gone; the
	// screen said nothing and stayed empty. Now it says so, with a way out.
	let viewFailed = $state(false);
	$effect(() => {
		if (frame === 'desktop' && !DesktopView)
			void import('#lib/desktop/Desktop.svelte').then(
				(m) => (DesktopView = m.default),
				() => (viewFailed = true),
			);
		if (frame === 'phone' && page.url.pathname === '/' && !PhoneHomeView)
			void import('#lib/desktop/NordlichtHome.svelte').then(
				(m) => (PhoneHomeView = m.default),
				() => (viewFailed = true),
			);
	});
	$effect(() => {
		if (frame !== 'phone') return;
		const open = () => {
			if (page.url.pathname === '/notifications') return;
			void goto('/notifications', { state: { noticeReturn: page.url.pathname + page.url.search } });
		};
		window.addEventListener('titanos-phone-notices', open);
		return () => window.removeEventListener('titanos-phone-notices', open);
	});

	afterNavigate(() => {
		if (inWindow)
			announcePage(
				page.url.pathname + page.url.search,
				pageTitle.value,
				$state.snapshot(pagePath.value),
			);
	});
	// PLAN 86: a hit of the settings search leads to the row itself (tab,
	// rows on the way opened, the setting marked) – after every navigation
	// and also on a page loaded fresh with such an address (a new window).
	let jumped = '';
	$effect(() => {
		const url = page.url;
		if (url.href === jumped) return;
		// The desktop itself shows no settings page (its window does).
		if (frame === 'desktop') return;
		jumped = url.href;
		const path = url.pathname;
		if (path.startsWith('/settings') || path === '/account' || url.hash.startsWith('#find='))
			untrack(() => void jumpToSetting(url));
	});
	$effect(() => {
		if (inWindow)
			announcePage(
				page.url.pathname + page.url.search,
				pageTitle.value,
				$state.snapshot(pagePath.value),
			);
	});
	$effect(() => {
		if (!inWindow) return;
		// The side bar of the window moves the frame to another page of its program.
		const message = (event: MessageEvent) => {
			const msg = frameMessage(event);
			// A page may send it on at once (an area's old address, PLAN 86):
			// the first navigation then ends as "aborted", which is no error.
			if (msg?.type === 'titanos-goto' && event.source === window.parent && ownPath(msg.href))
				goto(msg.href).catch(() => {});
		};
		// Keys of the desktop (Alt+Q, Alt+W, Alt+arrows, Ctrl+Space) also work inside a window.
		const key = (event: KeyboardEvent) => {
			const desk = !!deskKey(event) || ((event.ctrlKey || event.metaKey) && event.code === 'Space');
			if (!desk) return;
			event.preventDefault();
			window.parent.postMessage(
				{
					type: 'titanos-key',
					key: deskKey(event) || event.key,
					alt: event.altKey,
					ctrl: event.ctrlKey,
					shift: event.shiftKey,
					meta: event.metaKey,
				},
				location.origin,
			);
		};
		window.addEventListener('message', message);
		window.addEventListener('keydown', key);
		return () => {
			window.removeEventListener('message', message);
			window.removeEventListener('keydown', key);
		};
	});
	// PLAN 87: menus become sheets from the bottom on the phone (app.css).
	$effect(() => {
		const root = document.documentElement;
		if (frame === 'phone') root.dataset.phone = '';
		else delete root.dataset.phone;
		return () => delete root.dataset.phone;
	});
	// 1.81: the phone's keyboard hides the bar at the bottom and the field
	// being typed into stays in sight (every page, not only Agent and Notizen).
	$effect(() => {
		// Untracked: the watcher reads and writes its own state.
		if (frame === 'phone') return untrack(watchKeyboard);
	});
	// Only the phone's bar sticks above a page.
	$effect(() => {
		const root = document.documentElement.style;
		root.setProperty(
			'--header-height',
			frame === 'phone' ? 'calc(var(--phone-bar-height) + var(--phone-top))' : '0px',
		);
		return () => root.removeProperty('--header-height');
	});

	// The nodes of the cluster, for the switcher; once per page load.
	$effect(() => {
		void loadClusterNodes();
	});

	/** Whether a key press belongs to a field, an editor or the terminal. */
	function typing(target: EventTarget | null) {
		const el = target as HTMLElement | null;
		return !!el?.closest?.('input, textarea, select, [contenteditable], .xterm, .terminal, canvas');
	}

	function hotkey(event: KeyboardEvent) {
		// "?" lists the shortcuts, unless someone is typing or a dialog is open.
		if (
			event.key === '?' &&
			!event.ctrlKey &&
			!event.metaKey &&
			!event.altKey &&
			effectOn(appearance.current, 'shortcuts') &&
			!typing(event.target) &&
			!document.querySelector('dialog[open]')
		) {
			event.preventDefault();
			shortcutsOpen = true;
			return;
		}
		if (
			(event.ctrlKey || event.metaKey) &&
			!event.altKey &&
			!event.shiftKey &&
			event.code === 'KeyK'
		) {
			if (!palette.open && document.querySelector('dialog[open]')) return;
			event.preventDefault();
			togglePalette();
			return;
		}
		// Ctrl+` wherever the key is; layouts differ in what it types.
		if (
			admin &&
			event.ctrlKey &&
			!event.altKey &&
			!event.metaKey &&
			(event.key === '`' || event.code === 'Backquote')
		) {
			event.preventDefault();
			toggleTerminal();
		}
	}

	const pendingSeconds = $derived(system.info?.networkPendingSeconds ?? 0);
	let settling = $state(false);
	// A refused "keep" says why (Durchsicht 102: it went by unseen, and the
	// change went back when the time ran out).
	let settleError = $state('');
	async function settle(action: 'confirm' | 'revert') {
		settling = true;
		settleError = '';
		try {
			await api.post(`/network/${action}`);
		} catch (err) {
			settleError = apiErrorText(err);
		}
		settling = false;
	}

	$effect(() => watchSystem());
	const noticeVersion = $derived(system.info?.notificationsLatest ?? 0);
	$effect(() => {
		if (frame === 'phone') {
			void noticeVersion;
			untrack(() => {
				void loadNotifications();
			});
		}
	});
	// PLAN 87: the number of unread messages on the app's symbol (where the system offers it).
	$effect(() => {
		if (!inWindow) return watchAppBadge();
	});
	$effect(() => watchStorage());
	// 1.13: the reminders of events as hints where the toasts are (the desktop, not its windows).
	$effect(() => {
		if (!inWindow) return watchReminders();
	});
</script>

<svelte:window onkeydown={hotkey} />

{#if admin && pendingSeconds > 0}
	<!-- A network change on trial: whoever still reaches the NAS confirms it, from any page. -->
	<div class="trial" role="alert">
		<span>{t('netcfg.pending', { seconds: pendingSeconds })}</span>
		<button
			type="button"
			class="btn btn-primary"
			onclick={() => settle('confirm')}
			disabled={settling}>{t('netcfg.keep')}</button
		>
		<button type="button" class="btn" onclick={() => settle('revert')} disabled={settling}
			>{t('netcfg.back')}</button
		>
		{#if settleError}<span class="settle-error">{settleError}</span>{/if}
	</div>
{/if}
{#snippet failed()}
	<div class="view-failed" role="alert">
		<p>{t('desktop.window.loadFailed')}</p>
		<button type="button" class="btn" onclick={() => location.reload()}>{t('common.retry')}</button>
	</div>
{/snippet}
{#if frame === 'window'}
	<main class="in-window" class:readable={!dockerPage}>
		{#if !dockerPage}<ConnectionBanner />{/if}
		{@render children()}
	</main>
{:else if frame === 'desktop'}
	{#if DesktopView}<DesktopView />{:else if viewFailed}{@render failed()}{/if}
{:else if frame === 'phone'}
	{#if page.url.pathname === '/'}
		{#if PhoneHomeView}<PhoneHomeView />{:else if viewFailed}{@render failed()}{/if}
	{:else}
		{#if !phoneChrome.immersive}<PhoneBar />{/if}
		<main class="phone-page" class:immersive={!!phoneChrome.immersive} class:readable={!dockerPage}>
			<ClusterBanner />
			{#if !dockerPage}<ConnectionBanner />{/if}
			{@render children()}
		</main>
	{/if}
	<PhoneDock home={page.url.pathname === '/'} full={phoneFull} />
	<!-- §121: the bar Start · Apps · Dateien · Konto, unless the account chose the dock or nothing. -->
	{#if phoneBottom(desktop.prefs.phone) === 'tabs' && !phoneFull && !phoneChrome.immersive && page.url.searchParams.get('phone') !== 'pages'}
		<PhoneTabBar />
	{/if}
	<PhoneGestures />
	<!-- PLAN 66: a web app full screen (opened from the home grid or the file manager). -->
	{#if page.state.webapp || phoneApp}
		{#await import('#lib/webapps/WebAppPhone.svelte') then { default: WebAppPhone }}
			<WebAppPhone />
		{/await}
	{/if}
{:else}
	<!-- The page alone; the page ends above the open terminal, so that all of it can be scrolled into view. -->
	<div
		class="bare"
		class:agent-app={agentApp}
		style:padding-bottom={admin && terminal.open && !terminal.full
			? `${terminal.height}px`
			: undefined}
	>
		<!-- The test scripts' page alone looks as in a window (lib/desktop/mode.svelte.ts). -->
		<main class:readable={!dockerPage} class:agent-app={agentApp} class:in-window={mode.bare}>
			<ClusterBanner />
			{#if !dockerPage}<ConnectionBanner />{/if}
			{@render children()}
		</main>
	</div>
{/if}
{#if admin && (frame === 'window' ? page.url.pathname === '/terminal' : frame !== 'desktop')}<TerminalPanel
	/>{/if}
{#if palette.open}<CommandPalette onclose={() => (palette.open = false)} />{/if}
<!-- 1.07: the NAS stopped answering – where no ConnectionBanner stands. -->
{#if frame === 'desktop' || (frame === 'phone' && page.url.pathname === '/') || agentApp}<OfflineBanner
	/>{/if}
<!-- 1.03: short notices at the bottom, once, in the top window. -->
{#if !inWindow}<Toasts />{/if}
{#if shortcutsOpen}<ShortcutsDialog {admin} onclose={() => (shortcutsOpen = false)} />{/if}
{#if shell.tasksSheet}<TasksPanel sheetOnly />{/if}

<style>
	.settle-error {
		flex-basis: 100%;
		font-weight: 600;
	}
	.view-failed {
		max-width: 32rem;
		margin: 20vh auto 0;
		padding: var(--tile-pad);
		display: grid;
		gap: var(--space-3);
		justify-items: start;
		border-radius: var(--radius);
		background: var(--panel-bg);
		color: var(--text);
	}
	/* PLAN 61: a page alone in a window of the desktop, or full screen on the phone. */
	.in-window,
	.phone-page {
		padding: var(--page-pad);
		min-height: 100dvh;
	}
	/* 1.81: held sideways the notch is at a side; the page stays beside it. */
	.phone-page {
		padding-left: max(var(--page-pad), env(safe-area-inset-left));
		padding-right: max(var(--page-pad), env(safe-area-inset-right));
	}
	.phone-page:not(.immersive) {
		padding-bottom: calc(var(--phone-dock-height, 0px) + 45px + env(safe-area-inset-bottom));
	}
	/* 1.81: with the keyboard open the last field can still be scrolled up above it. */
	:global(:root[data-keyboard]) .phone-page:not(.immersive) {
		padding-bottom: max(
			calc(var(--phone-dock-height, 0px) + 45px + env(safe-area-inset-bottom)),
			calc(var(--phone-keyboard, 0px) + var(--space-5))
		);
	}
	/* As an app on the home screen the phone's home indicator lies over
	   the bottom edge. */
	@media (display-mode: standalone) {
		/* The agent app keeps that space itself (PLAN 59: counted twice it
		   left a gap above the keyboard and a page that scrolls). */
		.bare:not(.agent-app) {
			padding-bottom: env(safe-area-inset-bottom);
		}
	}
	.trial {
		position: sticky;
		top: 0;
		z-index: 30;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: center;
		gap: var(--space-2-5) var(--space-4);
		padding: var(--space-2-5) var(--space-4);
		background: var(--warn-bg);
		border-bottom: 1px solid var(--warn-border);
		color: var(--warn-text);
		font-size: 0.875rem;
	}
	.bare {
		position: relative;
		z-index: 1;
		min-height: 100vh;
		display: flex;
		flex-direction: column;
	}
	.bare main {
		flex: 1 1 auto;
		width: 100%;
		min-width: 0;
		margin: 0 auto;
		padding: var(--page-pad) var(--page-pad) 28px;
		display: flex;
		flex-direction: column;
		gap: var(--gap);
	}
	.bare main.agent-app {
		padding: 0;
	}
	@media (max-width: 760px) {
		.bare main:not(.agent-app) {
			padding: 16px var(--page-pad) 24px;
		}
	}
</style>
