<script lang="ts">
	// The head of a page: the title, a line or two below it and the page's
	// buttons.
	//
	// PLAN 64: inside a window of the desktop the title bar of the window
	// names the page, so the page shows no big heading of its own (it stays
	// for screen readers). Its buttons sit in one compact tool bar right under
	// the title bar, sticky at the top, the main action on the right; what
	// does not fit moves into a "⋯" menu instead of being cut off. The phone's
	// full-screen view does the same, with the page's name at the left of the
	// bar (the bar above it names only the program).
	import type { Snippet } from 'svelte';
	import { largeTitle, pagePath, pageTitle, type PathCrumb } from '#lib/page-title.svelte.ts';
	import { t, tOr } from '#lib/i18n/index.svelte.ts';
	import { phoneView } from '#lib/desktop/mode.svelte.ts';
	import { page } from '$app/state';
	import { SYSTEM_APPS } from '#lib/desktop/apps.ts';
	import Dropdown from './Dropdown.svelte';
	import {
		settingsAreas,
		settingsBackHref,
		settingsCrumbs,
		settingsGroupLabel,
	} from '#lib/settings-search.ts';
	import { session } from '#lib/session.svelte.ts';
	import { inWindow, windowApp } from '#lib/desktop/frame.ts';
	import { goto } from '$app/navigation';
	import { tick } from 'svelte';
	import Icon from './Icon.svelte';

	type Props = {
		title: string;
		id?: string;
		children?: Snippet;
		actions?: Snippet;
		/** The places above this page, for the large path title ("Area › Page"). */
		path?: { label: string; href?: string }[];
		/**
		 * The part of the page that is open ("Verbindung und Modelle" of
		 * KI-Agent): the last place of the path; the page's name leads back.
		 */
		section?: string;
	};
	let { title, id, children, actions, path, section }: Props = $props();

	// The browser tab shows the title of the page; the last head that leaves clears it.
	$effect(() => {
		const shown = title;
		pageTitle.value = shown;
		return () => {
			if (pageTitle.value === shown) pageTitle.value = '';
		};
	});

	const phone = $derived(phoneView());
	// §121: on the phone the one bar above names the page and the NAS.
	const mobileHeading = $derived(
		phone && /^\/(settings|apps|docker|notifications)(\/|$)/.test(page.url.pathname),
	);
	// A bar only with something in it: actions or the page's name on the phone.
	// PLAN 74: in a window the intro alone gets no strip of its own; it is the
	// first line of the page (no room lost above the content).
	// PLAN 78-1 (owner 10.11.2026, draft 78): a page of the control panel shows
	// its title large, as a path: "Hardware und Energie › Energie". The area is
	// a link to the list of its pages (in a window of another program it only
	// names the place); the page's own name stays the one <h1>.
	const settingsPage = $derived(/^\/settings(\/|$)/.test(page.url.pathname));
	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));
	// `path` gives any page this head (PLAN 78-5: every program's pages get the
	// same structure); pages of the control panel get theirs from their address.
	const pathHead = $derived(settingsPage || !!path);
	// PLAN 78-5: a page of the control panel shown in the window of another
	// program (Energie in Aufgabenplaner) is a page of that program there: its
	// path starts with the program instead of the control panel's area.
	const hostProgram = $derived.by(() => {
		const key = windowApp();
		if (!settingsPage || !key || key === 'app:settings') return undefined;
		return SYSTEM_APPS.find((app) => `app:${app.id}` === key);
	});
	const shownCrumbs = $derived.by(() => {
		let crumbs =
			path ??
			(settingsPage
				? settingsCrumbs(page.url.pathname, admin).map((c) => ({ label: t(c.label), href: c.href }))
				: []);
		if (hostProgram && !path)
			crumbs = [{ label: t(hostProgram.label) }, ...crumbs.slice(1)].filter(
				(crumb, i, all) => all.findIndex((c) => c.label === crumb.label) === i,
			);
		// An area named like its page ("Netzwerk › Netzwerk") says it once.
		return crumbs.filter((crumb) => crumb.label !== title);
	});
	const crumbLinks = $derived(!inWindow || windowApp() === 'app:settings' || !settingsPage);
	// Owner 16 Nov 2026: the path stands once. In a window the title bar shows
	// it (Window.svelte), every place above the page a link, and the page has
	// no visible heading; elsewhere it is the one line at the top of the page.
	const ownHref = $derived(page.url.pathname);
	const trail = $derived.by((): PathCrumb[] => {
		if (!pathHead) return [];
		const above = shownCrumbs.map((c) => ({
			label: c.label,
			href: crumbLinks ? c.href : undefined,
		}));
		return section
			? [...above, { label: title, href: ownHref }, { label: section }]
			: [...above, { label: title }];
	});
	$effect(() => {
		const shown = trail;
		pagePath.value = shown;
		return () => {
			if (pagePath.value === shown) pagePath.value = [];
		};
	});
	// §121: on the phone the bar above names the page; a strip of its own only for actions.
	const hasBar = $derived(!!actions);

	// 1.51 (§138-4, owner 29.11.2026 "wie am Handy"): a page below the start
	// page of the settings – in their window and in a tab of its own – has no
	// side bar; it begins like the page on the phone (settings-phone-sub.png):
	// a round back button one level up, the search of all settings at the
	// right, the page's name large and one sentence below it. Not in the
	// window of another program (Energie in Aufgabenplaner: its side bar
	// stays) and not on the phone (its bar has the arrow already).
	const subHead = $derived(
		settingsPage &&
			!phone &&
			!hostProgram &&
			!path &&
			page.url.pathname.replace(/\/$/, '') !== '/settings',
	);
	const backHref = $derived(
		section ? ownHref : subHead ? settingsBackHref(page.url.pathname, admin) : '/settings',
	);
	const backPlace = $derived.by(() => {
		if (section) return title;
		if (backHref === '/settings') return t('desktop.app.settings');
		const parts = backHref.split('?')[0].split('/');
		const area = settingsAreas.find((a) => a.id === parts[2]);
		if (parts.length > 2 && area) return t(area.label);
		return area || !backHref.includes('area=')
			? t('desktop.app.settings')
			: t(
					settingsGroupLabel(
						new URLSearchParams(backHref.split('?')[1]).get('area') as Parameters<
							typeof settingsGroupLabel
						>[0],
					),
				);
	});
	// A page that brings no sentence of its own says what it is for (the
	// line of its row on the start page); pages below a page bring their own.
	const fallbackIntro = $derived.by(() => {
		if (!subHead || children) return '';
		const parts = page.url.pathname.replace(/\/$/, '').split('/');
		return tOr(`settings147.intro.${parts.slice(2).join('.')}`, '');
	});
	/** The search of all settings lives on the start page: go there and put the cursor in it. */
	async function searchAll() {
		try {
			await goto('/settings');
		} catch {
			return; // another navigation came first
		}
		await tick();
		const field = () =>
			document.querySelector<HTMLInputElement>('.home-search input[type="search"]');
		if (field()) field()?.focus();
		else requestAnimationFrame(() => field()?.focus());
	}

	// 1.47: the settings on the phone show the page's name large (iOS); the
	// bar hides its own name while this title is in sight.
	const large = $derived(mobileHeading && settingsPage);
	let big = $state<HTMLElement>();
	$effect(() => {
		if (!large || !big) return;
		if (typeof IntersectionObserver === 'undefined') {
			largeTitle.shown = true;
			return () => (largeTitle.shown = false);
		}
		// The bar covers the top of the page: what lies under it is out of sight.
		const bar =
			parseFloat(getComputedStyle(big).getPropertyValue('--header-height')) ||
			(document.querySelector('.phone-bar')?.getBoundingClientRect().height ?? 0);
		const seen = new IntersectionObserver(([entry]) => (largeTitle.shown = entry.isIntersecting), {
			rootMargin: `-${Math.round(bar)}px 0px 0px 0px`,
			threshold: 0.4,
		});
		seen.observe(big);
		return () => {
			seen.disconnect();
			largeTitle.shown = false;
		};
	});

	// Buttons that can move into the "⋯" menu: plain buttons and links of the
	// bar, never the main action, a field, a group or a button with a menu of
	// its own (its menu would open at a hidden button).
	type Hidden = { el: HTMLElement; label: string; disabled: boolean };
	let bar = $state<HTMLElement>();
	let box = $state<HTMLElement>();
	let hidden = $state<Hidden[]>([]);

	function movable(el: Element): el is HTMLElement {
		return (
			el instanceof HTMLElement &&
			el.matches('button.btn, a.btn') &&
			!el.matches('.btn-primary, [aria-haspopup]') &&
			!el.matches('.win-more')
		);
	}
	function labelOf(el: HTMLElement) {
		return (el.textContent ?? '').trim() || el.getAttribute('aria-label') || el.title || '';
	}
	let more = $state<HTMLElement>();
	/** Whether the bar's content needs more room than the bar has, keeping `reserve` px free. */
	function overflows(reserve: number) {
		if (!box) return false;
		const gap = parseFloat(getComputedStyle(box).columnGap) || 0;
		const shown = [...box.children].filter(
			(el): el is HTMLElement =>
				el instanceof HTMLElement && el !== more && el.getBoundingClientRect().width > 0,
		);
		// What grows (a spacer) only takes free room: it needs none.
		const need =
			shown.reduce(
				(sum, el) =>
					sum +
					(parseFloat(getComputedStyle(el).flexGrow) > 0 ? 0 : el.getBoundingClientRect().width),
				0,
			) +
			gap * Math.max(0, shown.length - 1);
		return need > box.clientWidth - reserve + 0.5;
	}
	// Measured in one go (reading sizes lays the page out): no waiting between steps.
	function fit() {
		if (!box) return;
		const candidates = [...box.children].filter(movable).reverse();
		for (const el of candidates) el.removeAttribute('data-win-overflow');
		if (more) more.style.display = 'none';
		const moved: Hidden[] = [];
		// Room for the "⋯" button once something has moved into it.
		const reserve = 40;
		for (const el of candidates) {
			if (!overflows(moved.length ? reserve : 0)) break;
			el.setAttribute('data-win-overflow', '');
			moved.unshift({
				el,
				label: labelOf(el),
				disabled: el.matches(':disabled, [aria-disabled="true"]'),
			});
		}
		if (more) more.style.display = '';
		const same =
			moved.length === hidden.length &&
			moved.every(
				(m, i) =>
					m.el === hidden[i].el && m.label === hidden[i].label && m.disabled === hidden[i].disabled,
			);
		if (!same) hidden = moved;
	}
	/** Changes that come from the "⋯" menu itself do not count. */
	function ownChange(record: MutationRecord) {
		const inMore = (node: Node) =>
			node instanceof Element ? !!node.closest('.win-more') || node.matches('.win-more') : false;
		if (record.target instanceof Element && record.target.closest('.win-more')) return true;
		const nodes = [...record.addedNodes, ...record.removedNodes];
		return nodes.length > 0 && nodes.every(inMore);
	}
	$effect(() => {
		// Without ResizeObserver (tests in jsdom) the bar simply does not fold.
		if (!box || !bar || typeof ResizeObserver === 'undefined') return;
		let frame = 0;
		const later = () => {
			cancelAnimationFrame(frame);
			frame = requestAnimationFrame(fit);
		};
		const size = new ResizeObserver(later);
		size.observe(bar);
		// Buttons come and go with the page's state; their text changes too.
		const content = new MutationObserver((records) => {
			if (records.some((r) => !ownChange(r))) later();
		});
		content.observe(box, {
			childList: true,
			subtree: true,
			characterData: true,
			attributes: true,
			attributeFilter: ['disabled', 'hidden', 'class'],
		});
		later();
		return () => {
			cancelAnimationFrame(frame);
			size.disconnect();
			content.disconnect();
		};
	});
