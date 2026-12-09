<script lang="ts">
	// PLAN 61: the bar above a program on the phone – back to the home
	// screen, the program's name and its pages.
	import { page } from '$app/state';
	import { tick } from 'svelte';
	import { goto } from '$app/navigation';
	import Icon from '../components/Icon.svelte';
	import { t } from '../i18n/index.svelte.ts';
	import ActionMenu from '../notes/ActionMenu.svelte';
	import DesktopIcon from './DesktopIcon.svelte';
	import { sideFor, appForPath, sideActive } from './apps.ts';
	import { nvr } from '../nvr/nvr.svelte.ts';
	import { nvrPageAllowed, nvrSideFor, rightsOf } from '../nvr/side.svelte.ts';
	import { activeNode } from '../cluster-node.ts';
	import { clusterNodes } from '../cluster.svelte.ts';
	import { session } from '../session.svelte.ts';
	import { localCommandStates, runLocalCommand } from '../menu-commands.svelte.ts';
	import { entries, goTarget, menusFor, type MenuEntry } from './menubar/menus.ts';
	import { unreadCount } from '../notifications.svelte.ts';
	import { swipeDown } from '../components/sheet.ts';
	import { settingsGroupOf, settingsMenu } from '../settings-search.ts';
	import { mailUp } from '../tmail/levels.ts';
	import { kyceUp } from '../kyce/levels.ts';
	import { contactsUp } from '../pim/contact-levels.ts';
	import { largeTitle, pagePath, pageTitle } from '../page-title.svelte.ts';
	import { phoneBottom } from './phone-home.ts';
	import { desktop } from './wm.svelte.ts';

	// PLAN 87: the bell, and pulling the bar down shows the notifications.
	const unread = $derived(unreadCount());
	const notices = () => window.dispatchEvent(new CustomEvent('titanos-phone-notices'));
	let pullFrom: { x: number; y: number } | null = null;
	let pulled = $state(0);
	function pullStart(e: TouchEvent) {
		if ((e.target as Element)?.closest('dialog')) {
			pullFrom = null;
			return;
		}
		pullFrom = e.touches.length === 1 ? { x: e.touches[0].clientX, y: e.touches[0].clientY } : null;
		pulled = 0;
	}
	function pullMove(e: TouchEvent) {
		if (!pullFrom) return;
		const dy = e.touches[0].clientY - pullFrom.y;
		const dx = e.touches[0].clientX - pullFrom.x;
		if (Math.abs(dx) > Math.abs(dy) || dy < -10) {
			pullFrom = null;
			return;
		}
		pulled = Math.max(0, dy);
		if (pulled > 10 && e.cancelable) e.preventDefault();
	}
	function pullEnd() {
		if (pullFrom && pulled > 60) notices();
		pullFrom = null;
		pulled = 0;
	}

	const app = $derived(
		page.url.pathname === '/notifications' ? undefined : appForPath(page.url.pathname),
	);
	const globalHeader = $derived(
		/^\/(settings|apps|docker|notifications)(\/|$)/.test(page.url.pathname),
	);
	// §121: one bar names the page (its path's last place, else the page's own
	// title, else the program) and the NAS below it.
	const title = $derived(
		pagePath.value.at(-1)?.label || pageTitle.value || (app ? t(app.label) : ''),
	);
	// The arrow goes one level up: in the settings from a page to its area,
	// from an area to the list of areas, and only from there (and from every
	// other program) to the home screen.
	const up = $derived.by(() => {
		const path = page.url.pathname.replace(/\/$/, '');
		// 1.05: T-Mail in levels – message › list › mailboxes › home screen.
		if (path === '/notifications') {
			if (page.url.searchParams.has('id')) return '/notifications';
			const back = page.state.noticeReturn;
			return back && back.startsWith('/') && !back.startsWith('//') ? back : '/';
		}
		if (path === '/mail' || path.startsWith('/mail/')) return mailUp(page.url);
		// 1.94: Kyce in levels – settings page › settings › chats › home screen.
		if (path === '/kyce') return kyceUp(page.url);
		// 1.13: Kontakte in levels – form › contact › list › books and groups › home screen.
		if (path === '/contacts') return contactsUp(page.url);
		if (
			path === '/docker' &&
			(page.url.searchParams.has('group') || page.url.searchParams.has('area'))
		)
			return '/docker';
		if (path !== '/settings' && !path.startsWith('/settings/'))
			return globalHeader && app && path !== app.href ? app.href : '/';
		// 1.47 (§127): the settings are one list; a page leads back to its
		// area's heading in it, the list to the home screen.
		if (path === '/settings') return '/';
		const group = settingsGroupOf(path);
		const admin = ['owner', 'admin'].includes(session.data?.user?.role ?? '');
		const area = settingsMenu(admin).find((entry) => entry.group === group);
		return area ? `/settings?area=${area.group}` : '/settings';
	});
	const role = $derived(session.data?.user?.role ?? 'user');
	// PLAN 79-7: entries only some roles see (the NVR's settings) are left out,
	// and an account without the admin role sees the NVR's pages it has a right for.
	const nvrRights = $derived(
		app?.id === 'nvr' && role === 'user' && nvr.loaded ? rightsOf(nvr.cameras) : null,
	);
	const items = $derived(
		nvrSideFor(sideFor(app?.side ?? [], role), nvrRights).filter((i) => 'href' in i),
	);
	let open = $state(false);
	let menuTrigger = $state<HTMLButtonElement>();
	let menuPanel = $state<HTMLDivElement>();
	function closeMenu() {
		open = false;
		menuTrigger?.focus({ preventScroll: true });
	}
	async function toggleMenu() {
		if (open) return closeMenu();
		open = true;
		await tick();
		if (open && app?.id !== 'notes') {
			const focus = menuPanel?.querySelector<HTMLElement>('button:not([disabled])') ?? menuPanel;
			focus?.focus({ preventScroll: true });
		}
	}
	function menuKey(event: KeyboardEvent) {
		if (!open || event.key !== 'Escape') return;
		event.preventDefault();
		event.stopPropagation();
		closeMenu();
	}

	// PLAN 67-1: the program's menus of the desktop's menu bar, as groups in the ⋯ menu.
	const pageHrefs = $derived(
		new Set(items.length > 1 ? items.map((i) => ('href' in i ? i.href : '')) : []),
	);
	const groups = $derived(
		app
			? menusFor('app:' + app.id, role, 'phone')
					.filter((m) => m.id !== 'window' && m.id !== 'help')
					.map((m) => ({
						label: m.label,
						items: entries([m]).filter(
							(e) =>
								e.do &&
								('cmd' in e.do ||
									// A page already listed above is not repeated.
									('go' in e.do &&
										!pageHrefs.has(e.do.go) &&
										(!e.do.go.startsWith('/nvr') || nvrPageAllowed(e.do.go, nvrRights)))),
						),
					}))
					.filter((g) => g.items.length)
			: [],
	);
	const states = $derived(open ? localCommandStates() : {});
	function enabled(e: MenuEntry): boolean {
		if (!e.do) return false;
		if ('cmd' in e.do) return !!states[e.do.cmd]?.enabled;
		if ('go' in e.do) return !!goTarget(e.do.go, 'app:' + app?.id, role, session.services);
		return false;
	}
	function runEntry(e: MenuEntry) {
		open = false;
		if (!e.do) return;
		if ('cmd' in e.do) runLocalCommand(e.do.cmd);
		else if ('go' in e.do) {
			const target = goTarget(e.do.go, 'app:' + app?.id, role, session.services);
			if (target) void goto(target.href);
		}
	}
	// PLAN 64: while this tab manages another node of the cluster, its name stays in sight.
	const nodeId = activeNode();
	const node = $derived(nodeId ? clusterNodes.nodes.find((n) => n.id === nodeId) : undefined);
	const host = $derived(node?.name || session.data?.hostname || '');
