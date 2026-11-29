<script lang="ts">
	// Ruhemodus in the disk details: value, origin, state with its time, or
	// why the disk cannot sleep. 1.44 (§127): the disk's own value is set on
	// the page Ruhezustand only – the link leads to this disk there.
	import type { DiskSleepStatus } from '#lib/api.ts';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import DiskWakes from './DiskWakes.svelte';
	import { diskSleep, sleepDuration, sleepOrigin, sleepSince } from './sleep-view.ts';

	type Props = {
		name: string;
		status: DiskSleepStatus | undefined;
		canAdminister: boolean;
	};
	let { name, status, canAdminister }: Props = $props();

	const entry = $derived(diskSleep(status, name));
	const disk = $derived(entry?.disk);
	const since = $derived(disk ? sleepSince(disk) : undefined);
</script>

<!-- PLAN 78-5: a plain heading; the value with its state is a flat row. -->
{#if entry}
	<div class="sleep">
		<SettingGroup title={t('storage.sleepCard')} id="disk-sleep-{name}">
			{#if disk}
				<SettingRow icon="moon" title={sleepDuration(disk.effective)}>
					{#snippet description()}<span>({sleepOrigin(disk.origin)})</span>{#if since}<span
								class="since">{since}</span
							>{/if}{/snippet}
					{#snippet control()}<span class="chip" class:ok={disk.state === 'asleep'}
							>{disk.state === 'asleep' ? t('storage.sleepAsleep') : t('storage.sleepAwake')}</span
						>
						{#if disk.error}<span class="chip error" title={disk.error}
								>{t('storage.sleepStandbyFailed')}</span
							>{/if}{/snippet}
				</SettingRow>
			{:else}
				<p class="muted">{entry.reason ? t(`storage.sleepReason.${entry.reason}`) : '–'}</p>
			{/if}
			{#if disk && !disk.id}<p class="muted small">{t('storage.sleepNoIdentity')}</p>{/if}
			{#if disk}<DiskWakes {disk} />{/if}
			{#if disk && canAdminister}
				<div class="row-actions">
					<a class="btn small" href="/storage/sleep#sleep-disk-{encodeURIComponent(name)}"
						>{t('storage.sleepOpenHint')}</a
					>
				</div>
			{/if}
		</SettingGroup>
	</div>
{/if}

<style>
	.sleep {
		min-width: 0;
	}
	.small {
		font-size: var(--text-sm);
	}
	.since {
		display: block;
	}
	.row-actions {
		margin-top: var(--space-1-5);
	}
</style>
