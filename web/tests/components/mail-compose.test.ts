// 1.05, T-Mail: writing – suggestions from the address book with the
// keyboard, the draft saved every 30 s while it changes (and only then),
// a failed send says why, throwing away asks first.
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import AddressField from '#lib/tmail/AddressField.svelte';
import Compose from '../../src/routes/mail/compose/+page.svelte';
import { i18n } from '#lib/i18n/index.svelte.ts';
import { mail } from '#lib/tmail/store.svelte.ts';
import type { MailAccount } from '#lib/tmail/types.ts';
import { page } from '$app/state';
import { reply } from './fetch.ts';
import { forgetGuards, gotoCalls, tryNavigate } from './stubs/app-navigation.ts';

i18n.locale = 'de';

const account: MailAccount = {
	id: 'a1',
	name: 'Privat',
	email: 'me@example.org',
	user: 'me@example.org',
	imap: { host: 'imap.example.org', port: 993, security: 'tls' },
	smtp: { host: 'smtp.example.org', port: 465, security: 'tls' },
	passwordSet: true,
	notify: true,
	signature: 's1',
	status: { state: 'ok' },
	unread: 0,
};

type Call = { method: string; url: URL; body: unknown };
let calls: Call[] = [];
let sendAnswer: () => Response | Promise<Response> = () => reply(204);
/** Stands before the answer of POST …/draft: a wait, or an error instead of it. */
let beforeDraft: () => Promise<Response | void> = async () => {};
let drafts = 0;
/** What GET /message answers differently from the usual mail. */
let message: Record<string, unknown> = {};
const names = new Map<string, string>();

beforeEach(() => {
	calls = [];
	drafts = 0;
	message = {};
	page.url = new URL('http://nas.test/mail/compose');
	sendAnswer = () => reply(204);
	beforeDraft = async () => {};
	mail.accounts = [account];
	mail.folders = {
		a1: [{ path: 'Drafts', name: 'Drafts', role: 'drafts', unread: 0, total: 0 }],
		b2: [{ path: 'Entwürfe', name: 'Entwürfe', role: 'drafts', unread: 0, total: 0 }],
	};
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string, init?: RequestInit) => {
			const u = new URL(url, 'http://nas.test');
			calls.push({ method: init?.method ?? 'GET', url: u, body: init?.body });
			if (u.pathname.endsWith('/mail/contacts'))
				return Promise.resolve(
					reply(200, [
						{ name: 'Anna Beispiel', addr: 'anna@example.org', count: 3, last: '' },
						{ name: '', addr: 'anton@example.org', count: 1, last: '' },
					]),
				);
			if (u.pathname.endsWith('/mail/settings'))
				return Promise.resolve(
					reply(200, { signatures: [{ id: 's1', name: 'Kurz', text: 'Gruß, Max' }], rules: [] }),
				);
			if (u.pathname.endsWith('/draft')) {
				const form = init?.body as FormData;
				const sent = form.getAll('file') as File[];
				const meta = JSON.parse(form.get('meta') as string);
				// Like titand: the new draft holds the uploads and what attachFrom names.
				const kept = (meta.attachFrom?.parts ?? []).map((part: string) => ({
					part,
					name: names.get(part) ?? part,
					type: 'text/plain',
					size: 3,
					inline: false,
					cid: '',
				}));
				const fresh = sent.map((f, i) => ({
					part: String(10 + i),
					name: f.name,
					type: 'text/plain',
					size: f.size,
					inline: false,
					cid: '',
				}));
				for (const f of fresh) names.set(f.part, f.name);
				const uid = 41 + drafts++;
				return beforeDraft().then(
					(refused) => refused ?? reply(200, { uid, attachments: [...kept, ...fresh] }),
				);
			}
			if (u.pathname.endsWith('/message'))
				return Promise.resolve(
					reply(200, {
						uid: 7,
						folder: 'INBOX',
						from: { name: 'Anna', addr: 'anna@example.org' },
						to: [{ name: '', addr: 'me@example.org' }],
						cc: [],
						replyTo: [],
						subject: 'Frage',
						date: '2026-11-16T09:00:00Z',
						messageId: '<m7@example.org>',
						inReplyTo: '',
						references: '<m1@example.org>',
						flags: { seen: true, flagged: false, answered: false },
						text: 'Kommst du?',
						html: '',
						externalImages: false,
						attachments: [],
						truncated: false,
						...message,
					}),
				);
			if (u.pathname.endsWith('/send')) return Promise.resolve(sendAnswer());
			return Promise.resolve(reply(204));
		}),
	);
});
afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
	forgetGuards();
	mail.accounts = null;
	mail.folders = {};
});

