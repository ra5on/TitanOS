<script lang="ts">
	// "Rechte von Nod" of an account, beside its Nod switch (1.98; rows since
	// 2.02; 2.03 owner 11.12.2026: "einmal reicht"): the one set of rights of
	// the account, per area and kind of action Nie, Nachfragen or Automatisch
	// ({rights: {"area:action": level}}), set here by owners and
	// administrators, for their own account too; Einstellungen › Nod only
	// shows it. Docker, VMs, system and Home Assistant only for owners and
	// administrators. /users?account=<name>&nod=rights opens it.
	import { page } from '$app/state';
	import { api } from '../api.ts';
	import Expander from '../components/explorer/Expander.svelte';
	import { apiErrorText, t } from '../i18n/index.svelte.ts';
	import NodRightsList from './NodRightsList.svelte';
	import { actionLevel, nodAreas, type Choice, type NodArea } from './nod.ts';

	let { name }: { name: string } = $props();
	// Opened by the link of Einstellungen › Nod: in view once loaded.
	let wanted = page.url.searchParams.get('nod') === 'rights',
		box = $state<HTMLElement>();
	$effect(() => {
		if (wanted && areas && box) {
			wanted = false;
			box.scrollIntoView({ block: 'start' });
		}
	});
	let areas = $state<NodArea[] | null>(null),
		error = $state(''),
		busy = $state(false),
		open = $state(page.url.searchParams.get('nod') === 'rights');
	const path = $derived('/users/' + encodeURIComponent(name) + '/nod/rights');
	$effect(() => {
		const p = path;
		areas = null;
		error = '';
		api
			.get<{ areas?: NodArea[] }>(p)
			.then((v) => p === path && (areas = nodAreas(v)))
			.catch(() => {});
	});

	async function save(rights: Record<string, Choice>) {
		busy = true;
		error = '';
		try {
			areas = nodAreas(await api.put<{ areas?: NodArea[] }>(path, { rights }));
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	const summary = $derived(
		t('nod198.rights.summary', {
			count: String(
				(areas ?? []).filter((a) => (a.actions ?? []).some((act) => actionLevel(act) !== 'never'))
					.length,
			),
		}),
	);
</script>

{#if areas}
	<div class="nod-rights-at" bind:this={box}></div>
	<Expander icon="shield" title={t('nod198.rights.title')} {summary} bind:open>
		<div class="nod-rights" data-nod-rights>
			<p class="muted small">{t('nod203.edit.hint')}</p>
			<NodRightsList {areas} mode="edit" {busy} onchange={(v) => void save(v)} />
			{#if error}<p class="notice-error small" role="alert">{error}</p>{/if}
		</div>
	</Expander>
{/if}

<style>
	/* Where the link of Einstellungen › Nod scrolls to: the row's title,
	   below the page's sticky head. */
	.nod-rights-at {
		scroll-margin-top: 96px;
	}
	.nod-rights {
		display: grid;
		gap: var(--space-3);
		padding: var(--space-2) 0;
	}
	.nod-rights p {
		margin: 0;
	}
</style>
