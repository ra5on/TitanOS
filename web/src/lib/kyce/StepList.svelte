<script lang="ts">
	// 1.94: what Kyce did for an answer, in a few words per step ("Kalender
	// gelesen"); a click shows what it asked for and what came back. A step
	// that waits for the person is an approval card right here: "Freigeben"
	// or "Ablehnen" (POST /kyce-app/approvals/{id}); the run goes on at once.
	import { api } from '../api.ts';
	import Icon from '../components/Icon.svelte';
	import { apiErrorText, t } from '../i18n/index.svelte.ts';
	import { argsText, stepLabel, stepStateText } from './logic.ts';
	import type { Step } from './types.ts';

	let { steps, live = false }: { steps: Step[]; live?: boolean } = $props();

	let deciding = $state(''),
		decided = $state<Record<string, boolean>>({}),
		error = $state<Record<string, string>>({});

	async function decide(id: string, approve: boolean) {
		deciding = id;
		error = { ...error, [id]: '' };
		try {
			await api.post('/kyce-app/approvals/' + encodeURIComponent(id), { approve });
			decided = { ...decided, [id]: approve };
		} catch (e) {
			error = { ...error, [id]: apiErrorText(e) };
		} finally {
			deciding = '';
		}
	}
	const done = $derived(steps.filter((s) => s.state !== 'running' && s.state !== 'asking').length);
</script>

{#if steps.length}
	<div class="steps">
		<details class="all" open={live}>
			<summary
				><Icon name="tool" size={15} /><span
					>{live && done < steps.length
						? steps.length === 1
							? t('kyce.steps.workingOne')
							: t('kyce.steps.working', { n: String(steps.length) })
						: steps.length === 1
							? t('kyce.steps.countOne')
							: t('kyce.steps.count', { n: String(steps.length) })}</span
				></summary
			>
			<ol>
				{#each steps as s, i (i)}
					{@const state = stepStateText(s.state)}
					{@const args = argsText(s.args)}
					<li class="step" data-state={s.state}>
						{#if args || s.result || s.summary}
							<details>
								<summary>
									<span class="name">{stepLabel(s)}</span>
									{#if state}<span class="state">{state}</span>{/if}
								</summary>
								<div class="detail">
									{#if s.summary}<p>{s.summary}</p>{/if}
									{#if args}<p class="label">{t('kyce.steps.args')}</p>
										<pre>{args}</pre>{/if}
									{#if s.result}<p class="label">{t('kyce.steps.result')}</p>
										<pre>{s.result}</pre>{/if}
									<p class="tool mono">{s.name}</p>
								</div>
							</details>
						{:else}
							<p class="plain">
								<span class="name">{stepLabel(s)}</span>
								{#if state}<span class="state">{state}</span>{/if}
							</p>
						{/if}
					</li>
				{/each}
			</ol>
		</details>
		{#each steps.filter((s) => s.state === 'asking' && s.approval) as s (s.approval)}
			{@const id = s.approval ?? ''}
			<div class="approval" role="group" aria-label={t('kyce.approval.title')}>
				<p class="a-title"><Icon name="shield" size={16} />{t('kyce.approval.title')}</p>
				<p class="a-text">{s.summary || stepLabel(s)}</p>
				{#if id in decided}
					<p class="muted" role="status">
						{decided[id] ? t('kyce.approval.approved') : t('kyce.approval.denied')}
					</p>
				{:else}
					<div class="a-actions">
						<button
							type="button"
							class="btn btn-primary"
							disabled={deciding === id}
							onclick={() => void decide(id, true)}>{t('kyce.approval.approve')}</button
						>
						<button
							type="button"
							class="btn"
							disabled={deciding === id}
							onclick={() => void decide(id, false)}>{t('kyce.approval.deny')}</button
						>
					</div>
				{/if}
				{#if error[id]}<p class="notice-error" role="alert">{error[id]}</p>{/if}
			</div>
		{/each}
	</div>
{/if}

<style>
	.steps {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
	}
	summary {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-2);
		min-height: 32px;
		cursor: pointer;
		color: color-mix(in srgb, var(--text) 80%, var(--muted));
		font-size: var(--text-sm);
		list-style: none;
	}
	summary::-webkit-details-marker {
		display: none;
	}
	summary::before {
		content: '';
		width: 6px;
		height: 6px;
		border-right: 1.5px solid currentColor;
		border-bottom: 1.5px solid currentColor;
		transform: rotate(-45deg);
		transition: transform 0.15s;
	}
	details[open] > summary::before {
		transform: rotate(45deg);
	}
	.all > summary :global(svg) {
		color: var(--muted);
	}
	ol {
		list-style: none;
		margin: 0 0 0 var(--space-2);
		padding: 0 0 0 var(--space-3);
		border-left: 2px solid var(--border);
		display: flex;
		flex-direction: column;
		gap: 2px;
	}
	.step summary,
	.plain {
		margin: 0;
		min-height: 28px;
		font-size: var(--text-sm);
		color: var(--text);
	}
	.plain {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-2);
		padding-left: 14px;
	}
	.name {
		overflow-wrap: break-word;
		hyphens: auto;
		min-width: 0;
	}
	.state {
		padding: 0 var(--space-1-5);
		border-radius: 999px;
		background: var(--chip);
		color: color-mix(in srgb, var(--text) 85%, var(--muted));
		font-size: var(--text-xs);
	}
	[data-state='failed'] .state,
	[data-state='refused'] .state,
	[data-state='denied'] .state,
	[data-state='expired'] .state {
		background: var(--error-bg);
		color: var(--error-text);
	}
	[data-state='running'] .state,
	[data-state='asking'] .state {
		background: color-mix(in srgb, var(--accent) 14%, transparent);
	}
	.detail {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		margin: var(--space-1) 0 var(--space-2) 14px;
		min-width: 0;
	}
	.detail p {
		margin: 0;
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.label {
		color: var(--muted);
	}
	.detail p.tool {
		color: var(--muted);
		font-size: var(--text-xs);
	}
	pre {
		margin: 0;
		padding: var(--space-2);
		border-radius: var(--radius-small);
		background: var(--chip);
		font-family: var(--font-mono);
		font-size: var(--text-xs);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		max-height: 18rem;
		overflow-y: auto;
	}
	.approval {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3);
		border: 1px solid color-mix(in srgb, var(--accent) 45%, var(--border));
		border-radius: var(--radius-tile);
		background: color-mix(in srgb, var(--accent) 7%, var(--surface));
	}
	.approval p {
		margin: 0;
	}
	.a-title {
		display: flex;
		align-items: center;
		gap: var(--space-1-5);
		font-weight: 600;
	}
	.a-text {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.a-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	@media (prefers-reduced-motion: reduce) {
		summary::before {
			transition: none;
		}
	}
</style>
