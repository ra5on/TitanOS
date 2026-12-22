<script lang="ts">
	// 1.44 (§127, owner 28.11.2026: "Generell der ganze Aufbau … ganz komisch
	// … komplett einmal alles umkrempeln"): the overview of Speicher – how
	// much is used (per volume: TitanOS knows no split by kind without
	// reading the volumes, which would wake sleeping disks), the volumes and
	// the disks as grouped rows with their state as symbol and word, and the
	// way to the other areas. Old links (?tab=disks, #volume-…, #disk-…)
	// lead to the pages Volumes and Platten.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount, untrack } from 'svelte';
	import { api, type Disk, type StorageStatus, type Volume } from '#lib/api.ts';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { degradedCause, oldVms } from '#lib/disk-swap.ts';
	import { formatDiskBytes, formatPercent } from '#lib/format.ts';
	import { apiErrorText, i18n, t } from '#lib/i18n/index.svelte.ts';
	import { registerMenuCommands } from '#lib/menu-commands.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { refreshStorage, storage } from '#lib/storage.svelte.ts';
	import DriveFormatDialog from '../files/DriveFormatDialog.svelte';
	import CreateVolumeDialog from './CreateVolumeDialog.svelte';
	import { lockedBlocks } from './crypt.ts';
	import { stateTone } from './labels.ts';
	import { sleepCount } from './sleep-view.ts';
	import { StoragePage } from './storage-page.svelte.ts';

	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));
	// The hint about missing checks, as before on the one storage page.
	const sp = new StoragePage('volumes', 'overview');
	const volumes = $derived(storage.status?.volumes ?? []);
	const disks = $derived(storage.status?.disks ?? []);
	let creating = $state(false);
	let formatDrive = $state(false);
	let loadError = $state('');
	let busy = $state(false);

	// Old addresses of the one storage page lead to the page they meant.
	$effect(() => {
		const url = page.url;
		untrack(() => {
			const hash = url.hash;
			const tab = url.searchParams.get('tab');
			const volume = url.searchParams.get('volume');
			if (tab === 'disks' || hash.startsWith('#disk-') || volume !== null)
				void goto(
					`/storage/disks${volume !== null ? `?volume=${encodeURIComponent(volume)}` : ''}${hash}`,
					{
						replaceState: true,
					},
				);
			else if (tab === 'volumes' || hash.startsWith('#volume-'))
				void goto(`/storage/volumes${hash}`, { replaceState: true });
		});
	});
	onMount(() => {
		if (!storage.status)
			api.get<StorageStatus>('/storage').then(
				(status) => (storage.status = status),
				(err) => (loadError = apiErrorText(err)),
			);
	});

	async function rescan() {
		busy = true;
		try {
			storage.status = await api.post<StorageStatus>('/storage/rescan');
		} catch (err) {
			loadError = apiErrorText(err);
		}
		busy = false;
	}
	registerMenuCommands({
		'storage.newVolume': { run: () => (creating = true), enabled: () => admin },
		'storage.formatDrive': { run: () => (formatDrive = true), enabled: () => admin },
		'storage.rescan': { run: rescan, enabled: () => admin && !busy },
	});

	// --- use -----------------------------------------------------------------
	const COLORS = ['#ff9f0a', '#bf5af2', '#30b0c7', '#34c759', '#0a84ff', '#ff375f', '#ffd60a'];
	const colorOf = (index: number) => COLORS[index % COLORS.length];
	const mounted = $derived(volumes.filter((v) => v.mounted && v.sizeBytes > 0));
	const total = $derived(mounted.reduce((sum, v) => sum + v.sizeBytes, 0));
	const used = $derived(mounted.reduce((sum, v) => sum + v.usedBytes, 0));
	const problems = $derived(volumes.filter((v) => stateTone(v) === 'error').length);
	const working = $derived(volumes.filter((v) => stateTone(v) === 'warn').length);

	// --- rows ----------------------------------------------------------------
	function volumeLine(volume: Volume): string {
		const parts = [
			t(`level.${volume.level}`),
			volume.members.length === 1
				? t('stg.disksCountOne')
				: t('stg.disksCount', { count: volume.members.length }),
			t(`fs.${volume.filesystem}`),
		];
		if (volume.mounted && volume.sizeBytes > 0)
			parts.push(
				t('storage.usedOf', {
					used: formatDiskBytes(volume.usedBytes),
					total: formatDiskBytes(volume.sizeBytes),
				}),
			);
		else parts.push(t('storage.notMounted'));
		if (volume.sync)
			parts.push(`${t(`state.${volume.state}`)} ${formatPercent(volume.sync.percent)}`);
		if (lockedBlocks(volume)) parts.push(t('stg.locked'));
		return parts.join(' · ');
	}
	const toneIcon: Record<string, IconName> = { ok: 'check', warn: 'warning', error: 'warning' };
	function volumeState(volume: Volume): { tone: 'ok' | 'warn' | 'error'; text: string } {
		const tone = stateTone(volume);
		if (lockedBlocks(volume)) return { tone, text: t('stg.locked') };
		return { tone, text: volume.state === 'ok' ? t('stg.healthy') : t(`state.${volume.state}`) };
	}
	const days = $derived(new Intl.NumberFormat(i18n.locale));
	function diskLine(disk: Disk): string {
		const parts = [
			disk.volume
				? t('storage.sleepInVolume', { volume: disk.volume })
				: disk.role === 'stick'
					? t('disk.stick')
					: t('storage.unassigned'),
		];
		if (disk.smart?.temperatureC) parts.push(`${disk.smart.temperatureC} °C`);
		if (disk.smart && disk.smart.powerOnHours > 0)
			parts.push(
				Math.floor(disk.smart.powerOnHours / 24) === 1
					? t('stg.runningDaysOne')
					: t('stg.runningDays', { days: days.format(Math.floor(disk.smart.powerOnHours / 24)) }),
			);
		if (disk.smart && disk.smart.errors > 0)
			parts.push(
				disk.smart.errors === 1
					? t('stg.errorsOne')
					: t('stg.errors', { count: disk.smart.errors }),
			);
		if (disk.smart && disk.smart.wearPercent >= 0)
			parts.push(t('disk.smartWear', { percent: disk.smart.wearPercent }));
		return parts.join(' · ');
	}
	function diskState(disk: Disk): { tone: 'ok' | 'warn' | 'error' | ''; text: string } {
		if (disk.testing) return { tone: 'warn', text: t('disk.testing') };
		if (disk.memberState === 'faulty') return { tone: 'error', text: t('member.faulty') };
		if (!disk.smart) return { tone: '', text: t('stg.smartNone') };
		if (!disk.smart.healthy) return { tone: 'error', text: t('disk.smartBad') };
		if (disk.smart.errors > 0) return { tone: 'warn', text: t('stg.watch') };
		return { tone: 'ok', text: t('stg.smartGood') };
	}
	const diskTitle = (disk: Disk) => (disk.model ? `${disk.model} · ${disk.name}` : disk.name);
	const sleep = $derived(storage.status?.diskSleep);
	const sleepers = $derived(sleep?.diskStatus ?? []);
	const cached = $derived(volumes.filter((v) => v.cache).length);
