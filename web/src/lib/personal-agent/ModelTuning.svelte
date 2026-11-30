<script lang="ts">
	// 1.54 (PLAN §143, owner 29.11.2026: "Wie wäre es, wenn man das
	// grundlegend in den Einstellungen einstellen kann? Mit dem
	// Kontextfenster und Thinking Level."): thinking level and window of
	// each local model, for every account and both Agents. Owners and
	// administrators only (the page and the server check). The window has a
	// suggestion after the free graphics memory – an estimate – and a
	// warning above it.
	import { onMount } from 'svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { getTuning, saveTuning, type Tuning, type TuningModel } from './api.ts';
	import { msg } from './labels.ts';
	let tuning = $state<Tuning | null>(null),
		error = $state(''),
		busy = $state(''),
		saved = $state(''),
		// What the page shows per model until it is saved.
		draft = $state<Record<string, { think: string; context: number }>>({});
	onMount(() => {
		void getTuning()
			.then(take)
			.catch((e) => (error = apiErrorText(e)));
	});
	function take(v: Tuning) {
		// An older titand (or a test without this route) answers otherwise.
		v = { ...v, models: Array.isArray(v?.models) ? v.models : [] };
		tuning = v;
		const next: Record<string, { think: string; context: number }> = {};
		for (const m of v.models) next[m.name] = { think: m.think, context: m.context };
		draft = next;
	}
	function level(l: string): string {
		return msg('think.' + l);
	}
	function gb(bytes: number): string {
		return (
			new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 }).format(bytes / 2 ** 30) + ' GB'
		);
	}
	function tokens(n: number): string {
		return new Intl.NumberFormat().format(n);
	}
	function need(m: TuningModel, ctx: number): number {
		return (m.size ?? 0) + ctx * (m.kvPerToken ?? 0);
	}
	function windowOf(m: TuningModel): number {
		return draft[m.name]?.context || m.defaultContext;
	}
	async function save(m: TuningModel) {
		busy = m.name;
		error = '';
		saved = '';
		try {
			const d = draft[m.name] ?? { think: '', context: 0 };
			take(await saveTuning(m.name, d.think, d.context));
			saved = m.name;
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = '';
		}
	}
</script>

<SettingGroup id="model-tuning" title={msg('tuning.title')} desc={msg('tuning.note')}>
	{#if tuning?.gpu}<p class="pa-muted pa-tuning-gpu">
			<Icon name="gpu" size={15} />{t('pa.tuning.gpu' as MessageKey, {
				name: tuning.gpu.name,
				free: gb(tuning.gpu.free),
				total: gb(tuning.gpu.total),
			})}
		</p>{:else if tuning}<p class="pa-muted">{msg('tuning.noGpu')}</p>{/if}
	{#if tuning?.offline}<p class="notice-error" role="alert">{msg('tuning.offline')}</p>{/if}
	{#if tuning && !tuning.offline && !tuning.models.length}<p class="pa-muted">
			{msg('tuning.none')}
		</p>{/if}
	{#each tuning?.models ?? [] as m (m.name)}
		<h3 class="pa-tuning-model"><Icon name="chip" size={16} />{m.name}</h3>
		<SettingRow icon="bulb" title={msg('tuning.think')} for="pa-think-{m.name}">
			{#snippet control()}{#if m.levels.length}<select
						id="pa-think-{m.name}"
						class="field"
						value={draft[m.name]?.think ?? ''}
						disabled={busy === m.name}
						onchange={(e) => {
							draft[m.name] = { ...draft[m.name], think: e.currentTarget.value };
							saved = '';
						}}
						><option value="">{msg('default')} · {level(m.default || 'off')}</option
						>{#each m.levels as l (l)}<option value={l}>{level(l)}</option>{/each}</select
					>{:else}<span class="pa-muted">{msg('tuning.noThink')}</span>{/if}{/snippet}
		</SettingRow>
		<SettingRow icon="memory" title={msg('tuning.context')} for="pa-context-{m.name}">
			{#snippet control()}<select
					id="pa-context-{m.name}"
					class="field"
					value={String(draft[m.name]?.context ?? 0)}
					disabled={busy === m.name}
					onchange={(e) => {
						draft[m.name] = { ...draft[m.name], context: Number(e.currentTarget.value) };
						saved = '';
					}}
					><option value="0">{msg('default')} · {tokens(m.defaultContext)}</option
					>{#each m.choices as c (c)}<option value={String(c)}
							>{tokens(c)}{c === m.suggest ? ' · ' + msg('tuning.suggested') : ''}</option
						>{/each}</select
				>{/snippet}
		</SettingRow>
		{#if m.kvPerToken && m.size}<p class="pa-muted pa-tuning-need">
				{t('pa.tuning.need' as MessageKey, {
					need: gb(need(m, windowOf(m))),
					max: tokens(m.maxContext),
				})}
			</p>{/if}
		{#if (draft[m.name]?.think || m.default) === 'high'}<p class="pa-tuning-warn" role="note">
				<Icon name="warning" size={15} /><span>{msg('tuning.highSlow')}</span>
			</p>{/if}
		{#if m.suggest && windowOf(m) > m.suggest}<p class="pa-tuning-warn" role="note">
				<Icon name="warning" size={15} /><span
					>{t('pa.tuning.warn' as MessageKey, { suggest: tokens(m.suggest) })}</span
				>
			</p>{/if}
		<div class="row-actions">
			<button class="btn btn-primary" disabled={busy === m.name} onclick={() => save(m)}
				>{msg('save')}</button
			>{#if saved === m.name}<span class="chip ok" role="status"
					><Icon name="check" size={14} />{msg('saved')}</span
				>{/if}
		</div>
	{/each}
	{#if error}<p role="alert" class="notice-error">{error}</p>{/if}
</SettingGroup>

<style>
	.pa-tuning-model {
		display: flex;
		gap: 8px;
		align-items: center;
		margin: 14px 0 2px;
		overflow-wrap: anywhere;
	}
	.pa-tuning-gpu,
	.pa-tuning-warn {
		display: flex;
		gap: 8px;
		align-items: flex-start;
	}
	.pa-tuning-need,
	.pa-tuning-warn,
	.pa-tuning-gpu {
		margin: 4px 0;
		padding-inline: 16px;
	}
</style>
