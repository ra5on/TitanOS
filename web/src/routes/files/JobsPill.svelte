<script lang="ts">
	// 1.43: the jobs of the file manager as a pill in the bar ("Kopieren · 2 %"
	// with a ring); it opens the list as a popover, on the phone as a sheet
	// (Dropdown does both). Hidden while there is no job. The state is in
	// words, never only in the colour of the ring.
	import Dropdown from '#lib/components/Dropdown.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { FilesPage } from './files-page.svelte.ts';
	import { jobKind, withErrors } from './file-jobs.svelte.ts';
	import JobsPanel from './JobsPanel.svelte';

	let { p, compact = false }: { p: FilesPage; compact?: boolean } = $props();
	const jobs = $derived(p.jobs);

	// Jobs that wait for the one before them move no data yet: the share and
	// the word come from the jobs that do (all of them when every one waits).
	const moving = $derived.by(() => {
		const going = jobs.active.filter((job) => !job.waiting || job.paused);
		return going.length ? going : jobs.active;
	});
	const share = $derived.by(() => {
		const total = moving.reduce((sum, job) => sum + job.bytes, 0);
		if (!moving.length || moving.some((job) => job.bytes <= 0) || total <= 0) return null;
		const copied = moving.reduce((sum, job) => sum + job.copied, 0);
		return Math.min(100, Math.round((100 * copied) / total));
	});
	const state = $derived.by(() => {
		if (moving.length) {
			const what =
				moving.length === 1
					? jobKind(moving[0])
					: t('files.jobsPill.several', { count: moving.length });
			if (moving.every((job) => job.paused))
				return {
					text: t('files.jobsPill.paused', { percent: share ?? 0 }),
					kind: 'paused' as const,
				};
			if (share === null)
				return { text: t('files.jobsPill.starting', { what }), kind: 'running' as const };
			return {
				text: t('files.jobsPill.percent', { what, percent: share }),
				kind: 'running' as const,
			};
		}
		if (jobs.jobs.some((job) => job.state === 'failed' || job.state === 'cancelled'))
			return { text: t('files.jobsPill.failed'), kind: 'problem' as const };
		if (jobs.jobs.some(withErrors))
			return { text: t('files.jobsPill.partial'), kind: 'problem' as const };
		return { text: t('files.jobsPill.done'), kind: 'done' as const };
	});
	// The ring: r = 7, circumference ≈ 44.
	const dash = $derived(((share ?? 0) / 100) * 44);
</script>

{#if jobs.jobs.length > 0}
	<Dropdown
		label={t('files.jobsPill.label', { state: state.text })}
		kind="panel"
		align="right"
		buttonClass="jobs-pill {state.kind}"
		panelClass="jobs-pop"
	>
		{#snippet trigger()}
			{#if state.kind === 'running' || state.kind === 'paused'}
				<svg class="ring" width="18" height="18" viewBox="0 0 18 18" aria-hidden="true">
					<circle cx="9" cy="9" r="7" class="track" />
					<circle
						cx="9"
						cy="9"
						r="7"
						class="value"
						stroke-dasharray="{dash} 44"
						transform="rotate(-90 9 9)"
					/>
				</svg>
			{:else}<Icon name={state.kind === 'done' ? 'check' : 'info'} size={16} />{/if}
			<!-- The phone shows only the share while a job runs (draft files-phone-jobs);
			     the button's name says the whole state. -->
			<span class="pill-text" class:compact
				>{compact && state.kind !== 'problem' && state.kind !== 'done' && share !== null
					? `${share} %`
					: state.text}</span
			>
		{/snippet}
		{#snippet children(close)}
			<JobsPanel
				{jobs}
				roots={p.safeRoots}
				canRetry={p.canRetry}
				onopen={(root, path) => {
					close();
					p.open(root, path);
				}}
			/>
		{/snippet}
	</Dropdown>
{/if}

<style>
	:global(.btn.jobs-pill) {
		gap: var(--space-1-5);
		padding-inline: var(--space-2-5) var(--space-3);
		background: color-mix(in srgb, var(--accent) 16%, transparent);
		color: var(--text);
		font-weight: 600;
		white-space: nowrap;
	}
	:global(.btn.jobs-pill.problem) {
		background: var(--warn-bg);
		color: var(--warn-text);
	}
	.ring {
		flex: none;
	}
	.ring .track {
		fill: none;
		stroke: color-mix(in srgb, var(--text) 22%, transparent);
		stroke-width: 2.5;
	}
	.ring .value {
		fill: none;
		stroke: var(--accent);
		stroke-width: 2.5;
		stroke-linecap: round;
	}
	/* On the phone the pill keeps its words but may wrap between them. */
	.pill-text.compact {
		white-space: normal;
		text-align: left;
	}
	:global(.dropdown-panel.jobs-pop) {
		width: min(25rem, calc(100vw - 32px));
		max-width: none;
		padding: var(--space-3);
	}
</style>
