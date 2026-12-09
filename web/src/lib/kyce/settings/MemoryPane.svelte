<script lang="ts">
	// 1.94: Kyce's memory (docs/KYCE.md "Gedächtnis") – what Kyce keeps
	// for itself and what it knows about the person. Both texts are edited
	// here; entries are separated by a line with only "§". A bar shows how
	// much of the limit is used.
	import { api } from '../../api.ts';
	import { formatNumber } from '../../format.ts';
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import { apiErrorText, t } from '../../i18n/index.svelte.ts';
	import type { MemoryState } from '../types.ts';

	type Target = 'memory' | 'user';
	let loaded = $state<MemoryState | null>(null),
		error = $state(''),
		texts = $state<Record<Target, string>>({ memory: '', user: '' }),
		saving = $state<Target | ''>(''),
		saved = $state<Target | ''>(''),
		saveError = $state<Record<Target, string>>({ memory: '', user: '' });

	function take(v: MemoryState) {
		loaded = v;
		texts = { memory: v.memory?.text ?? '', user: v.user?.text ?? '' };
	}
	$effect(() => {
		api.get<MemoryState>('/kyce/memory').then(take, (e) => (error = apiErrorText(e)));
	});
	const limit = (target: Target) => loaded?.[target]?.limit ?? 0;
	const used = (target: Target) => [...texts[target]].length;
	const changed = (target: Target) => texts[target] !== (loaded?.[target]?.text ?? '');

	async function save(target: Target) {
		saving = target;
		saved = '';
		saveError = { ...saveError, [target]: '' };
		try {
			const v = await api.put<MemoryState>('/kyce/memory', { target, text: texts[target] });
			const other: Target = target === 'memory' ? 'user' : 'memory';
			const keep = texts[other];
			take(v);
			texts[other] = keep;
			saved = target;
		} catch (e) {
			saveError = { ...saveError, [target]: apiErrorText(e, { detail: true }) };
		} finally {
			saving = '';
		}
	}
</script>

{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
{#if !loaded && !error}<p class="muted" role="status">{t('common.loading')}</p>{/if}
{#if loaded}
	<p class="muted intro">{t('kyce.memory.intro')}</p>
	{#each ['memory', 'user'] as const as target (target)}
		{@const max = limit(target)}
		{@const n = used(target)}
		<SettingGroup
			id="kyce-memory-{target}"
			title={target === 'memory' ? t('kyce.memory.memory') : t('kyce.memory.user')}
			desc={target === 'memory' ? t('kyce.memory.memoryHint') : t('kyce.memory.userHint')}
		>
			<div class="block">
				<label class="sr-only" for="kyce-mem-{target}"
					>{target === 'memory' ? t('kyce.memory.memory') : t('kyce.memory.user')}</label
				>
				<textarea
					id="kyce-mem-{target}"
					class="field"
					rows="8"
					bind:value={texts[target]}
					aria-describedby="kyce-mem-{target}-use"
					aria-invalid={max > 0 && n > max ? true : undefined}></textarea>
				{#if max > 0}
					<div class="use" id="kyce-mem-{target}-use">
						<div
							class="meter"
							role="meter"
							aria-valuemin={0}
							aria-valuemax={max}
							aria-valuenow={Math.min(n, max)}
							aria-label={t('kyce.memory.usage')}
						>
							<span style:width="{Math.min(100, (n / max) * 100)}%" class:over={n > max}></span>
						</div>
						<span class:warn={n > max}
							>{t('kyce.memory.used', { used: formatNumber(n), limit: formatNumber(max) })}</span
						>
					</div>
				{/if}
				{#if saveError[target]}<p class="notice-error" role="alert">{saveError[target]}</p>{/if}
				<div class="actions">
					<button
						type="button"
						class="btn btn-primary"
						disabled={saving !== '' || !changed(target) || (max > 0 && n > max)}
						onclick={() => void save(target)}>{t('common.save')}</button
					>
					{#if saved === target && !changed(target)}<span class="muted" role="status"
							>{t('kyce.saved')}</span
						>{/if}
				</div>
			</div>
		</SettingGroup>
	{/each}
{/if}

<style>
	.intro {
		margin: 0 0 var(--space-3);
		overflow-wrap: break-word;
	}
	.block {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
	}
	textarea {
		width: 100%;
		box-sizing: border-box;
		min-height: 10rem;
		resize: vertical;
		font-family: var(--font-mono);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.use {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-3);
		font-size: var(--text-sm);
		color: var(--muted);
	}
	.meter {
		flex: 1 1 10rem;
		height: 8px;
		border-radius: 999px;
		background: var(--track);
		overflow: hidden;
	}
	.meter span {
		display: block;
		height: 100%;
		background: var(--accent);
	}
	.meter span.over {
		background: var(--error-text);
	}
	.warn {
		color: var(--error-text);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
</style>
