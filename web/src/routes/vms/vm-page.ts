// What the VMs page works out from the status, without the page itself.

import { ApiError, type VM, type VMStatus, type Volume } from '#lib/api.ts';
import { errorText, t, type Locale, type MessageKey } from '#lib/i18n/index.svelte.ts';
import { vmLabel } from '#lib/vm-name.ts';
import type { ScaleMode } from './VncScreen.svelte';

export type Problem = { text: string; detail: string; code?: string };
export type Failure = { problem: Problem; action: string };

export function problem(err: unknown): Problem {
	const code = err instanceof ApiError ? err.code : 'internal';
	return {
		code,
		text: errorText(code),
		detail: code === 'vm_failed' && err instanceof ApiError ? err.message : '',
	};
}

/** Mounted volumes at least 90 % full that hold a disk of the VM. */
export function lowSpaceVolumes(volumes: Volume[], vm: VM | undefined): string[] {
	return volumes
		.filter(
			(volume) =>
				volume.mounted &&
				volume.sizeBytes > 0 &&
				volume.usedBytes / volume.sizeBytes >= 0.9 &&
				vm?.disks.some(
					(disk) => disk.volume === volume.name || disk.path?.startsWith(`/mnt/${volume.name}/`),
				),
		)
		.map((volume) => volume.name);
}

export const pendingText = (action: string) =>
	t(action === 'start' ? 'ui.starting' : action === 'shutdown' ? 'ui.stopping' : 'ui.rebooting');

// One line of notices above the tabs; the most serious first, the rest
// behind "+N more".
export type Notice = {
	level: 'error' | 'warn' | 'info' | 'ok';
	text: string;
	detail?: string;
	retry?: boolean;
	/**
	 * The VM is held after an interrupted backup of its running disks
	 * (error vm_backup_recovery): the notice explains it and offers the
	 * way out, POST /vms/{name}/backup-recovery.
	 */
	repair?: boolean;
};

export function vmNotices(input: {
	current: VM | undefined;
	status: VMStatus | null;
	vms: VM[];
	failures: Record<string, Failure>;
	pending: Record<string, string>;
	lowSpace: string[];
	feedback: string;
}): Notice[] {
	const { current, status, vms, failures, pending, lowSpace, feedback } = input;
	if (!current) return [];
	const list: Notice[] = [];
	const failure = failures[current.name];
	// PLAN 80-2: the list says the VM is held, without a refused start first.
	if (failure?.problem.code === 'vm_backup_recovery' || (current.backupHeld && !failure))
		list.push({
			level: 'error',
			text: `${t('vms.backupRecovery.title')}. ${t('vms.backupRecovery.text')}`,
			repair: true,
		});
	else if (failure)
		list.push({
			level: 'error',
			text: failure.problem.text,
			detail: failure.problem.detail,
			retry: !!failure.action,
		});
	if (current.job?.state === 'failed') {
		// A copy that titand's end cut off has a sentence of its own; other
		// failures show what the tool said.
		if (current.job.operation === 'copy-interrupted')
			list.push({ level: 'error', text: t('vms.copyInterrupted') });
		else list.push({ level: 'error', text: t('vms.jobFailed'), detail: current.job.text });
	}
	if (current.oldDisks) list.push({ level: 'warn', text: t('vms.oldDisksNote') });
	if (status && !status.kvm) list.push({ level: 'warn', text: t('vms.noKvm') });
	if (!current.available) list.push({ level: 'warn', text: t('vms.unavailable') });
	if (current.job?.state === 'running')
		list.push({ level: 'warn', text: t('vms.jobRunning', { file: current.job.text }) });
	if (lowSpace.length)
		list.push({ level: 'warn', text: t('vms.lowSpace', { volumes: lowSpace.join(', ') }) });
	for (const [name, action] of Object.entries(pending))
		list.push({
			level: 'info',
			text: `${vmLabel(vms.find((vm) => vm.name === name) ?? current)}: ${pendingText(action)}`,
		});
	if (feedback) list.push({ level: 'ok', text: feedback });
	return list;
}

export const noticeClass = {
	error: 'notice-error',
	warn: 'notice-warn',
	info: 'notice-info',
	ok: 'notice-ok',
} as const;

// Key combinations the browser or the NAS's own desktop would keep for
// themselves; as X keysyms with the codes of the keys.
const CTRL: [number, string] = [0xffe3, 'ControlLeft'];
const ALT: [number, string] = [0xffe9, 'AltLeft'];
export const KEYS: { label: string; keys: [number, string][] }[] = [
	{ label: 'Ctrl+Alt+Delete', keys: [CTRL, ALT, [0xffff, 'Delete']] },
	{ label: 'Ctrl+Alt+⌫', keys: [CTRL, ALT, [0xff08, 'Backspace']] },
	...[1, 2, 3, 7].map((n) => ({
		label: `Ctrl+Alt+F${n}`,
		keys: [CTRL, ALT, [0xffbd + n, `F${n}`]] as [number, string][],
	})),
	{ label: 'Alt+Tab', keys: [ALT, [0xff09, 'Tab']] },
	{ label: 'Win', keys: [[0xffeb, 'MetaLeft']] },
	{ label: 'Print', keys: [[0xff61, 'PrintScreen']] },
];
// Key names come from the translations ("Strg+Alt+Entf" in German); the
// locale argument makes the label follow a language switch.
const KEY_NAMES: Record<string, MessageKey> = {
	Ctrl: 'shortcuts.ctrl',
	Alt: 'shortcuts.alt',
	Delete: 'shortcuts.delete',
	Print: 'shortcuts.print',
};
export const keyLabel = (label: string, _locale?: Locale) =>
	label
		.split('+')
		.map((part) => (KEY_NAMES[part] ? t(KEY_NAMES[part]) : part))
		.join('+');

export const MODES: ScaleMode[] = ['scale', 'remote', 'full'];

const startErrorKey = 'titanos.vm.startError';

/** Keeps why the first start of a new VM failed for the page of the VM. */
export function rememberStartError(name: string, error: { code: string; message: string }) {
	try {
		sessionStorage.setItem(startErrorKey, JSON.stringify({ name, ...error }));
	} catch {
		// No storage (private window): the VM is listed as stopped, without the reason.
	}
}

/** The start error rememberStartError kept, once. */
export function takeStartError(): { name: string; problem: Problem } | null {
	try {
		const raw = sessionStorage.getItem(startErrorKey);
		if (!raw) return null;
		sessionStorage.removeItem(startErrorKey);
		const kept = JSON.parse(raw) as { name?: string; code?: string; message?: string };
		if (!kept.name || !kept.code) return null;
		return {
			name: kept.name,
			problem: problem(new ApiError(409, kept.code, kept.message ?? '')),
		};
	} catch {
		return null;
	}
}
