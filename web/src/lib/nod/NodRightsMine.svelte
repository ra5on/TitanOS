<script lang="ts">
	// 1.98 (owner 10.12.2026): what the person's own Nod may do over MCP, per
	// area and kind of action Erlauben, Nachfragen or Nie, below the ceiling
	// the administrator set (GET/PUT /nod/rights). "Nachfragen" makes Nod
	// wait for a confirmation in TitanOS (ApprovalCards).
	import { api } from '../api.ts';
	import Segments from '../components/Segments.svelte';
	import SettingGroup from '../components/settings/SettingGroup.svelte';
	import SettingRow from '../components/settings/SettingRow.svelte';
	import { apiErrorText, t, tOr } from '../i18n/index.svelte.ts';
	import { nodActionLabel, nodAreaLabel, nodAreas, type Choice, type NodArea } from './nod.ts';

	let areas = $state<NodArea[] | null>(null),
		has = $state(false),
		error = $state(''),
		busy = $state(false);

	$effect(() => {
		api.get<{ areas?: NodArea[]; nod?: boolean }>('/nod/rights').then(
			(v) => {
				areas = nodAreas(v);
				has = v?.nod === true;
			},
			(e) => {
				areas = [];
				error = apiErrorText(e);
			},
		);
	});

	async function choose(area: string, action: string, choice: Choice) {
		if (!areas) return;
		busy = true;
		error = '';
		const choices: Record<string, Choice> = {};
		for (const a of areas)
			for (const act of a.actions ?? [])
				choices[a.id + ':' + act.id] =
					a.id === area && act.id === action ? choice : (act.choice ?? 'ask');
		try {
			const v = await api.put<{ areas?: NodArea[]; nod?: boolean }>('/nod/rights', { choices });
			areas = nodAreas(v);
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	const choices = $derived<{ value: Choice; label: string }[]>([
		{ value: 'auto', label: t('nod198.choice.auto') },
		{ value: 'ask', label: t('nod198.choice.ask') },
		{ value: 'never', label: t('nod198.choice.never') },
	]);
	const ceilingLabel = (a: NodArea) =>
		tOr('kyceapp.ceiling.' + (a.ceiling ?? 'never'), t('kyceapp.ceiling.never'));
</script>

{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
{#if areas === null}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else}
	{#if !has}<p class="muted" data-nod-none>{t('nod198.mine.none')}</p>{/if}
	<SettingGroup id="nod-mine" title={t('nod198.mine.title')} desc={t('nod198.mine.hint')}>
		{#each areas as a (a.id)}
			<SettingRow icon="sparkle" title={nodAreaLabel(a.id)}>
				{#snippet description()}
					<p>{ceilingLabel(a)}</p>
					<div class="actions-wrap">
						<div class="actions-grid">
							{#each a.actions ?? [] as act (act.id)}
								<span class="act">{nodActionLabel(act.id)}</span>
								<Segments
									compact
									label={nodAreaLabel(a.id) + ': ' + nodActionLabel(act.id)}
									options={choices}
									value={act.choice ?? 'ask'}
									disabled={busy || a.ceiling === 'never' || (a.off ?? []).includes(act.id)}
									onchange={(c) => void choose(a.id, act.id, c)}
								/>
							{/each}
						</div>
					</div>
				{/snippet}
			</SettingRow>
		{/each}
	</SettingGroup>
{/if}

<style>
	.actions-grid {
		display: grid;
		grid-template-columns: minmax(6rem, max-content) auto;
		align-items: center;
		gap: var(--space-2) var(--space-3);
		margin-top: var(--space-2);
	}
	.act {
		font-size: var(--text-sm);
	}
	.actions-wrap {
		container-type: inline-size;
	}
	@container (max-width: 22rem) {
		.actions-grid {
			grid-template-columns: 1fr;
			gap: var(--space-1);
		}
		.actions-grid .act:not(:first-child) {
			margin-top: var(--space-2);
		}
	}
</style>