const metas = (what: 'draft' | 'send') =>
	calls
		.filter((c) => c.url.pathname.endsWith('/' + what))
		.map((c) => JSON.parse((c.body as FormData).get('meta') as string));
/** An answer that waits until the test lets it go. */
function gate<T>() {
	let open!: (value: T) => void;
	const wait = new Promise<T>((r) => (open = r));
	return { wait, open };
}

test('suggestions come from the address book and are picked with the keyboard', async () => {
	const onchange = vi.fn();
	const view = render(AddressField, { id: 'to', label: 'An:', values: [], onchange });
	const input = screen.getByRole('combobox');
	await fireEvent.input(input, { target: { value: 'an' } });
	const list = await screen.findByRole('listbox');
	expect(calls.at(-1)?.url.searchParams.get('q')).toBe('an');
	expect(list.textContent).toContain('anna@example.org');
	await fireEvent.keyDown(input, { key: 'ArrowDown' });
	expect(input.getAttribute('aria-activedescendant')).toBe('to-opt-0');
	await fireEvent.keyDown(input, { key: 'Enter' });
	expect(screen.getByText('Anna Beispiel <anna@example.org>')).toBeTruthy();
	expect(onchange).toHaveBeenCalled();
	// A typed address is taken at a comma; an invalid one is marked in words.
	await fireEvent.input(input, { target: { value: 'kaputt,' } });
	expect(screen.getByText('kaputt')).toBeTruthy();
	expect(view.container.textContent).toContain('keine gültige Adresse');
});

test('the draft is saved after 30 s of changes, not before and not without one', async () => {
	vi.useFakeTimers({ shouldAdvanceTime: true });
	render(Compose);
	const subject = await screen.findByLabelText('Betreff');
	await vi.advanceTimersByTimeAsync(31_000);
	expect(calls.some((c) => c.url.pathname.endsWith('/draft'))).toBe(false);

	await fireEvent.input(subject, { target: { value: 'Treffen' } });
	await vi.advanceTimersByTimeAsync(20_000);
	expect(calls.some((c) => c.url.pathname.endsWith('/draft'))).toBe(false);
	await vi.advanceTimersByTimeAsync(11_000);
	const draft = calls.find((c) => c.url.pathname.endsWith('/draft'))!;
	expect(draft.method).toBe('POST');
	const meta = JSON.parse((draft.body as FormData).get('meta') as string);
	expect(meta).toMatchObject({ subject: 'Treffen', draftUid: 0, signature: 's1' });
	await screen.findByText(/Entwurf gespeichert um/);

	// The next save replaces this draft.
	await fireEvent.input(subject, { target: { value: 'Treffen am Freitag' } });
	await vi.advanceTimersByTimeAsync(31_000);
	const drafts = calls.filter((c) => c.url.pathname.endsWith('/draft'));
	expect(drafts.length).toBe(2);
	expect(JSON.parse((drafts[1].body as FormData).get('meta') as string).draftUid).toBe(41);
});

test('sending without a recipient says so; a refused send shows the server answer', async () => {
	render(Compose);
	await fireEvent.click(await screen.findByRole('button', { name: /Senden/ }));
	expect((await screen.findByRole('alert')).textContent).toContain('mindestens einen Empfänger');
	expect(calls.some((c) => c.url.pathname.endsWith('/send'))).toBe(false);

	sendAnswer = () =>
		reply(502, { error: { code: 'mail_send_failed', message: '550 mailbox unavailable' } });
	// The field of the recipients (the sender's choice is a combobox too).
	const to = screen.getByLabelText('An:');
	await fireEvent.input(to, { target: { value: 'ben@example.org,' } });
	await fireEvent.click(screen.getByRole('button', { name: /Senden/ }));

	await waitFor(() =>
		expect(screen.getByRole('alert').textContent).toContain('550 mailbox unavailable'),
	);
	expect(screen.getByRole('alert').textContent).toContain('nicht angenommen');
});

test('a send without an answer says that the e-mail may be out, and keeps the text', async () => {
	sendAnswer = () =>
		reply(502, { error: { code: 'mail_send_unconfirmed', message: 'may have been sent' } });
	render(Compose);
	const subject = (await screen.findByLabelText('Betreff')) as HTMLInputElement;
	await fireEvent.input(subject, { target: { value: 'Angebot' } });
	await fireEvent.input(screen.getByLabelText('An:'), { target: { value: 'ben@example.org,' } });
	await fireEvent.click(screen.getByRole('button', { name: /Senden/ }));
	const alert = await screen.findByRole('alert');
	expect(alert.textContent).toContain('Unklar, ob die E-Mail verschickt wurde');
	expect(alert.textContent).toContain('bevor du sie noch einmal sendest');
	expect(alert.textContent).not.toContain('nicht angenommen');
	expect(subject.value).toBe('Angebot');
	expect(calls.filter((c) => c.url.pathname.endsWith('/send')).length).toBe(1);
});

