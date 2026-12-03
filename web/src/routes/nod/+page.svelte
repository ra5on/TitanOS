<script lang="ts">
	// 1.80 (owner 03.12.2026: "Gut wäre, wenn Nod wie der Agent eine eigene
	// /-Adresse hat … jetzt sehe ich die ganzen Fensterrahmen"): the account's
	// own Nod as a page of its own, filling the screen, without desktop, dock
	// or window frame; also on the home screen (nod.webmanifest, titand sends
	// its links in the HTML, api/ui.go). Directly under its name where the
	// browser reaches that (the enter page with ?frame=1, like a direct
	// window), else in the remote view. Only the account's own Nod: the list
	// is /apps/mine of this login, and every way into Nod checks its owner
	// on the NAS (no administrator sees another account's Nod).
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api } from '#lib/api.ts';
	import { t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { pageTitle } from '#lib/page-title.svelte.ts';
	import AppWaiting from '#lib/desktop/AppWaiting.svelte';
	import DesktopIcon from '#lib/desktop/DesktopIcon.svelte';
	import DirectView from '#lib/desktop/DirectView.svelte';
	import { comingUp, directChosen, isNodApp, stuck } from '#lib/desktop/direct.ts';
	import { mode } from '#lib/desktop/mode.svelte.ts';
	import { nodPageURL } from '#lib/desktop/programs.svelte.ts';
	import { hurrySources, sources, watchSources } from '#lib/desktop/sources.svelte.ts';

	onMount(() => {
		pageTitle.value = 'Nod';
		const stop = watchSources();
		return () => {
			stop();
			if (pageTitle.value === 'Nod') pageTitle.value = '';
		};
	});

	const entry = $derived(sources.mine?.find((m) => m.stream === 'nod' && isNodApp(m.app)));
	const app = $derived(entry?.app ?? '');
	const busy = $derived(comingUp(entry));
	$effect(() => {
		if (busy) return hurrySources();
	});

	// Not listed: why, in words (GET /nod/mine knows a locked or failed Nod).
	let why = $state<'none' | 'locked' | 'failed' | 'stopped' | ''>('');
	$effect(() => {
		// 1.80: a Nod that does not run is listed with its state.
		const halted = stuck(entry);
		if (halted) {
			why = halted;
			return;
		}
		if (!sources.loaded || sources.mine === null || entry) {
			why = '';
			return;
		}
		let active = true;
		api
			.get<{ nod?: { state?: string } }>('/nod/mine')
			.then((r) => {
				if (!active) return;
				const state = r?.nod?.state;
				why = !state ? 'none' : state === 'locked' || state === 'failed' ? state : 'stopped';
			})
			.catch(() => active && (why = 'none'));
		return () => {
			active = false;
		};
	});

	const remoteOnly = $derived(page.url.searchParams.get('view') === 'remote');
	let directFailed = $state(false);
	const direct = $derived(!!app && !remoteOnly && !directFailed && directChosen(app));

	// While Nod comes up no view is shown; once it runs a fresh one mounts
	// and tries the direct way first again.
	$effect(() => {
		if (busy) directFailed = false;
	});

	function openTab() {
		window.open(nodPageURL(true), '_blank', 'noopener');
	}
</script>

<div class="nod-page" data-nod-page>
	{#snippet splash()}<DesktopIcon
			glyph=""
			gradient="blue"
			image="/icons/nod.svg"
			size={72}
			name="Nod"
		/>{/snippet}
	{#if !sources.loaded}
		<AppWaiting title={t('common.loading')} {splash} />
	{:else if busy}
		<AppWaiting
			title={t(`desktop.direct.busy.${busy}` as MessageKey, { app: 'Nod' })}
			text={t('desktop.direct.busyText', { app: 'Nod' })}
			{splash}
		/>
	{:else if !entry || why}
		{#if why}
			<AppWaiting
				title={t(`nodpage.${why}.title` as MessageKey)}
				text={t(`nodpage.${why}.text` as MessageKey)}
				busy={why === 'stopped'}
				link={{ href: '/', label: t('nodpage.home') }}
				{splash}
			/>
		{:else}
			<AppWaiting title={t('common.loading')} {splash} />
		{/if}
	{:else}
		{#if direct}
			<DirectView {app} title="Nod" onfallback={() => (directFailed = true)} {splash} />
		{:else}
			{#await import('#lib/desktop/RemoteView.svelte') then { default: RemoteView }}
				<RemoteView
					{app}
					title="Nod"
					phone={!mode.wide}
					onback={() => location.assign('/')}
					onopentab={openTab}
					{splash}
				/>
			{:catch}
				<p class="failed">{t('desktop.window.loadFailed')}</p>
			{/await}
		{/if}
	{/if}
</div>

<style>
	/* The whole screen: no frame, no padding of the page alone. */
	.nod-page {
		position: fixed;
		inset: 0;
		z-index: 40;
		display: flex;
		flex-direction: column;
		background: var(--bg);
	}
	.failed {
		margin: 0;
		padding: var(--space-5);
		color: var(--text);
	}
</style>
