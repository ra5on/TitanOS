<script lang="ts">
	// The start page of the settings, 1.47 (§127, owner 28.11.2026, drafts
	// Entwuerfe/127-ios/bilder/settings-desktop.png, settings-phone.png,
	// settings-phone-alle.png): beside it the NAS (NasPanel – its facts,
	// locking, power and the live values; the window shows no side bar here),
	// on top the areas as pills and the search, below every page as a row
	// under the heading of its area, with its state and – where the page
	// itself does it without asking – one button. On the phone: the card of
	// the NAS, its buttons, what is to do, every area one after the other
	// and the shortcuts (this replaces the phone's "one row per area" of
	// 15 Nov 2026: the draft of 28 Nov is the newer decision).
	//
	// "?area=<area>" (the menu bar, old links, the side bar of the pages)
	// chooses its pill; on the phone it scrolls to the area's heading. Old
	// links to a page of an area (`legacySettingsGroups`) open that page.
	import { goto } from '$app/navigation';
	import { untrack } from 'svelte';
	import { navigating, page } from '$app/state';
	import { phoneView } from '#lib/desktop/mode.svelte.ts';
	import { inWindow } from '#lib/desktop/frame.ts';
	import { sources, watchSources } from '#lib/desktop/sources.svelte.ts';
	import { showsNew } from '#lib/settings-seen.svelte.ts';
	import {
		legacySettingsGroups,
		settingsAreaTarget,
		settingsEntries,
		settingsGroupHref,
		settingsGroupLabel,
		settingsGroupOf,
		type SettingsEntry,
		type SettingsGroup,
	} from '#lib/settings-search.ts';
	import {
		asksForContainerLogs,
		findSettings,
		loadSettingsIndex,
		settingsIndexNow,
		type SettingsHit,
		type SettingsIndexEntry,
	} from '#lib/settings-find.ts';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import SettingsSearch from '#lib/components/SettingsSearch.svelte';
	import { apiErrorText, i18n, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { formatDateTime, osVersion } from '#lib/format.ts';
	import { live } from '#lib/live-usage.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { system } from '#lib/system.svelte.ts';
	import {
		checkUpdates,
		settingsSearch,
		settingsStates,
		updateLine,
	} from '#lib/settings-states.svelte.ts';
	import { registerMenuCommands } from '#lib/menu-commands.svelte.ts';
	import { openInProgram, opensElsewhere } from '#lib/open-program.ts';
	import NasPanel from './NasPanel.svelte';
	import SettingsShortcuts from './SettingsShortcuts.svelte';

	const prefix = 'settings-home';
	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));
	const phone = $derived(phoneView());
	const searching = $derived(settingsSearch.query.trim() !== '');
	let index = $state<SettingsIndexEntry[] | null>(settingsIndexNow());
	// The phone's list is its search page: its index comes with it, so the
	// first letters already find rows. Elsewhere it comes with the first letter.
	$effect(() => {
		if ((searching || phone) && !index) void loadSettingsIndex().then((loaded) => (index = loaded));
	});
	const logSearch = $derived(
		admin && session.services.docker !== false && asksForContainerLogs(settingsSearch.query),
	);
	$effect(() => {
		if (logSearch) return watchSources();
	});
	const flat = $derived(
		searching
			? findSettings(settingsSearch.query, admin, t, index, 80, logSearch ? sources.containers : [])
			: [],
	);
	const active = $derived(
		searching && flat.length ? Math.min(settingsSearch.active, flat.length - 1) : -1,
	);

	// 1.42 (§127): the list also leads to what lives outside the settings –
	// Mein Konto under "Persönlich", Speicher and Freigaben under "Daten" –
	// so nobody has to know where a setting is kept.
	const links: Record<string, SettingsEntry[]> = $derived({
		appearance: [
			{
				id: 'account',
				group: 'appearance',
				icon: 'person',
				href: '/account',
				label: t('settingshome.link.account'),
			},
		],
		data: admin
			? [
					{
						id: 'storage',
						group: 'data',
						icon: 'disk',
						href: '/storage',
						label: t('settingshome.link.storage'),
					},
					{
						id: 'shares',
						group: 'data',
						icon: 'folder',
						href: '/shares',
						label: t('settingshome.link.shares'),
					},
				]
			: [],
	});
	const groups = $derived(
		settingsEntries('', admin, t).map((group) => ({
			...group,
			entries: [...(links[group.group] ?? []), ...group.entries],
		})),
	);

	// The pills: "Alle" and one per area the account may open.
	type Pill = 'all' | SettingsGroup;
	const wanted = $derived(page.url.searchParams.get('area') ?? '');
	const legacy = $derived(legacySettingsGroups[wanted]);
	const legacyPage = $derived(!!legacy && typeof legacy !== 'string');
	const pill = $derived.by((): Pill => {
		if (phone || !wanted) return 'all';
		const group = settingsGroupOf(`/settings?area=${wanted}`);
		return group && groups.some((g) => g.group === group) ? group : 'all';
	});
	const pills = $derived<{ id: Pill; label: string }[]>([
		{ id: 'all', label: t('settings147.pill.all') },
		...groups.map((group) => ({
			id: group.group as Pill,
			label: t(`settings147.pill.${group.group}` as MessageKey),
		})),
	]);
	const shown = $derived(pill === 'all' ? groups : groups.filter((g) => g.group === pill));
	function choose(id: Pill) {
		settingsSearch.query = '';
		goto(id === 'all' ? '/settings' : settingsGroupHref(id), {
			replaceState: true,
			reset: false,
		}).catch(() => {});
	}
	/** Arrow keys, Home and End between the pills (one Tab stop, like Tabs.svelte). */
	function pillKeys(e: KeyboardEvent) {
		const keys = ['ArrowLeft', 'ArrowRight', 'Home', 'End'];
		if (!keys.includes(e.key)) return;
		const at = pills.findIndex((p) => p.id === pill);
		const next =
			e.key === 'Home'
				? 0
				: e.key === 'End'
					? pills.length - 1
					: (at + (e.key === 'ArrowRight' ? 1 : -1) + pills.length) % pills.length;
		e.preventDefault();
		choose(pills[next].id);
		requestAnimationFrame(() =>
			document.querySelector<HTMLElement>(`[data-pill="${pills[next].id}"]`)?.focus(),
		);
	}

	// Old links to a page of an area open that page; on the phone "?area="
	// scrolls to the area's heading. Once the navigation that brought it has
	// ended (a goto during it would abort it); also when the page appears
	// only after it (session, texts).
	let handled = '';
	$effect(() => {
		const href = page.url.href;
		if (!wanted || navigating.to || handled === href) return;
		handled = href;
		const search = page.url.search;
		untrack(() => toArea(search));
	});
	function toArea(search: string) {
		if (legacyPage) {
			goto(settingsAreaTarget(search, admin) ?? '/settings', { replaceState: true }).catch(
				() => {},
			);
			return;
		}
		if (!phone) return; // the pill shows the area
		const group = settingsGroupOf(`/settings${search}`);
		if (!group) return;
		// The list comes with the session and the texts; look for it a while,
		// not after the page is gone (1.03, D102-48).
		const until = Date.now() + 5000;
		const find = () => {
			findTimer = undefined;
			const heading = document.getElementById(`${prefix}-group-${group}`);
			if (heading) requestAnimationFrame(() => heading.scrollIntoView({ block: 'start' }));
			else if (Date.now() < until) findTimer = setTimeout(find, 100);
		};
		clearTimeout(findTimer);
		find();
	}
	let findTimer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => () => clearTimeout(findTimer));

	function clear() {
		settingsSearch.query = '';
		settingsSearch.active = 0;
	}

	// In a window, a row or hit that leads out of the settings (Mein Konto,
	// Speicher, Freigaben, the logs of a container) opens in its own program,
	// as the side bar's search does; pages of the settings stay in this window.
	function leaves(e: MouseEvent) {
		if (e.defaultPrevented || e.button !== 0) return;
		if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
		const link = (e.target as Element | null)?.closest?.('a[href]');
		if (!(link instanceof HTMLAnchorElement) || link.target) return;
		const url = new URL(link.href, location.href);
		if (url.origin !== location.origin) return;
		const href = url.pathname + url.search + url.hash;
		if (!opensElsewhere(href)) return;
		e.preventDefault();
		clear();
		openInProgram(href);
	}

	// PLAN 67-1: Ablage › Einstellungen suchen puts the cursor in the search
	// (the window asks the page since 1.47; the phone's ⋯ menu, too).
	registerMenuCommands({
		'settings.search': () =>
			document.querySelector<HTMLInputElement>('.home-search input[type="search"]')?.focus(),
	});

	// What a row says beyond its explanation (1.47): only answers the NAS
	// already gave (the states read once by the layout, the system's facts,
	// the live values of the NAS column) – no request of its own.
	const states = $derived(settingsStates());
	const update = $derived(updateLine());
	const info = $derived(system.info);
	const address = $derived(info?.network?.ipv4?.split('/')[0] ?? '');
	const temp = $derived(live.value?.temperature ?? null);
	let checking = $state(false);
	let checkError = $state('');
	async function check() {
		checking = true;
		checkError = '';
		try {
			await checkUpdates();
		} catch (err) {
			checkError = apiErrorText(err);
		}
		checking = false;
	}
	function descOf(entry: SettingsEntry): string {
		const own = descText(entry);
		// On the phone the value leads the explanation (settings-phone-alle.png).
		const value = phone ? valueOf(entry) : '';
		return value ? `${value} · ${own}` : own;
	}
	function descText(entry: SettingsEntry): string {
		if (entry.id === 'updates' && checkError) return checkError;
		if (entry.id === 'updates' && update && !update.available) {
			if (update.checkError) return t('settings147.update.checkFailed');
			const current = t('settings147.update.current', { version: osVersion(update.version) });
			return update.lastCheck
				? `${current} · ${t('settings147.update.checked', { time: formatDateTime(new Date(update.lastCheck)) })}`
				: current;
		}
		return t(`settingshome.desc.${entry.id}` as MessageKey);
	}
	function valueOf(entry: SettingsEntry): string {
		if (entry.id === 'timezone') return t(`lang.${i18n.locale}` as MessageKey);
		if (entry.id === 'about' && info) return `TitanOS ${osVersion(info.version)}`;
		if (entry.id === 'network') return address;
		if (entry.id === 'temperatures' && temp !== null) return `${Math.round(temp)} °C`;
		return '';
	}
