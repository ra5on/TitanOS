// 1.69 (PLAN §149): the switch "Eigener Nod" of an account.
import { afterEach, expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import NodSwitch from '#lib/nod/NodSwitch.svelte';
import { i18n } from '#lib/i18n/index.svelte.ts';
import { reply } from './fetch.ts';

afterEach(() => vi.unstubAllGlobals());

const ready = {
	available: true,
	ready: true,
	version: '0.10.6',
	mcp: false,
	docker: true,
	proxy: true,
	ollama: { network: 'ollama_default', host: 'ollama-1' },
};

test('a release without images switches nothing on', async () => {
	i18n.locale = 'de';
	vi.stubGlobal(
		'fetch',
		vi.fn(() => Promise.resolve(reply(200, { ...ready, ready: false }))),
	);
	render(NodSwitch, { props: { name: 'bea' } });
	const toggle = await screen.findByRole('switch', { name: 'Eigener Nod' });
	expect((toggle as HTMLInputElement).disabled).toBe(true);
	expect(screen.getByText('Diese TitanOS-Version bringt noch keine Nod-Images mit.')).toBeTruthy();
});

test('switching on asks for the model and the MCP server, then sends both', async () => {
	i18n.locale = 'de';
	const sent: unknown[] = [];
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string, init?: RequestInit) => {
			if (init?.method === 'PUT') {
				sent.push(JSON.parse(String(init.body)));
				return Promise.resolve(
					reply(200, {
						...ready,
						mcp: true,
						nod: {
							state: 'installing',
							version: '0.10.6',
							update: false,
							model: { kind: 'ollama' },
						},
					}),
				);
			}
			return Promise.resolve(reply(200, ready));
		}),
	);
	render(NodSwitch, { props: { name: 'bea' } });
	const toggle = (await screen.findByRole('switch', { name: 'Eigener Nod' })) as HTMLInputElement;
	await fireEvent.click(toggle);
	// The switch shows the stored state until the dialog decides.
	expect(toggle.checked).toBe(false);
	expect(await screen.findByText('Nod für bea einschalten')).toBeTruthy();
	expect(screen.getByText(/Gefunden: ollama-1/)).toBeTruthy();
	const enable = screen.getByRole('button', { name: 'Einschalten' }) as HTMLButtonElement;
	expect(enable.disabled).toBe(true); // the MCP server is off
	await fireEvent.click(screen.getByRole('checkbox', { name: 'MCP-Server einschalten' }));
	expect(enable.disabled).toBe(false);
	await fireEvent.click(enable);
	await waitFor(() => expect(sent).toHaveLength(1));
	expect(sent[0]).toEqual({
		enabled: true,
		model: { kind: 'ollama', model: 'gpt-oss:20b' },
		enableMCP: true,
	});
	expect(await screen.findByText(/Wird eingerichtet/)).toBeTruthy();
});

test('switching off asks whether the data go too', async () => {
	i18n.locale = 'de';
	const sent: unknown[] = [];
	const on = {
		...ready,
		mcp: true,
		nod: {
			state: 'running',
			version: '0.10.6',
			update: true,
			memory: 512 * 1048576,
			model: { kind: 'later' },
		},
		version: '0.10.7',
	};
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string, init?: RequestInit) => {
			if (init?.method === 'PUT') {
				sent.push(JSON.parse(String(init.body)));
				return Promise.resolve(reply(200, ready));
			}
			return Promise.resolve(reply(200, on));
		}),
	);
	render(NodSwitch, { props: { name: 'bea' } });
	const state = await screen.findByRole('status');
	expect(state.textContent?.replace(/\s+/g, ' ').trim()).toBe(
		'Läuft · Nod 0.10.6 · 512 MB Arbeitsspeicher',
	);
	expect(screen.getByRole('button', { name: 'Auf Nod 0.10.7 aktualisieren' })).toBeTruthy();
	await fireEvent.click(screen.getByRole('switch', { name: 'Eigener Nod' }));
	await fireEvent.click(
		await screen.findByRole('checkbox', { name: /Auch die Daten des Nods löschen/ }),
	);
	await fireEvent.click(screen.getByRole('button', { name: 'Ausschalten und Daten löschen' }));
	await waitFor(() => expect(sent).toEqual([{ enabled: false, purge: true }]));
});
