<script lang="ts">
	// Ruhemodus in the volume details: the value of the volume and the state
	// of each disk. 1.44 (§127): it is set on the page Ruhezustand only – the
	// link leads to this volume there.
	import type { DiskSleepStatus } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import DiskWakes from './DiskWakes.svelte';
	import { sleepDuration, sleepOrigin, sleepSince, volumeSleep } from './sleep-view.ts';

	type Props = {
		volume: string;
		status: DiskSleepStatus | undefined;
		canAdminister: boolean;
	};
	let { volume, status, canAdminister }: Props = $props();

	const info = $derived(volumeSleep(status, volume));
	const unavailable = $derived(
		(status?.unavailable ?? []).filter((disk) => disk.volume === volume),
	);
</script>

{#if info}
	<div class="block sleep">
		<div class="head">
			<span class="label">{t('storage.sleepCard')}</span>
			{#if info.total > 0}
				<span>{sleepDuration(info.minutes)}</span>
				<span class="muted small">({sleepOrigin(info.origin)})</span>
				<span class="chip" class:ok={info.asleep > 0}
					>{t('storage.sleepCount', { asleep: info.asleep, total: info.total })}</span
				>
			{:else}
				<span class="muted">{t('storage.sleepNoSleeper')}</span>
			{/if}
			{#if canAdminister}<a
					class="btn small"
					href="/storage/sleep#sleep-volume-{encodeURIComponent(volume)}"
					>{t('storage.sleepOpenHint')}</a
				>{/if}
		</div>
		{#if info.total === 0 && unavailable.length}
			<ul class="reasons muted small">
				{#each unavailable as disk (disk.name)}
					<li><span class="mono">{disk.name}</span>: {t(`storage.sleepReason.${disk.reason}`)}</li>
				{/each}
			</ul>
		{/if}
		{#if info.total > 0}
			<ul class="members-sleep small">
				{#each info.disks as disk (disk.name)}
					<li>
						<span class="mono">{disk.name}</span>
						<span class="chip" class:ok={disk.state === 'asleep'}
							>{disk.state === 'asleep' ? t('storage.sleepAsleep') : t('storage.sleepAwake')}</span
						>
						{#if sleepSince(disk)}<span class="muted">{sleepSince(disk)}</span>{/if}
						<span class="muted">{sleepDuration(disk.effective)} · {sleepOrigin(disk.origin)}</span>
						<div class="wakes"><DiskWakes {disk} /></div>
					</li>
				{/each}
			</ul>
		{/if}
	</div>
{/if}

<style>
	.sleep {
		display: grid;
		gap: var(--space-2-5);
		border-top: 1px solid var(--border);
		padding-top: var(--space-3);
	}
	.head {
		display: flex;
		align-items: center;
		gap: var(--space-2-5);
		flex-wrap: wrap;
	}
	.label {
		font-weight: 600;
	}
	.small {
		font-size: var(--text-sm);
	}
	.members-sleep,
	.reasons {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: var(--space-1-5);
	}
	.members-sleep li {
		display: flex;
		align-items: center;
		gap: var(--space-2-5);
		flex-wrap: wrap;
	}
	.wakes {
		flex-basis: 100%;
		min-width: 0;
	}
	.wakes:empty {
		display: none;
	}
</style>
