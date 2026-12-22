import { expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { i18n, loadLocale } from '#lib/i18n/index.svelte.ts';
import { api } from '#lib/api.ts';
import PhoneHandoff from '#lib/kyce/PhoneHandoff.svelte';

test('Ein Browserentwurf wartet ausschließlich auf das ausgewählte Handy', async () => {
	i18n.locale = 'de';
	await loadLocale('de');
	const devices = [
		{ id: 'one', name: 'Erstes Handy', paired: true, seen: 20, drafts: [] },
		{ id: 'two', name: 'Zweites Handy', paired: true, seen: 30, drafts: [] },
	];
	const sent: Record<string, unknown>[] = [];
	const rpc = vi.spyOn(api, 'post').mockImplementation(async (_path, body) => {
		const command = body as Record<string, unknown>;
		if (command.op === 'list') return { devices };
		sent.push(command);
		return {};
	});
	try {
		render(PhoneHandoff, { initialText: 'Nur ein Entwurf' });
		await screen.findByRole('option', { name: 'Zweites Handy' });
		const target = screen.getByLabelText('Handy auswählen');
		await fireEvent.change(target, { target: { value: 'two' } });
		await fireEvent.input(screen.getByLabelText('Empfänger mit Ländervorwahl'), {
			target: { value: '+49305550123' },
		});
		expect(sent).toHaveLength(0);
		await fireEvent.click(screen.getByRole('button', { name: 'Auf dem Handy fortsetzen' }));
		await waitFor(() =>
			expect(sent).toEqual([
				expect.objectContaining({
					op: 'save',
					device: 'two',
					number: '+49305550123',
					text: 'Nur ein Entwurf',
				}),
			]),
		);
	} finally {
		rpc.mockRestore();
	}
});

test('Koppeln verlangt das Passwort', async () => {
	i18n.locale = 'de';
	await loadLocale('de');
	const rpc = vi.spyOn(api, 'post').mockResolvedValue({ devices: [] });
	try {
		render(PhoneHandoff, {});
		const pair = screen.getByRole('button', { name: 'Kopplung starten' });
		await fireEvent.input(screen.getByPlaceholderText('Mein Handy'), {
			target: { value: 'Testhandy' },
		});
		expect(pair).toHaveProperty('disabled', true);
		await fireEvent.input(screen.getByLabelText('Passwort'), { target: { value: 'geheim' } });
		await waitFor(() => expect(pair).toHaveProperty('disabled', false));
	} finally {
		rpc.mockRestore();
	}
});
