// Shared pieces of the VM form (VmForm.svelte) and its sections.
import type { Volume, VMHost } from '#lib/api.ts';
import { t } from '#lib/i18n/index.svelte.ts';

import { GB } from '#lib/format.ts';

export { GB };
/** The tag a shared folder is mounted by inside the VM. */
const TAG = /^[A-Za-z0-9_-]{1,36}$/;

export type DiskDraft = {
	/** A new empty disk, a copy of an image, an image as it is, or a whole disk. */
	mode: 'new' | 'copy' | 'direct' | 'block';
	format: 'qcow2' | 'raw';
	/** Decimal gigabytes as typed; sent to titand as bytes. */
	sizeGB: number;
	volume: string;
	/** The image or the whole disk, for everything but `new`. */
	path: string;
};

export type Folder = { path: string; tag: string; readOnly: boolean };

/** Free bytes on a mounted volume, 0 for one that is not among them. */
export function freeOn(volumes: Volume[], volume: string): number {
	const found = volumes.find((candidate) => candidate.name === volume);
	return found ? found.sizeBytes - found.usedBytes : 0;
}

export const imageOf = (images: VMHost['images'], disk: DiskDraft) =>
	images.find((image) => image.path === disk.path);

/** Whether a new disk cannot be made as it is set up. */
export function diskBlocked(
	disk: DiskDraft,
	images: VMHost['images'],
	free: (volume: string) => number,
): boolean {
	if (disk.mode === 'direct' || disk.mode === 'block') return disk.path === '';
	const image = imageOf(images, disk);
	return (
		!(disk.sizeGB >= 1) ||
		(disk.mode === 'copy' && (!image || disk.sizeGB * GB < image.virtualBytes)) ||
		(disk.format === 'raw' && disk.sizeGB * GB > free(disk.volume))
	);
}

/** What is wrong with a shared folder, or '' if nothing is. */
export const folderProblem = (folders: Folder[], folder: Folder, index: number) =>
	!folder.path.startsWith('/mnt/')
		? t('vms.form.folderPath')
		: !TAG.test(folder.tag)
			? t('vms.form.folderTag')
			: folders.some((other, at) => at !== index && other.tag === folder.tag)
				? t('vms.form.folderTwice')
				: '';

// --- 1.44: the system disk of a new VM -------------------------------------

/** Where the system of a new VM comes from: installed from an ISO, or a ready image. */
export type SystemSource = 'iso' | 'image';
/** How a ready image becomes the VM's disk: the file itself, or a copy of it. */
export type ImageUse = 'direct' | 'copy';

/**
 * The folder `vms/<folder>` on a volume that an image lies in, when that
 * folder can become the new VM's own: no other VM has it.
 */
export function imageFolder(
	path: string,
	otherFolders: string[],
): { volume: string; directory: string } | null {
	const match = path.match(/^\/mnt\/([^/]+)\/vms\/([^/]+)\/[^/]+$/);
	if (!match || otherFolders.includes(match[2])) return null;
	return { volume: match[1], directory: match[2] };
}

/**
 * Whether an image may be used as it is, and what is chosen at first:
 * only qcow2 and raw images that no other VM uses can be used directly
 * (titand checks the same); "direct" comes first when the image lies in a
 * folder that becomes this VM's.
 */
export function imageUse(
	path: string,
	image: Pick<VMHost['images'][number], 'format' | 'usedBy'> | undefined,
	folder: { volume: string; directory: string } | null,
): { direct: boolean; preferDirect: boolean; reason: '' | 'used' | 'format' } {
	if (!path) return { direct: false, preferDirect: false, reason: '' };
	if (image?.usedBy) return { direct: false, preferDirect: false, reason: 'used' };
	const format =
		image?.format ?? (/\.(qcow2)$/i.test(path) ? 'qcow2' : /\.(img|raw)$/i.test(path) ? 'raw' : '');
	if (format !== 'qcow2' && format !== 'raw')
		return { direct: false, preferDirect: false, reason: 'format' };
	return { direct: true, preferDirect: !!folder, reason: '' };
}

/**
 * The one system disk of a new VM as titand takes it: the image as it is
 * (`path`), a copy of it (`source`, grown to the size) or, for an
 * installation from an ISO, a new empty disk.
 */
export function newDiskPayload(
	source: SystemSource,
	use: ImageUse,
	image: string,
	disk: { format: 'qcow2' | 'raw'; sizeGB: number; volume: string },
):
	| { path: string }
	| { format: 'qcow2' | 'raw'; sizeBytes: number; volume: string; source?: string } {
	if (source === 'image' && use === 'direct') return { path: image };
	return {
		format: disk.format,
		sizeBytes: Math.round(disk.sizeGB * GB),
		volume: disk.volume,
		...(source === 'image' ? { source: image } : {}),
	};
}