</script>

{#snippet toolbar()}
	<div
		class="win-toolbar"
		class:phone
		class:sticky={!pathHead && (!!actions || phone)}
		class:beside={pathHead}
		bind:this={bar}
	>
		{#if mobileHeading || pathHead}{:else if phone}
			<!-- §121: on the phone the one bar above names the page. -->
			<h1 class="sr-only" {id}>{title}</h1>
		{:else}
			<h1 class="sr-only" {id}>{title}</h1>
		{/if}
		{#if actions}
			<div class="win-actions" bind:this={box}>
				{@render actions()}
				{#if hidden.length}
					<span class="win-more" bind:this={more}>
						<Dropdown label={t('ui.more')} icon="more" align="right">
							{#snippet children(close)}
								{#each hidden as item, i (i)}
									<button
										type="button"
										role="menuitem"
										disabled={item.disabled}
										onclick={() => {
											close();
											item.el.click();
										}}>{item.label}</button
									>
								{/each}
							{/snippet}
						</Dropdown>
					</span>
				{/if}
			</div>
		{/if}
	</div>
{/snippet}

{#if subHead}
	<div class="sub-head">
		<div class="sub-bar">
			<a
				class="round-btn"
				href={backHref}
				aria-label={t('settings147.backTo', { place: backPlace })}
				title={t('settings147.backTo', { place: backPlace })}
				><Icon name="chevronLeft" size={20} /></a
			>
			{#if hasBar}{@render toolbar()}{:else}<span class="sub-gap"></span>{/if}
			<button
				type="button"
				class="round-btn"
				data-settings-search
				aria-label={t('settings147.searchAll')}
				title={t('settings147.searchAll')}
				onclick={() => void searchAll()}><Icon name="search" size={19} /></button
			>
		</div>
		<h1 class="large-title sub-title" {id}>{section ?? title}</h1>
		{#if children}<div class="win-intro alone sub-intro">{@render children()}</div>
		{:else if fallbackIntro}<p class="win-intro alone sub-intro">{fallbackIntro}</p>{/if}
	</div>
{:else if large}
	<h1 class="large-title" {id} bind:this={big}>{section ?? title}</h1>
	{#if actions}<div class="nord-tools">{@render toolbar()}</div>{/if}
	{#if children}<div class="win-intro alone">{@render children()}</div>{/if}
{:else if mobileHeading}
	<!-- §121: the phone's one bar shows the page and the NAS; the page keeps its name for screen readers. -->
	<h1 class="sr-only" {id}>{section ?? title}</h1>
	{#if actions}<div class="nord-tools">{@render toolbar()}</div>{/if}
	{#if children}<div class="win-intro alone">{@render children()}</div>{/if}
{:else if pathHead && inWindow}
	<!-- The window's title bar shows the path; the page keeps its name for screen readers. -->
	<h1 class="sr-only set-mark" {id}>{section ?? title}</h1>
	{#if hasBar}<div class="set-head">{@render toolbar()}</div>{/if}
	{#if children}<div class="win-intro alone">{@render children()}</div>{/if}
{:else if pathHead && phone}
	<!-- The phone bar shows the current page and provides the way up. -->
	<h1 class="sr-only set-mark" {id}>{section ?? title}</h1>
	{#if hasBar}<div class="set-head">{@render toolbar()}</div>{/if}
	{#if children}<div class="win-intro alone">{@render children()}</div>{/if}
{:else if pathHead}
	<!-- PLAN 78-1: the path title; the page's actions stand at its right (below it when narrow). -->
	<div class="set-head">
		<div class="set-path">
			<nav aria-label={t('settings.path')}>
				{#each trail.slice(0, -1) as crumb (crumb.label + (crumb.href ?? ''))}{#if crumb.href}<a
							href={crumb.href}>{crumb.label}</a
						>{:else}<span class="sep">{crumb.label}</span>{/if}<span class="sep" aria-hidden="true"
						>›</span
					>{/each}
			</nav>
			<h1 {id}>{section ?? title}</h1>
		</div>
		{#if hasBar}{@render toolbar()}{/if}
	</div>
	{#if children}<div class="win-intro alone">{@render children()}</div>{/if}
{:else if !hasBar}
	<h1 class="sr-only" {id}>{title}</h1>
	{#if children}<div class="win-intro alone">{@render children()}</div>{/if}
{:else}
	{@render toolbar()}
	{#if (actions || phone) && children}<div class="win-intro">{@render children()}</div>{/if}
{/if}

<style>
	/* PLAN 64: the tool bar of a window (see app.css for the page around it). */
	.win-toolbar {
		display: flex;
		align-items: center;
		gap: var(--space-2-5);
		min-height: 49px;
		margin: 0 calc(-1 * var(--page-pad));
		padding: 8px var(--page-pad);
		background: var(--win-toolbar-bg, var(--bg));
		border-bottom: 1px solid var(--border);
		min-width: 0;
		flex-wrap: wrap;
	}
	/* Beside the path title: no strip of its own, just the page's buttons. */
	.win-toolbar.beside {
		flex: 1 1 auto;
		min-height: 0;
		margin: 0;
		padding: 0;
		border: 0;
		background: none;
	}
	.win-toolbar.sticky {
		position: sticky;
		top: var(--header-height, 0px);
		z-index: 20;
	}
	/* 1.81: a phone held sideways keeps only its bar on top; the page's own
	   row of buttons scrolls with the page (else three bars filled the low
	   screen). */
	@media (pointer: coarse) and (max-height: 500px) {
		.win-toolbar.sticky.phone {
			position: relative;
			top: 0;
		}
	}
	/* Never cut off, never over each other (owner 10.11.2026): the name keeps
	   its words, the controls keep their width; what does not fit beside
	   the name takes the next row. */
	.win-actions {
		flex: 1 1 auto;
		min-width: min-content;
		max-width: 100%;
		display: flex;
		/* In a narrow window the controls take a second row; none is cut off. */
		flex-wrap: wrap;
		align-items: center;
		justify-content: flex-end;
		gap: var(--space-2);
	}
	/* Compact controls: 32 px high (on the phone they keep their touch size). */
	.win-toolbar:not(.phone) .win-actions :global(:is(.btn, .field, .segmented, select)) {
		min-height: 32px;
		height: 32px;
		font-size: var(--text-base);
		flex-shrink: 0;
	}
	.win-toolbar:not(.phone) .win-actions :global(.btn) {
		padding: 0 var(--space-3);
	}
	.win-toolbar:not(.phone) .win-actions :global(.btn.icon-only),
	.win-toolbar:not(.phone) .win-actions :global(.btn.icon-btn) {
		width: 32px;
		padding: 0;
	}
	/* Nothing in the bar is squeezed (a page lets its search give way itself);
	   the main action stays at the right, the "⋯" menu just before it. */
	.win-actions > :global(*) {
		flex-shrink: 0;
	}
	.win-actions :global(.btn-primary),
	.win-actions > :global(:has(.btn-primary)) {
		order: 10;
	}
	.win-toolbar.phone .win-actions :global(.btn) {
		flex-shrink: 0;
	}
	.win-actions :global([data-win-overflow]) {
		display: none !important;
	}
	.win-more {
		order: 9;
		flex: none;
		display: inline-flex;
	}
	.win-intro {
		margin-top: calc(-1 * var(--gap) + var(--space-1));
		font-size: var(--text-base);
		color: var(--muted);
	}
	.win-intro.alone {
		margin-top: 0;
	}
	/* Straight in the page's <main> (a block, no gap to pull back): it sits
	   below the bar, not half under it (PLAN 65: Speicher, Freigaben). */
	:global(main) > .win-intro:not(.alone) {
		margin-top: var(--space-2);
		margin-bottom: var(--gap, var(--space-4));
	}
	/* PLAN 67: in a window and on the phone the page is a column with gaps. */
	:global(:is(main.in-window, main.phone-page)) > .win-intro {
		margin: 0;
	}
	.win-intro :global(p) {
		margin: 0;
		max-width: 60rem;
	}
	/* 1.47: the large title of a settings page on the phone. */
	.large-title {
		margin: var(--space-2) 0 0;
		font-size: 2rem;
		line-height: 1.15;
		font-weight: 700;
		letter-spacing: -0.02em;
		overflow-wrap: break-word;
		hyphens: manual;
	}
	/* 1.51: the head of a settings page on the desktop (settings-phone-sub.png). */
	.sub-head {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
	}
	.sub-bar {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-width: 0;
	}
	.sub-bar > .win-toolbar {
		justify-content: flex-end;
	}
	.sub-gap {
		flex: 1 1 auto;
	}
	.round-btn {
		flex: none;
		display: inline-grid;
		place-items: center;
		width: 2.5rem;
		height: 2.5rem;
		border-radius: 50%;
		border: 1px solid var(--ios-sep, var(--border));
		background: var(--ios-fill, var(--surface-2));
		color: var(--text);
		cursor: pointer;
		text-decoration: none;
	}
	.round-btn:hover {
		background: var(--ios-fill-hover, var(--surface-3, var(--surface-2)));
	}
	.round-btn:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	/* Whole words only (owner 10.11.2026): a long name ("Anwendungswieder-
	   herstellung") gets smaller with a narrow window instead of breaking;
	   the settings layout is the container (settings-content). */
	.sub-title {
		margin: var(--space-1) 0 0;
		font-size: clamp(1.25rem, 5.6cqi, 2rem);
		overflow-wrap: normal;
		word-break: normal;
	}
	.sub-intro {
		max-width: 60rem;
		font-size: var(--text-md, var(--text-base));
		line-height: 1.45;
	}
	/* The phone: the page's name and the main action; a second row for the rest. */
	.win-toolbar.phone {
		flex-wrap: wrap;
		min-height: 48px;
	}
</style>
