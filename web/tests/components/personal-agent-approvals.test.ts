import { afterEach, expect, test, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { reply } from './fetch.ts';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import Approvals from '#lib/personal-agent/Approvals.svelte';
import type { Approval, Job } from '#lib/personal-agent/api.ts';

// 1.83 (AP E.3): the approval card of a run without the person, with
// isolated test data only (no NAS, no real mail).

afterEach(() => vi.unstubAllGlobals());

function mailJob(id: string, to: string, subject: string, text: string): Job {
	return {
		id,
		parent: 'root',
		request: { tool: 'mail.new', requestId: 'agent-' + id, chatId: 'c1' },
		status: 'waiting',
		phase: 'approval',
		token: 'tok-' + id,
		completedSteps: 0,
		totalSteps: 1,
		created: '2026-12-04T08:00:00Z',
		updated: '2026-12-04T08:00:00Z',
		seen: false,
		preview: {
			title: 'Neue E-Mail senden',
			text: 'Mail senden an ' + to,
			data: { tool: 'mail_send', args: { to: [to], subject, text } },
		},
	} as unknown as Job;
}

function approval(over: Partial<Approval>): Approval {
	return {
		id: 'ap1',
		ref: 'a1',
		runId: 'run1',
		taskId: 't1',
		jobId: 'j1',
		tool: 'mail.new',
		title: 'Neue E-Mail senden',
		summary: 'Mail senden an anna@example.org',
		kind: 'change',
		sensitive: false,
		state: 'pending',
		created: '2026-12-04T08:00:00Z',
		expires: '2026-12-07T08:00:00Z',
		taskTitle: 'Mails beantworten',
		job: mailJob('j1', 'anna@example.org', 'Termin', 'Hallo Anna, Freitag passt.'),
		...over,
	};
}

function serve(list: Approval[]) {
	const posts: { url: string; body: unknown }[] = [];
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string, init?: RequestInit) => {
			if (init?.method === 'POST') {
				posts.push({ url: String(url), body: JSON.parse(String(init.body ?? '{}')) });
				return Promise.resolve(reply(200, list[0]));
			}
			return Promise.resolve(reply(200, list));
		}),
	);
	return posts;
}

test('the section counts open approvals and the card shows the mail in plain words', async () => {
	setLocale('de');
	const posts = serve([approval({})]);
	const { container, findByText, getByText } = render(Approvals, { open: '' });
	await findByText('Mails beantworten');
	expect(container.querySelector('.pa-approvals-count')?.textContent).toBe('1');
	expect(container.textContent).toContain('1 warten auf deine Freigabe');
	await fireEvent.click(getByText('Mails beantworten'));
	await findByText(/^a1 · /);
	const card = document.body.textContent ?? '';
	for (const s of [
		'anna@example.org',
		'Termin',
		'Hallo Anna, Freitag passt.',
		'Betreff',
		'Wartet auf deine Freigabe',
	])
		expect(card).toContain(s);
	await fireEvent.click(getByText('Freigeben'));
	await waitFor(() => expect(posts).toHaveLength(1));
	expect(posts[0].url).toMatch(/\/approvals\/ap1\/approve$/);
	expect(posts[0].body).toEqual({ token: 'tok-j1' });
});

test('"Alle freigeben" takes only entries without a warning; sensitive ones need a confirmation with every recipient', async () => {
	setLocale('de');
	const list = [
		approval({ id: 'ap1', ref: 'a1', jobId: 'j1' }),
		approval({
			id: 'ap2',
			ref: 'a2',
			jobId: 'j2',
			job: mailJob('j2', 'bob@example.org', 'Hallo', 'x'),
		}),
		approval({
			id: 'ap3',
			ref: 'a3',
			jobId: 'j3',
			sensitive: true,
			job: mailJob('j3', 'chef@example.org', 'Kündigung', 'y'),
		}),
		approval({
			id: 'ap4',
			ref: 'a4',
			jobId: 'j4',
			sensitive: true,
			job: mailJob('j4', 'bank@example.org', 'Konto', 'z'),
		}),
	];
	const posts = serve(list);
	const { findByText, getByText } = render(Approvals, { open: 'run1' });
	await findByText('Alle ohne Warnung freigeben (2)');
	await fireEvent.click(getByText('Alle ohne Warnung freigeben (2)'));
	await waitFor(() => expect(posts).toHaveLength(2));
	expect(posts.map((p) => p.url.split('/').at(-2))).toEqual(['ap1', 'ap2']);
	await fireEvent.click(getByText('Sensible gemeinsam freigeben (2) …'));
	const confirm = document.querySelector('.pa-approval-confirm')?.textContent ?? '';
	expect(confirm).toContain('chef@example.org');
	expect(confirm).toContain('bank@example.org');
	expect(confirm).toContain('Kündigung');
	await fireEvent.click(getByText('Alle 2 prüfen und freigeben'));
	await waitFor(() => expect(posts).toHaveLength(4));
	expect(posts.slice(2).map((p) => p.url.split('/').at(-2))).toEqual(['ap3', 'ap4']);
});

