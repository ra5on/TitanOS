<script lang="ts">
	// §121 (owner 28.11.2026, draft Entwuerfe/121-desktop/3-vm-hardware): the
	// VM's hardware set directly in its rows instead of through "Bearbeiten" –
	// processor and memory with − / +, the first disk grows after a click on
	// "Vergrößern", autostart as a switch, the network as two choices.
	// Firmware and the disk's connection were fixed when the VM was made
	// (docs/rules/VMS-LXC.md) and are shown, not changed.
	//
	// PUT /vms/<name> replaces every setting of the VM, so each change sends
	// all of them as they are (folders, devices, pinning stay as they were).
	import { api, ApiError, type VM, type VMStatus } from '#lib/api.ts';
	import ChoiceCards from '#lib/components/ChoiceCards.svelte';
	import Stepper from '#lib/components/Stepper.svelte';
	import type { NASNetwork } from '#lib/network.ts';
	import Segments from '#lib/components/Segments.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { formatBytes, GB, MIB } from '#lib/format.ts';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';

	let {
		vm,
		host,
		bridge,
		networks = [],
		busy,
		onchanged,
	}: {
		vm: VM;
		host: VMStatus['host'] | undefined;
		bridge: boolean;
		/** 1.44: the named networks with a bridge, as further cards. */
		networks?: NASNetwork[];
		busy: boolean;
		onchanged: () => void;
	} = $props();

	const running = $derived(vm.state === 'running');
	const locked = $derived(running || busy || !!vm.job);
	// The NAS keeps 2 GB for itself; a VM never gets more than the machine has.
	const RESERVE = 2 * GB;
	const maxMiB = $derived(
		host ? Math.max(512, Math.floor((host.memoryBytes - RESERVE) / MIB / 512) * 512) : vm.memoryMiB,
	);
	const maxCPUs = $derived(host?.cpus ?? vm.vcpus);

	let vcpus = $state(0);
	let memoryMiB = $state(0);
	let saving = $state(false);
	let error = $state('');
	// The drafts follow the VM until the account changes them.
	$effect(() => {
		vcpus = vm.vcpus;
		memoryMiB = vm.memoryMiB;
	});

	const diskIndex = $derived(vm.disks.findIndex((d) => !d.path?.startsWith('/dev/') && !d.source));
	const disk = $derived(diskIndex >= 0 ? vm.disks[diskIndex] : undefined);
	let diskBytes = $state(0);
	$effect(() => {
		diskBytes = disk?.sizeBytes ?? 0;
	});
	const DISK_STEP = 10 * GB;

	function settings(change: Partial<Record<string, unknown>>) {
		return {
			description: vm.description,
			autostart: vm.autostart,
			vcpus: vm.vcpus,
			memoryMiB: vm.memoryMiB,
			iso: vm.iso,
			virtioISO: vm.virtioISO ?? '',
			cpuPin: vm.cpuPin ?? [],
			exclusive: vm.exclusive,
			folders: vm.folders ?? [],
			pci: vm.pci ?? [],
			autoGPU: !!vm.autoGPU,
			usb: vm.usb ?? [],
			network: vm.network,
			...change,
		};
	}
	async function save(change: Partial<Record<string, unknown>>) {
		saving = true;
		error = '';
		try {
			await api.put(`/vms/${encodeURIComponent(vm.name)}`, settings(change));
			onchanged();
		} catch (err) {
			error = apiErrorText(err);
			vcpus = vm.vcpus;
			memoryMiB = vm.memoryMiB;
			// The switch shows what the VM has again.
			const autostart = document.getElementById('hw-autostart') as HTMLInputElement | null;
			if (autostart) autostart.checked = vm.autostart;
		} finally {
			saving = false;
		}
	}
	// − and + in a row are one change: saved a moment after the last click.
	let timer: ReturnType<typeof setTimeout> | undefined;
	function later(change: Partial<Record<string, unknown>>) {
		clearTimeout(timer);
		timer = setTimeout(() => void save(change), 700);
	}
	$effect(() => () => clearTimeout(timer));

	async function grow() {
		if (!disk || diskBytes <= disk.sizeBytes) return;
		saving = true;
		error = '';
		try {
			await api.post(`/vms/${encodeURIComponent(vm.name)}/grow`, {
				disk: diskIndex,
				sizeBytes: diskBytes,
			});
			onchanged();
		} catch (err) {
			error = err instanceof ApiError ? apiErrorText(err) : String(err);
			diskBytes = disk.sizeBytes;
		} finally {
			saving = false;
		}
	}
	const network = $derived(
		vm.network === 'bridge' ? 'bridge' : vm.network === 'user' ? 'user' : 'own',
	);
</script>

