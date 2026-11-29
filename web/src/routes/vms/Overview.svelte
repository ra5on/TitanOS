<script lang="ts">
	// The settings of a VM and its tab "Zeitplan". 1.44 (§127): "Übersicht"
	// and "Hardware" are one page – power, start and network in their rows,
	// everything else (load, address and guest agent, disks and CD drive,
	// connection of the disk, processor, devices, folders, snapshots,
	// schedule, all settings) under "Erweitert". The CD drive can be changed
	// also while the VM runs.
	import { poll } from '#lib/poll.ts';
	import { api, ApiError, type Hardware, type Volume, type VM, type VMStatus } from '#lib/api.ts';
	import VmHardware from './VmHardware.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import SettingSub from '#lib/components/settings/SettingSub.svelte';
	import Segments from '#lib/components/Segments.svelte';
	import type { NASNetwork } from '#lib/network.ts';
	import Sparkline from '#lib/components/Sparkline.svelte';
	import { formatBytes, formatDateTime, formatDuration, formatPercent } from '#lib/format.ts';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import type { SnapshotStatus } from './snapshots.ts';
	import IsoPicker from './IsoPicker.svelte';
	import { WEEK } from '#lib/vm-schedule.ts';

	type Props = {
		vm: VM;
		/** The last CPU loads of the VM, oldest first. */
		history: number[];
		volumes: Volume[];
		busy: boolean;
		onchanged: () => void;
		part?: 'overview' | 'hardware' | 'schedule';
		/** §121: the machine's CPUs and memory and whether the bridge exists (hardware tab). */
		host?: VMStatus['host'];
		bridge?: boolean;
		/** 1.44: named networks with a bridge (status.networks). */
		networks?: NASNetwork[];
		/** 1.44: where the rows "Snapshots" and "Zeitplan" lead. */
		snapshotsHref?: string;
		scheduleHref?: string;
	};
	let {
		vm,
		history,
		volumes,
		busy,
		onchanged,
		part = 'overview',
		host,
		bridge = false,
		networks = [],
		snapshotsHref = '',
		scheduleHref = '',
	}: Props = $props();
	function snapshotLine(status: SnapshotStatus): string {
		const latest = status.snapshots
			.filter((s) => !s.incomplete)
			.sort((a, b) => b.created.localeCompare(a.created))[0];
		const parts = [
			status.snapshots.length === 1
				? t('vmpage.snapshotCountOne')
				: t('vmpage.snapshotCount', { count: status.snapshots.length }),
		];
		if (latest) parts.push(formatDateTime(new Date(latest.created)));
		if (status.schedule.enabled)
			parts.push(t('vms.ov.snapshotPlanOn', { time: status.schedule.time }));
		return parts.join(' · ');
	}
	const editHref = $derived(`/vms/edit?vm=${encodeURIComponent(vm.name)}`);

	const running = $derived(vm.state === 'running');
	const base = $derived(`/vms/${encodeURIComponent(vm.name)}`);

	// Addresses: from the guest agent, or from the neighbour table for a VM
	// on the bridge. Asked when the tab opens and every 30 seconds.
	// agent: whether the QEMU guest agent runs in the VM (libvirt's channel
	// state); without it a desktop may answer the power button with a
	// question and not shut down.
	type Addresses = {
		addresses: string[];
		source: '' | 'agent' | 'arp';
		agent?: '' | 'connected' | 'missing';
	};
	let addresses = $state<Addresses | null>(null);
	$effect(() => {
		const url = base;
		addresses = null;
		if (!running) return;
		const ask = async () => {
			try {
				const result = await api.get<Addresses>(url + '/addresses');
				if (url === base) addresses = result;
			} catch {
				if (url === base) addresses = { addresses: [], source: '' };
			}
		};
		return poll(ask, { interval: 30000 });
	});

	let snapshots = $state<SnapshotStatus | null>(null);
	$effect(() => {
		const url = base;
		snapshots = null;
		const ask = async () => {
			try {
				const result = await api.get<SnapshotStatus>(url + '/snapshots');
				if (url === base) snapshots = result;
			} catch {
				// The group then says nothing about snapshots.
			}
		};
		return poll(ask, { interval: 30000 });
	});

	// Names of the devices handed to the VM; the configuration only has addresses.
	let hardware = $state<Hardware['hardware'] | null>(null);
	const devices = $derived([...(vm.pci ?? []), ...(vm.usb ?? [])]);
	// Further functions of a card (its sound, …) are listed with the card.
	const companionOf = (id: string) =>
		hardware?.pci.find(
			(device) => device.companions.includes(id) && vm.pci?.includes(device.address),
		);
	const deviceRows = $derived(
		devices
			.filter((id) => !companionOf(id))
			.map((id) => ({
				id,
				ids: [
					id,
					...(hardware?.pci
						.find((device) => device.address === id)
						?.companions.filter((c) => vm.pci?.includes(c)) ?? []),
				],
			})),
	);
	$effect(() => {
		if (!devices.length || hardware) return;
		api
			.get<Hardware>('/hardware')
			.then((result) => (hardware = result.hardware))
			.catch(() => {});
	});
	function deviceName(id: string): string {
		const pci = hardware?.pci.find((device) => device.address === id);
		if (pci) return `${t(`hardware.kind.${pci.kind}`)} · ${pci.vendorName || pci.vendor}`;
		return hardware?.usb.find((device) => device.id === id)?.name || id;
	}
	const gpu = $derived(
		(vm.pci ?? []).some(
			(id) => hardware?.pci.find((device) => device.address === id)?.kind === 'gpu',
		),
	);

	const fileName = (path: string) => path.split('/').at(-1) ?? path;
	const volumeOf = (path: string) =>
		volumes.find((volume) => path.startsWith(`${volume.mountPoint || `/mnt/${volume.name}`}/`));
	const usage = (volume: Volume | undefined) =>
		volume && volume.sizeBytes > 0 ? volume.usedBytes / volume.sizeBytes : 0;
	const diskVolume = (disk: VM['disks'][number]) =>
		volumes.find((volume) => volume.name === disk.volume) ??
		(disk.path ? volumeOf(disk.path) : undefined);

	const memoryShare = $derived(
		vm.memoryMiB > 0 ? Math.min(100, (vm.memoryBytes / (vm.memoryMiB * 1024 * 1024)) * 100) : 0,
	);
	const uptime = $derived.by(() => {
		const since = new Date(vm.since).getTime();
		return running && since > 0 ? formatDuration(Math.max(0, (Date.now() - since) / 1000)) : '';
	});

	// Installing the guest agent in common Linux guests; it starts by itself
	// once the package is there (systemd starts it when its port appears).
	const agentCommands = [
		{
			os: 'Debian · Ubuntu · Mint',
			line: 'sudo apt install -y qemu-guest-agent && sudo systemctl start qemu-guest-agent',
		},
		{
			os: 'Fedora',
			line: 'sudo dnf install -y qemu-guest-agent && sudo systemctl start qemu-guest-agent',
		},
		{
			os: 'Arch',
			line: 'sudo pacman -S --noconfirm qemu-guest-agent && sudo systemctl start qemu-guest-agent',
		},
	];

	let copied = $state('');
	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			copied = text;
			setTimeout(() => {
				if (copied === text) copied = '';
			}, 2000);
		} catch {
			copied = '';
		}
	}

	// Changing the medium in the CD drive.
	let medium = $state<{ error: string } | null>(null);
	let mediumBusy = $state(false);
	let ejectError = $state('');
	function chooseMedium() {
		medium = { error: '' };
	}
	/** PLAN 67-1: Medien › ISO einlegen / auswerfen in the menu bar. */
	export function insertMedium() {
		if (!mediumBusy) chooseMedium();
	}
	export function canEject(): boolean {
		return !!vm.iso && vm.disks.length > 0 && !mediumBusy;
	}
	export function ejectMedium() {
		if (canEject()) void setMedium('');
	}
	async function setMedium(path: string) {
		mediumBusy = true;
		ejectError = '';
		try {
			await api.put(`${base}/medium`, { path });
			medium = null;
			onchanged();
		} catch (err) {
			const text =
				apiErrorText(err) +
				(err instanceof ApiError && err.code === 'vm_failed' ? ` ${err.message}` : '');
			if (medium) medium.error = text;
			else ejectError = text;
		} finally {
			mediumBusy = false;
		}
	}
