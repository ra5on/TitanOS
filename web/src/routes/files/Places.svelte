<script lang="ts">
	import BackendDetail from '#lib/components/BackendDetail.svelte';
	import type { FileRoot, UsbDevice } from '#lib/api.ts';
	import type { Favorite } from '#lib/file-actions.ts';
	import Icon from '#lib/components/Icon.svelte';
	import { formatBytes, formatDiskBytes, formatDateTime } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import FolderTree from './FolderTree.svelte';
	import { backupFolder, type USBBackup } from './usb-backup.ts';
	import { notesLine } from '#lib/backup-notes.ts';
	import { placesInOrder, SECTION_KIND, sectionShown, sectionsInOrder } from '#lib/file-side.ts';

	type Props = {
		roots: FileRoot[];
		/** The place on screen; "" while the trash is open. */
		current: string;
		dir: string;
		showHidden: boolean;
		admin: boolean;
		usbDevices: UsbDevice[];
		usbBusy: string;
		usbLoadError: boolean;
		backups: USBBackup[];
		backupLoadError: boolean;
		backupProgressError: boolean;
		openingBackup: string;
		favorites: Favorite[];
		onopen: (root: string, path: string) => void;
		onusb: (device: UsbDevice, action: 'mount' | 'eject') => void;
		onbackup: (backup: USBBackup, restore: boolean) => void;
		onrefreshbackups: () => void;
		onmanagefavorites: () => void;
		onremovefavorite: (favorite: Favorite) => void;
		/** PLAN 69: the places are the side bar of the window (symbols, group headings like it). */
		windowed?: boolean;
		/** 1.43: the folders opened before, newest first (from the history of this page). */
		recent?: { root: string; path: string; label: string }[];
		/** 1.51 (PLAN 141): the account's order of sections and places, and what it hides. */
		sectionOrder?: string[];
		hidden?: string[];
	};
	let {
		roots,
		current,
		dir,
		showHidden,
		admin,
		usbDevices,
		usbBusy,
		usbLoadError,
		backups,
		backupLoadError,
		backupProgressError,
		openingBackup,
		favorites,
		onopen,
		onusb,
		onbackup,
		onrefreshbackups,
		onmanagefavorites,
		onremovefavorite,
		windowed = false,
		recent = [],
		sectionOrder = [],
		hidden = [],
	}: Props = $props();
	// 1.43 (draft files-desktop): "Zuletzt" and "Favoriten" are rows with a
	// coloured tile that unfold their folders; favorites start unfolded.
	let recentOpen = $state(false);
	// Open while there are favorites, until the row is toggled.
	let favoritesToggled = $state<boolean | null>(null);
	const favoritesOpen = $derived(favoritesToggled ?? favorites.length > 0);

	const kinds = ['share', 'volume', 'usb', 'stick'] as const;
	const unmounted = $derived(usbDevices.filter((device) => !device.mounted));
	const groupName = (kind: (typeof kinds)[number]) =>
		t(
			kind === 'share'
				? 'files.shares'
				: kind === 'volume'
					? 'files.volumes'
					: kind === 'usb'
						? 'files.usb'
						: 'files.stick',
		);
	const favoriteName = (favorite: Favorite) =>
		favorite.label ||
		favorite.path.split('/').at(-1) ||
		roots.find((r) => r.id === favorite.root)?.name ||
		favorite.root;
</script>

