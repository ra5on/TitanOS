import { describe, expect, it } from 'vitest';
import { imageFolder, imageUse, newDiskPayload } from '../../src/routes/vms/vm-form.ts';

// 1.44 (§127): a new VM gets exactly one system disk – the ready image (as it
// is or as a copy) or one empty disk for an installation from an ISO.
describe('new VM: the system disk', () => {
	const disk = { format: 'qcow2' as const, sizeGB: 40, volume: 'Daten' };

	it('uses a ready image as it is, without an empty disk', () => {
		expect(newDiskPayload('image', 'direct', '/mnt/Daten/vms/ha/haos.qcow2', disk)).toEqual({
			path: '/mnt/Daten/vms/ha/haos.qcow2',
		});
	});
	it('copies a ready image to the chosen size and volume', () => {
		expect(newDiskPayload('image', 'copy', '/mnt/Daten/img/haos.qcow2', disk)).toEqual({
			format: 'qcow2',
			sizeBytes: 40e9,
			volume: 'Daten',
			source: '/mnt/Daten/img/haos.qcow2',
		});
	});
	it('makes one empty disk for an ISO, whatever image was chosen before', () => {
		expect(newDiskPayload('iso', 'direct', '/mnt/Daten/img/haos.qcow2', disk)).toEqual({
			format: 'qcow2',
			sizeBytes: 40e9,
			volume: 'Daten',
		});
	});
});

describe('new VM: how an image may be used', () => {
	it('finds the VM folder an image lies in, unless another VM has it', () => {
		expect(imageFolder('/mnt/Daten/vms/ha/haos.qcow2', [])).toEqual({
			volume: 'Daten',
			directory: 'ha',
		});
		expect(imageFolder('/mnt/Daten/vms/ha/haos.qcow2', ['ha'])).toBeNull();
		expect(imageFolder('/mnt/Daten/images/haos.qcow2', [])).toBeNull();
		expect(imageFolder('/mnt/Daten/vms/ha/sub/haos.qcow2', [])).toBeNull();
	});
	it('offers "direct" only for unused qcow2 and raw images', () => {
		const folder = { volume: 'Daten', directory: 'ha' };
		expect(imageUse('/x/a.qcow2', { format: 'qcow2', usedBy: '' }, folder)).toEqual({
			direct: true,
			preferDirect: true,
			reason: '',
		});
		expect(imageUse('/x/a.qcow2', { format: 'qcow2', usedBy: '' }, null).preferDirect).toBe(false);
		expect(imageUse('/x/a.qcow2', { format: 'qcow2', usedBy: 'other' }, folder)).toEqual({
			direct: false,
			preferDirect: false,
			reason: 'used',
		});
		expect(imageUse('/x/a.vmdk', { format: 'vmdk', usedBy: '' }, folder).reason).toBe('format');
		// A file the image search did not list: its ending decides.
		expect(imageUse('/x/a.img', undefined, null).direct).toBe(true);
		expect(imageUse('/x/a.vdi', undefined, null).direct).toBe(false);
		expect(imageUse('', undefined, null).direct).toBe(false);
	});
});

describe('new VM: handed over from the file manager', () => {
	it('opens the page with the image or the ISO of a volume', async () => {
		const { newVmHref, newVmKind } = await import('../../src/lib/iso-browser.ts');
		expect(newVmKind('haos_ova-18.4.qcow2')).toBe('image');
		expect(newVmKind('debian.ISO')).toBe('iso');
		expect(newVmKind('notes.txt')).toBe('');
		expect(newVmHref('Daten', 'vms/ha', 'haos.qcow2')).toBe(
			'/vms/new?image=%2Fmnt%2FDaten%2Fvms%2Fha%2Fhaos.qcow2',
		);
		expect(newVmHref('Daten', '', 'debian.iso')).toBe('/vms/new?iso=%2Fmnt%2FDaten%2Fdebian.iso');
	});
});
