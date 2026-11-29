<script lang="ts">
	import { guardWindowClose } from '#lib/desktop/unsaved.svelte.ts';
	// The form a VM is changed with (1.44: a new VM is made on VmNew). The
	// internal identifier, template and firmware stay fixed. The
	// sections live in VmCpu, VmDisks, VmInstall and VmConnections; this
	// component owns the values, checks and sends them.
	import { untrack } from 'svelte';
	import { beforeNavigate, goto } from '$app/navigation';
	import {
		api,
		ApiError,
		type Hardware,
		type Share,
		type VM,
		type VMHost,
		type VMStatus,
	} from '#lib/api.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import VirtCheck from '#lib/components/VirtCheck.svelte';
	import FormRow from '#lib/components/appform/FormRow.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import VmConnections from './VmConnections.svelte';
	import VmCpu from './VmCpu.svelte';
	import VmDisks from './VmDisks.svelte';
	import VmInstall from './VmInstall.svelte';
	import VmSchedule from './VmSchedule.svelte';
	import { GB, diskBlocked, folderProblem, freeOn, type DiskDraft } from './vm-form.ts';
	import { MIB, formatBytes } from '#lib/format.ts';
	import { scheduleDraft, schedulePayload, scheduleProblems } from '#lib/vm-schedule.ts';
	import { apiErrorText, errorText, t } from '#lib/i18n/index.svelte.ts';
	import { storage } from '#lib/storage.svelte.ts';
	import { validVMDisplayName, vmLabel } from '#lib/vm-name.ts';

	let { existing }: { existing: VM } = $props();

	let status = $state<VMStatus | null>(null);
	let host = $state<VMHost>({ cpus: [], images: [], disks: [] });
	let hardware = $state<Hardware | null>(null);
	let shares = $state<Share[]>([]);
	let media = $state<{ path: string; sizeBytes: number }[]>([]);

	// The form is made anew for every VM, so what it starts from is read once.
	const initial = untrack(() => existing);
	const template = initial.template;
	let displayName = $state(initial ? vmLabel(initial) : '');
	let description = $state(initial?.description ?? '');
	let vcpus = $state(initial?.vcpus ?? 2);
	// Kept in MiB as titand stores it; the form shows decimal GB (2 GB for a new VM).
	let memoryMiB = $state(initial ? initial.memoryMiB : Math.round((2 * GB) / MIB));
	let pinning = $state((initial?.cpuPin?.length ?? 0) > 0);
	let pinned = $state<number[]>(initial?.cpuPin ?? []);
	let exclusive = $state(initial?.exclusive ?? false);
	let firmware = $state<'uefi' | 'bios'>(initial?.firmware || 'uefi');
	let secure = $state(initial ? initial.tpm : false);
	let disks = $state<DiskDraft[]>([]);
	let iso = $state(initial?.iso ?? '');
	let virtioISO = $state(initial?.virtioISO ?? '');
	let virtioPending = $state(false);
	$effect(() => {
		if (template !== 'windows') {
			virtioISO = '';
			virtioPending = false;
		}
	});
	let autostart = $state(initial?.autostart ?? false);
	let schedule = $state(scheduleDraft(initial?.powerSchedule));
	let folders = $state((initial?.folders ?? []).map((folder) => ({ ...folder })));
	let autoGPU = $state(initial?.autoGPU ?? false);
	let pci = $state<string[]>(initial?.pci ?? []);
	let usb = $state<string[]>(initial?.usb ?? []);
	let net = $state<VM['network']>(initial?.network ?? 'user');
	let bridgePending = $state(false);
	let bridgeChecked = false;
	async function bridgeState(ready: boolean, pending: boolean) {
		bridgePending = pending;
		if (ready && !bridgeChecked) {
			bridgeChecked = true;
			try {
				status = await api.get<VMStatus>('/vms');
				if (!existing && status.bridge) net = 'bridge';
			} catch (err) {
				fail(err);
			}
		} else if (!ready) bridgeChecked = false;
	}
	let grow = $state<Record<number, number>>({});
	let busy = $state(false);
	let error = $state<{ text: string; detail: string } | null>(null);
	let touched = false;

	const running = $derived(existing?.state === 'running');
	const volumes = $derived((storage.status?.volumes ?? []).filter((volume) => volume.mounted));
	const free = (volume: string) => freeOn(volumes, volume);
	const directory = initial.directory || initial.name;

	const fail = (err: unknown) => (error = { text: apiErrorText(err), detail: '' });
	// What the sections offer comes from separate reads; a failed one says so
	// in its section, with a way to ask again, instead of looking empty.
	const PARTS = ['host', 'hardware', 'shares', 'media'] as const;
	type Part = (typeof PARTS)[number];
	let partErrors = $state<Partial<Record<Part, string>>>({});
	const readers: Record<Part, () => Promise<unknown>> = {
		host: () => api.get<VMHost>('/vms/host').then((res) => (host = res)),
		hardware: () => api.get<Hardware>('/hardware').then((res) => (hardware = res)),
		shares: () =>
			api.get<Share[]>('/shares').then((res) => (shares = res.filter((share) => share.available))),
		media: () => api.get<{ media: typeof media }>('/vms/media').then((res) => (media = res.media)),
	};
	function loadPart(part: Part) {
		delete partErrors[part];
		readers[part]().catch((err) => (partErrors[part] = apiErrorText(err)));
	}
	$effect(() => {
		api.get<VMStatus>('/vms').then((res) => {
			status = res;
			if (!existing) {
				vcpus = Math.min(2, res.host.cpus);
				if (!bridgeChecked) net = res.bridge ? 'bridge' : 'user';
			}
		}, fail);
		untrack(() => {
			for (const part of PARTS) loadPart(part);
		});
	});

	const vcpuCount = $derived(pinning ? pinned.length : vcpus);

	async function growDisk(index: number) {
		busy = true;
		error = null;
		try {
			await api.post(`/vms/${existing.name}/grow`, {
				disk: index,
				sizeBytes: Math.round(grow[index] * GB),
			});
			existing.disks[index].sizeBytes = Math.round(grow[index] * GB);
			delete grow[index];
		} catch (err) {
			fail(err);
		}
		busy = false;
	}

	// --- submit --------------------------------------------------------------

	const duplicateName = $derived(
		(status?.vms ?? []).some(
			(vm) =>
				vm.name !== existing?.name &&
				vmLabel(vm).toLowerCase() === displayName.trim().toLowerCase(),
		),
	);
	const nameProblem = $derived(
		displayName === ''
			? ''
			: !validVMDisplayName(displayName)
				? t('vms.displayNameInvalid')
				: duplicateName
					? t('vms.new.nameExists')
					: '',
	);
	// Everything that still keeps the form from being sent, said in words
	// right above the buttons instead of a silently disabled button.
	const openPoints = $derived.by(() => {
		const list: string[] = [];
		if (displayName.trim() === '') list.push(t('vms.form.openName'));
		else if (!validVMDisplayName(displayName)) list.push(t('vms.displayNameInvalid'));
		else if (duplicateName) list.push(t('vms.new.nameExists'));
		disks.forEach((disk, index) => {
			if (diskBlocked(disk, host.images, free))
				list.push(t('vms.form.openDiskInvalid', { n: index + 1 }));
		});
		if (pinning && pinned.length === 0) list.push(t('vms.form.warnNone'));
		folders.forEach((folder, index) => {
			const issue = folderProblem(folders, folder, index);
			if (issue) list.push(t('vms.form.openFolder', { n: index + 1, problem: issue }));
		});
		if (bridgePending) list.push(t('vms.form.openBridgePending'));
		else if (net === 'bridge' && !status?.bridge) list.push(t('vms.form.openBridge'));
		if (virtioPending) list.push(t('vms.form.openVirtio'));
		for (const issue of scheduleProblems(schedule))
			list.push(
				t('vms.form.openSchedule', {
					problem: t(`vms.sched.problem.${issue.key}` as 'vms.sched.problem.noRule', {
						n: 'n' in issue ? issue.n : 0,
					}),
				}),
			);
		return list;
	});
	const blocked = $derived(busy || openPoints.length > 0);

	// --- unsaved changes ---------------------------------------------------

	// What the form shows, as one value. Until the user touches the form,
	// values filled in by the page itself (defaults, loaded data) only move
	// the starting point along.
	const formState = $derived(
		JSON.stringify({
			displayName,
			description,
			vcpus,
			memoryMiB,
			pinning,
			pinned,
			exclusive,
			firmware,
			secure,
			disks,
			iso,
			virtioISO,
			autostart,
			schedule,
			folders,
			autoGPU,
			pci,
			usb,
			net,
		}),
	);
	let baseline = $state('');
	let edited = false;
	$effect(() => {
		const current = formState;
		if (!edited) baseline = current;
	});
	const markEdited = () => (edited = true);
	const dirty = $derived(formState !== baseline);
	guardWindowClose(() => dirty && !busy);
	let leaving = $state<URL | null>(null),
		allowNavigation = false;
	beforeNavigate((navigation) => {
		if (!dirty || busy || allowNavigation || navigation.willUnload) return;
		navigation.cancel();
		leaving = navigation.to?.url ?? null;
	});
	function unload(event: BeforeUnloadEvent) {
		if (dirty && !busy) {
			event.preventDefault();
			event.returnValue = '';
		}
	}
	function discard() {
		const url = leaving;
		leaving = null;
		if (!url) return;
		allowNavigation = true;
		void goto(url.href).finally(() => (allowNavigation = false));
	}

	function problem(err: unknown) {
		const code = err instanceof ApiError ? err.code : 'internal';
		error = {
			text: errorText(code),
			detail:
				['vm_failed', 'hardware_incomplete_group', 'invalid_folder'].includes(code) &&
				err instanceof ApiError
					? err.message
					: '',
		};
	}

	const hardwareSettings = () => ({
		vcpus: vcpuCount,
		memoryMiB,
		cpuPin: pinning ? pinned : [],
		exclusive: pinning && exclusive,
		iso: iso.trim(),
		virtioISO: virtioISO.trim(),
		folders: folders.map((folder) => ({
			path: folder.path.trim().replace(/\/+$/, ''),
			tag: folder.tag,
			readOnly: folder.readOnly,
		})),
		pci,
		autoGPU,
		usb,
		network: net,
	});

	async function save() {
		busy = true;
		error = null;
		try {
			await api.put(`/vms/${existing.name}`, {
				displayName: displayName.trim(),
				description,
				autostart,
				powerSchedule: schedulePayload(schedule),
				...hardwareSettings(),
			});
			await goto(`/vms?vm=${existing.name}`);
		} catch (err) {
			problem(err);
			busy = false;
		}
	}
