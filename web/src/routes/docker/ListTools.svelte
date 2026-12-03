<script lang="ts">
	// 1.46 (§127): above the apps the filters as one segmented control with
	// the number of apps in each, and the search as a pill. In a narrow
	// window the search takes a line of its own below the filters.
	import Icon from '#lib/components/Icon.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { DockerPage } from './docker-page.svelte.ts';

	let { p }: { p: DockerPage } = $props();
</script>

<div class="list-tools">
	<div class="segmented" role="group" aria-label={t('docker.filter')}>
		{#each p.FILTERS as [id, label] (id)}
			<button type="button" aria-pressed={p.filter === id} onclick={() => (p.filter = id)}
				><span>{t(label)}</span><span class="count">{p.counts[id]}</span></button
			>
		{/each}
	</div>
	<span class="search-pill"
		><Icon name="search" size={15} /><input
			class="field"
			type="search"
			bind:value={p.search}
			placeholder={t('docker146.search')}
			aria-label={t('docker146.search')}
		/></span
	>
</div>

<style>
	.list-tools {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2-5) var(--space-3);
		margin-bottom: var(--space-3);
	}
	.segmented {
		display: inline-flex;
		flex-wrap: wrap;
		gap: 2px;
		max-width: 100%;
		padding: 3px;
		border-radius: 999px;
		background: var(--ios-row, var(--panel-bg));
	}
	.segmented button {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		min-height: 2rem;
		padding: 0 var(--space-3-5, 14px);
		border: 0;
		border-radius: 999px;
		background: transparent;
		color: var(--muted);
		font: inherit;
		font-size: var(--text-base);
		font-weight: 500;
		white-space: nowrap;
		cursor: pointer;
	}
	.segmented button:hover {
		color: var(--text);
	}
	.segmented button[aria-pressed='true'] {
		background: color-mix(in srgb, var(--text) 16%, transparent);
		color: var(--text);
		box-shadow:
			inset 0 1px 0 rgb(255 255 255 / 0.12),
			0 2px 8px rgb(0 0 0 / 0.18);
	}
	.segmented button:focus-visible {
		outline: 2px solid color-mix(in srgb, var(--text) 55%, transparent);
		outline-offset: 1px;
	}
	.count {
		font-variant-numeric: tabular-nums;
		font-weight: 400;
	}
	.search-pill {
		position: relative;
		display: inline-flex;
		align-items: center;
		flex: 0 1 16rem;
		min-width: 11rem;
		margin-left: auto;
		color: var(--muted);
	}
	.search-pill :global(svg) {
		position: absolute;
		left: 12px;
		pointer-events: none;
	}
	.search-pill input {
		width: 100%;
		padding-left: 34px;
		border-radius: 999px;
	}
	@media (max-width: 639px) {
		.segmented button {
			min-height: 2.5rem;
		}
		.search-pill {
			flex: 1 1 100%;
			margin-left: 0;
		}
	}
	/* 1.81 (mobile review): by touch every filter is at least 44 px high. */
	@media (pointer: coarse) {
		.segmented button {
			min-height: 44px;
		}
	}
</style>
