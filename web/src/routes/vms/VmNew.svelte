<script lang="ts">
	// 1.44 (§127, owner 28.11.2026: "unübersichtlich, mittendrin kann ich den
	// Namen … auswählen … Autostart steht auch mittendrin … komplett
	// aufräumen"): a new VM on one page, no steps – the name on top, the two
	// start switches right below it ("viel weiter hochholen"), what should
	// run (template and where the system comes from), its power with − / +,
	// the network as cards, everything else under "Erweitert". A sticky bar
	// at the bottom sums it up.
	//
	// The disks follow where the system comes from (owner: "wird … direkt …
	// ausgewählt, dass ein Volume verwendet wird … sicherer und einfacher"):
	// a ready image is the one disk – used as it is or copied – and an ISO
	// gets exactly one empty disk. Further disks only under "Erweitert".
	import { untrack } from 'svelte';
	import { beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import {
		api,
		ApiError,
		type Hardware,
		type Share,
		type VM,
		type VMHost,
		type VMStatus,
	} from '#lib/api.ts';
	import ChoiceCards from '#lib/components/ChoiceCards.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import NetworkBridgeSetup from '#lib/components/NetworkBridgeSetup.svelte';
	import PageHead from '#lib/components/PageHead.svelte';
	import RetryNotice from '#lib/components/RetryNotice.svelte';
	import Segments from '#lib/components/Segments.svelte';
	import Stepper from '#lib/components/Stepper.svelte';
	import VirtCheck from '#lib/components/VirtCheck.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { guardWindowClose } from '#lib/desktop/unsaved.svelte.ts';
	import { GB, MIB, formatBytes } from '#lib/format.ts';
	import { apiErrorText, errorText, t } from '#lib/i18n/index.svelte.ts';
	import { radioKeys } from '#lib/radio-group.ts';
	import { storage } from '#lib/storage.svelte.ts';
	import { scheduleDraft, schedulePayload, scheduleProblems } from '#lib/vm-schedule.ts';
	import { newVMIdentifier, validVMDisplayName, vmLabel } from '#lib/vm-name.ts';
	import IsoPicker from './IsoPicker.svelte';
	import VmConnections from './VmConnections.svelte';
	import VmCpu from './VmCpu.svelte';
	import VmDisks from './VmDisks.svelte';
	import VmInstall from './VmInstall.svelte';
	import VmSchedule from './VmSchedule.svelte';
	import { rememberStartError } from './vm-page.ts';
	import {
		diskBlocked,
		folderProblem,
		freeOn,
		imageFolder,
		imageUse,
		newDiskPayload,
		type DiskDraft,
		type ImageUse,
		type SystemSource,
	} from './vm-form.ts';

	// The cards of "Was soll laufen?": the templates of titand (linux,
	// windows, other) and Home Assistant, a Linux VM from a ready image on
	// the home network.
	type Preset = 'windows' | 'linux' | 'homeassistant' | 'other';
	const PRESETS: { value: Preset; icon: IconName; tile: string }[] = [
		{ value: 'windows', icon: 'windows', tile: '#0a84ff' },
		{ value: 'linux', icon: 'linux', tile: '#ff9f0a' },
		{ value: 'homeassistant', icon: 'home', tile: '#30b0c7' },
		{ value: 'other', icon: 'file', tile: '#8e8e93' },
	];
	const templateOf = (preset: Preset): VM['template'] =>
		preset === 'windows' ? 'windows' : preset === 'other' ? 'other' : 'linux';

	let status = $state<VMStatus | null>(null);
	let host = $state<VMHost>({ cpus: [], images: [], disks: [] });
	let hardware = $state<Hardware | null>(null);
	let shares = $state<Share[]>([]);
	let media = $state<{ path: string; sizeBytes: number }[]>([]);
	let hostLoaded = $state(false);

	// What the page was opened with: an image (`?image=`, "Öffnen mit" from
	// the file manager) or an installation medium (`?iso=`).
	const handed = untrack(() => ({
		image: page.url.searchParams.get('image') ?? '',
		iso: page.url.searchParams.get('iso') ?? '',
	}));

	let displayName = $state('');
	let description = $state('');
	let startNow = $state(true);
	let autostart = $state(false);
	let preset = $state<Preset>('linux');
	const template = $derived(templateOf(preset));
	let source = $state<SystemSource>(handed.image ? 'image' : 'iso');
	let image = $state(handed.image);
	let use = $state<ImageUse>('copy');
	let iso = $state(handed.iso);
	let virtioISO = $state('');
	let virtioPending = $state(false);
	let vcpus = $state(2);
	// Kept in MiB as titand stores it; shown and stepped in decimal GB.
	let memoryMiB = $state(Math.round((2 * GB) / MIB));
	let sizeGB = $state(64);
	let format = $state<'qcow2' | 'raw'>('qcow2');
	let volume = $state('');
	let firmware = $state<'uefi' | 'bios'>('uefi');
	let secure = $state(false);
	let pinning = $state(false);
	let pinned = $state<number[]>([]);
	let exclusive = $state(false);
	let net = $state<VM['network']>('user');
	let pci = $state<string[]>([]);
	let usb = $state<string[]>([]);
	let autoGPU = $state(false);
	let folders = $state<{ path: string; tag: string; readOnly: boolean }[]>([]);
	let schedule = $state(scheduleDraft(undefined));
	let extra = $state<DiskDraft[]>([]);
	let grow = $state<Record<number, number>>({});
	let chosenDirectory = $state('');
	let reuseImageFolder = $state(true);
	let advanced = $state(false);
	let picking = $state(false);
	let busy = $state(false);
	let error = $state<{ text: string; detail: string } | null>(null);
	let bridgePending = $state(false);

	const volumes = $derived((storage.status?.volumes ?? []).filter((v) => v.mounted));
	const free = (name: string) => freeOn(volumes, name);
	const taken = $derived((status?.vms ?? []).map((vm) => vm.name));
	const name = $derived(newVMIdentifier(displayName, taken));
	const machine = $derived(status?.host);
	// The NAS keeps 2 GB for itself, like on the page of a VM.
	const maxMiB = $derived(
		machine ? Math.max(512, Math.floor((machine.memoryBytes - 2 * GB) / MIB)) : 64 * 1024,
	);
	const maxCPUs = $derived(machine?.cpus ?? 1);

	// --- loading -------------------------------------------------------------
	const fail = (err: unknown) => (error = { text: apiErrorText(err), detail: '' });
	const PARTS = ['host', 'hardware', 'shares', 'media'] as const;
	type Part = (typeof PARTS)[number];
	let partErrors = $state<Partial<Record<Part, string>>>({});
	const readers: Record<Part, () => Promise<unknown>> = {
		host: () =>
			api.get<VMHost>('/vms/host').then((res) => {
				host = res;
				hostLoaded = true;
			}),
		hardware: () => api.get<Hardware>('/hardware').then((res) => (hardware = res)),
		shares: () =>
			api.get<Share[]>('/shares').then((res) => (shares = res.filter((share) => share.available))),
		media: () => api.get<{ media: typeof media }>('/vms/media').then((res) => (media = res.media)),
	};
	function loadPart(part: Part) {
		delete partErrors[part];
		readers[part]().catch((err) => (partErrors[part] = apiErrorText(err)));
	}
	let bridgeChecked = false;
	$effect(() => {
		api.get<VMStatus>('/vms').then((res) => {
			status = res;
			vcpus = Math.min(2, res.host.cpus);
			if (!touched && !bridgeChecked) net = res.bridge ? 'bridge' : 'user';
		}, fail);
		untrack(() => {
			for (const part of PARTS) loadPart(part);
		});
	});
	async function bridgeState(ready: boolean, pending: boolean) {
		bridgePending = pending;
		if (ready && !bridgeChecked) {
			bridgeChecked = true;
			try {
				status = await api.get<VMStatus>('/vms');
				if (status.bridge) net = 'bridge';
			} catch (err) {
				fail(err);
			}
		} else if (!ready) bridgeChecked = false;
	}
	// The place of the disk: the first mounted volume until one is chosen.
	$effect(() => {
		if (!volume && volumes.length) volume = volumes[0].name;
	});

	// --- the image -----------------------------------------------------------
	const images = $derived(host.images);
	const chosenImage = $derived(images.find((entry) => entry.path === image));
	/** A file chosen with "Andere Datei wählen …" that the image search did not list. */
	const otherImage = $derived(image && !chosenImage ? image : '');
	const folder = $derived(
		imageFolder(
			image,
			(status?.vms ?? []).map((vm) => vm.directory || vm.name),
		),
	);
	// "Direkt verwenden" comes first when the image lies in the folder this
	// VM gets (its name, or the folder typed under "Erweitert").
	const ownFolder = $derived(!!folder && folder.directory === (chosenDirectory.trim() || name));
	const useChoice = $derived(imageUse(image, chosenImage, ownFolder ? folder : null));
	// Every new choice of an image asks again how to use it: direct when the
	// file lies in a folder that becomes this VM's, copy otherwise. The size
	// starts at the image's own.
	let lastImage = '';
	$effect(() => {
		const path = image;
		const known = chosenImage;
		const choice = useChoice;
		const place = folder;
		const key = `${path}|${known ? known.virtualBytes : ''}|${choice.preferDirect}`;
		if (key === lastImage) return;
		lastImage = key;
		untrack(() => {
			use = choice.preferDirect ? 'direct' : 'copy';
			if (known && known.virtualBytes > 0) sizeGB = Math.ceil(known.virtualBytes / GB);
			if (use === 'direct' && place) volume = place.volume;
		});
	});
	$effect(() => {
		if (!useChoice.direct && use === 'direct') use = 'copy';
	});
	const minGB = $derived(
		source === 'image' && chosenImage ? Math.max(1, Math.ceil(chosenImage.virtualBytes / GB)) : 1,
	);
	// The image from "Öffnen mit" is chosen once the search knows it, too.
	$effect(() => {
		if (!hostLoaded || preset !== 'homeassistant' || source !== 'image' || image) return;
		const haos = images.find((entry) => /haos/i.test(entry.path) && !entry.usedBy);
		if (haos) untrack(() => (image = haos.path));
	});

	function choosePreset(next: Preset) {
		preset = next;
		if (next === 'homeassistant') {
			source = 'image';
			if (status?.bridge) net = 'bridge';
			if (memoryMiB * MIB < 4 * GB) memoryMiB = Math.round((4 * GB) / MIB);
			if (!image) {
				const haos = images.find((entry) => /haos/i.test(entry.path) && !entry.usedBy);
				if (haos) image = haos.path;
			}
		} else if (next === 'windows') {
			// Windows 11 asks for 4.3 GB at least, a TPM and Secure Boot.
			if (memoryMiB * MIB < 5 * GB) memoryMiB = Math.round((5 * GB) / MIB);
		}
	}
	// Windows 11 asks for a TPM and Secure Boot: on with that template and
	// UEFI unless switched off, not offered with the others.
	$effect(() => {
		secure = template === 'windows' && firmware === 'uefi';
	});
	$effect(() => {
		if (template !== 'windows') {
			virtioISO = '';
			virtioPending = false;
		}
	});

	// --- steps of − / + --------------------------------------------------------
	// Rounded to a tenth, so 1907 MiB counts as the 2 GB it was made from.
	const memoryGB = $derived(Math.round(((memoryMiB * MIB) / GB) * 10) / 10);
	const toMiB = (gb: number) => Math.round((gb * GB) / MIB);
	function memoryDown() {
		const gb = memoryGB > 1 ? Math.ceil(memoryGB) - 1 : 0.5;
		memoryMiB = Math.max(512, toMiB(gb));
	}
	function memoryUp() {
		const gb = memoryGB < 1 ? 1 : Math.floor(memoryGB) + 1;
		memoryMiB = Math.min(maxMiB, toMiB(gb));
	}
	const STEP = 8;
	const sizeDown = () => (sizeGB = Math.max(minGB, Math.ceil(sizeGB / STEP) * STEP - STEP));
	const sizeUp = () => (sizeGB = Math.min(16384, Math.floor(sizeGB / STEP) * STEP + STEP));

	// --- the disks -------------------------------------------------------------
	const direct = $derived(source === 'image' && use === 'direct');
	const copying = $derived(source === 'image' && use === 'copy');
	/** The direct image grows after the VM is made (POST /grow), before its first start. */
	const growDirect = $derived(direct && !!chosenImage && sizeGB * GB > chosenImage.virtualBytes);
	const systemDisk = $derived(newDiskPayload(source, use, image, { format, sizeGB, volume }));
	const copies = $derived(copying || extra.some((disk) => disk.mode === 'copy'));
	const directory = $derived(
		chosenDirectory.trim() ||
			(direct && reuseImageFolder && folder?.volume === volume ? folder.directory : '') ||
			name,
	);

	// --- what keeps the page from being sent --------------------------------------
	const duplicateName = $derived(
		(status?.vms ?? []).some(
			(vm) => vmLabel(vm).toLowerCase() === displayName.trim().toLowerCase(),
		),
	);
	const nameProblem = $derived(
		displayName.trim() === ''
			? ''
			: !validVMDisplayName(displayName)
				? t('vms.displayNameInvalid')
				: duplicateName
					? t('vms.new.nameExists')
					: '',
	);
	const openPoints = $derived.by(() => {
		const list: string[] = [];
		if (displayName.trim() === '') list.push(t('vms.form.openName'));
		else if (nameProblem) list.push(nameProblem);
		if (volumes.length === 0) list.push(t('vms.new.needVolume'));
		if (source === 'image' && !image) list.push(t('vmnew.openImage'));
		if (!direct && format === 'raw' && sizeGB * GB > free(volume))
			list.push(t('vms.new.rawTooLarge', { free: formatBytes(free(volume)) }));
		if (!(sizeGB >= minGB)) list.push(t('vmnew.openSize', { min: `${minGB} GB` }));
		extra.forEach((disk, index) => {
			if (diskBlocked(disk, host.images, free))
				list.push(t('vms.form.openDiskInvalid', { n: index + 2 }));
		});
		if (pinning && pinned.length === 0) list.push(t('vms.form.warnNone'));
		folders.forEach((entry, index) => {
			const issue = folderProblem(folders, entry, index);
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
	const blocked = $derived(busy || openPoints.length > 0 || !status);

	// --- summary of the bar at the bottom ----------------------------------------
	const fileName = (path: string) => path.split('/').at(-1) ?? path;
	const stem = (path: string) => fileName(path).replace(/\.[^.]+$/, '');
	const networkName = $derived(
		net.startsWith('network:')
			? (status?.networks?.find((n) => 'network:' + n.id === net)?.name ?? net)
			: t(net === 'bridge' ? 'vmhw.home' : 'vmhw.private'),
	);
	const willStart = $derived(startNow && !copies);
	const summary = $derived(
		[
			t('vmhw.cores', { count: vcpus }),
			formatBytes(memoryMiB * MIB),
			`${extra.length ? t('vmnew.sumDisks', { count: 1 + extra.length }) : t('vmnew.sumDisk')} (${
				source === 'iso'
					? t('vmnew.sumNew', { size: `${sizeGB} GB` })
					: image
						? t(direct ? 'vmnew.sumDirect' : 'vmnew.sumCopy', {
								file: stem(image),
								size: `${sizeGB} GB`,
							})
						: '–'
			})`,
			networkName,
			startNow && copies
				? t('vmnew.sumAfterCopy')
				: t(willStart ? 'vmnew.sumStartNow' : 'vmnew.sumStartLater'),
		].join(' · '),
	);

	// --- unsaved input ---------------------------------------------------------
	let touched = $state(false);
	const touch = () => (touched = true);
	let done = false;
	guardWindowClose(() => touched && !busy && !done);
	let leaving = $state<URL | null>(null),
		allowNavigation = false;
	beforeNavigate((navigation) => {
		if (!touched || busy || done || allowNavigation || navigation.willUnload) return;
		navigation.cancel();
		leaving = navigation.to?.url ?? null;
	});
	function unload(event: BeforeUnloadEvent) {
		if (touched && !busy && !done) {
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

	// --- creating ----------------------------------------------------------------
	function problem(err: unknown) {
		const code = err instanceof ApiError ? err.code : 'internal';
		error = {
			text: errorText(code),
			detail:
				['vm_failed', 'hardware_incomplete_group', 'invalid_folder', 'bad_image'].includes(code) &&
				err instanceof ApiError
					? err.message
					: '',
		};
	}
	const failure = (err: unknown) =>
		err instanceof ApiError
			? { code: err.code, message: err.message }
			: { code: 'internal', message: String(err) };

	async function create() {
		if (blocked) return;
		busy = true;
		error = null;
		try {
			const made = await api.post<{
				started?: boolean;
				startError?: { code: string; message: string };
			}>('/vms', {
				name,
				directory: directory !== name ? directory : undefined,
				// A VM that only uses an image as it is keeps its folder where the owner chose.
				volume: direct ? volume : undefined,
				displayName: displayName.trim(),
				description,
				template,
				firmware,
				autostart,
				powerSchedule: schedulePayload(schedule),
				tpm: secure,
				secureBoot: secure,
				vcpus: pinning ? pinned.length : vcpus,
				memoryMiB,
				cpuPin: pinning ? pinned : [],
				exclusive: pinning && exclusive,
				iso: iso.trim(),
				virtioISO: virtioISO.trim(),
				folders: folders.map((entry) => ({
					path: entry.path.trim().replace(/\/+$/, ''),
					tag: entry.tag,
					readOnly: entry.readOnly,
				})),
				pci,
				autoGPU,
				usb,
				network: net,
				disks: [
					systemDisk,
					...extra.map((disk) =>
						disk.mode === 'direct' || disk.mode === 'block'
							? { path: disk.path }
							: {
									format: disk.format,
									sizeBytes: Math.round(disk.sizeGB * GB),
									volume: disk.volume,
									source: disk.mode === 'copy' ? disk.path : undefined,
								},
					),
				],
				// A copy is made in the background and a direct image grows first.
				start: willStart && !growDirect,
			});
			done = true;
			if (made?.startError) rememberStartError(name, made.startError);
			else if (growDirect) {
				// The image used as it is grows before its first start; the VM
				// exists already, so a problem is told on its page.
				try {
					await api.post(`/vms/${encodeURIComponent(name)}/grow`, {
						disk: 0,
						sizeBytes: Math.round(sizeGB * GB),
					});
					if (willStart) await api.post(`/vms/${encodeURIComponent(name)}/start`);
				} catch (err) {
					rememberStartError(name, failure(err));
				}
			}
			await goto(`/vms?vm=${encodeURIComponent(name)}`);
		} catch (err) {
			done = false;
			problem(err);
			busy = false;
		}
	}

	// --- what the rows say -------------------------------------------------------
	const placeOf = (path: string) =>
		path
			.replace(/^\/mnt\//, '')
			.split('/')
			.slice(0, -1)
			.join(' › ');
	const vmName = (id: string) => {
		const vm = status?.vms.find((entry) => entry.name === id);
		return vm ? vmLabel(vm) : id;
	};
	const imageLine = (entry: VMHost['images'][number]) =>
		[
			placeOf(entry.path),
			formatBytes(entry.actualBytes),
			entry.format,
			entry.usedBy ? t('vmnew.imageUsedBy', { vm: vmName(entry.usedBy) }) : '',
		]
			.filter(Boolean)
			.join(' · ');
	const presetLabel = (value: Preset) => t(`vmnew.preset.${value}`);
	const advancedCount = 11;
	const advancedLine = $derived(
		[
			firmware === 'uefi' ? 'UEFI' : 'BIOS',
			template === 'linux' ? 'VirtIO' : 'SATA',
			direct ? (chosenImage?.format ?? 'qcow2') : format,
			'q35',
		].join(' · '),
	);
	const headTile = $derived(PRESETS.find((entry) => entry.value === preset) ?? PRESETS[1]);
</script>

<svelte:window onbeforeunload={unload} />

<PageHead title={t('vmnew.title')} />

{#if host?.virt}<VirtCheck virt={host.virt} problemsOnly />{:else if status && !status.kvm}<p
		class="notice-warn"
		role="status"
	>
		{t('vms.noKvm')}
	</p>{/if}
{#if storage.status && volumes.length === 0}<p class="notice-warn" role="status">
		{t('vms.new.needVolume')}
	</p>{/if}

<div
	class="vmnew"
	oninput={touch}
	onchange={touch}
	onpointerdown={touch}
	onkeydown={touch}
	role="presentation"
>
	<!-- 1. The name -->
	<div class="head">
		<span class="head-tile" style:--tile={headTile.tile} aria-hidden="true"
			><Icon name={headTile.icon} size={34} fill /></span
		>
		<div class="head-name">
			<label class="name-label" for="vm-name">{t('vms.new.name')}</label>
			<input
				id="vm-name"
				class="field name-field"
				type="text"
				bind:value={displayName}
				maxlength="160"
				aria-invalid={nameProblem !== ''}
				aria-describedby="vm-name-state"
				disabled={busy}
				placeholder={t('vms.form.displayNameExample')}
			/>
			<p class="name-state" id="vm-name-state" role="status">
				{#if nameProblem}<span class="warn"><Icon name="warning" size={14} />{nameProblem}</span>
				{:else if displayName.trim() && status}<span class="ok"
						><Icon name="check" size={14} />{t('vmnew.nameFree')}</span
					>{/if}
			</p>
		</div>
	</div>

	<!-- 2. Starting, right under the name -->
	<SettingGroup title={t('vmnew.start')} id="vm-start">
		<SettingRow
			title={t('vmnew.startNow')}
			desc={copies ? t('vmnew.startNowCopy') : undefined}
			for="vm-start-now"
		>
			{#snippet control()}<input
					id="vm-start-now"
					class="switch"
					type="checkbox"
					role="switch"
					bind:checked={startNow}
					disabled={busy || !status?.kvm}
				/>{/snippet}
		</SettingRow>
		<SettingRow title={t('vmnew.autostart')} desc={t('vmhw.autostartHint')} for="vm-autostart">
			{#snippet control()}<input
					id="vm-autostart"
					class="switch"
					type="checkbox"
					role="switch"
					bind:checked={autostart}
					disabled={busy}
				/>{/snippet}
		</SettingRow>
	</SettingGroup>

	<!-- 3. What should run, and from where -->
	<SettingGroup title={t('vmnew.what')} id="vm-what">
		<div class="block">
			<ChoiceCards
				grid
				label={t('vmnew.what')}
				value={preset}
				onchange={choosePreset}
				options={PRESETS.map((entry) => ({
					value: entry.value,
					title: presetLabel(entry.value),
					icon: entry.icon,
					tile: entry.tile,
				}))}
			/>
			<div class="source-row">
				<span class="source-label" id="vm-source-label">{t('vmnew.source')}</span>
				<Segments
					compact
					label={t('vmnew.source')}
					bind:value={source}
					options={[
						{ value: 'iso', label: t('vmnew.source.iso') },
						{ value: 'image', label: t('vmnew.source.image') },
					]}
				/>
			</div>

			{#if source === 'image'}
				<h3 class="sub-title" id="vm-image-title">{t('vmnew.which')}</h3>
				{#if partErrors.host}<RetryNotice
						text={partErrors.host}
						onretry={() => loadPart('host')}
					/>{/if}
				<!-- svelte-ignore a11y_interactive_supports_focus -->
				<div
					class="images"
					role="radiogroup"
					aria-labelledby="vm-image-title"
					onkeydown={radioKeys}
				>
					{#each images as entry, i (entry.path)}
						<button
							type="button"
							role="radio"
							class="image"
							aria-checked={image === entry.path}
							tabindex={image === entry.path || (!image && i === 0) ? 0 : -1}
							onclick={() => (image = entry.path)}
						>
							<span class="mark" aria-hidden="true"
								>{#if image === entry.path}<Icon name="check" size={16} />{/if}</span
							>
							<span class="file-ico" aria-hidden="true"><Icon name="file" size={20} /></span>
							<span class="image-text">
								<span class="image-name">{fileName(entry.path)}</span>
								<span class="image-place">{imageLine(entry)}</span>
							</span>
						</button>
					{/each}
					{#if otherImage}
						<button type="button" role="radio" class="image" aria-checked="true" tabindex="0">
							<span class="mark" aria-hidden="true"><Icon name="check" size={16} /></span>
							<span class="file-ico" aria-hidden="true"><Icon name="file" size={20} /></span>
							<span class="image-text">
								<span class="image-name">{fileName(otherImage)}</span>
								<span class="image-place">{placeOf(otherImage)} · {t('vmnew.imageUnknown')}</span>
							</span>
						</button>
					{/if}
					{#if hostLoaded && images.length === 0 && !otherImage}<p class="muted none">
							{t('vmnew.noImages')}
						</p>{/if}
					<button type="button" class="image other" onclick={() => (picking = true)}>
						<span class="mark" aria-hidden="true"></span>
						<span class="file-ico" aria-hidden="true"><Icon name="folder" size={20} /></span>
						<span class="image-text"><span class="image-name">{t('vmnew.other')}</span></span>
						<Icon name="chevronRight" size={16} />
					</button>
				</div>

				{#if image}
					<h3 class="sub-title">{t('vmnew.use')}</h3>
					<ChoiceCards
						label={t('vmnew.use')}
						bind:value={use}
						options={[
							{
								value: 'direct',
								title: t('vmnew.use.direct'),
								desc: t('vmnew.use.directDesc'),
								icon: 'check',
								disabled: !useChoice.direct,
							},
							{
								value: 'copy',
								title: t('vmnew.use.copy'),
								desc: t('vmnew.use.copyDesc'),
								icon: 'copy',
							},
						]}
					/>
				{/if}
			{:else}
				<VmInstall
					{media}
					{template}
					running={false}
					virtioVolume={volume || volumes[0]?.name || ''}
					virtioInitial=""
					virtioAuto
					mediaError={partErrors.media}
					onretrymedia={() => loadPart('media')}
					autostartRow={false}
					bind:iso
					bind:virtioISO
					bind:virtioPending
					bind:autostart
				/>
			{/if}
		</div>
	</SettingGroup>
	{#if source === 'image' && image}
		<p class="note">
			<Icon name="info" size={14} />
			<span
				>{#if useChoice.reason === 'used'}{t('vmnew.useNote.used', {
						vm: vmName(chosenImage?.usedBy ?? ''),
					})}{:else if useChoice.reason === 'format'}{t('vmnew.useNote.format', {
						format: chosenImage?.format ?? fileName(image).split('.').at(-1) ?? '',
					})}{:else if use === 'direct' && ownFolder && folder}{t('vmnew.useNote.folder', {
						folder: `${folder.volume} › vms › ${folder.directory}`,
					})}{/if}
				{t('vmnew.useNote.noExtra')}</span
			>
		</p>
	{:else if source === 'iso'}
		<p class="note"><Icon name="info" size={14} /><span>{t('vmnew.isoNote')}</span></p>
	{/if}

	<!-- 4. Power -->
	<SettingGroup title={t('vmhw.power')} id="vm-power">
		<SettingRow title={t('vms.ov.cpus')} desc={t('vmhw.cpusHint', { count: maxCPUs })}>
			{#snippet control()}<Stepper
					label={t('vms.ov.cpus')}
					value={t('vmhw.cores', { count: pinning ? pinned.length : vcpus })}
					disabled={busy || pinning}
					canDown={vcpus > 1}
					canUp={vcpus < maxCPUs}
					ondown={() => (vcpus = Math.max(1, vcpus - 1))}
					onup={() => (vcpus = Math.min(maxCPUs, vcpus + 1))}
				/>{/snippet}
		</SettingRow>
		<SettingRow title={t('vms.ov.memory')}>
			{#snippet description()}
				<span>{t('vmhw.memoryHint', { max: formatBytes(maxMiB * MIB) })}</span>
				{#if template === 'windows' && memoryMiB < 4096}<span class="warn block-line"
						>{t('vms.new.memoryWindows')}</span
					>{/if}
				{#if machine && memoryMiB * MIB > (machine.availableMemoryBytes ?? machine.memoryBytes - machine.usedMemoryBytes)}<span
						class="warn block-line"
						>{t('vms.new.memoryOver', {
							free: formatBytes(
								machine.availableMemoryBytes ?? machine.memoryBytes - machine.usedMemoryBytes,
							),
						})}</span
					>{/if}
			{/snippet}
			{#snippet control()}<Stepper
					label={t('vms.ov.memory')}
					value={formatBytes(memoryMiB * MIB)}
					disabled={busy}
					canDown={memoryMiB > 512}
					canUp={memoryMiB < maxMiB}
					ondown={memoryDown}
					onup={memoryUp}
				/>{/snippet}
		</SettingRow>
		<SettingRow
			title={t('vmhw.disk')}
			desc={source === 'iso'
				? t('vmnew.diskNew')
				: direct
					? t('vmnew.diskDirect', { min: `${minGB} GB` })
					: t('vmnew.diskCopy', { min: `${minGB} GB` })}
		>
			{#snippet control()}<Stepper
					label={t('vmhw.disk')}
					value="{sizeGB} GB"
					disabled={busy}
					canDown={sizeGB > minGB}
					canUp={sizeGB < 16384}
					ondown={sizeDown}
					onup={sizeUp}
				>
					<span class="size-field"
						><input
							class="field size-input"
							type="number"
							min={minGB}
							max="16384"
							bind:value={sizeGB}
							aria-label={t('vmnew.diskField')}
						/><span>GB</span></span
					>
				</Stepper>{/snippet}
		</SettingRow>
		<SettingRow
			title={t('vmnew.place')}
			for="vm-volume"
			desc={direct ? t('vmnew.placeDirect') : t('vmnew.placeDisk')}
		>
			{#snippet control()}<select
					id="vm-volume"
					class="field"
					bind:value={volume}
					disabled={busy || volumes.length === 0}
				>
					{#each volumes as entry (entry.name)}<option value={entry.name}
							>{t('vmnew.placeOption', {
								volume: entry.name,
								free: formatBytes(entry.sizeBytes - entry.usedBytes),
							})}</option
						>{/each}
				</select>{/snippet}
		</SettingRow>
	</SettingGroup>
	{#if !direct && format !== 'raw' && sizeGB * GB > free(volume) && volumes.length}<p
			class="note warn"
		>
			{t('vms.new.qcowOver', { free: formatBytes(free(volume)) })}
		</p>{/if}

	<!-- 5. Network -->
	<SettingGroup title={t('vms.ov.network')} id="vm-network">
		<ChoiceCards
			label={t('vms.ov.network')}
			bind:value={net}
			disabled={busy}
			options={[
				{
					value: 'user',
					title: t('vmhw.private'),
					desc: t('vmhw.privateHint'),
					icon: 'shield',
				},
				{
					value: 'bridge',
					title: t('vmhw.home'),
					desc: status?.bridge ? t('vmhw.homeHint') : t('vmhw.noBridge'),
					icon: 'home',
					disabled: !status?.bridge,
				},
				...(status?.networks?.filter((n) => n.bridge) ?? []).map((n) => ({
					value: `network:${n.id}` as const,
					title: n.name,
					desc: n.vlan ? `VLAN ${n.vlan}` : t('vmhw.own'),
					icon: 'globe' as const,
				})),
			]}
		/>
		<NetworkBridgeSetup onstate={bridgeState} />
	</SettingGroup>

	<!-- 6. Everything else -->
	<SettingGroup title={t('vmnew.advanced')} id="vm-advanced">
		{#snippet tools()}<button
				type="button"
				class="link-btn"
				aria-expanded={advanced}
				aria-controls="vm-advanced"
				onclick={() => (advanced = !advanced)}
				>{advanced
					? t('vmnew.advancedHide')
					: t('vmnew.advancedShow', { count: advancedCount })}</button
			>{/snippet}
		{#if !advanced}
			<button type="button" class="srow plain fold" onclick={() => (advanced = true)}>
				<span class="srow-head">
					<span class="srow-text">
						<span class="srow-title">{advancedLine}</span>
						<span class="srow-desc">{t('vmnew.advancedDesc')}</span>
					</span>
					<span class="srow-chev" aria-hidden="true"><Icon name="chevronRight" size={16} /></span>
				</span>
			</button>
		{:else}
			<SettingRow title={t('vmnew.firmware')} desc={t('vmnew.firmwareDesc')}>
				{#snippet control()}<Segments
						compact
						label={t('vmnew.firmware')}
						bind:value={firmware}
						options={[
							{ value: 'uefi', label: 'UEFI', hint: t('vms.form.uefi') },
							{ value: 'bios', label: 'BIOS', hint: t('vms.form.bios') },
						]}
					/>{/snippet}
			</SettingRow>
			{#if template === 'windows' && firmware === 'uefi'}
				<SettingRow title={t('vms.form.secure')} desc={t('vms.form.secureNote')} for="vm-secure">
					{#snippet control()}<input
							id="vm-secure"
							class="switch"
							type="checkbox"
							role="switch"
							bind:checked={secure}
						/>{/snippet}
				</SettingRow>
			{/if}
			{#if firmware === 'bios' && template === 'windows'}<p class="note warn inset">
					{t('vms.form.biosWindows')}
				</p>{/if}
			<SettingRow title={t('vmhw.bus')} desc={t('vmhw.busHint')}>
				{#snippet control()}<Segments
						compact
						disabled
						label={t('vmhw.bus')}
						value={template === 'linux' ? 'virtio' : 'sata'}
						options={[
							{ value: 'virtio', label: 'VirtIO' },
							{ value: 'sata', label: 'SATA' },
						]}
					/>{/snippet}
			</SettingRow>
			<SettingRow
				title={t('vmnew.format')}
				desc={direct ? t('vmnew.formatDirect') : t('vmnew.formatDesc')}
			>
				{#snippet control()}<Segments
						compact
						disabled={direct}
						label={t('vmnew.format')}
						value={direct ? (chosenImage?.format === 'raw' ? 'raw' : 'qcow2') : format}
						onchange={(value) => (format = value)}
						options={[
							{ value: 'qcow2', label: 'qcow2' },
							{ value: 'raw', label: 'raw' },
						]}
					/>{/snippet}
			</SettingRow>
			<SettingRow id="vm-cpu-mode" title={t('vmnew.cpu')} desc={t('vmnew.cpuDesc')}>
				<div class="srow-block">
					<VmCpu
						{status}
						cpus={host.cpus}
						editing={false}
						running={false}
						{busy}
						{template}
						{secure}
						hostError={partErrors.host}
						onretryhost={() => loadPart('host')}
						pinningOnly
						bind:vcpus
						bind:memoryMiB
						bind:pinning
						bind:pinned
						bind:exclusive
						bind:firmware
					/>
					<p class="muted small">{t('vms.new.cpuMode')}</p>
				</div>
			</SettingRow>
			<SettingRow title={t('vmnew.machine')} desc={t('vmnew.machineDesc')}>
				{#snippet control()}<span class="value">q35</span>{/snippet}
			</SettingRow>
			<VmConnections
				{status}
				{hardware}
				{shares}
				{template}
				running={false}
				network={false}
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
			<SettingRow
				id="vm-schedule-row"
				title={t('vms.sched.title')}
				summary={schedule.enabled
					? t('vms.sched.count', { n: schedule.rules.length })
					: t('vms.sched.off')}
			>
				<div class="srow-block"><VmSchedule bind:draft={schedule} /></div>
			</SettingRow>
			<SettingRow
				id="vm-more-disks"
				title={t('vmnew.moreDisks')}
				summary={String(extra.length)}
				desc={t('vmnew.moreDisksDesc')}
			>
				<div class="srow-block">
					<VmDisks
						{host}
						{volumes}
						{directory}
						running={false}
						{busy}
						hostError={partErrors.host}
						onretryhost={() => loadPart('host')}
						ongrow={() => {}}
						ontouch={touch}
						offset={direct ? 0 : 1}
						dataOnly
						bind:disks={extra}
						bind:grow
					/>
				</div>
			</SettingRow>
			{#if source === 'image'}
				<SettingRow id="vm-medium-row" title={t('vmnew.medium')} desc={t('vmnew.mediumDesc')}>
					<div class="srow-block">
						<VmInstall
							{media}
							{template}
							running={false}
							virtioVolume={volume || volumes[0]?.name || ''}
							virtioInitial=""
							virtioAuto={false}
							mediaError={partErrors.media}
							onretrymedia={() => loadPart('media')}
							autostartRow={false}
							bind:iso
							bind:virtioISO
							bind:virtioPending
							bind:autostart
						/>
					</div>
				</SettingRow>
			{/if}
			<SettingRow
				id="vm-directory"
				title={t('vmnew.folder')}
				summary={`${volume} › vms › ${directory}`}
			>
				<div class="srow-block dir">
					<label class="small" for="vm-directory-name">{t('vms.directoryHint')}</label>
					<input
						id="vm-directory-name"
						class="field"
						bind:value={chosenDirectory}
						placeholder={directory}
						disabled={busy}
					/>
					{#if direct && folder && folder.volume === volume}<label class="check-line"
							><input
								type="checkbox"
								class="switch"
								role="switch"
								bind:checked={reuseImageFolder}
								disabled={busy || !!chosenDirectory.trim()}
							/>{t('vms.reuseDirectory', { name: folder.directory })}</label
						>{/if}
				</div>
			</SettingRow>
			<SettingRow title={t('vmnew.description')} for="vm-description">
				{#snippet control()}<input
						id="vm-description"
						class="field"
						type="text"
						bind:value={description}
						maxlength="200"
						placeholder={t('vmnew.optional')}
					/>{/snippet}
			</SettingRow>
		{/if}
	</SettingGroup>

	<!-- The bar at the bottom: what will be made, and the buttons. -->
	<div class="footer" role="region" aria-label={t('vms.new.summary')}>
		<div class="footer-text">
			<p class="sum">{summary}</p>
			{#if error}<div class="notice-error" role="alert">
					{error.text}{#if error.detail}<pre>{error.detail}</pre>{/if}
				</div>{/if}
			{#if openPoints.length > 0 && !busy && touched}
				<div class="open-points" role="status">
					<span>{t('vms.form.open')}</span>
					<ul>
						{#each openPoints as point, index (index)}<li>{point}</li>{/each}
					</ul>
				</div>
			{/if}
		</div>
		<div class="footer-actions">
			<a class="btn" href="/vms">{t('common.cancel')}</a>
			<button type="button" class="btn btn-primary" onclick={create} disabled={blocked}
				>{busy ? t('vmnew.creating') : t('vmnew.create')}</button
			>
		</div>
	</div>
</div>

{#if picking}<IsoPicker
		title={t('vmnew.pickTitle')}
		text={t('vmnew.pickText')}
		initial={image}
		submit={t('vmnew.pickSubmit')}
		images={images.map((entry) => ({ path: entry.path, sizeBytes: entry.actualBytes }))}
		onpick={(path) => {
			image = path;
			picking = false;
		}}
		onclose={() => (picking = false)}
	/>{/if}

{#if leaving}
	<Dialog title={t('shares.unsaved')} onclose={() => (leaving = null)}>
		<p>{t('vms.form.unsavedNew')}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (leaving = null)}
				>{t('shares.keepEditing')}</button
			><button type="button" class="btn btn-warn" onclick={discard}>{t('shares.discard')}</button>
		</div>
	</Dialog>
{/if}

<style>
	.vmnew {
		display: flex;
		flex-direction: column;
		gap: var(--space-5);
		width: 100%;
		max-width: 980px;
		margin: 0 auto;
		min-width: 0;
	}
	.head {
		display: flex;
		align-items: center;
		gap: var(--space-4);
		min-width: 0;
	}
	.head-tile {
		display: grid;
		place-items: center;
		flex: none;
		width: 64px;
		height: 64px;
		border-radius: 18px;
		color: #fff;
		background-color: var(--tile);
		background-image: linear-gradient(170deg, rgb(255 255 255 / 0.3), rgb(0 0 0 / 0.15));
		box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.3);
	}
	.head-name {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	.name-label {
		color: var(--muted);
		font-size: var(--text-sm);
		font-weight: 600;
	}
	.name-field {
		height: 46px;
		font-size: var(--text-lg);
		font-weight: 700;
	}
	.name-state {
		min-height: 1.3em;
		margin: 0;
		font-size: var(--text-sm);
	}
	.name-state span,
	.note {
		display: inline-flex;
		align-items: flex-start;
		gap: var(--space-1-5);
	}
	.ok {
		color: var(--ok-text);
	}
	.warn {
		color: var(--warn-text);
	}
	.block {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		padding: var(--space-3);
		border-radius: var(--ios-radius, 20px);
		background: var(--ios-row, var(--surface));
		min-width: 0;
	}
	.source-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2) var(--space-3);
		padding: var(--space-2) var(--space-1) 0;
	}
	.source-label,
	.sub-title {
		font-weight: 600;
		font-size: var(--text-base);
	}
	.sub-title {
		margin: var(--space-2) var(--space-1) 0;
	}
	.images {
		display: flex;
		flex-direction: column;
		border-radius: calc(16px * var(--radius-scale, 1));
		background: color-mix(in srgb, var(--text) 4%, transparent);
		overflow: hidden;
	}
	.image {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		width: 100%;
		min-height: 54px;
		padding: var(--space-2) var(--space-4);
		border: 0;
		border-top: 1px solid var(--ios-sep, var(--border));
		background: transparent;
		color: var(--text);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.image:first-child {
		border-top: 0;
	}
	.image:hover {
		background: color-mix(in srgb, var(--text) 5%, transparent);
	}
	.image:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.image[aria-checked='true'] .mark {
		color: color-mix(in srgb, var(--accent) 78%, var(--text));
	}
	.mark {
		flex: none;
		width: 18px;
		display: grid;
		place-items: center;
	}
	.file-ico {
		flex: none;
		color: var(--muted);
		display: grid;
	}
	.image-text {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 2px;
	}
	.image-name {
		overflow-wrap: anywhere;
	}
	.image-place {
		color: var(--muted);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.other {
		color: color-mix(in srgb, var(--accent) 78%, var(--text));
	}
	.other .file-ico {
		color: inherit;
	}
	.none {
		margin: 0;
		padding: var(--space-3) var(--space-4);
	}
	.note {
		margin: calc(var(--space-3) * -1) var(--space-4) 0;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.note :global(svg) {
		flex: none;
		margin-top: 2px;
	}
	.note.warn {
		color: var(--warn-text);
	}
	.note.inset {
		margin: 0;
		padding: 0 var(--space-4) var(--space-2);
	}
	.block-line {
		display: block;
	}
	.size-field {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		font-weight: 600;
	}
	.size-input {
		width: 6.5em;
		text-align: center;
		font-weight: 600;
	}
	.value {
		font-weight: 600;
	}
	.link-btn {
		padding: 0;
		border: 0;
		background: none;
		color: color-mix(in srgb, var(--accent) 78%, var(--text));
		font: inherit;
		cursor: pointer;
	}
	.link-btn:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.fold {
		width: 100%;
		border: 0;
		color: var(--text);
		font: inherit;
		text-align: start;
		cursor: pointer;
		border-radius: var(--ios-radius, 20px);
	}
	.fold .srow-head {
		display: flex;
		align-items: center;
	}
	.fold .srow-text {
		display: flex;
		flex-direction: column;
	}
	.dir {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.check-line {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
	.small {
		font-size: var(--text-sm);
	}
	.muted {
		color: var(--muted);
	}
	.footer {
		position: sticky;
		/* Above the bar at the bottom of the phone, when there is one, and
		   (1.47, owner 29.11.2026) above the window's status bar. */
		bottom: calc(
			var(--phone-dock-height, -10px) + 10px + var(--space-3) + var(--statusbar-height, 0px)
		);
		z-index: 5;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		padding: var(--space-3) var(--space-4);
		border-radius: calc(22px * var(--radius-scale, 1));
		background: color-mix(in srgb, var(--surface) 88%, transparent);
		-webkit-backdrop-filter: blur(18px) saturate(1.3);
		backdrop-filter: blur(18px) saturate(1.3);
		box-shadow:
			0 0 0 1px var(--ios-sep, var(--border)),
			0 6px 24px rgb(0 0 0 / 0.25);
	}
	.footer-text {
		flex: 1 1 18rem;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.sum {
		margin: 0;
		color: var(--muted);
		font-size: var(--text-sm);
	}
	.footer-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-left: auto;
	}
	.open-points {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		font-size: var(--text-sm);
		color: var(--warn-text);
	}
	.open-points ul {
		margin: 0;
		padding-left: 1.1rem;
	}
	pre {
		margin: var(--space-2) 0 0;
		font-family: var(--font-mono);
		font-size: var(--text-sm);
		white-space: pre-wrap;
		word-break: break-word;
	}
	@media (max-width: 600px) {
		.head {
			flex-direction: column;
			align-items: stretch;
			text-align: center;
		}
		.head-tile {
			align-self: center;
			width: 76px;
			height: 76px;
		}
		.footer-actions {
			width: 100%;
		}
		.footer-actions > * {
			flex: 1;
			justify-content: center;
		}
		.footer-actions .btn-primary {
			flex: 2;
		}
	}
</style>
