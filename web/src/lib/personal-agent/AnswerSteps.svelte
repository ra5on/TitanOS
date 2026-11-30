<script lang="ts">
	// 1.54 (PLAN §142, owner 29.11.2026: the Agent read a page and still
	// named the wrong kick-off): under "Details" the steps of an answer –
	// each search with its words and hits, each page with its result or why
	// it failed – and the plan the Agent made. Status in words and symbol,
	// never by colour alone; every text wraps whole.
	import Icon from '#lib/components/Icon.svelte';
	import { jobOutput } from './sources.ts';
	import { msg } from './labels.ts';
	import { t, tOr, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import type { Job } from './api.ts';
	type Step = { tool: string; detail?: string; hits: number; error?: string; asked?: boolean };
	let { job }: { job: Job } = $props();
	const data = $derived.by(() => {
		const d = jobOutput(job)?.data;
		return d && typeof d === 'object' ? (d as Record<string, unknown>) : {};
	});
	const steps = $derived(Array.isArray(data.steps) ? (data.steps as Step[]) : []);
	const plan = $derived(
		Array.isArray(data.plan) ? (data.plan as unknown[]).filter((x) => typeof x === 'string') : [],
	);
	const unproven = $derived(
		Array.isArray(data.unproven)
			? (data.unproven as unknown[]).filter((x) => typeof x === 'string')
			: [],
	);
	function toolName(tool: string): string {
		return tOr('pa.tool.' + tool, tool);
	}
	function state(s: Step): string {
		if (s.asked) return msg('answer.asked');
		if (s.error) return msg('answer.failed') + ': ' + errorText(s.error);
		if (s.hits >= 0) return t('pa.answer.hits' as MessageKey, { n: s.hits });
		return msg('answer.ok');
	}
	function errorText(e: string): string {
		const code = /answered (\d{3})/.exec(e);
		if (code) return t('pa.answer.http' as MessageKey, { code: code[1] });
		if (e === 'empty page') return msg('answer.empty');
		return e;
	}
</script>

{#if plan.length || steps.length || unproven.length}
	<section class="pa-answer-steps" aria-label={msg('answer.steps')}>
		{#if plan.length}<h3>{msg('answer.plan')}</h3>
			<ol class="pa-answer-plan">
				{#each plan as p, i (i)}<li>{p}</li>{/each}
			</ol>{/if}
		{#if steps.length}<h3>{msg('answer.steps')}</h3>
			<ol>
				{#each steps as s, i (i)}<li class:failed={!!s.error}>
						<Icon name={s.asked ? 'lock' : s.error ? 'warning' : 'check'} size={15} /><span
							><b>{toolName(s.tool)}</b>{#if s.detail}<span class="pa-answer-detail"
									>{s.detail}</span
								>{/if}<small>{state(s)}</small></span
						>
					</li>{/each}
			</ol>{/if}
		{#if unproven.length}<p class="pa-answer-unproven" role="note">
				<Icon name="warning" size={15} /><span>{msg('answer.unproven')} {unproven.join(', ')}</span>
			</p>{/if}
	</section>
{/if}

<style>
	.pa-answer-steps {
		display: grid;
		gap: 8px;
		margin-top: 12px;
	}
	.pa-answer-steps h3 {
		margin: 4px 0 0;
		font-size: 0.95em;
	}
	.pa-answer-steps ol {
		margin: 0;
		padding: 0;
		list-style: none;
		display: grid;
		gap: 6px;
	}
	.pa-answer-steps ol.pa-answer-plan {
		list-style: decimal;
		padding-inline-start: 1.4em;
	}
	.pa-answer-steps ol.pa-answer-plan li {
		display: list-item;
	}
	.pa-answer-steps :global(svg) {
		flex-shrink: 0;
		margin-top: 2px;
	}
	.pa-answer-steps li {
		display: flex;
		gap: 8px;
		align-items: flex-start;
		overflow-wrap: anywhere;
	}
	.pa-answer-steps li > span {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.pa-answer-detail {
		overflow-wrap: anywhere;
		word-break: normal;
	}
	.pa-answer-steps small {
		color: var(--text-muted, var(--muted));
	}
	.pa-answer-unproven {
		display: flex;
		gap: 8px;
		align-items: flex-start;
		margin: 0;
	}
</style>
