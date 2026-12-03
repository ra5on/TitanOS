<script lang="ts">
	// 1.46 (§127): one quiet line below the apps – how many run, CPU and RAM
	// of all, updates, the volume, when updates were looked for (with a
	// button to look again) and the version of Docker.
	import Icon from '#lib/components/Icon.svelte';
	import { formatBytes, formatPercent } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { DockerPage } from './docker-page.svelte.ts';

	let { p }: { p: DockerPage } = $props();
</script>

{#if p.status}
	<div class="summary" role="group" aria-label={t('docker146.summary')}>
		<span>{t('docker146.running', { running: p.counts.running, total: p.counts.all })}</span>
		<span>{t('docker146.cpuTotal', { value: formatPercent(p.totalCpu) })}</span>
		<span>{t('docker146.ramTotal', { value: formatBytes(p.totalRam) })}</span>
		<span class:warn={p.counts.updates > 0}
			>{p.counts.updates === 0
				? t('docker146.noUpdates')
				: p.counts.updates === 1
					? t('docker146.oneUpdate')
					: t('docker146.updates', { count: p.counts.updates })}</span
		>
		<span>{t('docker.onVolume', { volume: p.status.settings.volume })}</span>
		<span class="checked"
			>{p.checked}<button
				type="button"
				aria-label={t('docker.checkUpdates')}
				title={t('docker.checkUpdates')}
				onclick={p.checkUpdates}
				disabled={p.globalBusy}><Icon name="refresh" size={14} /></button
			></span
		>
		<span>{t('docker.version', { version: p.status.version })}</span>
	</div>
{/if}

<style>
	.summary {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1-5) var(--space-4);
		margin-top: var(--space-3);
		padding: 0 var(--space-2);
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.warn {
		color: var(--warn-text);
	}
	.checked {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
	}
	.checked button {
		display: grid;
		place-items: center;
		width: 28px;
		height: 28px;
		padding: 0;
		border: 0;
		border-radius: 999px;
		background: none;
		color: inherit;
		cursor: pointer;
	}
	.checked button:hover:not(:disabled) {
		background: var(--ios-fill, var(--chip));
		color: var(--text);
	}
	.checked button:disabled {
		opacity: 0.6;
		cursor: default;
	}
	/* 1.81 (mobile review): by touch the button takes 44 × 44 px, the line keeps its height. */
	@media (pointer: coarse) {
		.checked button {
			width: 44px;
			height: 44px;
			margin: -8px;
		}
	}
</style>
