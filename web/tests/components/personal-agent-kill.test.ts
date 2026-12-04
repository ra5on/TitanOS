import { afterEach, expect, test, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { reply } from './fetch.ts';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import KillSwitch from '#lib/personal-agent/KillSwitch.svelte';
import type { KillState } from '#lib/personal-agent/api.ts';

// 1.83 (AP K.5): the emergency stop with isolated test data only.

afterEach(() => vi.unstubAllGlobals());

function serve() {
	const calls: { method: string; url: string; body: unknown }[] = [];
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string, init?: RequestInit) => {
			const method = init?.method ?? 'GET';
			calls.push({
				method,
				url: String(url),
				body: init?.body ? JSON.parse(String(init.body)) : undefined,
			});
			if (String(url).endsWith('/kill/resume'))
				return Promise.resolve(reply(200, { paused: false, cancelled: 0, tasks: 2, rules: 1 }));
			if (String(url).endsWith('/kill'))
				return Promise.resolve(
					reply(200, {
						kill: { at: '2026-12-04T10:00:00Z' },
						paused: true,
						cancelled: 3,
						tasks: 2,
						rules: 1,
					}),
				);
			return Promise.resolve(reply(404, { code: 'missing' }));
		}),
	);
	return calls;
}

test('the stop asks first, then cancels and tells what it did', async () => {
	setLocale('de');
	const calls = serve();
	const changed = vi.fn();
	const { getByText, findByText } = render(KillSwitch, { onchange: changed });
	await fireEvent.click(getByText('Not-Aus'));
	// A simple dialog with the consequences; nothing was sent yet.
	await findByText(/Alle laufenden Aufträge des Agenten werden sofort abgebrochen/);
	expect(calls).toHaveLength(0);
	// "Abbrechen" closes it without a request.
	await fireEvent.click(
		document.body.querySelector('.dialog-actions .btn:not(.btn-danger)') as HTMLElement,
	);
	expect(calls).toHaveLength(0);
	await fireEvent.click(getByText('Not-Aus'));
	const danger = document.body.querySelector('.dialog-actions .btn-danger') as HTMLButtonElement;
	expect(danger.textContent).toBe('Not-Aus auslösen');
	await fireEvent.click(danger);
	await waitFor(() =>
		expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/kill'))).toBe(true),
	);
	await findByText(
		'Not-Aus ausgelöst. Abgebrochene Aufträge: 3, pausierte Aufgaben: 2, pausierte Regeln: 1.',
	);
	expect(changed).toHaveBeenCalledTimes(1);
});

test('while stopped: the state in words and symbol, resuming only on purpose', async () => {
	setLocale('de');
	const calls = serve();
	const kill: KillState = {
		at: '2026-12-04T10:00:00Z',
		by: 'api',
		tasks: ['t1', 't2'],
		rules: ['r1'],
	};
	const { container, getByText, findByText } = render(KillSwitch, { kill });
	const status = container.querySelector('[role="status"]');
	expect(status?.textContent).toContain('Not-Aus aktiv seit');
	expect(status?.textContent).toContain('Ausgelöst über die API.');
	expect(status?.querySelector('svg')).not.toBeNull();
	expect(calls).toHaveLength(0); // nothing resumes by itself
	await fireEvent.click(getByText('Wieder aufnehmen'));
	await findByText(/bleiben pausiert, bis du sie einzeln fortsetzt/);
	await fireEvent.click(getByText('Nur Not-Aus aufheben'));
	await waitFor(() => expect(calls.at(-1)?.body).toEqual({ all: false }));
	await findByText('Not-Aus aufgehoben. Aufgaben und Regeln bleiben pausiert.');
	await fireEvent.click(getByText('Wieder aufnehmen'));
	await fireEvent.click(getByText('Alles fortsetzen'));
	await waitFor(() => expect(calls.at(-1)?.body).toEqual({ all: true }));
	expect(calls.every((c) => c.url.endsWith('/kill/resume'))).toBe(true);
});

test('the round button of the head says its state and opens the same dialogs', async () => {
	setLocale('de');
	serve();
	const { container, findByText, rerender } = render(KillSwitch, { compact: true });
	const button = container.querySelector('button') as HTMLButtonElement;
	expect(button.getAttribute('aria-label')).toBe('Not-Aus');
	await fireEvent.click(button);
	await findByText('Not-Aus auslösen?');
	await rerender({ compact: true, kill: { at: '2026-12-04T10:00:00Z' } });
	expect(
		(container.querySelector('button') as HTMLButtonElement).getAttribute('aria-label'),
	).toContain('Wieder aufnehmen');
});

test('English texts', async () => {
	setLocale('en');
	serve();
	const { getByText, findByText } = render(KillSwitch, {});
	await fireEvent.click(getByText('Emergency stop'));
	await findByText('Trigger the emergency stop?');
	expect(document.body.textContent).toContain('Nothing starts again by itself');
	setLocale('de');
});
