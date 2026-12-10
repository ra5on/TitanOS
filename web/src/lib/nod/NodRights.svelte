<script lang="ts">
	// 1.98 (owner 10.12.2026): "Rechte von Nod" of an account, beside its Nod
	// switch. The administrator sets per area the ceiling (Nie, Lesen, Lesen
	// und Schreiben) and may switch single kinds of action off; below that
	// the person chooses Erlauben, Nachfragen or Nie in Einstellungen › Nod.
	// Docker, VMs, system and Home Assistant only for owners and
	// administrators. The scopes of the Nod's token follow.
	import { api } from '../api.ts';
	import Expander from '../components/explorer/Expander.svelte';
	import Segments from '../components/Segments.svelte';
	import { apiErrorText, t } from '../i18n/index.svelte.ts';
	import { nodActionLabel, nodAreaLabel, nodAreas, type Level, type NodArea } from './nod.ts';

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

	async function save(change: (body: Record<string, string>) => void) {
		if (!areas) return;
		const body: Record<string, string> = {};
		for (const a of areas) {
			body[a.id] = a.ceiling ?? 'never';
			for (const off of a.off ?? []) body[a.id + ':' + off] = 'never';
		}
		change(body);
		busy = true;
		error = '';
		try {
			areas = nodAreas(await api.put<{ areas?: NodArea[] }>(path, { areas: body }));
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	const levels = (a: NodArea) => [
		{ value: 'never' as Level, label: t('kyceapp.ceiling.never') },
		{ value: 'read' as Level, label: t('kyceapp.ceiling.read') },
		...(a.write ? [{ value: 'write' as Level, label: t('kyceapp.ceiling.write') }] : []),
	];
	const summary = $derived(
		t('nod198.rights.summary', {
			count: String((areas ?? []).filter((a) => a.ceiling && a.ceiling !== 'never').length),
		}),
	);
	const choiceLabel = (c?: string) => t(('nod198.choice.' + (c ?? 'ask')) as 'nod198.choice.ask');
</script>

{#if areas}
	<Expander icon="shield" title={t('nod198.rights.title')} {summary} bind:open>
		<div class="nod-rights" data-nod-rights>
			<p class="muted small">{t('nod198.rights.hint')}</p>
			{#each areas as a (a.id)}
				<div class="area">
					<p class="area-name">{nodAreaLabel(a.id)}</p>
					<Segments
						compact
						label={nodAreaLabel(a.id)}
						options={levels(a)}
						value={a.ceiling ?? 'never'}
						disabled={busy}
						onchange={(l) => void save((b) => (b[a.id] = l))}
					/>
					{#if a.ceiling !== 'never'}
						<div class="acts">
							{#each a.actions ?? [] as act (act.id)}
								{@const off = (a.off ?? []).includes(act.id)}
								<label class="act">
									<input
										type="checkbox"
										checked={!off}
										disabled={busy}
										onchange={(e) =>
											void save((b) => {
												if (e.currentTarget.checked) delete b[a.id + ':' + act.id];
												else b[a.id + ':' + act.id] = 'never';
											})}
									/>
									<span
										>{nodActionLabel(act.id)}
										<small class="muted">{choiceLabel(act.choice)}</small></span
									>
								</label>
							{/each}
						</div>
					{/if}
				</div>
			{/each}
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
	.area {
		display: grid;
		gap: var(--space-1-5);
	}
	.area-name {
		font-weight: 600;
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
	}
	.act {
		display: flex;
		align-items: flex-start;
		gap: var(--space-1-5);
	}
	.act span {
		display: grid;
		overflow-wrap: anywhere;
	}
</style>
