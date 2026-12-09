// 1.95: the Kyce field – tasks as titand offers them (a change that may not
// happen says "zeigt nur"), a task runs and its answer shows right in the
// field with "Als Antwort öffnen", a stopped Kyce says why and offers no
// task, and a person's question goes into the same chat.
import { expect, test, vi, beforeEach } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';

const calls = vi.hoisted(() => ({
	list: [] as [string, string, unknown][],
	replies: {} as Record<string, unknown>,
}));
vi.mock('#lib/api.ts', () => {
	class ApiError extends Error {
		constructor(
			readonly status: number,
			readonly code: string,
			message = code,
		) {
			super(message);
		}
	}
	const record = (method: string) => async (path: string, body?: unknown) => {
		calls.list.push([method, path, body]);
		const v = calls.replies[method + ' ' + path];
		if (typeof v === 'function') return v();
		return v;
	};
	return {
		ApiError,
		api: { get: record('GET'), post: record('POST'), put: record('PUT'), delete: record('DELETE') },
		apiFetch: vi.fn(),
	};
});
const opened = vi.hoisted(() => [] as string[]);
vi.mock('#lib/open-program.ts', () => ({ openInProgram: (h: string) => opened.push(h) }));

import { i18n } from '#lib/i18n/index.svelte.ts';
import KycePanel from '#lib/kyce-app/KycePanel.svelte';

i18n.locale = 'de';

const mail = {
	kind: 'mail',
	id: 'a/INBOX/42',
	label: 'Angebot Sofa',
	ref: { account: 'a', folder: 'INBOX', uid: '42', from: 'anna@example.org' },
};
const helpers = {
	from: 'mail',
	blocked: '',
	read: true,
	helpers: [
		{ id: 'mail.summary', kinds: ['mail'], needs: 'item', mode: 'read' },
		{
			id: 'mail.reply',
			kinds: ['mail'],
			needs: 'item',
			text: 'hint',
			block: 'antwort',
			mode: 'read',
		},
		{ id: 'mail.contact', kinds: ['mail'], needs: 'item', write: 'contacts', mode: 'answer' },
		{ id: 'mail.ask', kinds: ['', 'mail'], needs: 'text', text: 'question', mode: 'read' },
	],
};

beforeEach(() => {
	calls.list.length = 0;
	opened.length = 0;
	calls.replies = { 'GET /kyce/helpers?from=mail': helpers };
	sessionStorage.clear();
});

test('the tasks of the mail, "zeigt nur" for a change Kyce may not make', async () => {
	render(KycePanel, { props: { ctx: { from: 'mail', items: [mail] }, onclose: () => {} } });
	expect(await screen.findByRole('button', { name: 'Zusammenfassen' })).toBeTruthy();
	expect(screen.getByRole('button', { name: /Absender als Kontakt.*zeigt nur/ })).toBeTruthy();
	expect(document.querySelector('[data-kyce-answeronly]')?.textContent).toContain('Kontakte');
	expect(document.body.textContent).not.toContain('undefined');
	expect(document.querySelector('[data-helper="mail.ask"]')).toBeNull();
});

test('a task runs, its answer shows in the field and opens as a reply', async () => {
	let reads = 0;
	calls.replies['POST /kyce/helpers/mail.reply'] = { chat: 'c1', run: 'r1', message: 'm2' };
	calls.replies['GET /kyce/chats/c1'] = () =>
		++reads < 2
			? {
					id: 'c1',
					messages: [
						{ id: 'm1', role: 'user', content: 'prompt' },
						{ id: 'm2', role: 'assistant', status: 'running' },
					],
					live: {
						run: 'r1',
						chat: 'c1',
						content: 'Ich schreibe',
						steps: [{ name: 'mail_read', state: 'running' }],
					},
				}
			: {
					id: 'c1',
					messages: [
						{ id: 'm1', role: 'user', content: 'prompt' },
						{
							id: 'm2',
							role: 'assistant',
							status: 'done',
							content: 'Vorschlag:\n\n```antwort\nHallo Anna, gern.\n```',
						},
					],
				};
	render(KycePanel, { props: { ctx: { from: 'mail', items: [mail] }, onclose: () => {} } });
	const field = (await screen.findByLabelText('Frage an Kyce')) as HTMLTextAreaElement;
	await fireEvent.input(field, { target: { value: 'kurz' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Antwort vorschlagen' }));
	const post = calls.list.find(([m, p]) => m === 'POST' && p === '/kyce/helpers/mail.reply');
	expect(post?.[2]).toMatchObject({ items: [mail], text: 'kurz', lang: 'de' });
	const open = await screen.findByRole('button', { name: 'Als Antwort öffnen' }, { timeout: 4000 });
	expect(screen.getByText('Antwort vorschlagen: kurz')).toBeTruthy();
	await fireEvent.click(open);
	expect(opened[0]).toMatch(/^\/mail\/compose\?mode=reply&a=a&f=INBOX&uid=42/);
	expect(sessionStorage.getItem('titanos.kyce.reply')).toContain('Hallo Anna, gern.');
	// A question afterwards goes into the same chat.
	calls.replies['POST /kyce/chats/c1/messages'] = {};
	await fireEvent.input(field, { target: { value: 'Und förmlicher?' } });
	await fireEvent.keyDown(field, { key: 'Enter' });
	await waitFor(() =>
		expect(calls.list.some(([m, p]) => m === 'POST' && p === '/kyce/chats/c1/messages')).toBe(true),
	);
});

test('stopped: the field says why and offers no task', async () => {
	calls.replies['GET /kyce/helpers?from=mail'] = { ...helpers, blocked: 'stopped' };
	render(KycePanel, { props: { ctx: { from: 'mail', items: [mail] }, onclose: () => {} } });
	expect((await screen.findByRole('note')).textContent).toContain('angehalten');
	expect(screen.queryByRole('button', { name: 'Zusammenfassen' })).toBeNull();
	expect(screen.getByRole('button', { name: 'In Kyce öffnen' })).toBeTruthy();
});

test('watching the sender makes the preset schedule', async () => {
	calls.replies['POST /kyce/presets/watch-sender'] = {
		id: 's1',
		title: 'Mail von anna@example.org',
		when: 'every 1h',
	};
	render(KycePanel, { props: { ctx: { from: 'mail', items: [mail] }, onclose: () => {} } });
	await fireEvent.click(
		await screen.findByRole('button', { name: 'Mails dieses Absenders melden' }),
	);
	expect(await screen.findByText('Angelegt: „Mail von anna@example.org“.')).toBeTruthy();
	const post = calls.list.find(([, p]) => p === '/kyce/presets/watch-sender');
	expect(post?.[2]).toEqual({ params: { sender: 'anna@example.org' } });
});
