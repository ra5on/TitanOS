<script lang="ts">
	// 1.44 (§127, owner 28.11.2026: "was einfacher gebaut werden muss bei
	// Speicher, der Ruhezustand für die Platten"): the sleep of the disks on
	// one page instead of a dialog and two editors in the details. On top the
	// default for every HDD (on/off and the time with − / +), then how many
	// sleep now and what woke them last, per volume its disks with their
	// state and the volume's own value, a disk's own value by tapping it,
	// and the list "Was hat geweckt?". Every change is saved at once with the
	// same request as before (disk > volume > default, docs/DISK-SLEEP.md).
	import { onMount } from 'svelte';
	import {
		api,
		type DiskSleepDisk,
		type DiskSleepStatus,
		type DiskSleepUnavailable,
		type DiskWake,
	} from '#lib/api.ts';
	import BackendDetail from '#lib/components/BackendDetail.svelte';
	import Dropdown from '#lib/components/Dropdown.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import Stepper from '#lib/components/Stepper.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { formatDiskBytes } from '#lib/format.ts';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { poll } from '#lib/poll.ts';
	import { session } from '#lib/session.svelte.ts';
	import { storage } from '#lib/storage.svelte.ts';
	import { SLEEP_MINUTES, sleepBody, stepSleep } from '../disk-sleep.ts';
	import {
		sleepCount,
		sleepListed,
		sleepSince,
		wakeCausesText,
		wakeHints,
		wakeTime,
		type WakeHint,
	} from '../sleep-view.ts';

	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));
	let status = $state<DiskSleepStatus | undefined>(storage.status?.diskSleep);
	let loadError = $state('');
	let saving = $state(false);
	let saved = $state(false);
	let error = $state('');

	onMount(() =>
		poll(
			async () => {
				try {
					status = await api.get<DiskSleepStatus>('/storage/disk-sleep');
					loadError = '';
				} catch (err) {
					loadError = apiErrorText(err);
				}
			},
			{ interval: 10000 },
		),
	);

	const listed = $derived(sleepListed(status));
	// A link to a volume or disk (#sleep-volume-…, from the details or the
	// list) brings it into view once the disks are listed, and marks it.
	let marked = $state('');
	$effect(() => {
		if (!listed || marked) return;
		let id = '';
		try {
			id = decodeURIComponent(location.hash.slice(1));
		} catch {
			return;
		}
		if (!id.startsWith('sleep-')) return;
		marked = id;
		requestAnimationFrame(() => document.getElementById(id)?.scrollIntoView({ block: 'center' }));
	});
	const disks = $derived(status?.diskStatus ?? []);
	const unavailable = $derived(status?.unavailable ?? []);
	const volumeNames = $derived(
		[
			...new Set([
				...(status?.volumeStatus ?? []).map((volume) => volume.name),
				...(storage.status?.volumes ?? []).map((volume) => volume.name),
			]),
		].filter((name) => (status?.volumeStatus ?? []).some((volume) => volume.name === name)),
	);
	const loose = $derived(disks.filter((disk) => !disk.volume));
	const looseOther = $derived(unavailable.filter((disk) => !disk.volume));
	const missing = $derived(
		(status?.missingVolumes?.length ?? 0) + (status?.missingDisks?.length ?? 0),
	);

	// The default: on with its time, or off (0). The time stays while off,
	// so switching on again brings it back.
	let lastMinutes = $state(30);
	let shownMinutes = $state<number | null>(null);
	const enabled = $derived((status?.idleMinutes ?? 0) > 0);
	$effect(() => {
		if (status && status.idleMinutes > 0) lastMinutes = status.idleMinutes;
	});
	const minutes = $derived(shownMinutes ?? (enabled ? (status?.idleMinutes ?? 30) : lastMinutes));
	const anyOwn = $derived(
		Object.keys(status?.volumes ?? {}).length + Object.keys(status?.disks ?? {}).length > 0,
	);

	async function save(change: Parameters<typeof sleepBody>[1]) {
		if (!status || !admin) return;
		saving = true;
		saved = false;
		error = '';
		try {
			const updated = await api.put<DiskSleepStatus>(
				'/storage/disk-sleep',
				sleepBody(status, change),
			);
			status = updated;
			if (storage.status) storage.status.diskSleep = updated;
			saved = true;
		} catch (err) {
			error = apiErrorText(err);
			// The switch shows the setting the NAS has again.
			const toggle = document.getElementById('sleep-enable') as HTMLInputElement | null;
			if (toggle) toggle.checked = enabled;
		} finally {
			saving = false;
			shownMinutes = null;
		}
	}
	// − and + in a row are one change: saved a moment after the last click.
	let timer: ReturnType<typeof setTimeout> | undefined;
	function step(up: boolean) {
		const next = stepSleep(minutes, up);
		shownMinutes = next;
		if (!enabled) {
			lastMinutes = next;
			shownMinutes = null;
			return;
		}
		clearTimeout(timer);
		timer = setTimeout(() => void save({ idleMinutes: next }), 700);
	}
	$effect(() => () => clearTimeout(timer));

	/** "Nach 30 Min.", "Nach 2 Std.", "Nie". */
	function after(value: number): string {
		if (value === 0) return t('sleep.never');
		return value < 60
			? t('sleep.afterMinutes', { count: value })
			: t('sleep.afterHours', { count: value / 60 });
	}
	const short = (value: number) =>
		value < 60 ? t('sleep.minutes', { count: value }) : t('sleep.hours', { count: value / 60 });

	// --- the state ------------------------------------------------------------
	const asleep = $derived(disks.filter((disk) => disk.state === 'asleep').length);
	type Woken = DiskWake & { disk: DiskSleepDisk };
	const wakes = $derived(
		disks
			.flatMap((disk) => (disk.wakes ?? []).map((wake) => ({ ...wake, disk })))
			.sort((a: Woken, b: Woken) => b.at.localeCompare(a.at))
			.slice(0, 20),
	);
	const hints = $derived([...new Set(disks.flatMap((disk) => wakeHints(disk)))] as WakeHint[]);
	const diskName = (disk: { model: string; name: string }) =>
		disk.model ? `${disk.model} · ${disk.name}` : disk.name;
	function stateLine(disk: DiskSleepDisk): string {
		const parts = [sleepSince(disk) ?? ''];
		if (disk.override !== null && disk.override !== undefined)
			parts.push(t('sleep.own', { value: after(disk.override) }));
		else if (disk.origin === 'volume')
			parts.push(t('sleep.fromVolume', { value: after(disk.effective) }));
		if (disk.wakesToday) parts.push(t('storage.wakeCountToday', { count: disk.wakesToday }));
		return parts.filter(Boolean).join(' · ');
	}
	function volumeValue(name: string): { label: string; own: number | null; sleepers: number } {
		const own = status?.volumes?.[name];
		const sleepers = disks.filter((disk) => disk.volume === name).length;
		if (sleepers === 0) return { label: t('sleep.onlySsd'), own: own ?? null, sleepers };
		return {
			label: own === undefined ? t('sleep.likeDefault') : after(own),
			own: own ?? null,
			sleepers,
		};
	}
	const reason = (disk: DiskSleepUnavailable) => t(`storage.sleepReason.${disk.reason}`);