test('throwing away a draft asks first, with Abbrechen first', async () => {
	render(Compose);
	const subject = await screen.findByLabelText('Betreff');
	await fireEvent.input(subject, { target: { value: 'Etwas' } });
	await fireEvent.click(screen.getByRole('button', { name: /Verwerfen/ }));
	const dialog = await screen.findByRole('dialog', { name: 'E-Mail verwerfen?' });
	const buttons = dialog.querySelectorAll('.dialog-actions button');
	expect(buttons[0].textContent).toBe('Abbrechen');
	expect(buttons[1].classList.contains('btn-danger')).toBe(true);
});

test('an uploaded file goes up once; later drafts take it from the previous one', async () => {
	vi.useFakeTimers({ shouldAdvanceTime: true });
	const { container } = render(Compose);
	await screen.findByLabelText('Betreff');
	const input = container.querySelector('input[type=file]') as HTMLInputElement;
	const file = new File(['abc'], 'plan.txt', { type: 'text/plain' });
	Object.defineProperty(input, 'files', { value: [file], configurable: true });
	await fireEvent.change(input);
	await vi.advanceTimersByTimeAsync(31_000);
	await fireEvent.input(screen.getByLabelText('Betreff'), { target: { value: 'Plan' } });
	await vi.advanceTimersByTimeAsync(31_000);
	const saves = calls.filter((c) => c.url.pathname.endsWith('/draft'));
	expect(saves.length).toBe(2);
	const first = saves[0].body as FormData;
	expect((first.getAll('file') as File[]).map((f) => f.name)).toEqual(['plan.txt']);
	const second = saves[1].body as FormData;
	expect(second.getAll('file')).toEqual([]);
	expect(JSON.parse(second.get('meta') as string)).toMatchObject({
		draftUid: 41,
		attachFrom: { parts: ['10'] },
	});
	expect(JSON.parse(second.get('meta') as string).attachFrom.uid).toBeUndefined();
	// Still listed, now as part of the draft.
	expect(container.textContent).toContain('plan.txt');
});

test('a reply names the mail it answers (answers), with references and quote', async () => {
	page.url = new URL('http://nas.test/mail/compose?a=a1&mode=reply&f=INBOX&uid=7');
	render(Compose);
	await screen.findByDisplayValue('Re: Frage');
	await fireEvent.click(screen.getByRole('button', { name: /Senden/ }));
	await waitFor(() => expect(calls.some((c) => c.url.pathname.endsWith('/send'))).toBe(true));
	const send = calls.find((c) => c.url.pathname.endsWith('/send'))!;
	const meta = JSON.parse((send.body as FormData).get('meta') as string);
	expect(meta).toMatchObject({
		to: ['Anna <anna@example.org>'],
		inReplyTo: '<m7@example.org>',
		references: '<m1@example.org> <m7@example.org>',
		answers: { folder: 'INBOX', uid: 7 },
	});
	expect(meta.text).toContain('> Kommst du?');
});

test.each([
	['reply', /^\n\nAm .+ schrieb Anna:\n> Kommst du\?\n> \n> Gruß\n$/],
	['forward', /Weitergeleitete Nachricht[^]+\n\nKommst du\?\n\nGruß\n$/],
])('%s of a mail that is only HTML takes its text along', async (mode, want) => {
	message = { text: '', html: '<p>Kommst du?</p><p>Gruß</p>', textFromHtml: 'Kommst du?\n\nGruß' };
	page.url = new URL(`http://nas.test/mail/compose?a=a1&mode=${mode}&f=INBOX&uid=7`);
	render(Compose);
	const text = (await screen.findByLabelText('Text der E-Mail')) as HTMLTextAreaElement;
	expect(text.value).toMatch(want);
});

test('leaving the page saves the draft first, also what was typed while a save ran', async () => {
	render(Compose);
	const text = (await screen.findByLabelText('Text der E-Mail')) as HTMLTextAreaElement;
	await fireEvent.input(text, { target: { value: 'eins' } });
	const first = gate<void>();
	beforeDraft = () => first.wait;
	expect(tryNavigate('/mail')).toBe(true);
	await waitFor(() => expect(metas('draft').length).toBe(1));
	await fireEvent.input(text, { target: { value: 'eins zwei' } });
	// A second tap on the arrow starts nothing of its own.
	expect(tryNavigate('/mail')).toBe(true);
	expect(gotoCalls).toEqual([]);
	beforeDraft = async () => {};
	first.open();
	await waitFor(() => expect(gotoCalls).toEqual(['/mail']));
	expect(metas('draft').map((m) => m.text)).toEqual(['eins', 'eins zwei']);
});