</script>

{#snippet pageCommands()}
	{#if items.length > 1}<div class="menu-title">{t('menubar.phone.pages')}</div>{/if}
	{#each items.length > 1 ? items : [] as item, i (i)}
		{#if 'label' in item}
			<button
				type="button"
				role="menuitemradio"
				aria-checked={sideActive(item, page.url.pathname, app?.side ?? [])}
				onclick={() => ((open = false), goto(item.href))}><span>{t(item.label)}</span></button
			>
		{/if}
	{/each}
	{#each groups as g (g.label)}
		<hr />
		<div class="menu-title">{t(g.label)}</div>
		{#each g.items as e (e.id)}
			{@const st = e.do && 'cmd' in e.do ? states[e.do.cmd] : undefined}
			{#if e.list}
				<!-- A list the page supplies (shares, recent files …): its entries in place. -->
				{#if st?.items?.length}<div class="menu-sub">{t(e.label, { name: '' })}</div>{/if}
				{#each st?.items ?? [] as item, i (i)}
					<button
						type="button"
						role={item.checked === undefined ? 'menuitem' : 'menuitemradio'}
						aria-checked={item.checked}
						class="sub"
						onclick={() => {
							open = false;
							if (e.do && 'cmd' in e.do) runLocalCommand(e.do.cmd, item.id);
						}}><span>{item.text}</span></button
					>
				{/each}
			{:else}
				<button
					type="button"
					role={e.mark === 'check'
						? 'menuitemcheckbox'
						: e.mark === 'radio'
							? 'menuitemradio'
							: 'menuitem'}
					aria-checked={e.mark ? !!st?.checked : undefined}
					disabled={!enabled(e)}
					onclick={() => runEntry(e)}><span>{t(e.label, { name: '' })}</span></button
				>
			{/if}
		{/each}
	{/each}
{/snippet}

<!-- svelte-ignore a11y_no_static_element_interactions -->
<header
	class="phone-bar"
	ontouchstart={pullStart}
	ontouchmove={pullMove}
	ontouchend={pullEnd}
	ontouchcancel={pullEnd}
	style:--pulled="{Math.min(pulled, 80)}px"
>
	<button
		type="button"
		class="back"
		onclick={() => goto(up, up === '/notifications' ? { state: page.state } : {})}
		aria-label={up === '/' ? t('desktop.phone.home') : t('desktop.phone.up')}
		><Icon name="chevronLeft" size={22} /></button
	>
	{#if app}<DesktopIcon glyph={app.glyph} gradient={app.gradient} size={30} name="" />{/if}
	<!-- §121: without the bar at the bottom the home screen stays one tap away from every level. -->
	{#if up !== '/' && phoneBottom(desktop.prefs.phone) !== 'tabs'}<a
			class="back"
			href="/"
			aria-label={t('desktop.phone.home')}
			title={t('desktop.phone.home')}><Icon name="home" size={20} /></a
		>{/if}
	<!-- 1.47: while the page shows its name large, the bar leaves it out (not while managing another node). -->
	<span
		class="heading"
		class:quiet={largeTitle.shown && !node}
		aria-hidden={largeTitle.shown && !node}
	>
		<b>{title}</b>
		{#if host}<small
				class:managing={!!node}
				title={node ? t('cluster.managing', { name: node.name }) : undefined}
				aria-label={node ? t('cluster.managing', { name: node.name }) : undefined}>{host}</small
			>{/if}
	</span>
	{#if page.url.pathname !== '/notifications'}
		<button
			type="button"
			class="back bell"
			data-phone-bell
			aria-label={unread ? t('phone.bellUnread', { count: unread }) : t('phone.bell')}
			title={t('phone.bell')}
			onclick={notices}
			><Icon name="bell" size={20} />{#if unread}<span class="count"
					>{unread > 9 ? '9+' : unread}</span
				>{/if}</button
		>{/if}
	{#if items.length > 1 || groups.length}
		<button
			type="button"
			class="back"
			bind:this={menuTrigger}
			aria-haspopup="menu"
			aria-expanded={open}
			onkeydown={menuKey}
			onclick={toggleMenu}
			aria-label={t('desktop.phone.pages')}><Icon name="more" size={20} /></button
		>
		{#if open && app?.id === 'notes'}
			<ActionMenu
				label={t('desktop.app.notes')}
				compact={true}
				x={0}
				y={0}
				onclose={() => (open = false)}
			>
				{@render pageCommands()}
			</ActionMenu>
		{:else if open}
			<!-- PLAN 87: a sheet from the bottom (app.css); a touch beside it or a swipe down closes it. -->
			<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
			<div class="sheet-back" onclick={closeMenu}></div>
			<div
				class="pages dropdown-panel floating-menu"
				bind:this={menuPanel}
				role="menu"
				tabindex="-1"
				use:swipeDown={{ close: closeMenu }}
				onkeydown={menuKey}
			>
				{@render pageCommands()}
			</div>
		{/if}
	{/if}
</header>

<style>
	.phone-bar {
		position: sticky;
		top: 0;
		z-index: 30;
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-height: calc(var(--phone-bar-height) + var(--phone-top));
		padding: calc(var(--phone-bar-pad) + var(--phone-top))
			calc(var(--space-2) + env(safe-area-inset-right)) 0 calc(8px + env(safe-area-inset-left));
		background: var(--header);
		border-bottom: 1px solid var(--border);
	}
	/* 1.81: held sideways the bar is just as high as its buttons; the line
	   below it takes no room. */
	@media (pointer: coarse) and (max-height: 500px) {
		.phone-bar {
			border-bottom: 0;
			box-shadow: 0 1px 0 var(--border);
		}
	}
	.heading {
		display: flex;
		flex-direction: column;
		min-width: 0;
		flex: 1;
		line-height: 1.2;
	}
	.heading.quiet {
		opacity: 0;
	}
	@media (prefers-reduced-motion: no-preference) {
		.heading {
			transition: opacity 0.18s ease;
		}
	}
	.heading small {
		color: var(--muted);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	/* While this tab manages another node of the cluster, its name stands out. */
	.heading small.managing {
		color: var(--accent);
		font-weight: 600;
	}
	.bell {
		position: relative;
	}
	.count {
		position: absolute;
		top: 4px;
		right: 2px;
		min-width: 18px;
		height: 18px;
		padding: 0 4px;
		border-radius: 9px;
		background: var(--accent);
		color: var(--on-accent);
		font-size: 11px;
		font-weight: 700;
		display: grid;
		place-items: center;
	}
	.phone-bar {
		touch-action: pan-x;
	}
	a.back {
		text-decoration: none;
	}
	.back {
		width: 44px;
		height: 44px;
		display: grid;
		place-items: center;
		border: 0;
		border-radius: 10px;
		background: none;
		color: var(--text);
		cursor: pointer;
	}
	b {
		min-width: 0;
		font-size: 1.02rem;
		overflow-wrap: break-word;
	}
	/* The ⋯ button stays above the dimmed page: a second tap closes the sheet. */
	.back[aria-expanded='true'] {
		position: relative;
		z-index: 61;
	}
	.sheet-back {
		position: fixed;
		inset: 0;
		z-index: 60;
		background: var(--overlay);
	}
	.menu-sub {
		padding: var(--space-1-5) var(--space-2-5) 2px;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.sub {
		padding-left: 22px !important;
	}
	.pages > * {
		flex-shrink: 0;
	}
	.pages {
		background: var(--surface);
		padding: var(--space-1-5);
		display: flex;
		flex-direction: column;
		max-height: calc(100dvh - 70px);
		overflow-y: auto;
		position: absolute;
		right: 8px;
		top: calc(100% + 4px);
		min-width: 14rem;
		max-width: calc(100vw - 16px);
	}
</style>