<div class="hw">
	<SettingGroup title={t('vmhw.power')} id="hw-power">
		<SettingRow title={t('vms.ov.cpus')} desc={t('vmhw.cpusHint', { count: maxCPUs })}>
			{#snippet control()}<Stepper
					label={t('vms.ov.cpus')}
					value={t('vmhw.cores', { count: vcpus })}
					ondown={() => {
						vcpus = Math.max(1, vcpus - 1);
						later({ vcpus });
					}}
					onup={() => {
						vcpus = Math.min(maxCPUs, vcpus + 1);
						later({ vcpus });
					}}
					canDown={!locked && vcpus > 1}
					canUp={!locked && vcpus < maxCPUs}
				/>{/snippet}
		</SettingRow>
		<SettingRow
			title={t('vms.ov.memory')}
			desc={t('vmhw.memoryHint', { max: formatBytes(maxMiB * MIB) })}
		>
			{#snippet control()}<Stepper
					label={t('vms.ov.memory')}
					value={formatBytes(memoryMiB * MIB)}
					ondown={() => {
						memoryMiB = Math.max(512, memoryMiB - (memoryMiB > 2048 ? 1024 : 512));
						later({ memoryMiB });
					}}
					onup={() => {
						memoryMiB = Math.min(maxMiB, memoryMiB + (memoryMiB >= 2048 ? 1024 : 512));
						later({ memoryMiB });
					}}
					canDown={!locked && memoryMiB > 512}
					canUp={!locked && memoryMiB < maxMiB}
				/>{/snippet}
		</SettingRow>
		{#if disk}
			<SettingRow title={t('vmhw.disk')} desc={t('vmhw.diskHint')}>
				{#snippet control()}
					<Stepper
						label={t('vmhw.disk')}
						value={formatBytes(diskBytes)}
						ondown={() => (diskBytes = Math.max(disk!.sizeBytes, diskBytes - DISK_STEP))}
						onup={() => (diskBytes = Math.min(16 * 1024 * GB, diskBytes + DISK_STEP))}
						canDown={!locked && diskBytes > disk!.sizeBytes}
						canUp={!locked}
					/>
					{#if diskBytes > disk!.sizeBytes}<button
							type="button"
							class="btn btn-primary"
							disabled={saving}
							onclick={grow}>{t('vmhw.grow', { size: formatBytes(diskBytes) })}</button
						>{/if}
				{/snippet}
			</SettingRow>
		{/if}
	</SettingGroup>

	<SettingGroup title={t('vmhw.start')} id="hw-start">
		<SettingRow title={t('vms.ov.firmware')} desc={t('vmhw.fixed')}>
			{#snippet control()}<Segments
					compact
					disabled
					label={t('vms.ov.firmware')}
					value={vm.firmware === 'bios' ? 'bios' : 'uefi'}
					options={[
						{ value: 'uefi', label: 'UEFI' },
						{ value: 'bios', label: 'BIOS' },
					]}
				/>{/snippet}
		</SettingRow>
		<SettingRow title={t('vmnew.autostart')} desc={t('vmhw.autostartHint')} for="hw-autostart">
			{#snippet control()}<input
					id="hw-autostart"
					type="checkbox"
					role="switch"
					class="switch"
					checked={vm.autostart}
					disabled={busy || saving}
					onchange={(e) => void save({ autostart: e.currentTarget.checked })}
				/>{/snippet}
		</SettingRow>
	</SettingGroup>

	<SettingGroup title={t('vms.ov.network')} id="hw-network">
		<!-- A refused change shows the network the VM has again. -->
		{#key `${vm.network}|${error}`}
			<ChoiceCards
				label={t('vms.ov.network')}
				value={vm.network}
				disabled={locked || saving}
				onchange={(value) => void save({ network: value })}
				options={[
					{ value: 'user', title: t('vmhw.private'), desc: t('vmhw.privateHint'), icon: 'shield' },
					{
						value: 'bridge',
						title: t('vmhw.home'),
						desc: bridge || network === 'bridge' ? t('vmhw.homeHint') : t('vmhw.noBridge'),
						icon: 'home',
						disabled: !bridge && network !== 'bridge',
					},
					...networks
						.filter((n) => n.bridge || vm.network === `network:${n.id}`)
						.map((n) => ({
							value: `network:${n.id}` as const,
							title: n.name,
							desc: n.vlan ? `VLAN ${n.vlan}` : t('vmhw.own'),
							icon: 'globe' as const,
						})),
					...(network === 'own' && !networks.some((n) => vm.network === `network:${n.id}`)
						? [
								{
									value: vm.network,
									title: t('vmhw.own'),
									desc: vm.network.replace(/^network:/, ''),
									icon: 'globe' as const,
								},
							]
						: []),
				]}
			/>
		{/key}
	</SettingGroup>
	{#if running}<p class="muted small">{t('vmhw.runningHint')}</p>{/if}
	{#if saving}<p class="muted small" role="status">{t('vmhw.saving')}</p>{/if}
	{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
</div>

<style>
	.hw {
		display: flex;
		flex-direction: column;
		gap: var(--gap, 16px);
	}
	.muted {
		color: var(--muted);
	}
	.small {
		font-size: var(--text-sm);
	}
</style>