</script>

{#snippet editButton()}
	<a class="btn" href={editHref}>{t('vms.ov.edit')}</a>
{/snippet}

{#snippet scheduleSummary()}
	{#if vm.schedule && vm.powerSchedule?.enabled}
		<span
			>{t('vms.sched.nextStart')}: {vm.schedule.nextStart
				? formatDateTime(new Date(vm.schedule.nextStart))
				: '–'}</span
		>
		<span class="muted"
			>{t('vms.sched.nextStop')}: {vm.schedule.nextStop
				? formatDateTime(new Date(vm.schedule.nextStop))
				: '–'}</span
		>
		{#if vm.schedule.waiting}<span class="muted"
				>{t(
					`vms.sched.wait.${vm.schedule.waiting}.${vm.schedule.waitReason ?? 'busy'}` as 'vms.sched.wait.start.busy',
				)}</span
			>{/if}
	{:else}
		<span>{t('vms.sched.off')}</span>
	{/if}
{/snippet}

<!-- PLAN 78-5: every group is a plain heading above its facts as flat rows
     (name left, value right); the buttons of a group stand beside its heading. -->
<!-- 1.44 (§127, draft vm-desktop): the settings of the VM – power with
     − / +, start and network in their rows (VmHardware), everything else
     under "Erweitert" as rows that open or lead to their page. -->
<div class="cards sfacts">
	{#if part === 'overview' || part === 'hardware'}
		<VmHardware {vm} {host} {bridge} {networks} {busy} {onchanged} />

		<SettingGroup title={t('vmnew.advanced')} id="ov-advanced">
			{#if running}
				<SettingRow
					id="ov-load"
					icon="activity"
					title={t('vms.ov.load')}
					summary={`${formatPercent(vm.cpuPercent)} · ${formatBytes(vm.memoryBytes)}`}
				>
					<SettingSub title={t('vms.ov.cpus')}>
						{#snippet control()}
							<span class="meter">
								<span class="meter-top"
									><span>{formatPercent(vm.cpuPercent)}</span><span class="muted"
										>{vm.vcpus} vCPU</span
									></span
								>
								<Sparkline values={history} label={t('vms.ov.cpuHistory')} />
							</span>
						{/snippet}
					</SettingSub>
					<SettingSub title={t('vms.ov.memory')}>
						{#snippet control()}
							<span class="meter">
								<span class="meter-top"
									><span>{formatBytes(vm.memoryBytes)}</span><span class="muted"
										>{t('vms.ov.of', { total: formatBytes(vm.memoryMiB * 1024 * 1024) })}</span
									></span
								>
								<span class="bar" aria-hidden="true"
									><span class="metric-level" style:width="{memoryShare}%"></span></span
								>
							</span>
						{/snippet}
					</SettingSub>
					{#if uptime}<SettingSub title={t('vms.ov.uptime')}>
							{#snippet control()}<span>{uptime}</span>{/snippet}
						</SettingSub>{/if}
				</SettingRow>
			{/if}
			<SettingRow
				id="ov-network"
				icon="globe"
				title={t('vmpage.address')}
				summary={addresses?.addresses[0] ??
					(vm.network === 'bridge' ? t('vms.ov.bridge') : t('vms.ov.user'))}
			>
				{#if running}
					<SettingSub title={t('vms.ov.address')}>
						{#snippet control()}
							{#if addresses === null}
								<span class="muted">{t('common.loading')}</span>
							{:else if addresses.addresses.length}
								{#each addresses.addresses as address (address)}
									<span class="address">
										<span class="mono">{address}</span>
										<button
											type="button"
											class="icon"
											aria-label={t('vms.ov.copyAddress', { address })}
											title={t('vms.ov.copyAddress', { address })}
											onclick={() => copy(address)}
											><Icon name={copied === address ? 'check' : 'copy'} size={14} /></button
										>
									</span>
								{/each}
								<span class="muted small"
									>{t(addresses.source === 'agent' ? 'vms.ov.fromAgent' : 'vms.ov.fromArp')}</span
								>
							{:else}
								<span class="muted"
									>{t(vm.network === 'bridge' ? 'vms.ov.noAddress' : 'vms.ov.noAddressUser')}</span
								>
							{/if}
						{/snippet}
					</SettingSub>
				{/if}
				<SettingSub title={t('vms.ov.connection')}>
					{#snippet control()}<span
							>{t(vm.network === 'bridge' ? 'vms.ov.bridge' : 'vms.ov.user')}</span
						>{/snippet}
				</SettingSub>
				<SettingSub title="MAC">
					{#snippet control()}<span class="mono">{vm.mac}</span>{/snippet}
				</SettingSub>
			</SettingRow>
			{#if running && addresses?.agent}
				<SettingRow id="ov-agent" icon="terminal" title={t('vms.ov.agent')}>
					{#snippet description()}
						{#if addresses?.agent === 'missing'}
							<p>
								{t(
									vm.template === 'windows' ? 'vms.ov.agentMissingWindows' : 'vms.ov.agentMissing',
								)}
							</p>
							{#if vm.template !== 'windows'}
								<p class="install-title">{t('vms.ov.agentInstall')}</p>
								<ul class="install">
									{#each agentCommands as command (command.os)}
										<li>
											<span class="muted small">{command.os}</span>
											<span class="command">
												<code class="mono">{command.line}</code>
												<button
													type="button"
													class="icon"
													aria-label={t('vms.ov.copyCommand', { os: command.os })}
													title={t('vms.ov.copyCommand', { os: command.os })}
													onclick={() => copy(command.line)}
													><Icon
														name={copied === command.line ? 'check' : 'copy'}
														size={14}
													/></button
												>
											</span>
										</li>
									{/each}
								</ul>
							{/if}
						{/if}
					{/snippet}
					{#snippet control()}
						{#if addresses?.agent === 'connected'}
							<span class="agent-ok"
								><Icon name="check" size={14} />{t('vms.ov.agentConnected')}</span
							>
						{:else}
							<span class="agent-missing"
								><Icon name="info" size={14} />{t('vms.ov.agentMissingShort')}</span
							>
						{/if}
					{/snippet}
				</SettingRow>
			{/if}
			<SettingRow
				id="ov-disks"
				icon="disk"
				title={t('vms.ov.disks')}
				summary={t('vmpage.disksSummary', {
					count: vm.disks.length,
					cd: vm.iso ? fileName(vm.iso) : t('vmpage.cdEmpty'),
				})}
				anchors={['ov-cd']}
			>
				{#each vm.disks as disk, index (index)}
					{@const volume = diskVolume(disk)}
					<SettingSub title="{t('vms.ov.disk')}{vm.disks.length > 1 ? ` ${index + 1}` : ''}">
						{#snippet control()}
							<span class="mono name" title={disk.path || disk.file}
								>{disk.path ? fileName(disk.path) : disk.file}</span
							>
							<span class="muted">{formatBytes(disk.sizeBytes)}</span>
							{#if volume}<span
									class="chip"
									class:warn={usage(volume) >= 0.9}
									title={t('vms.ov.volumeUse', {
										volume: volume.name,
										percent: Math.round(usage(volume) * 100),
									})}>{volume.name} · {Math.round(usage(volume) * 100)} %</span
								>{/if}
						{/snippet}
					</SettingSub>
				{/each}
				<SettingSub title={t('vms.ov.cd')} id="ov-cd">
					{#snippet control()}
						{#if vm.iso}
							<span class="mono name" title={vm.iso}>{fileName(vm.iso)}</span>
						{:else}
							<span class="muted name">{t('vms.ov.cdEmpty')}</span>
						{/if}
						<button type="button" class="btn" onclick={chooseMedium} disabled={mediumBusy}
							>{t(vm.iso ? 'vms.ov.cdChange' : 'vms.ov.cdInsert')}</button
						>
						{#if vm.iso && vm.disks.length}<button
								type="button"
								class="btn"
								onclick={() => setMedium('')}
								disabled={mediumBusy}>{t('vms.ov.cdEject')}</button
							>{/if}
					{/snippet}
				</SettingSub>
				<div class="srow-block">
					{#if ejectError}<p class="notice-error" role="alert">{ejectError}</p>{/if}
					{#if running}<p class="muted small">{t('vms.ov.cdLive')}</p>{/if}
				</div>
			</SettingRow>
			<SettingRow icon="disk" title={t('vmhw.bus')} desc={t('vmhw.busHint')}>
				{#snippet control()}<Segments
						compact
						disabled
						label={t('vmhw.bus')}
						value={vm.template === 'linux' ? 'virtio' : 'sata'}
						options={[
							{ value: 'virtio', label: 'VirtIO' },
							{ value: 'sata', label: 'SATA' },
						]}
					/>{/snippet}
			</SettingRow>
			<SettingRow
				icon="chip"
				title={t('vmnew.cpu')}
				href={editHref + '#vm-cpu'}
				desc={t('vmpage.cpuDesc')}
				summary={vm.cpuPin?.length
					? t('vms.ov.pinned', { cpus: vm.cpuPin.join(', ') }) +
						(vm.exclusive ? ` · ${t('vms.ov.exclusive')}` : '')
					: t('vmpage.cpuHost')}
			/>
			{#if vm.secureBoot || vm.tpm}<SettingRow icon="lock" title={t('vms.ov.firmware')}>
					{#snippet control()}<span
							>{[vm.secureBoot ? 'Secure Boot' : '', vm.tpm ? 'TPM 2.0' : '']
								.filter(Boolean)
								.join(' · ')}</span
						>{/snippet}
				</SettingRow>{/if}
			<SettingRow
				id="ov-devices"
				icon="gpu"
				title={t('vmpage.devices')}
				summary={deviceRows.length ? String(deviceRows.length) : t('vmpage.none')}
			>
				{#each deviceRows as row (row.id)}
					<SettingSub title={deviceName(row.id)}>
						{#snippet control()}<span class="mono muted">{row.ids.join(', ')}</span>{/snippet}
					</SettingSub>
				{/each}
				<div class="srow-block">
					{#if gpu}<p class="muted small">{t('vms.ov.gpuScreen')}</p>{/if}
					<a href={editHref + '#vm-devices'}>{t('vmpage.change')}</a>
				</div>
			</SettingRow>
			<SettingRow
				id="ov-folders"
				icon="folder"
				title={t('vms.form.step5')}
				summary={vm.folders?.length ? String(vm.folders.length) : t('vmpage.none')}
			>
				{#each vm.folders ?? [] as folder (folder.tag)}
					<SettingSub title={folder.tag}>
						{#snippet control()}<span class="mono" title={folder.path}>{folder.path}</span
							>{#if folder.readOnly}<span class="chip">{t('vms.ov.readOnly')}</span>{/if}{/snippet}
					</SettingSub>
				{/each}
				<div class="srow-block"><a href={editHref + '#vm-folders'}>{t('vmpage.change')}</a></div>
			</SettingRow>
			<SettingRow
				icon="archive"
				title={t('snapshots.title')}
				href={snapshotsHref}
				summary={snapshots ? snapshotLine(snapshots) : undefined}
			/>
			<SettingRow
				icon="clock"
				title={t('vms.sched.title')}
				href={scheduleHref}
				summary={vm.powerSchedule?.enabled ? t('vms.ov.scheduleOn') : t('vms.sched.off')}
			/>
			<SettingRow
				icon="edit"
				title={t('vmpage.editAll')}
				desc={t('vmpage.editAllDesc')}
				href={editHref}
			/>
		</SettingGroup>
	{/if}

	{#if part === 'schedule'}
		{@const plan = vm.powerSchedule}
		<SettingGroup title={t('vms.sched.title')} id="ov-schedule" tools={editButton}>
			<SettingRow title={t('vms.ov.state')}>
				{#snippet control()}<span
						>{plan?.enabled ? t('vms.ov.scheduleOn') : t('vms.sched.off')}</span
					>{/snippet}
			</SettingRow>
			{#if plan?.rules.length}
				{#each plan.rules as rule, index (index)}
					<SettingRow title={t(rule.action === 'start' ? 'vms.sched.start' : 'vms.sched.stop')}>
						{#snippet control()}<span class="mono">{rule.time}</span><span class="muted"
								>{WEEK.filter((d) => rule.days.includes(d))
									.map((d) => t(`backup.dayShort.${d}` as 'backup.dayShort.0'))
									.join(', ')}</span
							>{/snippet}
					</SettingRow>
				{/each}
			{:else}
				<p class="muted">{t('vms.sched.none')}</p>
			{/if}
			{#if plan?.enabled}
				<SettingRow title={t('vms.ov.next')}>
					{#snippet control()}<span class="column">{@render scheduleSummary()}</span>{/snippet}
				</SettingRow>
			{/if}
		</SettingGroup>
	{/if}
</div>

{#if medium}
	<IsoPicker
		title={t('vms.ov.cdTitle')}
		text={t(running ? 'vms.ov.cdTextLive' : 'vms.ov.cdText')}
		initial={vm.iso}
		submit={t('vms.ov.cdSubmit')}
		busy={mediumBusy}
		error={medium.error}
		onpick={(path) => {
			if (path !== vm.iso) void setMedium(path);
			else medium = null;
		}}
		onclose={() => (medium = null)}
	/>
{/if}

<style>
	.cards {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-5) var(--gap, var(--space-4));
		align-items: start;
	}
	.column {
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: var(--space-1);
	}
	/* CPU and memory: the figures above their graph or bar. */
	.meter {
		display: flex;
		flex-direction: column;
		gap: var(--space-1-5);
		flex: 1 1 12rem;
		min-width: 9rem;
		text-align: start;
	}
	.meter-top {
		display: flex;
		justify-content: space-between;
		gap: var(--space-2-5);
		font-size: var(--text-base);
	}
	.bar {
		height: 6px;
		background: var(--track);
		border-radius: var(--radius-bar);
		overflow: hidden;
	}
	.bar span {
		display: block;
		height: 100%;
		background: var(--accent);
	}
	.mono {
		font-size: var(--text-base);
	}
	.name {
		min-width: 0;
		max-width: 100%;
		overflow-wrap: anywhere;
	}
	.small {
		font-size: var(--text-sm);
	}
	.agent-ok,
	.agent-missing {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
	}
	.agent-ok {
		color: var(--ok-text);
	}
	.agent-missing {
		color: var(--warn-text);
	}
	.install-title {
		margin-top: var(--space-2-5);
		font-weight: 600;
	}
	.install {
		margin: var(--space-1-5) 0 0;
		padding: 0;
		list-style: none;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.install li {
		display: flex;
		flex-direction: column;
		gap: 2px;
	}
	.command {
		display: flex;
		align-items: flex-start;
		gap: var(--space-1-5);
	}
	.command code {
		flex: 1;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.address {
		display: inline-flex;
		align-items: center;
		gap: 2px;
	}
	.icon {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 1.75rem;
		height: 1.75rem;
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
	@media (max-width: 639px) {
		.column {
			align-items: flex-start;
		}
	}
</style>