test('a draft that cannot be saved keeps the page and asks', async () => {
	render(Compose);
	const text = (await screen.findByLabelText('Text der E-Mail')) as HTMLTextAreaElement;
	await fireEvent.input(text, { target: { value: 'wichtig' } });
	beforeDraft = async () => reply(502, { error: { code: 'mail_unreachable', message: 'x' } });
	expect(tryNavigate('/mail')).toBe(true);
	let dialog = await screen.findByRole('dialog', { name: 'Seite verlassen?' });
	expect(dialog.textContent).toContain('Keine Verbindung zum Mailserver');
	expect(gotoCalls).toEqual([]);
	await fireEvent.click(screen.getByRole('button', { name: 'Abbrechen' }));
	expect(screen.queryByRole('dialog')).toBeNull();
	expect(text.value).toBe('wichtig');

	expect(tryNavigate('/mail/settings')).toBe(true);
	dialog = await screen.findByRole('dialog', { name: 'Seite verlassen?' });
	await fireEvent.click(screen.getByRole('button', { name: 'Trotzdem verlassen' }));
	expect(gotoCalls).toEqual(['/mail/settings']);
	expect(tryNavigate('/mail/settings')).toBe(false);
});

test('without a mailbox nothing is saved, so leaving asks too', async () => {
	mail.accounts = [];
	render(Compose);
	const text = await screen.findByLabelText('Text der E-Mail');
	await fireEvent.input(text, { target: { value: 'wichtig' } });
	expect(tryNavigate('/mail')).toBe(true);
	await screen.findByRole('dialog', { name: 'Seite verlassen?' });
	expect(gotoCalls).toEqual([]);
});

test('leaving while the e-mail is being sent waits for the answer', async () => {
	render(Compose);
	await fireEvent.input(await screen.findByLabelText('An:'), {
		target: { value: 'ben@example.org,' },
	});
	const sent = gate<Response>();
	sendAnswer = () => sent.wait;
	await fireEvent.click(screen.getByRole('button', { name: /Senden/ }));
	await waitFor(() => expect(metas('send').length).toBe(1));
	expect(tryNavigate('/mail')).toBe(true);
	sent.open(reply(502, { error: { code: 'mail_send_failed', message: '550 no' } }));
	expect((await screen.findByRole('alert')).textContent).toContain('550 no');
	// No draft was made beside the e-mail under way, and the page is still there.
	expect(metas('draft')).toEqual([]);
	expect(gotoCalls).toEqual([]);
});

/** A second mailbox; "Von" changes to it. */
const other: MailAccount = { ...account, id: 'b2', name: 'Arbeit', email: 'me@work.example' };
async function writeFrom(id: string) {
	await fireEvent.change(screen.getByLabelText('Von'), { target: { value: id } });
}
const boxes = (what: 'draft' | 'send') =>
	calls
		.filter((c) => c.url.pathname.endsWith('/' + what))
		.map((c) => c.url.pathname.split('/').at(-2));

test('a changed sender takes the draft along by its own mailbox', async () => {
	vi.useFakeTimers({ shouldAdvanceTime: true });
	mail.accounts = [account, other];
	const { container } = render(Compose);
	const subject = await screen.findByLabelText('Betreff');
	const input = container.querySelector('input[type=file]') as HTMLInputElement;
	const file = new File(['abc'], 'plan.txt', { type: 'text/plain' });
	Object.defineProperty(input, 'files', { value: [file], configurable: true });
	await fireEvent.change(input);
	await vi.advanceTimersByTimeAsync(31_000);
	await writeFrom('b2');
	await vi.advanceTimersByTimeAsync(31_000);
	await fireEvent.input(subject, { target: { value: 'Plan' } });
	await vi.advanceTimersByTimeAsync(31_000);
	expect(boxes('draft')).toEqual(['a1', 'b2', 'b2']);
	const [, moved, next] = metas('draft');
	// The UID of a1 never stands for a draft of b2.
	expect(moved).toMatchObject({ draftUid: 0, oldDraft: { account: 'a1', uid: 41 } });
	expect(moved.attachFrom).toEqual({ parts: ['10'] });
	expect(next.draftUid).toBe(42);
	expect(next.oldDraft).toBeUndefined();
});

