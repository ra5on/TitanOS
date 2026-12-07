<script lang="ts">
	// The models Kyce uses (owner 07.12.2026: the administrator chooses
	// text, image and video model with context length and thinking level;
	// the person sets nothing). Each change is saved at once by onsave.
	import { api } from '#lib/api.ts';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { Model, Models, OllamaModel } from './kyce-app.ts';

	let {
		value,
		disabled = false,
		onsave,
	}: { value: Models; disabled?: boolean; onsave: (m: Models) => void } = $props();
	let installed = $state<OllamaModel[] | null>(null);
	$effect(() => {
		api
			.get<{ models: OllamaModel[] }>('/kyce-app/models')
			.then((v) => (installed = v.models ?? []))
			.catch(() => (installed = []));
	});
	const kinds = ['text', 'image', 'video'] as const;
	// The image model must understand pictures; the text model any.
	const fits = (kind: (typeof kinds)[number], m: OllamaModel) =>
		kind !== 'image' || (m.capabilities ?? []).includes('vision');
	const contexts = [0, 4096, 8192, 16384, 32768, 65536, 131072];
	function set(kind: (typeof kinds)[number], change: Partial<Model>) {
		onsave({ ...value, [kind]: { ...value[kind], ...change } });
	}
</script>

{#if installed && installed.length === 0}
	<p class="notice-warn">{t('kyceapp.models.none')}</p>
{/if}
{#each kinds as kind (kind)}
	{@const m = value[kind]}
	<SettingRow icon="sparkle" title={t(('kyceapp.model.' + kind) as 'kyceapp.model.text')}>
		{#snippet description()}
			{#if kind === 'video'}<p>{t('kyceapp.model.videoNote')}</p>{/if}
			{#if m.name && kind !== 'video'}
				<div class="tune">
					<label
						>{t('kyceapp.model.context')}
						<select
							class="field"
							value={m.context ?? 0}
							{disabled}
							onchange={(e) => set(kind, { context: Number(e.currentTarget.value) })}
						>
							{#each contexts as c (c)}
								<option value={c}
									>{c === 0 ? t('kyceapp.model.contextAuto') : c.toLocaleString()}</option
								>
							{/each}
						</select></label
					>
					<label
						>{t('kyceapp.model.think')}
						<select
							class="field"
							value={m.think ?? ''}
							{disabled}
							onchange={(e) => set(kind, { think: e.currentTarget.value as Model['think'] })}
						>
							<option value="">{t('kyceapp.think.default')}</option>
							<option value="off">{t('kyceapp.think.off')}</option>
							<option value="low">{t('kyceapp.think.low')}</option>
							<option value="medium">{t('kyceapp.think.medium')}</option>
							<option value="high">{t('kyceapp.think.high')}</option>
						</select></label
					>
				</div>
			{/if}
		{/snippet}
		{#snippet control()}
			<select
				class="field"
				aria-label={t(('kyceapp.model.' + kind) as 'kyceapp.model.text')}
				value={m.name}
				disabled={disabled || kind === 'video'}
				onchange={(e) => set(kind, { name: e.currentTarget.value })}
			>
				<option value="">{t('kyceapp.model.unset')}</option>
				{#if m.name && !installed?.some((i) => i.name === m.name)}
					<option value={m.name}>{m.name}</option>
				{/if}
				{#each (installed ?? []).filter((i) => fits(kind, i)) as i (i.name)}
					<option value={i.name}>{i.name}</option>
				{/each}
			</select>
		{/snippet}
	</SettingRow>
{/each}

<style>
	.tune {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
		margin-top: var(--space-2);
	}
	.tune label {
		display: grid;
		gap: var(--space-1);
		font-size: var(--text-sm);
	}
</style>
