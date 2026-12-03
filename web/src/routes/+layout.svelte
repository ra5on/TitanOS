<script lang="ts">
	import '@fontsource/ibm-plex-sans/latin-400.css';
	import '#lib/pwa-install.svelte.ts';
	import '@fontsource/ibm-plex-sans/latin-500.css';
	import '@fontsource/ibm-plex-sans/latin-600.css';
	import '@fontsource/ibm-plex-mono/latin-400.css';
	import '@fontsource/ibm-plex-mono/latin-500.css';
	import '../app.css';
	import '../nordlicht.css';
	import '../nordlicht-phone.css';
	import '../nordlicht-desktop.css';
	import '../ios.css';
	// 1.81: tap targets of at least 44 px by touch (loaded last).
	import '../touch.css';
	import PhoneWallpaper from '#lib/components/PhoneWallpaper.svelte';

	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { afterNavigate, beforeNavigate, goto, onNavigate } from '$app/navigation';
	import { savedStart } from '#lib/pwa-start.ts';
	import { standalone } from '#lib/web-push.ts';
	import { isAgentPath } from '#lib/agent-app.ts';
	import { isNotesPath, notesAppMode } from '#lib/notes-app.ts';
	import Backdrop from '#lib/components/Backdrop.svelte';
	import Shell from '#lib/components/Shell.svelte';
	import LockScreen from '#lib/components/LockScreen.svelte';
	import DisclaimerAsk from '#lib/components/DisclaimerAsk.svelte';
	import { i18n, t } from '#lib/i18n/index.svelte.ts';
	import Login from '#lib/pages/Login.svelte';
	import Problem from '#lib/pages/Problem.svelte';
	import OfflineView from '#lib/pages/OfflineView.svelte';
	import { offlineSnapshot } from '#lib/offline.svelte.ts';
	import Setup from '#lib/pages/Setup.svelte';
	import LoginPreview from '#lib/login/LoginPreview.svelte';
	import { loginBackgroundURL } from '#lib/login/look.ts';
	import { loadLoginLook, loginLook } from '#lib/login/state.svelte.ts';
	import { rememberLoginWallpaper } from '#lib/login/wallpaper.ts';
	import { sanitizeDesktop } from '#lib/desktop/prefs.ts';
	import { refreshServicesSoon, refreshSession, session } from '#lib/session.svelte.ts';
	import { appearance, applyAppearance, initAppearance } from '#lib/theme/appearance.svelte.ts';
	import { effectOn } from '#lib/theme/themes.ts';
	import { pageTitle } from '#lib/page-title.svelte.ts';
	import { frameFor, inWindow, mode } from '#lib/desktop/mode.svelte.ts';
	import { appForPath } from '#lib/desktop/apps.ts';
	import { desktop } from '#lib/desktop/wm.svelte.ts';
	import { guardWindowClose } from '#lib/desktop/unsaved.svelte.ts';
	import { uploads } from '#lib/uploads.svelte.ts';
	import { keepAwake } from '#lib/wake-lock.svelte.ts';
	import { wallpaperCss } from '#lib/desktop/wallpapers.ts';
	import { THEMES } from '#lib/theme/themes.ts';
	import { clearAgentNotifications, registerServiceWorker } from '#lib/web-push.ts';

	const agentRoute = $derived(isAgentPath(page.url.pathname));
	// 1.56: Notizen has a manifest and a symbol of its own (/notizen).
	const notesRoute = $derived(isNotesPath(page.url.pathname));
	// 1.80: the account's own Nod as a page of its own (routes/nod).
	const nodRoute = $derived(page.url.pathname === '/nod' || page.url.pathname.startsWith('/nod/'));
	// PLAN 64: the login page shows the wallpaper of the account last logged in here.
	$effect(() => {
		if (session.data?.user && !inWindow)
			rememberLoginWallpaper(sanitizeDesktop(session.desktop).wallpaper);
	});
	// The lock screen asks for the password like the login page, so it shows
	// the picture the owner chose for the login page (owner 13.11.2026: the
	// chosen picture was missing there); without one the desktop's wallpaper
	// (PLAN 61).
	const lockBackground = $derived.by(() => {
		const chosen = loginBackgroundURL(loginLook.value);
		if (chosen) return `url("${chosen}") center / cover`;
		const wp = desktop.prefs.wallpaper;
		if (wp.source === 'custom') return `url("/api/v1/background?v=${wp.version}") center / cover`;
		const light = THEMES[appearance.current.theme as keyof typeof THEMES]?.dark === false;
		return `${wallpaperCss(wp.id, light)} center / cover`;
	});
	// Safari reads the manifest only when a page loads: the step between
	// TitanOS and the KI-Agent loads the page anew, so "Add to Home Screen"
	// makes the right app on either side (PLAN 48). Links are turned into a
	// full load; back and forward keep the browser's history and reload
	// once they arrived.
	const crosses = (a: URL, b: URL) => isAgentPath(a.pathname) !== isAgentPath(b.pathname);
	beforeNavigate(({ from, to, type, cancel }) => {
		if (type !== 'link' && type !== 'goto') return;
		if (!from || !to || to.url.origin !== location.origin || !crosses(from.url, to.url)) return;
		cancel();
		location.assign(to.url.href);
	});
	afterNavigate(({ from, to, type }) => {
		if (type === 'popstate' && from && to && crosses(from.url, to.url)) location.reload();
	});

	$effect(() => {
		const user = session.data?.user;
		const url = page.url;
		if (
			inWindow ||
			!user ||
			session.data?.locked ||
			url.pathname !== '/' ||
			url.search !== '?launch=home' ||
			url.hash ||
			!standalone()
		)
			return;
		void goto(savedStart(user, session.services), { replaceState: true });
	});

	let { children } = $props();
	$effect(applyAppearance);
	// PLAN 76: closing a window would cut off an upload that still runs in its page.
	guardWindowClose(() =>
		uploads.items.some((u) => u.state !== 'done' && u.state !== 'failed') ? 'busy' : '',
	);

	// A tapped notification moves the open window (sw.js, PLAN 59): no
	// reload, nothing unsaved gets lost; crossing to the agent loads anew.
	onMount(() => {
		if (!('serviceWorker' in navigator)) return;
		const open = (e: MessageEvent) => {
			const url = e.data?.type === 'open' && typeof e.data.url === 'string' ? e.data.url : '';
			if (url.startsWith('/') && !url.startsWith('//')) void goto(url);
		};
		navigator.serviceWorker.addEventListener('message', open);
		// PLAN 76: a service worker a web app registered before titand refused
		// it (T-Effect) answers from its own cache, also for the bridge. It is
		// taken away; the one of TitanOS itself (scope "/") stays.
		void navigator.serviceWorker
			.getRegistrations()
			.then((all) =>
				all
					.filter((r) => new URL(r.scope).pathname.startsWith('/webapps/'))
					.forEach((r) => void r.unregister()),
			)
			.catch(() => {});
		return () => navigator.serviceWorker.removeEventListener('message', open);
	});
	onMount(() => {
		initAppearance();
		refreshSession();
		loadLoginLook();
		registerServiceWorker();
		// Notifications of agent chats read elsewhere go away (PLAN 48).
		const tidy = () => {
			if (document.visibilityState !== 'visible') return;
			refreshServicesSoon();
			if (session.services?.agent) void clearAgentNotifications();
		};
		setTimeout(tidy, 1500);
		document.addEventListener('visibilitychange', tidy);
		return () => document.removeEventListener('visibilitychange', tidy);
	});

	$effect(() => {
		document.documentElement.lang = i18n.locale;
	});

	// PLAN 67: a window's page never shows a login of its own. When its
	// session is gone (logout elsewhere, expired, a 401), it tells the
	// desktop, which loads anew at "/" and so shows the one login page.
	const frameWithoutLogin = $derived(
		inWindow && session.status === 'ready' && !!session.data && !session.data.user,
	);
	$effect(() => {
		if (frameWithoutLogin)
			window.parent.postMessage({ type: 'titanos-session-lost' }, location.origin);
	});
	onMount(() => {
		if (inWindow) return;
		const lost = (e: MessageEvent) => {
			if (e.origin !== location.origin || e.data?.type !== 'titanos-session-lost') return;
			// The whole page anew at "/": the one login page, no old state –
			// only while this page still thinks someone is logged in (no loop).
			if (session.data?.user) location.replace('/');
		};
		window.addEventListener('message', lost);
		return () => window.removeEventListener('message', lost);
	});

	// Page transitions (Settings › Appearance › Effects): only between pages,
	// not for a changed query on the same page, and never for reduced motion.
	onNavigate((navigation) => {
		if (!document.startViewTransition || !effectOn(appearance.current, 'transitions')) return;
		if (navigation.from?.url.pathname === navigation.to?.url.pathname) return;
		if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
		// PLAN 87: a program opening from its symbol on the phone has its own movement.
		if (document.documentElement.dataset.phoneZoom) return;
		// The phone's bar is named only while a transition runs: a named
		// element is a backdrop root, and the glass of the menu in it would
		// no longer blur the page behind it (app.css).
		const root = document.documentElement;
		root.dataset.viewTransition = 'running';
		return new Promise((resolve) => {
			const transition = document.startViewTransition(async () => {
				resolve();
				await navigation.complete;
			});
			transition.finished.finally(() => delete root.dataset.viewTransition);
		});
	});

	const pageFrame = $derived(
		frameFor({
			known: page.url.pathname === '/' || !!appForPath(page.url.pathname),
			agentApp: notesAppMode(page.url),
			agentAppMode: notesAppMode(page.url),
		}),
	);
	const ownBackground = $derived(
		inWindow ||
			(!!session.data?.user &&
				((pageFrame === 'desktop' && !agentRoute) || pageFrame === 'phone' || !mode.wide)),
	);
	const documentTitle = $derived.by(() => {
		const host = session.data?.hostname;
		// The terminal has no PageHead to name it.
		const route = page.url.pathname === '/terminal' ? t('terminal.title') : '';
		const name = session.data?.user ? pageTitle.value || route : '';
		return [name, host, 'TitanOS'].filter(Boolean).join(' – ');
	});

	// The KI-Agent and Notizen install as apps of their own (PLAN 44, §140):
	// their own manifest, icon and name; TitanOS everywhere else. 1.78: the
	// links are in app.html, as iOS wants them in the HTML it loads (titand
	// sends the Agent's and Notizen's there); here they only follow a change
	// of page, never twice. "agent2": iOS keeps the picture of an address it
	// has seen, so the Agent's sign of 0.95 has an address of its own. The
	// manifest in the language of the page (1.03).
	const homeApp = $derived(
		agentRoute
			? { manifest: '/agent.webmanifest', icon: '/icons/agent2-180.png', title: 'TitanOS Agent' }
			: notesRoute
				? { manifest: '/notizen.webmanifest', icon: '/icons/notes-180.png', title: 'Notizen' }
				: nodRoute
					? { manifest: '/nod.webmanifest', icon: '/icons/nod-180.png', title: 'Nod' }
					: {
							manifest: i18n.locale === 'en' ? '/manifest.en.webmanifest' : '/manifest.webmanifest',
							icon: '/icons/app-180.png',
							title: 'TitanOS',
						},
	);
	$effect(() => {
		const set = (selector: string, attribute: string, value: string) => {
			const el = document.head.querySelector(selector);
			if (el && el.getAttribute(attribute) !== value) el.setAttribute(attribute, value);
		};
		set('link[rel="manifest"]', 'href', homeApp.manifest);
		set('link[rel="apple-touch-icon"]', 'href', homeApp.icon);
		set('meta[name="apple-mobile-web-app-title"]', 'content', homeApp.title);
	});

	// Safari reads the safe-area viewport and status-bar style at launch (app.html).
	const phoneWorkspace = $derived(
		!!session.data?.user && !session.data?.setupRequired && !agentRoute && pageFrame === 'phone',
	);
	$effect(() => {
		document.documentElement.toggleAttribute('data-nordlicht', phoneWorkspace);
		return () => document.documentElement.removeAttribute('data-nordlicht');
	});
	// A narrow application window is still a desktop surface. The phone and
	// the standalone mobile agent keep their own chrome and touch targets.
	const desktopSurface = $derived(
		!!session.data?.user &&
			!session.data?.setupRequired &&
			(pageFrame === 'desktop' || pageFrame === 'window' || (pageFrame === 'bare' && mode.wide)),
	);
	$effect(() => {
		const root = document.documentElement;
		if (desktopSurface) root.dataset.nordDesktop = page.url.pathname.split('/')[1] || 'desktop';
		else delete root.dataset.nordDesktop;
		return () => delete root.dataset.nordDesktop;
	});
	// §121: files being uploaded keep the screen on (a phone would stop them when it sleeps).
	keepAwake(() =>
		uploads.items.some(
			(u) => u.state === 'uploading' || u.state === 'queued' || u.state === 'retrying',
		),
	);
	// §121: on iPhone and iPad a switch gets the attribute `switch` (Safari 18+):
	// WebKit then gives the short haptic feedback of a system switch. The look
	// stays TitanOS's (input.switch in app.css). Not checked on a real iPhone.
	$effect(() => {
		const apple =
			/iP(hone|ad|od)/.test(navigator.userAgent) ||
			(navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
		if (!apple) return;
		const mark = (root: ParentNode) =>
			root
				.querySelectorAll?.('input[type="checkbox"].switch:not([switch])')
				.forEach((el) => el.setAttribute('switch', ''));
		mark(document);
		const observer = new MutationObserver((records) => {
			for (const r of records)
				for (const node of r.addedNodes) if (node instanceof Element) mark(node.parentNode ?? node);
		});
		observer.observe(document.body, { childList: true, subtree: true });
		return () => observer.disconnect();
	});
</script>

<svelte:head>
	<title>{documentTitle}</title>
</svelte:head>

{#if phoneWorkspace && page.url.pathname !== '/'}<PhoneWallpaper
	/>{:else if !ownBackground}<Backdrop appearance={appearance.current} />{/if}

<!-- PLAN 65-6: the texts of the language load first (lib/i18n). -->
{#if !i18n.ready}
	<!-- Nothing yet: usually a moment only. -->
{:else if session.status === 'unreachable'}
	<!-- 1.07: with a snapshot of before, the last state instead of an error. -->
	{@const snap = inWindow ? null : offlineSnapshot()}
	{#if snap}
		<OfflineView {snap} />
	{:else}
		<Problem title={t('unreachable.title')} text={t('unreachable.text')} />
	{/if}
{:else if session.status === 'ready' && session.data}
	{#if !session.data.configAvailable}
		<Problem title={t('config.missingTitle')} text={t('config.missingText')} />
	{:else if session.data.setupRequired}
		<Setup />
	{:else if !session.data.user}
		<!-- In a window: nothing here; the desktop shows the login page (see above). -->
		{#if !inWindow}<Login />{/if}
	{:else if page.url.pathname === '/login-preview'}
		<LoginPreview />
	{:else}
		<Shell
			><!-- PLAN 78-5: every page's groups are headings above rows (SettingGroup,
			     SettingRow); the collapsible tiles of style E3 are gone. -->
			{@render children()}</Shell
		>
		<!-- Once for the owner: confirm the disclaimer (23 Nov 2026). Not in windows. -->
		{#if !inWindow && session.data.user.role === 'owner'}<DisclaimerAsk />{/if}
		<!-- PLAN 61: the lock screen of the session, above everything. -->
		<LockScreen background={lockBackground} />
	{/if}
{:else if session.status === 'loading'}
	<p class="starting muted" role="status" aria-live="polite">
		<span class="dot" aria-hidden="true"></span>{t('common.loading')}
	</p>
{/if}

<style>
	.starting {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: var(--space-2-5);
		min-height: 60vh;
		margin: 0;
		font-size: var(--text-md);
		/* Only after a moment, so that a quick start does not flash. */
		animation: appear 0.2s 0.4s both;
	}
	.dot {
		width: 10px;
		height: 10px;
		border-radius: 50%;
		background: var(--accent);
		animation: pulse 1s ease-in-out infinite alternate;
	}
	@keyframes appear {
		from {
			opacity: 0;
		}
	}
	@keyframes pulse {
		to {
			opacity: 0.25;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.dot {
			animation: none;
		}
	}
</style>