</script>

<PageHead title={t('sleep.title')} />

{#snippet choices(
	current: number | null,
	inherit: string,
	pick: (value: number | null) => void,
	close: () => void,
)}
	{#each [null, 0, ...SLEEP_MINUTES] as value (String(value))}
		<button
			type="button"
			role="menuitemradio"
			aria-checked={current === value}
			onclick={() => {
				close();
				if (current !== value) pick(value);
			}}
			><span class="menu-check" aria-hidden="true"
				>{#if current === value}<Icon name="check" size={15} />{/if}</span
			><span>{value === null ? inherit : after(value)}</span></button
		>
	{/each}
{/snippet}

{#snippet diskRow(disk: DiskSleepDisk, inherit: string)}
	{@const own = disk.override ?? null}
	{#snippet inner()}
		<span class="disk-text">
			<span class="disk-name">{diskName(disk)}</span>
			{#if stateLine(disk)}<span class="disk-sub">{stateLine(disk)}</span>{/if}
			{#if disk.error}<span class="disk-sub bad"
					><Icon name="warning" size={13} />{t('storage.sleepStandbyFailed')}</span
				>{/if}
			{#if !disk.id}<span class="disk-sub">{t('storage.sleepNoIdentity')}</span>{/if}
		</span>
		{#if disk.state === 'asleep'}<span class="state asleep"
				><Icon name="moon" size={15} fill />{t('sleep.asleep')}</span
			>{:else}<span class="state awake"><Icon name="sun" size={15} fill />{t('sleep.awake')}</span
			>{/if}
	{/snippet}
	{#if admin && disk.id}
		<div
			class="disk-line"
			class:marked={marked === `sleep-disk-${disk.name}`}
			id="sleep-disk-{disk.name}"
		>
			<Dropdown
				label={t('sleep.diskLabel', {
					disk: diskName(disk),
					state: disk.state === 'asleep' ? t('sleep.asleep') : t('sleep.awake'),
					value: own === null ? inherit : after(own),
				})}
				buttonClass="disk-btn"
				disabled={saving || !status?.available}
				trigger={inner}
			>
				{#snippet children(close)}
					<p class="menu-head">{t('sleep.diskOwn', { disk: diskName(disk) })}</p>
					{@render choices(own, inherit, (value) => save({ disk: [disk.id, value] }), close)}
				{/snippet}
			</Dropdown>
		</div>
	{:else}
		<div
			class="disk-line plain-line"
			class:marked={marked === `sleep-disk-${disk.name}`}
			id="sleep-disk-{disk.name}"
		>
			{@render inner()}
		</div>
	{/if}
{/snippet}

{#snippet otherRow(disk: DiskSleepUnavailable)}
	<div class="disk-line plain-line">
		<span class="disk-text">
			<span class="disk-name">{diskName(disk)}</span>
			<span class="disk-sub">{reason(disk)} · {formatDiskBytes(disk.sizeBytes)}</span>
		</span>
		<span class="state other"
			><Icon name="zap" size={15} />{disk.reason === 'ssd' || disk.reason === 'nvme'
				? 'SSD'
				: t('sleep.never')}</span
		>
	</div>
{/snippet}

<div class="sleep-page">
	{#if loadError && !status}<p class="notice-error" role="alert">{loadError}</p>{/if}
	{#if status && !status.available}<p class="notice-error" role="alert">
			{t('storage.sleepUnavailable')}
		</p>{/if}

	<SettingGroup id="sleep-default">
		<SettingRow title={t('sleep.enable')} desc={t('sleep.enableDesc')} for="sleep-enable">
			{#snippet control()}<input
					id="sleep-enable"
					type="checkbox"
					role="switch"
					class="switch"
					checked={enabled}
					disabled={!admin || saving || !status?.available}
					onchange={(event) =>
						void save({ idleMinutes: event.currentTarget.checked ? lastMinutes : 0 })}
				/>{/snippet}
		</SettingRow>
		<SettingRow title={t('sleep.after')} desc={t('sleep.afterDesc')}>
			{#snippet control()}<Stepper
					label={t('sleep.after')}
					value={short(minutes)}
					disabled={!admin || !status?.available}
					canDown={minutes > SLEEP_MINUTES[0]}
					canUp={minutes < SLEEP_MINUTES.at(-1)!}
					ondown={() => step(false)}
					onup={() => step(true)}
				/>{/snippet}
		</SettingRow>
	</SettingGroup>
	<p class="note">
		{t('sleep.note')}{#if !enabled && anyOwn}{' '}{t('sleep.offOwn')}{/if}
	</p>
	<p class="save-state" role="status">
		{#if saving}{t('vmhw.saving')}{:else if saved}{t('storage.sleepSaved')}{/if}
	</p>
	{#if error}<p class="notice-error" role="alert">{error}</p>{/if}

	{#if listed}
		<div class="summary">
			<span class="sum-tile" aria-hidden="true"><Icon name="moon" size={26} fill /></span>
			<div class="sum-text">
				<strong
					>{disks.length === 0
						? t('storage.sleepNoDisks')
						: sleepCount(asleep, disks.length)}</strong
				>
				{#if wakes[0]}<span
						>{t('sleep.lastWake', {
							time: wakeTime(wakes[0].at),
							cause: wakeCausesText(wakes[0]),
						})}</span
					>{/if}
			</div>
		</div>

		{#each volumeNames as name (name)}
			{@const value = volumeValue(name)}
			{@const members = disks.filter((disk) => disk.volume === name)}
			{@const others = unavailable.filter((disk) => disk.volume === name)}
			<section
				class="vol"
				class:marked={marked === `sleep-volume-${name}`}
				id="sleep-volume-{name}"
				aria-labelledby="sleep-volume-{name}-title"
			>
				<div class="vol-head">
					<h2 class="vol-title" id="sleep-volume-{name}-title">
						{t('sleep.volume', { volume: name })}
					</h2>
					{#if admin && value.sleepers > 0}
						<Dropdown
							label={t('sleep.volumeLabel', { volume: name, value: value.label })}
							buttonClass="value-btn"
							align="right"
							disabled={saving || !status?.available}
						>
							{#snippet trigger()}<span>{value.label}</span><Icon
									name="chevronRight"
									size={14}
								/>{/snippet}
							{#snippet children(close)}
								<p class="menu-head">{t('sleep.volumeOwn', { volume: name })}</p>
								{@render choices(
									value.own,
									t('sleep.likeDefault'),
									(minutes) => save({ volume: [name, minutes] }),
									close,
								)}
							{/snippet}
						</Dropdown>
					{:else}<span class="value-text">{value.label}</span>{/if}
				</div>
				<div class="rows">
					{#each members as disk (disk.name)}{@render diskRow(disk, t('sleep.likeVolume'))}{/each}
					{#each others as disk (disk.name)}{@render otherRow(disk)}{/each}
					{#if members.length === 0 && others.length === 0}<p class="disk-line plain-line muted">
							{t('sleep.noDisks')}
						</p>{/if}
				</div>
			</section>
		{/each}

		{#if loose.length || looseOther.length}
			<section class="vol" aria-labelledby="sleep-loose-title">
				<div class="vol-head">
					<h2 class="vol-title" id="sleep-loose-title">{t('sleep.loose')}</h2>
					<span class="value-text">{t('sleep.likeDefault')}</span>
				</div>
				<div class="rows">
					{#each loose as disk (disk.name)}{@render diskRow(disk, t('sleep.likeDefault'))}{/each}
					{#each looseOther as disk (disk.name)}{@render otherRow(disk)}{/each}
				</div>
			</section>
		{/if}
		<p class="note">{t('storage.sleepRaidNote')}</p>
		{#if missing > 0}<p class="notice-warn">{t('storage.sleepMissing', { count: missing })}</p>{/if}

		<section class="vol" aria-labelledby="sleep-wakes-title">
			<div class="vol-head">
				<h2 class="vol-title" id="sleep-wakes-title">{t('sleep.wakes')}</h2>
			</div>
			<div class="rows">
				{#each wakes as wake, index (index)}
					<div class="disk-line plain-line wake">
						<span class="when">{wakeTime(wake.at)}</span>
						<span class="disk-text">
							<span class="disk-name">{wakeCausesText(wake)}</span>
							<span class="disk-sub">{diskName(wake.disk)}</span>
						</span>
					</div>
				{:else}
					<p class="disk-line plain-line muted">{t('sleep.noWakes')}</p>
				{/each}
			</div>
		</section>
		{#each hints as hint (hint)}
			<p class="note">
				{#if hint === 'systemData'}{t('storage.wakeHint.systemData')}
					<a href="/settings/systemdata">{t('storage.wakeHint.systemDataLink')}</a>
				{:else if hint === 'likely'}{t('storage.wakeHint.likely')}
				{:else}{t('storage.wakeHint.unknown')}{/if}
			</p>
		{/each}
	{:else if status}
		<p class="note">{t('sleep.notListed')}</p>
	{/if}

	{#if status?.errors.length}
		<div class="notice-error" role="alert">
			<p>{t('storage.sleepFailed')}</p>
			{#each status.errors as problem (problem.disk)}<p>
					<strong class="mono">{problem.disk}</strong><BackendDetail text={problem.message} />
				</p>{/each}
		</div>
	{/if}
	<p class="note">{t('storage.sleepDetails')}</p>
</div>

<style>
	.sleep-page {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		width: 100%;
		max-width: 980px;
		min-width: 0;
	}
	.note {
		margin: calc(var(--space-2) * -1) var(--space-4) 0;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.save-state {
		margin: 0 var(--space-4);
		min-height: 0;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.save-state:empty {
		display: none;
	}
	.summary {
		display: flex;
		align-items: center;
		gap: var(--space-4);
		padding: var(--space-4);
		border-radius: var(--ios-radius, 20px);
		background: var(--ios-row, var(--surface));
	}
	.sum-tile {
		display: grid;
		place-items: center;
		flex: none;
		width: 52px;
		height: 52px;
		border-radius: 14px;
		color: #fff;
		background: linear-gradient(160deg, #7d7aff, #5e5ce6);
		box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.3);
	}
	.sum-text {
		display: flex;
		flex-direction: column;
		gap: 2px;
		min-width: 0;
	}
	.sum-text strong {
		font-size: var(--text-lg);
	}
	.sum-text span {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.vol {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
	}
	.vol-head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-1) var(--space-3);
		padding: 0 var(--space-4);
	}
	.vol-title {
		margin: 0;
		color: var(--muted);
		font-size: var(--text-sm);
		font-weight: 500;
	}
	.value-text {
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.vol-head :global(.btn.value-btn) {
		min-height: 0;
		height: auto;
		padding: 2px 0;
		border: 0;
		border-radius: 6px;
		background: none;
		box-shadow: none;
		color: color-mix(in srgb, var(--accent) 78%, var(--text));
		font-size: var(--text-sm);
		gap: 2px;
	}
	.vol-head :global(.btn.value-btn:hover) {
		background: none;
		text-decoration: underline;
	}
	.rows {
		display: flex;
		flex-direction: column;
		border-radius: var(--ios-radius, 20px);
		background: var(--ios-row, var(--surface));
		overflow: hidden;
	}
	.disk-line {
		position: relative;
	}
	/* Reached by a link: a quiet tint, the row's name says which it is. */
	.disk-line.marked,
	.vol.marked .rows {
		background: color-mix(in srgb, var(--accent) 10%, transparent);
	}
	.disk-line + .disk-line::before {
		content: '';
		position: absolute;
		top: 0;
		left: var(--space-4);
		right: 0;
		border-top: 1px solid var(--ios-sep, var(--border));
		pointer-events: none;
	}
	.plain-line,
	.disk-line :global(.btn.disk-btn) {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		width: 100%;
		min-height: 60px;
		margin: 0;
		padding: var(--space-2-5) var(--space-4);
		border: 0;
		border-radius: 0;
		background: none;
		box-shadow: none;
		color: var(--text);
		font: inherit;
		font-weight: 400;
		text-align: start;
	}
	.disk-line :global(.dropdown) {
		width: 100%;
	}
	.disk-line :global(.btn.disk-btn:hover:not(:disabled)) {
		background: var(--ios-row-hover, var(--surface));
	}
	.disk-line :global(.btn.disk-btn:focus-visible) {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.disk-text {
		display: flex;
		flex-direction: column;
		gap: 2px;
		flex: 1;
		min-width: 0;
	}
	.disk-name {
		font-weight: 500;
		overflow-wrap: break-word;
	}
	.disk-sub {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		color: var(--muted);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.disk-sub.bad {
		color: var(--error-text, var(--warn-text));
	}
	.state {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
		flex: none;
		font-size: var(--text-sm);
		white-space: nowrap;
	}
	.state.asleep {
		color: var(--sleep-text, color-mix(in srgb, #7d7aff 50%, var(--text)));
	}
	.state.awake {
		color: var(--ok-text);
	}
	.state.other {
		color: var(--muted);
	}
	.wake .when {
		flex: none;
		width: 7.5rem;
		color: var(--muted);
		font-variant-numeric: tabular-nums;
	}
	.muted {
		color: var(--muted);
	}
	.mono {
		font-family: var(--font-mono);
	}
	:global(.dropdown-panel) .menu-head {
		margin: 0;
		padding: var(--space-1-5) var(--space-2-5);
		color: var(--muted);
		font-size: var(--text-sm);
	}
	:global(.dropdown-panel) .menu-check {
		display: inline-grid;
		place-items: center;
		width: 16px;
		flex: none;
	}
	@media (max-width: 520px) {
		.wake {
			flex-wrap: wrap;
		}
		.wake .when {
			width: auto;
		}
	}
</style>
