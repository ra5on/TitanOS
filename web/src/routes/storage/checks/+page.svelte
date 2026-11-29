<script lang="ts">
	// 1.44 (§127): Speicher › Prüfungen und Wartung – what was hidden under
	// "Weitere Optionen" before: checking a volume now, the maintenance plan,
	// SMART, the disk tools, reading the disks again and formatting a drive.
	import { formatDateTime, formatPercent } from '#lib/format.ts';
	import Icon from '#lib/components/Icon.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { refreshStorage } from '#lib/storage.svelte.ts';
	import DriveFormatDialog from '../../files/DriveFormatDialog.svelte';
	import { lockedBlocks } from '../crypt.ts';
	import { StoragePage } from '../storage-page.svelte.ts';
	import type { Volume } from '#lib/api.ts';

	const sp = new StoragePage('volumes', 'checks');
	let formatDrive = $state(false);

	const canCheck = (volume: Volume) =>
		sp.canAdminister &&
		!sp.busy &&
		volume.level !== 'raid0' &&
		(volume.state === 'ok' || volume.state === 'checking') &&
		!lockedBlocks(volume);
	function checkLine(volume: Volume): string {
		if (volume.state === 'checking' && volume.sync)
			return t('stg.checkRunning', { percent: formatPercent(volume.sync.percent) });
		if (volume.level === 'raid0' && volume.filesystem !== 'btrfs') return t('stg.checkRaid0');
		if (volume.mismatches > 0)
			return volume.mismatches === 1
				? t('stg.mismatchesOne')
				: t('stg.mismatches', { count: volume.mismatches });
		return t(volume.filesystem === 'btrfs' ? 'stg.checkBtrfs' : 'stg.checkRaid');
	}
	const plan = $derived(sp.maintenance);
	const next = $derived(
		(plan?.jobs ?? [])
			.map((job) => job.next)
			.filter((at): at is string => !!at)
			.sort()[0],
	);
</script>

<PageHead title={t('desktop.side.checks')} />

<div class="checks">
	{#if sp.error}<div class="notice-error" role="alert">
			{sp.error.text}{#if sp.error.detail}<pre>{sp.error.detail}</pre>{/if}
		</div>{/if}
	{#if sp.checksHint.length > 0}<section
			class="notice-warn hint"
			aria-labelledby="checks-hint-title"
		>
			<strong id="checks-hint-title">{t('storage.checksHint.title')}</strong>
			<p>
				{t(sp.checksHint.length === 1 ? 'storage.checksHint.one' : 'storage.checksHint.many', {
					volumes: sp.checksHint.join(', '),
				})}
			</p>
			{#if sp.hintError}<p role="alert">{sp.hintError}</p>{/if}
			<div class="row-actions">
				<a class="btn btn-primary" href="/tools/maintenance">{t('storage.checksHint.setup')}</a>
				<button class="btn" disabled={sp.hintBusy} onclick={sp.dismissChecksHint}
					>{t('storage.checksHint.dismiss')}</button
				>
			</div>
		</section>{/if}

	<SettingGroup title={t('stg.checkNow')} id="checks-volumes" desc={t('stg.checkNowDesc')}>
		{#each sp.volumes as volume (volume.name)}
			<SettingRow icon="disk" title={volume.name} desc={checkLine(volume)}>
				{#snippet control()}{#if volume.level !== 'raid0' || volume.filesystem === 'btrfs'}<button
							type="button"
							class="btn"
							disabled={!canCheck(volume)}
							onclick={() => sp.check(volume, volume.state !== 'checking')}
							>{volume.state === 'checking' ? t('stg.checkStop') : t('stg.checkStart')}</button
						>{/if}{/snippet}
			</SettingRow>
		{:else}
			<p class="empty">{t('storage.noVolumes')}</p>
		{/each}
	</SettingGroup>

	<SettingGroup title={t('stg.plan')} id="checks-plan">
		<SettingRow
			href="/tools/maintenance"
			icon="clock"
			title={t('ops.maintenance')}
			desc={plan
				? plan.settings.enabled
					? next
						? t('stg.planNext', { time: formatDateTime(new Date(next)) })
						: plan.settings.jobs.length === 1
							? t('stg.planOnOne')
							: t('stg.planOn', { count: plan.settings.jobs.length })
					: t('stg.planOff')
				: t('stg.planDesc')}
		/>
	</SettingGroup>

	<SettingGroup title={t('desktop.side.disks')} id="checks-disks">
		<SettingRow
			href="/storage/smart"
			icon="activity"
			title={t('smart.open')}
			desc={t('stg.smartDesc')}
		/>
		<SettingRow
			href="/tools/disks"
			icon="tool"
			title={t('desktop.side.diskTools')}
			desc={t('stg.toolsDesc')}
		/>
		{#if sp.canAdminister}
			<SettingRow icon="refresh" title={t('storage.rescan')} desc={t('stg.rescanDesc')}>
				{#snippet control()}<button type="button" class="btn" disabled={sp.busy} onclick={sp.rescan}
						><Icon name="refresh" size={15} />{t('stg.rescanNow')}</button
					>{/snippet}
			</SettingRow>
			<SettingRow icon="disk" title={t('files.formatDrive')} desc={t('stg.formatDesc')}>
				{#snippet control()}<button type="button" class="btn" onclick={() => (formatDrive = true)}
						>{t('stg.formatOpen')}</button
					>{/snippet}
			</SettingRow>
		{/if}
	</SettingGroup>
</div>

{#if formatDrive && sp.canAdminister}
	<DriveFormatDialog onclose={() => (formatDrive = false)} onformatted={refreshStorage} />
{/if}

<style>
	.checks {
		display: flex;
		flex-direction: column;
		gap: var(--space-5);
		width: 100%;
		max-width: 980px;
		min-width: 0;
	}
	.hint {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.hint p {
		margin: 0;
	}
	.row-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2-5);
	}
	.empty {
		margin: 0;
		padding: var(--space-3) var(--space-4);
		color: var(--muted);
	}
	pre {
		margin: var(--space-2) 0 0;
		white-space: pre-wrap;
		word-break: break-word;
	}
</style>