</script>

{#snippet row(entry: SettingsEntry)}
	{@const state = states[entry.id]}
	{@const value = valueOf(entry)}
	{@const canCheck = entry.id === 'updates' && admin && !phone && !update?.available}
	<SettingRow
		href={entry.href}
		icon={entry.icon}
		title={entry.label}
		desc={descOf(entry)}
		action={canCheck ? checkButton : undefined}
	>
		{#snippet badge()}{#if showsNew(entry)}<span class="chip info">{t('settings.new')}</span
				>{/if}{/snippet}
		{#snippet control()}
			{#if state}<span class="chip {state.tone}">{t(state.text)}</span>{/if}
			{#if value && !phone}<span class="row-value">{value}</span>{/if}
		{/snippet}
	</SettingRow>
{/snippet}

{#snippet checkButton()}
	<button type="button" class="btn row-btn" disabled={checking} onclick={() => void check()}
		>{checking ? t('settings147.update.checking') : t('settings147.update.check')}</button
	>
{/snippet}

{#snippet found(hit: SettingsHit, id: string, highlight: boolean)}
	<div class="hit" class:highlight {id}>
		<SettingRow
			href={hit.href}
			icon={hit.icon}
			title={hit.label}
			desc={hit.kind === 'page' && hit.group
				? t(`settingshome.desc.${hit.page}` as MessageKey)
				: hit.where}
		/>
	</div>
{/snippet}

{#if legacyPage}
	<!-- An old link to a page: the page follows at once. -->
	<PageHead title={t(phone ? 'nav.settings' : 'desktop.app.settings')} />
{:else}
	<PageHead title={t(phone ? 'nav.settings' : 'desktop.app.settings')} />

	<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
	<div class="sh" class:phone onclick={leaves}>
		{#if !phone}
			<aside class="sh-nas" aria-label={t('settings147.nas')}>
				<!-- In a window the title bar names the program and the page keeps
				     its <h1> for screen readers: the large title is the visible one.
				     In a tab of its own PageHead shows the title already. -->
				{#if inWindow}<p class="large" aria-hidden="true">{t('desktop.app.settings')}</p>{/if}
				<NasPanel {admin} prefix="{prefix}-nas" />
			</aside>
		{/if}

		<div class="sh-list">
			<div class="sh-top">
				{#if !phone}
					<!-- svelte-ignore a11y_interactive_supports_focus -->
					<div
						class="pills"
						role="tablist"
						aria-label={t('settings147.areas')}
						onkeydown={pillKeys}
					>
						{#each pills as p (p.id)}
							<button
								type="button"
								class="pill"
								role="tab"
								data-pill={p.id}
								aria-selected={pill === p.id && !searching}
								aria-controls="{prefix}-results"
								tabindex={pill === p.id ? 0 : -1}
								onclick={() => choose(p.id)}>{p.label}</button
							>
						{/each}
					</div>
				{/if}
				<div class="home-search">
					<SettingsSearch
						results={flat}
						idPrefix={prefix}
						placeholder={t(phone ? 'settingshome.searchHint' : 'settings147.search')}
					/>
				</div>
			</div>
			{#if searching}<div class="search-result">
					<span role="status"
						>{flat.length ? t('ui.results', { count: flat.length }) : t('ui.noSettings')}</span
					><button class="btn" type="button" onclick={clear}>{t('ui.clear')}</button>
				</div>{/if}

			{#if phone && !searching}
				<NasPanel {admin} phone prefix="{prefix}-nas" />
			{/if}

			<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
			<div
				class="groups"
				id="{prefix}-results"
				role={phone ? undefined : 'tabpanel'}
				onclick={clear}
			>
				{#if searching}
					<SettingGroup>
						{#each flat as hit, i (hit.href + '\n' + hit.label + '\n' + hit.where)}
							{@render found(hit, `${prefix}-${i}`, i === active)}
						{/each}
					</SettingGroup>
				{:else}
					{#each shown as group (group.group)}
						<SettingGroup
							title={t(settingsGroupLabel(group.group))}
							id="{prefix}-group-{group.group}"
						>
							{#each group.entries as entry (entry.href)}{@render row(entry)}{/each}
						</SettingGroup>
					{/each}
					{#if phone}<SettingsShortcuts {admin} />{/if}
				{/if}
			</div>
		</div>
	</div>
{/if}

<style>
	/* The NAS at the left, the list at the right; in a narrower window the
	   NAS stands above the list (the settings layout is the container). */
	.sh {
		display: grid;
		grid-template-columns: minmax(16rem, 22rem) minmax(0, 1fr);
		gap: var(--space-5, 1.5rem);
		align-items: start;
		min-width: 0;
	}
	.sh.phone {
		display: block;
	}
	@container settings-content (max-width: 60rem) {
		.sh:not(.phone) {
			grid-template-columns: minmax(0, 1fr);
		}
	}
	.sh-nas {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
	}
	.sh-list {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
	}
	/* The big title of the draft; the page's <h1> stays for screen readers
	   (PageHead), the window's title bar names the program. */
	.large {
		margin: 0;
		font-size: 2rem;
		line-height: 1.15;
		font-weight: 700;
		letter-spacing: -0.02em;
		overflow-wrap: break-word;
	}
	.sh-top {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		min-width: 0;
	}
	.pills {
		display: flex;
		flex-wrap: wrap;
		gap: 4px;
		padding: 4px;
		border-radius: 999px;
		background: var(--seg-bg, color-mix(in srgb, var(--text) 8%, transparent));
		min-width: 0;
		max-width: 100%;
	}
	/* Wrapped pills keep round ends without a pill-shaped box around rows. */
	.pills:has(.pill:nth-child(5)) {
		border-radius: 20px;
	}
	.pill {
		appearance: none;
		border: 0;
		background: none;
		/* The text colour itself: muted text on the glass of the light theme
		   stayed under 4.5:1; the chosen pill stands out by its fill. */
		color: var(--text);
		font: inherit;
		font-weight: 500;
		padding: 6px 14px;
		border-radius: 999px;
		cursor: pointer;
		/* Whole words: a label never breaks inside a word. */
		white-space: nowrap;
		min-height: 32px;
	}
	.pill:hover {
		background: color-mix(in srgb, var(--text) 8%, transparent);
	}
	.pill[aria-selected='true'] {
		background: var(--seg-on, color-mix(in srgb, var(--text) 16%, transparent));
		color: var(--text);
		font-weight: 650;
	}
	.pill:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 1px;
	}
	.home-search {
		flex: 1 1 14rem;
		max-width: 24rem;
		margin-left: auto;
		min-width: 0;
	}
	.phone .home-search {
		max-width: none;
		margin-left: 0;
	}
	.search-result {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
	.groups {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.phone .sh-list > :global(.nas) {
		margin-bottom: 0;
	}
	/* "?area=" scrolls to a heading: below the phone's bar, not under it. */
	.groups :global(.sgroup) {
		scroll-margin-top: calc(var(--header-height, 0px) + var(--space-3));
	}
	.row-value {
		color: var(--muted);
		text-align: right;
		overflow-wrap: break-word;
	}
	.row-btn {
		border-radius: 999px;
		white-space: nowrap;
	}
	.hit {
		border-radius: var(--srow-radius);
	}
	/* The hit the arrow keys of the search stand on. */
	.hit.highlight {
		box-shadow: inset 0 0 0 2px var(--accent);
	}
</style>
