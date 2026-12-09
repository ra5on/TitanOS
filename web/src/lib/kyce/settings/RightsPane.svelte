<script lang="ts">
	// What Kyce may do for the person (moved from Einstellungen › Kyce in
	// 1.94): per area and action Auto, Nachfragen or Nie, below the ceiling
	// the administrator set (GET/PUT /kyce-app/mine).
	import { api } from '../../api.ts';
	import Segments from '../../components/Segments.svelte';
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import SettingRow from '../../components/settings/SettingRow.svelte';
	import { apiErrorText, t, tOr } from '../../i18n/index.svelte.ts';
	import { areaLabel, type Choice, type Level } from '../../kyce-app/kyce-app.ts';

	type Area = { id: string; ceiling?: Level; actions?: { id: string; choice?: Choice }[] };
	let areas = $state<Area[] | null>(null),
		error = $state(''),
		busy = $state(false);

	$effect(() => {
		api.get<{ areas?: Area[] }>('/kyce-app/mine').then(
			(v) => (areas = (v?.areas ?? []).filter((a) => !!a?.id)),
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
					a.id === area && act.id === action ? choice : (act.choice ?? 'auto');
		try {
			const v = await api.put<{ areas?: Area[] }>('/kyce-app/mine', { choices });
			areas = (v?.areas ?? []).filter((a) => !!a?.id);
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = false;
		}
	}
	const choices = $derived<{ value: Choice; label: string }[]>([
		{ value: 'auto', label: t('kyceapp.choice.auto') },
		{ value: 'ask', label: t('kyceapp.choice.ask') },
		{ value: 'never', label: t('kyceapp.choice.never') },
	]);
	const actionLabel = (id: string) => tOr('kyceapp.action.' + id, id);
	const ceilingLabel = (c: Level | undefined) =>
		tOr('kyceapp.ceiling.' + (c ?? 'never'), t('kyceapp.ceiling.never'));
</script>

{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
{#if areas === null}
	<p class="muted" role="status">{t('common.loading')}</p>
{:else}
	<SettingGroup id="kyce-mine" title={t('kyceapp.mine')} desc={t('kyceapp.choice.hint')}>
		{#if !areas.length && !error}<p class="muted">{t('kyce.rights.none')}</p>{/if}
		{#each areas as a (a.id)}
			<SettingRow icon="sparkle" title={areaLabel(a.id)}>
				{#snippet description()}
					<p>{ceilingLabel(a.ceiling)}</p>
					<div class="actions-wrap">
						<div class="actions-grid">
							{#each a.actions ?? [] as act (act.id)}
								<span class="act">{actionLabel(act.id)}</span>
								<Segments
									compact
									label={areaLabel(a.id) + ': ' + actionLabel(act.id)}
									options={choices}
									value={act.choice ?? 'auto'}
									disabled={busy || a.ceiling === 'never'}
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
