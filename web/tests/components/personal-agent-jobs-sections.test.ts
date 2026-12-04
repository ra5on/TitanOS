import { afterEach, expect, test, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { reply } from './fetch.ts';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import { session } from '#lib/session.svelte.ts';
import Jobs from '#lib/personal-agent/Jobs.svelte';
import type { Approval } from '#lib/personal-agent/api.ts';

// 1.83 (AP M): Aufträge in sections – Geplant first, Freigaben with its count,
// Überwachung only for owners and administrators, Protokoll and all jobs; a
// push link opens its section. Isolated test data only.

afterEach(() => {
	vi.unstubAllGlobals();
	session.data = null;
});

function signIn(role: 'owner' | 'user') {
	session.data = {
		configAvailable: true,
		setupRequired: false,
		hostname: 'test',
		user: { name: 'alex', role, twoFactor: false },
	};
}

const pending = (id: string): Approval =>
	({
		id,
		ref: 'a' + id,
		runId: 'run1',
		taskId: 't1',
		jobId: 'j' + id,
		tool: 'reminders.create',
		title: 'Erinnerung anlegen',
		summary: 'Erinnerung',
		kind: 'change',
		sensitive: false,
		state: 'pending',
		created: '2027-01-21T07:00:00Z',
		expires: '2027-01-24T07:00:00Z',
		taskTitle: 'Wochenplan',
	}) as Approval;

function serve() {
	vi.stubGlobal(
		'fetch',
		vi.fn((url: string) => {
			const u = String(url);
			if (u.includes('/approvals'))
				return Promise.resolve(reply(200, [pending('1'), pending('2')]));
			if (u.includes('/monitor/state'))
				return Promise.resolve(reply(200, { settled: true, series: 0, rules: [] }));
			return Promise.resolve(reply(200, []));
		}),
	);
}

const props = {
	jobs: [],
	caps: [],
	paused: false,
	pending: false,
	select: () => {},
	toggle: () => {},
};

test('Geplant is open first; Freigaben shows its count in words for screen readers', async () => {
	setLocale('de');
	signIn('owner');
	serve();
	const { container } = render(Jobs, props);
	const tabs = [...container.querySelectorAll('[role=tab]')];
	expect(tabs.map((t) => t.textContent?.replace(/\d+$/, '').trim())).toEqual([
		'Geplant',
		'Freigaben',
		'Überwachung',
		'Protokoll',
		'Alle Aufträge',
	]);
	expect(tabs[0].getAttribute('aria-selected')).toBe('true');
	expect((container.querySelector('#pa-panel-tasks') as HTMLElement).hidden).toBe(false);
	expect((container.querySelector('#pa-panel-approvals') as HTMLElement).hidden).toBe(true);
	await waitFor(() =>
		expect(container.querySelector('[data-section=approvals] .pa-section-count')?.textContent).toBe(
			'2',
		),
	);
	expect(
		container
			.querySelector('[data-section=approvals] .pa-section-count')
			?.getAttribute('aria-label'),
	).toBe('2 offene Freigaben');
	await fireEvent.click(tabs[3]);
	expect(tabs[3].getAttribute('aria-selected')).toBe('true');
	expect((container.querySelector('#pa-panel-audit') as HTMLElement).hidden).toBe(false);
	expect((container.querySelector('#pa-panel-tasks') as HTMLElement).hidden).toBe(true);
});

test('a push link opens Freigaben or Überwachung', async () => {
	setLocale('de');
	signIn('owner');
	serve();
	const a = render(Jobs, { ...props, approvalsRun: 'run1' });
	await waitFor(() =>
		expect(
			a.container.querySelector('[data-section=approvals]')?.getAttribute('aria-selected'),
		).toBe('true'),
	);
	a.unmount();
	const m = render(Jobs, { ...props, monitorLink: '1' });
	await waitFor(() =>
		expect(m.container.querySelector('[data-section=monitor]')?.getAttribute('aria-selected')).toBe(
			'true',
		),
	);
});

test('a user account has no Überwachung; English names', async () => {
	setLocale('en');
	signIn('user');
	serve();
	const { container } = render(Jobs, { ...props, monitorLink: '1' });
	const names = [...container.querySelectorAll('[role=tab]')].map((t) =>
		t.textContent?.replace(/\d+$/, '').trim(),
	);
	expect(names).toEqual(['Scheduled', 'Approvals', 'Log', 'All jobs']);
	expect(container.querySelector('#pa-panel-monitor')).toBeNull();
	expect(container.querySelector('[data-section=tasks]')?.getAttribute('aria-selected')).toBe(
		'true',
	);
	setLocale('de');
});