test('a save still running for the old sender changes nothing for the new one', async () => {
	mail.accounts = [account, other];
	render(Compose);
	await fireEvent.input(await screen.findByLabelText('An:'), {
		target: { value: 'ben@example.org,' },
	});
	const first = gate<void>();
	beforeDraft = () => first.wait;
	tryNavigate('/mail'); // saves now
	await waitFor(() => expect(boxes('draft')).toEqual(['a1']));
	beforeDraft = async () => reply(502, { error: { code: 'mail_unreachable', message: 'x' } });
	await writeFrom('b2');
	first.open();
	// The draft of a1 came in after the change: it is still the one of a1.
	await screen.findByRole('dialog', { name: 'Seite verlassen?' });
	expect(metas('draft')[1]).toMatchObject({ draftUid: 0, oldDraft: { account: 'a1', uid: 41 } });
	await fireEvent.click(screen.getByRole('button', { name: 'Abbrechen' }));
	await fireEvent.click(screen.getByRole('button', { name: /Senden/ }));
	await waitFor(() => expect(boxes('send')).toEqual(['b2']));
	expect(metas('send')[0]).toMatchObject({ draftUid: 0, oldDraft: { account: 'a1', uid: 41 } });
});

test.each([
	['reply', 'answers'],
	['forward', 'forwards'],
])('a %s from another mailbox names the one its mail lies in', async (mode, field) => {
	mail.accounts = [account, other];
	message = {
		attachments: [
			{ part: '2', name: 'plan.txt', type: 'text/plain', size: 3, inline: false, cid: '' },
		],
	};
	page.url = new URL(`http://nas.test/mail/compose?a=a1&mode=${mode}&f=INBOX&uid=7`);
	render(Compose);
	await fireEvent.input(await screen.findByLabelText('An:'), {
		target: { value: 'ben@example.org,' },
	});
	await writeFrom('b2');
	await fireEvent.click(screen.getByRole('button', { name: /Senden/ }));
	await waitFor(() => expect(boxes('send')).toEqual(['b2']));
	const [meta] = metas('send');
	expect(meta[field]).toEqual({ account: 'a1', folder: 'INBOX', uid: 7 });
	if (mode === 'forward')
		expect(meta.attachFrom).toEqual({ account: 'a1', folder: 'INBOX', uid: 7, parts: ['2'] });
});

test('sending waits for a draft being saved and takes that one', async () => {
	vi.useFakeTimers({ shouldAdvanceTime: true });
	render(Compose);
	await fireEvent.input(await screen.findByLabelText('An:'), {
		target: { value: 'ben@example.org,' },
	});
	const first = gate<void>();
	beforeDraft = () => first.wait;
	await vi.advanceTimersByTimeAsync(31_000);
	expect(boxes('draft')).toEqual(['a1']);
	const sent = gate<Response>();
	sendAnswer = () => sent.wait;
	await fireEvent.input(screen.getByLabelText('Betreff'), { target: { value: 'Plan' } });
	await fireEvent.click(screen.getByRole('button', { name: /Senden/ }));
	expect(boxes('send')).toEqual([]);
	first.open();
	await waitFor(() => expect(boxes('send')).toEqual(['a1']));
	expect(metas('send')[0]).toMatchObject({ draftUid: 41, subject: 'Plan' });
	// No draft beside the e-mail under way.
	await vi.advanceTimersByTimeAsync(61_000);
	expect(boxes('draft')).toEqual(['a1']);
	sent.open(reply(204));
	await waitFor(() => expect(gotoCalls).toEqual(['/mail']));
});

test('throwing away removes the draft where it lies, also one still being saved', async () => {
	vi.useFakeTimers({ shouldAdvanceTime: true });
	mail.accounts = [account, other];
	render(Compose);
	await fireEvent.input(await screen.findByLabelText('Betreff'), { target: { value: 'Etwas' } });
	const first = gate<void>();
	beforeDraft = () => first.wait;
	await vi.advanceTimersByTimeAsync(31_000);
	await writeFrom('b2');
	await fireEvent.click(screen.getByRole('button', { name: /Verwerfen/ }));
	const dialog = await screen.findByRole('dialog', { name: 'E-Mail verwerfen?' });
	await fireEvent.click(dialog.querySelector('.btn-danger')!);
	first.open();
	await waitFor(() => expect(gotoCalls).toEqual(['/mail']));
	const removed = calls.filter((c) => c.url.pathname.endsWith('/delete'));
	expect(
		removed.map((c) => [c.url.pathname.split('/').at(-2), JSON.parse(c.body as string)]),
	).toEqual([['a1', { folder: 'Drafts', uids: [41] }]]);
});