{#snippet recentBlock()}
	<div class="head-row">
		<button
			type="button"
			class="place tiled"
			aria-expanded={recentOpen}
			onclick={() => (recentOpen = !recentOpen)}
			><span class="tile blue" aria-hidden="true"><Icon name="clock" size={17} fill /></span><span
				class="place-name">{t('files.side.recent')}</span
			><Icon name={recentOpen ? 'chevronDown' : 'chevronRight'} size={13} /></button
		>
	</div>
	{#if recentOpen}
		<div class="sub">
			{#each recent as item (`${item.root}\n${item.path}`)}
				<button type="button" class="place" onclick={() => onopen(item.root, item.path)}
					><Icon name="folder" size={16} /><span class="place-name">{item.label}</span></button
				>
			{:else}<span class="note">{t('files.side.recentEmpty')}</span>{/each}
		</div>
	{/if}
{/snippet}
{#snippet favoritesBlock()}
	<div class="head-row">
		<button
			type="button"
			class="place tiled"
			aria-expanded={favoritesOpen}
			onclick={() => (favoritesToggled = !favoritesOpen)}
			><span class="tile yellow" aria-hidden="true"><Icon name="star" size={17} fill /></span><span
				class="place-name">{t('files.favorites')}</span
			><Icon name={favoritesOpen ? 'chevronDown' : 'chevronRight'} size={13} /></button
		>
		{#if favorites.length}<button
				type="button"
				class="icon"
				aria-label={t('files.manageFavorites')}
				title={t('files.manageFavorites')}
				onclick={onmanagefavorites}><Icon name="edit" size={14} /></button
			>{/if}
	</div>
	{#if favoritesOpen}
		<div class="sub">
			{#each favorites as favorite (`${favorite.root}/${favorite.path}`)}
				<div class="favorite-row">
					<button
						type="button"
						class="place"
						class:current={current === favorite.root && dir === favorite.path}
						title={`${roots.find((r) => r.id === favorite.root)?.name}/${favorite.path}`}
						onclick={() => onopen(favorite.root, favorite.path)}
					>
						<Icon name="star" size={16} /><span class="place-name">{favoriteName(favorite)}</span>
					</button>
					<button
						type="button"
						class="icon remove"
						aria-label={t('files.removeFavorite', { name: favorite.path || favorite.root })}
						onclick={() => onremovefavorite(favorite)}><Icon name="close" size={14} /></button
					>
				</div>
			{:else}<span class="note">{t('files.side.favoritesEmpty')}</span>{/each}
		</div>
	{/if}
{/snippet}
{#snippet kindBlock(kind: (typeof kinds)[number])}
	{@const list = placesInOrder(roots, sectionOrder, hidden).filter(
		(candidate) => candidate.kind === kind,
	)}
	{#if list.length > 0}
		{#snippet placesList()}
			{#each list as place (place.id)}
				<FolderTree
					readOnly={!place.writable && kind !== 'stick'}
					icon={kind === 'share' ? 'folder' : 'disk'}
					tile={kind === 'share' ? 'blue' : kind === 'usb' ? 'teal' : 'grey'}
					detail={kind !== 'share' &&
					kind !== 'stick' &&
					place.id !== current &&
					place.totalBytes > 0
						? t('files.free', {
								free: formatDiskBytes(place.freeBytes),
								total: formatDiskBytes(place.totalBytes),
							})
						: undefined}
					root={place.id}
					name={place.name}
					currentRoot={current}
					currentPath={dir}
					{showHidden}
					{onopen}
				/>
				{#if place.id === current && kind !== 'stick'}
					{@const used =
						place.totalBytes > 0
							? Math.min(100, Math.max(0, (1 - place.freeBytes / place.totalBytes) * 100))
							: 0}
					<div class="space" class:full={used >= 90}>
						<div class="bar" aria-hidden="true"><span style:width="{used}%"></span></div>
						<span
							>{t('files.free', {
								free: formatDiskBytes(place.freeBytes),
								total: formatDiskBytes(place.totalBytes),
							})}</span
						>
					</div>
				{/if}
				{#if kind === 'usb'}
					{@const device = usbDevices.find((d) => d.root === place.id)}
					{#if device?.readOnly}<span class="note">{t('files.driveReadOnly')}</span>{/if}
					{#if device}<button
							type="button"
							class="chip-btn eject"
							disabled={usbBusy === device.id}
							onclick={() => onusb(device, 'eject')}>{t('files.eject')}</button
						>{/if}
				{/if}
			{/each}
		{/snippet}
		{#if kind === 'volume'}
			<details class="advanced" open={roots.find((r) => r.id === current)?.kind === 'volume'}>
				<summary
					>{t('files.advancedAccess')}<span class="summary-note"
						>{t('files.volumes')} · {t('files.adminOnly')}</span
					></summary
				>
				{@render placesList()}
			</details>
		{:else}
			<span class="group"
				>{groupName(kind)}{kind === 'share' ? '' : ` · ${t('files.adminOnly')}`}</span
			>
			{@render placesList()}
		{/if}
	{/if}
{/snippet}
{#snippet usbExtras()}
	{#if admin && unmounted.length > 0}
		<span class="group">{t('files.usbPlugged')}</span>
		{#each unmounted as device (device.id)}
			<div class="usb">
				<Icon name="disk" size={16} />
				<span class="drive-description"
					><span class="place-name" title={device.name}>{device.name}</span><span
						class="drive-details mono"
						>{device.fsType}{#if device.transport}
							· {device.transport.toUpperCase()}{/if}{#if device.size > 0}
							· {formatDiskBytes(device.size)}{/if}</span
					></span
				>
				{#if device.busy}<span class="chip">{t('files.driveBusy')}</span>
				{:else if device.supported}
					<button
						type="button"
						class="chip-btn"
						disabled={usbBusy === device.id}
						onclick={() => onusb(device, 'mount')}>{t('files.mount')}</button
					>
				{:else}
					<span class="chip">{t('files.usbUnsupported')}</span>
				{/if}
			</div>
		{/each}
	{/if}

	<!-- USB backups only take room when there are some; setting them up happens under Settings. -->
	{#if admin && (backups.length > 0 || backupLoadError)}
		<div class="group-head">
			<span class="group">{t('files.usbBackups')}</span>
			<button
				type="button"
				class="icon"
				aria-label={t('files.usbBackupRefresh')}
				title={t('files.usbBackupRefresh')}
				onclick={onrefreshbackups}><Icon name="refresh" size={14} /></button
			>
		</div>
		{#each backups as backup (backup.job.id)}
			{@const drive = usbDevices.find((device) => device.id === backup.job.destination.deviceId)}
			<div class="backup">
				<button
					type="button"
					class="place"
					class:current={drive?.root === current && dir === backupFolder(backup)}
					disabled={!drive?.supported || openingBackup !== ''}
					onclick={() => onbackup(backup, false)}
				>
					<Icon name="disk" size={16} /><span class="place-name">{backup.job.id}</span>
				</button>
				<div class="backup-details">
					<span class="mono backup-path">/{backupFolder(backup)}</span>
					<span>
						{drive
							? drive.supported
								? drive.mounted
									? drive.name
									: t('files.usbBackupMount', { name: drive.name })
								: t('files.usbUnsupported')
							: t(
									usbLoadError ? 'files.usbDeviceLoadFailed' : 'files.usbBackupOffline',
								)}{#if drive?.mounted && Number.isFinite(drive.freeBytes)}
							· <span>{t('files.backupFree', { size: formatDiskBytes(drive.freeBytes) })}</span
							>{/if}
					</span>
					{#if backupProgressError}<span>{t('files.backupProgressStale')}</span>
					{:else if backup.state?.running}
						<span role="status">{t('files.backupRunning')}</span>
						<progress
							max="100"
							value={backup.state.bytesTotal > 0
								? Math.min(100, Math.max(0, backup.state.percent))
								: undefined}
							aria-label={t('files.backupRunning')}
						></progress>
						<span class="mono"
							>{backup.state.bytesTotal > 0
								? t('files.backupBytes', {
										done: formatBytes(backup.state.bytesDone),
										total: formatBytes(backup.state.bytesTotal),
									})
								: t('files.backupCounting')}</span
						>
					{:else if backup.state?.lastError}<span class="backup-error"
							>{t('files.backupFailed')}<BackendDetail text={backup.state.lastError} /></span
						>
					{:else}<span
							>{t('files.backupLastOK', {
								time: backup.state?.lastOK
									? formatDateTime(new Date(backup.state.lastOK))
									: t('files.backupNever'),
							})}</span
						>{/if}
					{#if backup.state && notesLine(backup.state)}<span>{notesLine(backup.state)}</span>{/if}
					{#if !backup.state?.running && backup.state?.skipped && !backup.state.problems?.length}<span
							>{t('backup.skipped', { n: backup.state.skipped })}</span
						>{/if}
					<button
						type="button"
						class="chip-btn"
						disabled={!drive?.supported || openingBackup !== '' || backup.state?.running}
						onclick={() => onbackup(backup, true)}>{t('files.restoreBackup')}</button
					>
				</div>
			</div>
		{/each}
		{#if backupLoadError}<span class="note" role="alert">{t('files.usbBackupLoadFailed')}</span
			>{/if}
		<a class="note link" href="/settings/backups/data">{t('files.usbBackupSettings')}</a>
	{/if}
{/snippet}

<!-- 1.51 (PLAN 141): the sections in the account's order; each one, and each
     share and volume, can be switched off under Einstellungen › Dateien. -->
{#each sectionsInOrder(sectionOrder) as section (section)}
	{#if sectionShown(section, hidden)}
		{#if section === 'recent'}{@render recentBlock()}
		{:else if section === 'favorites'}{@render favoritesBlock()}
		{:else if section === 'usb'}{@render kindBlock('usb')}{@render usbExtras()}
		{:else if SECTION_KIND[section]}{@render kindBlock(
				SECTION_KIND[section] as (typeof kinds)[number],
			)}
		{/if}
	{/if}
{/each}

<style>
	.group {
		display: block;
		padding: var(--space-2-5) var(--space-2-5) var(--space-1);
		font-size: var(--text-sm);
		color: var(--muted);
	}
	.group-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding-right: var(--space-1);
	}
	.icon {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 28px;
		height: 28px;
		margin-top: var(--space-1-5);
		padding: 0;
		background: transparent;
		border: 0;
		border-radius: var(--radius-ctl);
		color: var(--muted);
		cursor: pointer;
	}
	.icon:hover {
		background: var(--chip);
		color: var(--text);
	}
	.place {
		display: flex;
		align-items: center;
		gap: var(--space-2-5);
		width: 100%;
		min-height: 38px;
		padding: 0 var(--space-2-5);
		background: transparent;
		border: 0;
		border-radius: var(--radius-ctl);
		color: var(--muted);
		font: inherit;
		font-size: var(--text-md);
		text-align: left;
		cursor: pointer;
	}
	.place:hover,
	.place.current {
		background: var(--chip);
		color: var(--text);
	}
	.place:disabled {
		opacity: 0.6;
		cursor: default;
	}
	.head-row {
		display: flex;
		align-items: center;
		min-width: 0;
	}
	.head-row .icon {
		margin-top: 0;
		flex: none;
	}
	.place.tiled {
		min-height: 42px;
		padding: var(--space-1-5) var(--space-2);
		color: var(--text);
	}
	.place.tiled > :global(svg) {
		color: var(--muted);
	}
	.tile {
		display: inline-grid;
		place-items: center;
		flex: none;
		width: 28px;
		height: 28px;
		border-radius: 8px;
		color: #fff;
		background-image: linear-gradient(180deg, rgb(255 255 255 / 0.28), rgb(0 0 0 / 0.12));
		box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.3);
	}
	.tile.blue {
		background-color: #2f7ff0;
	}
	.tile.yellow {
		background-color: #e9a820;
	}
	.sub {
		display: flex;
		flex-direction: column;
		margin-left: 22px;
	}
	.sub .note {
		color: var(--muted);
		font-size: var(--text-sm);
		overflow-wrap: break-word;
	}
	.place-name {
		flex: 1 1 auto;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.favorite-row {
		display: flex;
		align-items: center;
		min-width: 0;
	}
	.favorite-row .remove {
		margin-top: 0;
		flex: none;
	}
	.advanced summary {
		padding: var(--space-2-5);
		cursor: pointer;
		font-size: var(--text-base);
		color: var(--text);
	}
	.summary-note {
		display: block;
		margin-left: 14px;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.space {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		margin: 2px var(--space-2-5) var(--space-2) 34px;
		font-size: var(--text-sm);
		color: var(--muted);
	}
	.bar {
		height: 6px;
		overflow: hidden;
		background: var(--track);
		border-radius: var(--radius-bar);
	}
	.bar span {
		display: block;
		height: 100%;
		background: var(--accent);
		border-radius: inherit;
	}
	.space.full .bar span {
		background: var(--warn-text);
	}
	.chip-btn {
		align-self: flex-start;
		background: var(--chip);
		border: 0;
		border-radius: var(--radius-ctl);
		color: var(--text);
		cursor: pointer;
		font: inherit;
		font-size: var(--text-sm);
		padding: 0.25rem 0.6rem;
	}
	.chip-btn:disabled {
		opacity: 0.6;
		cursor: default;
	}
	.eject {
		align-self: flex-end;
		margin: -4px var(--space-2-5) var(--space-1);
	}
	/* The name keeps a readable width; the button goes below it in a narrow sidebar. */
	.drive-description {
		flex: 1 1 7rem;
		min-width: 0;
	}
	.drive-description .place-name {
		display: block;
	}
	.drive-details {
		display: block;
		font-size: var(--text-xs);
		overflow-wrap: anywhere;
	}
	.usb {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2-5);
		min-height: 38px;
		padding: 0 var(--space-2-5);
		color: var(--muted);
		font-size: var(--text-md);
	}
	.backup-details {
		display: flex;
		flex-direction: column;
		gap: 3px;
		padding: 0 var(--space-2-5) var(--space-2) 36px;
		font-size: var(--text-sm);
		color: var(--muted);
	}
	.backup-details progress {
		width: 100%;
		height: 6px;
		accent-color: var(--accent);
	}
	.backup-path {
		overflow-wrap: anywhere;
	}
	.backup-error {
		color: var(--error-text);
		overflow-wrap: anywhere;
	}
	.note {
		padding: var(--space-1) var(--space-2-5);
		font-size: var(--text-base);
	}
	.link {
		color: var(--accent);
	}
</style>
