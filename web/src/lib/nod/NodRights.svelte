<script lang="ts">
	// "Rechte von Nod" of an account, beside its Nod switch (1.98; rows since
	// 2.02, owner 10.12.2026): the administrator sets per area and kind of
	// action the ceiling Nie, Nachfragen or Automatisch ({max: {"area:action":
	// level}}); below it the person chooses in Einstellungen › Nod. Docker,
	// VMs, system and Home Assistant only for owners and administrators. The
	// scopes of the Nod's token follow.
	import { api } from '../api.ts';
	import Expander from '../components/explorer/Expander.svelte';
	import { apiErrorText, t } from '../i18n/index.svelte.ts';
	import NodRightsList from './NodRightsList.svelte';
	import { actionMax, nodAreas, type Choice, type NodArea } from './nod.ts';

	let { name }: { name: string } = $props();
	let areas = $state<NodArea[] | null>(null),
		error = $state(''),
		busy = $state(false),
		open = $state(false);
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

	async function save(max: Record<string, Choice>) {
		busy = true;
		error = '';
		try {
			areas = nodAreas(await api.put<{ areas?: NodArea[] }>(path, { max }));
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	const summary = $derived(
		t('nod198.rights.summary', {
			count: String(
				(areas ?? []).filter((a) => (a.actions ?? []).some((act) => actionMax(a, act) !== 'never'))
					.length,
			),
		}),
	);
</script>

{#if areas}
	<Expander icon="shield" title={t('nod198.rights.title')} {summary} bind:open>
		<div class="nod-rights" data-nod-rights>
			<p class="muted small">{t('nod202.max.hint')}</p>
			<NodRightsList {areas} mode="max" {busy} onchange={(v) => void save(v)} />
			{#if error}<p class="notice-error small" role="alert">{error}</p>{/if}
		</div>
	</Expander>
{/if}

<style>
	.nod-rights {
		display: grid;
		gap: var(--space-3);
		padding: var(--space-2) 0;
	}
	.nod-rights p {
		margin: 0;
	}
</style>