test('a waiting entry says what it waits for, an expired one can be queued again, a rejection takes a reason', async () => {
	setLocale('de');
	const list = [
		approval({ id: 'ap1', ref: 'a1' }),
		approval({
			id: 'ap2',
			ref: 'a2',
			jobId: 'j2',
			after: ['ap1'],
			waits: ['a1'],
			job: mailJob('j2', 'bob@example.org', 'B', 'b'),
		}),
		approval({
			id: 'ap3',
			ref: 'a3',
			jobId: 'j3',
			state: 'expired',
			job: undefined,
			summary: 'Mail an chef@example.org',
		}),
	];
	const posts = serve(list);
	const { findByText, getAllByText, getByText } = render(Approvals, { open: 'run1' });
	await findByText('Wartet auf a1: erst wenn das ausgeführt ist, kann dies freigegeben werden.');
	expect(document.querySelector('.pa-approval-item.waits')).toBeTruthy();
	// Only the first entry has buttons; the waiting one is shown in words.
	expect(getAllByText('Freigeben')).toHaveLength(1);
	expect(getByText('Abgelaufen, bitte neu anstoßen')).toBeTruthy();
	await fireEvent.click(getByText('Neu einreihen'));
	await waitFor(() => expect(posts.at(-1)?.url).toMatch(/\/approvals\/ap3\/requeue$/));
	await fireEvent.click(getAllByText('Ablehnen')[0]);
	const area = document.querySelector('.pa-approval-reason textarea') as HTMLTextAreaElement;
	await fireEvent.input(area, { target: { value: ' erst Freitag ' } });
	await fireEvent.click(getAllByText('Ablehnen').at(-1)!);
	await waitFor(() => expect(posts.at(-1)?.url).toMatch(/\/approvals\/ap1\/reject$/));
	expect(posts.at(-1)?.body).toEqual({ reason: 'erst Freitag' });
});

test('paused and decided entries are shown in words, also in English', async () => {
	setLocale('en');
	serve([
		approval({ id: 'ap1', ref: 'a1', halted: true }),
		approval({ id: 'ap2', ref: 'a2', state: 'failed', reason: 'uncertain', job: undefined }),
		approval({ id: 'ap3', ref: 'a3', state: 'rejected', reason: 'not now', job: undefined }),
	]);
	const { findByText, queryByText } = render(Approvals, { open: 'run1' });
	await findByText('Paused – visible, but not carried out while the Agent is paused.');
	expect(queryByText('Approve')).toBeNull();
	expect(document.body.textContent).toContain(
		'Unconfirmed: it is unclear whether it was carried out.',
	);
	expect(document.body.textContent).toContain('Rejected: not now');
	setLocale('de');
});

// 1.83 (AP F.5): a mail to send warns about a recipient that is neither the
// sender of the answered mail nor a contact, and "Ändern" edits recipients,
// subject and text on the card itself (revise of the same waiting job).
test('a mail to send shows the recipient warning and is edited on the card', async () => {
	setLocale('de');
	const job = mailJob('j1', 'x@evil.example', 'Rechnungen', 'Anbei.');
	(job.preview!.data as Record<string, unknown>).warn = ['x@evil.example'];
	const posts = serve([approval({ job, summary: 'Mail senden an x@evil.example' })]);
	const { findByText, getByText, getByLabelText } = render(Approvals, { open: 'run1' });
	await findByText(
		'Achtung: x@evil.example ist weder Absender der beantworteten Mail noch in deinen Kontakten.',
	);
	await fireEvent.click(getByText('Ändern'));
	const to = getByLabelText('Empfänger (mit Komma getrennt)') as HTMLInputElement;
	expect(to.value).toBe('x@evil.example');
	await fireEvent.input(to, { target: { value: 'anna@example.org, bob@example.org' } });
	await fireEvent.input(getByLabelText('Betreff'), { target: { value: 'Termin' } });
	await fireEvent.input(getByLabelText('Text'), { target: { value: 'Hallo Anna' } });
	await fireEvent.click(getByText('Änderung übernehmen'));
	await waitFor(() => expect(posts).toHaveLength(1));
	expect(posts[0].url).toMatch(/\/approvals\/ap1\/revise$/);
	expect(posts[0].body).toEqual({
		token: 'tok-j1',
		args: {
			tool: 'mail_send',
			args: { to: ['anna@example.org', 'bob@example.org'], subject: 'Termin', text: 'Hallo Anna' },
		},
	});
});