</script>

<svelte:window onbeforeunload={unload} />

<PageHead title={t('vms.dialog.edit', { name: vmLabel(existing) })} />

{#if host?.virt}<VirtCheck virt={host.virt} problemsOnly />{:else if status && !status.kvm}<p
		class="notice-warn"
		role="status"
	>
		{t('vms.noKvm')}
	</p>{/if}
{#if storage.status && volumes.length === 0}<p class="notice-warn" role="status">
		{t('vms.new.needVolume')}
	</p>{/if}
{#if running}<p class="notice-warn" role="status">{t('vms.form.running')}</p>{/if}

{#snippet nameWarning()}<span class="warn" role="alert">{nameProblem}</span>{/snippet}
{#snippet fact(name: string, value: string, mono = false)}
	<SettingRow title={name}>
		{#snippet control()}<span class:mono>{value}</span>{/snippet}
	</SettingRow>
{/snippet}

<!-- PLAN 78-5: the sections are plain headings above flat rows (one setting
     per row); the summary beside them lists the choices the same way. -->
<div class="layout">
	<div
		class="steps"
		oninput={markEdited}
		onchange={markEdited}
		onpointerdown={markEdited}
		onkeydown={markEdited}
		role="presentation"
	>
		<SettingGroup title={t('vms.form.general')} id="vm-general">
			<FormRow label={t('vms.new.name')} id="vm-name" more={nameProblem ? nameWarning : undefined}>
				<input
					id="vm-name"
					class="field"
					type="text"
					bind:value={displayName}
					maxlength="160"
					aria-invalid={nameProblem !== ''}
					disabled={busy}
					placeholder={t('vms.form.displayNameExample')}
				/>
			</FormRow>
			<FormRow label={t('vms.new.description')} id="vm-description">
				<input
					id="vm-description"
					class="field"
					type="text"
					bind:value={description}
					maxlength="200"
				/>
			</FormRow>
			<SettingRow
				id="vm-directory"
				title={t('vms.directory')}
				summary={existing.directory || existing.name}
			>
				<div class="srow-block">
					<p class="mono muted">
						{t('vms.directoryPreview', { name: existing.directory || existing.name })}
					</p>
				</div>
			</SettingRow>
		</SettingGroup>
		<SettingGroup title={t('vms.new.step2')} id="vm-cpu">
			<VmCpu
				{status}
				cpus={host.cpus}
				vmName={existing?.name}
				editing={!!existing}
				{running}
				{busy}
				{template}
				{secure}
				hostError={partErrors.host}
				onretryhost={() => loadPart('host')}
				bind:vcpus
				bind:memoryMiB
				bind:pinning
				bind:pinned
				bind:exclusive
				bind:firmware
			/>
		</SettingGroup>
		<SettingGroup title={t('vms.new.step3')} id="vm-disks">
			<VmDisks
				{existing}
				{host}
				{volumes}
				{directory}
				{running}
				{busy}
				hostError={partErrors.host}
				onretryhost={() => loadPart('host')}
				ongrow={growDisk}
				ontouch={() => (touched = true)}
				bind:disks
				bind:grow
			/>
		</SettingGroup>
		<SettingGroup title={t('vms.form.installation')} id="vm-install">
			<VmInstall
				{media}
				{template}
				{running}
				virtioVolume={disks.find((d) => d.volume)?.volume ?? volumes[0]?.name ?? ''}
				virtioInitial={initial?.virtioISO ?? ''}
				virtioAuto={!existing}
				mediaError={partErrors.media}
				onretrymedia={() => loadPart('media')}
				bind:iso
				bind:virtioISO
				bind:virtioPending
				bind:autostart
			/>
		</SettingGroup>
		<SettingGroup title={t('vms.form.connections')} id="vm-connections">
			<VmConnections
				{status}
				{hardware}
				{shares}
				vmName={existing?.name}
				{template}
				{running}
				hardwareError={partErrors.hardware}
				sharesError={partErrors.shares}
				onretryhardware={() => loadPart('hardware')}
				onretryshares={() => loadPart('shares')}
				onbridgestate={bridgeState}
				bind:net
				bind:pci
				bind:usb
				bind:autoGPU
				bind:folders
			/>
		</SettingGroup>
		<SettingGroup title={t('vms.sched.title')} id="vm-schedule">
			<VmSchedule bind:draft={schedule} />
		</SettingGroup>
	</div>

	<aside class="sfacts" aria-labelledby="summary-title">
		<SettingGroup title={t('vms.new.summary')} id="summary">
			{@render fact(t('vms.new.name'), displayName.trim() || '–')}
			{@render fact(t('vms.new.template'), t(`vms.template.${template}`))}
			{@render fact(
				t('vms.new.vcpus'),
				`${vcpuCount}${pinning ? ` (CPU ${pinned.join(', ') || '–'})` : ''}`,
				true,
			)}
			{@render fact(t('vms.new.memory'), formatBytes(memoryMiB * MIB), true)}
			{@render fact(
				t('vms.form.network'),
				net.startsWith('network:')
					? (status?.networks?.find((n) => 'network:' + n.id === net)?.name ?? net)
					: t(net === 'bridge' ? 'vms.form.netBridge' : 'vms.form.netUser'),
			)}
			{@render fact(t('vms.autostart'), t(autostart ? 'vms.ov.yes' : 'vms.ov.no'))}
			{@render fact(
				t('vms.sched.title'),
				schedule.enabled ? t('vms.sched.count', { n: schedule.rules.length }) : t('vms.ov.no'),
			)}
			{@render fact(t('vms.new.medium'), iso.trim().split('/').at(-1) || '–', true)}
			{@render fact(t('vms.form.step4'), [...pci, ...usb].join(', ') || '–', true)}
			{@render fact(
				t('vms.form.step5'),
				folders.map((folder) => folder.tag).join(', ') || '–',
				true,
			)}
		</SettingGroup>
		{#if error}<div class="notice-error" role="alert">
				{error.text}{#if error.detail}<pre>{error.detail}</pre>{/if}
			</div>{/if}
		{#if openPoints.length > 0 && !busy}
			<div class="open-points" role="status">
				<span>{t('vms.form.open')}</span>
				<ul>
					{#each openPoints as point, index (index)}<li>{point}</li>{/each}
				</ul>
			</div>
		{/if}
		<button type="button" class="btn btn-primary" onclick={save} disabled={blocked}
			>{t('vms.submit.edit')}</button
		>
		<a class="btn" href="/vms?vm={existing.name}">{t('common.cancel')}</a>
	</aside>
</div>

{#if leaving}
	<Dialog title={t('shares.unsaved')} onclose={() => (leaving = null)}>
		<p>{t('vms.form.unsavedEdit')}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (leaving = null)}
				>{t('shares.keepEditing')}</button
			><button type="button" class="btn btn-warn" onclick={discard}>{t('shares.discard')}</button>
		</div>
	</Dialog>
{/if}

<style>
	.open-points {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		font-size: var(--text-base);
		color: var(--warn-text);
	}
	.open-points ul {
		margin: 0;
		padding-left: 1.1rem;
	}
	.layout {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 310px;
		align-items: start;
		gap: var(--space-5);
	}
	.steps {
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-5);
	}
	@media (max-width: 1100px) {
		.layout {
			grid-template-columns: minmax(0, 1fr) 280px;
		}
	}
	@media (max-width: 800px) {
		.layout {
			grid-template-columns: minmax(0, 1fr);
		}
		.layout > aside {
			position: static;
		}
	}
	.warn {
		color: var(--warn-text);
	}
	aside {
		min-width: 0;
		position: sticky;
		top: 80px;
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	/* The summary is a narrow column: a name is never broken inside a word,
	   a long value moves below its name. */
	aside :global(.srow-head) {
		flex-wrap: wrap;
	}
	aside :global(.srow-text) {
		flex: 1 1 auto;
		min-width: min-content;
	}
	aside :global(.srow-ctl) {
		flex: 1 1 auto;
		max-width: 100%;
	}
	pre {
		margin: var(--space-2) 0 0;
		font-family: var(--font-mono);
		font-size: var(--text-sm);
		white-space: pre-wrap;
		word-break: break-word;
	}
</style>
