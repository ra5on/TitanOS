import { afterEach, expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import type { DiskRebuild, ReturnedDisk, Volume } from '#lib/api.ts';
import { t } from '#lib/i18n/index.svelte.ts';
import ReturnedDisks from '../../src/routes/storage/ReturnedDisks.svelte';
import { reply } from './fetch.ts';

afterEach(() => vi.unstubAllGlobals());

const disk: ReturnedDisk = {
	id: '2',
	model: 'Disk X',
	serial: 'S-22',
	found: '2026-12-20T10:00:00Z',
};
const volume = (more: Partial<Volume> = {}) =>
	({ name: 'tank', filesystem: 'btrfs', returned: [disk], ...more }) as Volume;
const rebuild = (state: DiskRebuild['state']): DiskRebuild => ({
	id: '2',
	state,
	asked: '2026-12-22T10:00:00Z',
	model: 'Disk X',
	serial: 'S-22',
});
const button = (key: Parameters<typeof t>[0]) => screen.queryAllByRole('button', { name: t(key) });

test('the disk is only ordered to be cleared after the dialog, exactly the one shown', async () => {
	const fetch = vi
		.fn()
		.mockResolvedValueOnce(reply(409, { error: { code: 'rebuild_check_first', message: 'x' } }));
	vi.stubGlobal('fetch', fetch);
	render(ReturnedDisks, { volume: volume(), canAdminister: true });
	await fireEvent.click(button('storage.rebuild.action')[0]);
	expect(fetch).not.toHaveBeenCalled();
	const dialog = screen.getByRole('dialog');
	expect(dialog.textContent).toContain('Disk X · S-22');
	expect(dialog.textContent).toContain(t('storage.rebuild.risk'));
	const danger = [...dialog.querySelectorAll('button')].find((b) =>
		b.className.includes('danger'),
	)!;
	expect(document.activeElement).not.toBe(danger);
	await fireEvent.click(danger);
	await waitFor(() =>
		expect(screen.getByRole('alert').textContent).toBe(t('error.rebuild_check_first')),
	);
	expect(fetch.mock.calls[0][0]).toContain('/storage/volumes/tank/returned/rebuild');
	expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({ disk: { id: '2', found: disk.found } });
});

test('two returned disks, a running order and others than administrators get no button', () => {
	for (const props of [
		{ volume: volume({ returned: [disk, { ...disk, id: '1' }] }), canAdminister: true },
		{ volume: volume({ rebuild: rebuild('asked') }), canAdminister: true },
		{ volume: volume(), canAdminister: false },
	]) {
		const { unmount } = render(ReturnedDisks, props);
		expect(button('storage.rebuild.action')).toHaveLength(0);
		unmount();
	}
});

test('an order can be taken back until the disk is cleared', () => {
	for (const state of ['asked', 'erasing', 'erased'] as const) {
		const { unmount } = render(ReturnedDisks, {
			volume: volume({ rebuild: rebuild(state) }),
			canAdminister: true,
		});
		expect(button('storage.rebuild.cancel')).toHaveLength(state === 'erased' ? 0 : 1);
		unmount();
	}
});