</script>

{#snippet head()}{#if admin}<button
			type="button"
			class="btn btn-primary"
			onclick={() => (creating = true)}><Icon name="plus" size={15} />{t('stg.newVolume')}</button
		>{/if}{/snippet}

<PageHead title={t('storage.title')} actions={admin ? head : undefined} />

<div class="overview">
	{#if loadError}<p class="notice-error" role="alert">{loadError}</p>{/if}
	{#if !storage.status}<p class="muted" role="status">{t('common.loading')}</p>{/if}
	{#each volumes.filter((v) => v.state === 'degraded' || v.outdated) as volume (volume.name)}
		{@const cause = degradedCause(volume)}
		<section class="notice-warn notice" aria-labelledby="degraded-{volume.name}">
			<strong id="degraded-{volume.name}"
				>{t(`storage.${cause}Title`, { volume: volume.name })}</strong
			>
			<p>{t(`storage.${cause}Note`)}</p>
			<div class="row-actions">
				<a class="btn" href="/storage/volumes#volume-{encodeURIComponent(volume.name)}"
					>{t('storage.showVolume')}</a
				>
				{#if admin && cause === 'degraded'}<a class="btn" href="/storage/replace"
						>{t('desktop.side.replace')}</a
					>{/if}
			</div>
		</section>
	{/each}
	{#each volumes.filter((v) => oldVms(v) && v.state !== 'degraded' && !v.outdated) as volume (volume.name)}
		<section class="notice-warn notice" aria-labelledby="old-{volume.name}">
			<strong id="old-{volume.name}">{t('storage.old.title', { volume: volume.name })}</strong>
			<div class="row-actions">
				<a class="btn" href="/storage/volumes#volume-{encodeURIComponent(volume.name)}"
					>{t('storage.showVolume')}</a
				>
			</div>
		</section>
	{/each}
	{#if sp.checksHint.length > 0}<section
			class="notice-warn notice"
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

	{#if storage.status}
		<section class="use" aria-labelledby="use-title">
			<div class="use-head">
				<h2 class="use-title" id="use-title">
					{#if total > 0}{t('stg.usedOf', {
							used: formatDiskBytes(used),
							total: formatDiskBytes(total),
						})}{:else}{t('storage.noVolumes')}{/if}
				</h2>
				{#if volumes.length}
					<span class="state {problems ? 'error' : working ? 'warn' : 'ok'}"
						><Icon name={problems || working ? 'warning' : 'check'} size={15} />{problems
							? problems === 1
								? t('stg.problemsOne')
								: t('stg.problems', { count: problems })
							: working
								? t('stg.working', { count: working })
								: t('stg.allHealthy')}</span
					>
				{/if}
			</div>
			{#if total > 0}
				<div
					class="bar"
					role="img"
					aria-label={t('stg.usedOf', {
						used: formatDiskBytes(used),
						total: formatDiskBytes(total),
					})}
				>
					{#each mounted as volume, index (volume.name)}<i
							style:width="{(volume.usedBytes / total) * 100}%"
							style:background={colorOf(index)}
						></i>{/each}
				</div>
				<ul class="legend">
					{#each mounted as volume, index (volume.name)}
						<li>
							<i style:background={colorOf(index)} aria-hidden="true"></i>{volume.name}
							{formatDiskBytes(volume.usedBytes)}
						</li>
					{/each}
					<li>
						<i class="free" aria-hidden="true"></i>{t('stg.free', {
							free: formatDiskBytes(Math.max(0, total - used)),
						})}
					</li>
				</ul>
			{/if}
		</section>

		<SettingGroup title={t('desktop.side.volumes')} id="overview-volumes">
			{#each volumes as volume, index (volume.name)}
				{@const state = volumeState(volume)}
				<a class="srow row-link" href="/storage/volumes#volume-{encodeURIComponent(volume.name)}">
					<span class="srow-head">
						<span class="tile" style:--tile={colorOf(index)} aria-hidden="true"
							><Icon name="disk" size={19} fill /></span
						>
						<span class="srow-text">
							<span class="srow-title">{volume.name}</span>
							<span class="srow-desc">{volumeLine(volume)}</span>
							{#if volume.sync || (volume.mounted && volume.sizeBytes > 0)}
								{@const share = volume.sync
									? volume.sync.percent / 100
									: volume.usedBytes / volume.sizeBytes}
								<span class="row-bar" aria-hidden="true"
									><i style:width="{Math.min(100, share * 100)}%" style:background={colorOf(index)}
									></i></span
								>
							{/if}
						</span>
						<span class="state {state.tone}"
							><Icon name={toneIcon[state.tone]} size={15} />{state.text}</span
						>
						<span class="srow-chev" aria-hidden="true"><Icon name="chevronRight" size={16} /></span>
					</span>
				</a>
			{:else}
				<p class="empty">{t('storage.noVolumes')}</p>
			{/each}
		</SettingGroup>

		<SettingGroup title={t('desktop.side.disks')} id="overview-disks">
			{#each disks as disk (disk.name)}
				{@const state = diskState(disk)}
				<a class="srow row-link" href="/storage/disks#disk-{encodeURIComponent(disk.name)}">
					<span class="srow-head">
						<span class="tile grey" aria-hidden="true"><Icon name="drives" size={19} fill /></span>
						<span class="srow-text">
							<span class="srow-title">{diskTitle(disk)}</span>
							<span class="srow-desc">{diskLine(disk)}</span>
						</span>
						<span class="state {state.tone}"
							>{#if state.tone}<Icon name={toneIcon[state.tone]} size={15} />{/if}{state.text}</span
						>
						<span class="srow-chev" aria-hidden="true"><Icon name="chevronRight" size={16} /></span>
					</span>
				</a>
			{:else}
				<p class="empty">{t('storage.noDisks')}</p>
			{/each}
		</SettingGroup>

		<SettingGroup title={t('stg.more')} id="overview-more">
			<SettingRow
				href="/storage/sleep"
				icon="moon"
				title={t('desktop.side.sleep')}
				desc={sleepers.length
					? sleepCount(sleepers.filter((disk) => disk.state === 'asleep').length, sleepers.length)
					: t('stg.sleepDesc')}
			/>
			<SettingRow
				href="/storage/checks"
				icon="activity"
				title={t('desktop.side.checks')}
				desc={t('stg.checksDesc')}
			/>
			<SettingRow
				href="/storage/cache"
				icon="zap"
				title={t('desktop.side.cache')}
				desc={cached
					? t('stg.cacheOn', {
							count: cached,
							total: volumes.filter((v) => v.filesystem !== 'btrfs').length,
						})
					: t('stg.cacheOff')}
			/>
			<SettingRow
				href="/storage/import"
				icon="refresh"
				title={t('desktop.side.adoptReplace')}
				desc={t('stg.adoptDesc')}
			/>
		</SettingGroup>
	{/if}
</div>

{#if creating && admin}
	<CreateVolumeDialog
		{disks}
		taken={volumes.map((volume) => volume.name)}
		onclose={() => (creating = false)}
		ondone={() => {
			creating = false;
			refreshStorage();
		}}
	/>
{/if}
{#if formatDrive && admin}
	<DriveFormatDialog onclose={() => (formatDrive = false)} onformatted={refreshStorage} />
{/if}

<style>
	.overview {
		display: flex;
		flex-direction: column;
		gap: var(--space-5);
		width: 100%;
		max-width: 1100px;
		min-width: 0;
	}
	.notice {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.notice p {
		margin: 0;
	}
	.row-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2-5);
	}
	.use {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		padding: var(--space-4);
		border-radius: var(--ios-radius, 20px);
		background: var(--ios-row, var(--surface));
	}
	.use-head {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: var(--space-2) var(--space-3);
	}
	.use-title {
		margin: 0;
		font-size: var(--text-lg);
		font-weight: 700;
	}
	.bar {
		display: flex;
		height: 10px;
		border-radius: 5px;
		overflow: hidden;
		background: var(--track, color-mix(in srgb, var(--text) 12%, transparent));
	}
	.bar i {
		display: block;
		height: 100%;
	}
	.legend {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1-5) var(--space-4);
		margin: 0;
		padding: 0;
		list-style: none;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.legend li {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
	}
	.legend i {
		width: 9px;
		height: 9px;
		border-radius: 3px;
	}
	.legend i.free {
		background: color-mix(in srgb, var(--text) 18%, transparent);
	}
	.state {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
		flex: none;
		color: var(--muted);
		font-size: var(--text-sm);
		text-align: end;
	}
	.state.ok {
		color: var(--ok-text);
	}
	.state.warn {
		color: var(--warn-text);
	}
	.state.error {
		color: var(--error-text, var(--warn-text));
	}
	.row-link {
		text-decoration: none;
	}
	.row-link:hover {
		background: var(--srow-hover);
	}
	.row-link:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.tile {
		display: inline-grid;
		place-items: center;
		flex: none;
		width: 34px;
		height: 34px;
		border-radius: 9px;
		color: #fff;
		background-color: var(--tile, #8e8e93);
		background-image: linear-gradient(180deg, rgb(255 255 255 / 0.28), rgb(0 0 0 / 0.12));
	}
	.tile.grey {
		--tile: #8e8e93;
	}
	.row-bar {
		display: block;
		width: min(100%, 22rem);
		height: 5px;
		margin-top: var(--space-1-5);
		border-radius: 3px;
		overflow: hidden;
		background: color-mix(in srgb, var(--text) 12%, transparent);
	}
	.row-bar i {
		display: block;
		height: 100%;
	}
	.srow-chev {
		display: grid;
		color: var(--muted);
	}
	.empty {
		margin: 0;
		padding: var(--space-3) var(--space-4);
		border-radius: var(--ios-radius, 20px);
		background: var(--ios-row, var(--surface));
		color: var(--muted);
	}
	.muted {
		color: var(--muted);
	}
	@media (max-width: 639px) {
		.row-link .srow-head {
			flex-wrap: nowrap;
		}
		.row-link .state {
			max-width: 40%;
		}
	}
</style>
