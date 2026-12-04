import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { setLocale } from '#lib/i18n/index.svelte.ts';
import NoticeBanner from '#lib/personal-agent/NoticeBanner.svelte';
import NoticeSettings from '#lib/personal-agent/NoticeSettings.svelte';
import { pendingNotices } from '#lib/personal-agent/notices.ts';
import type { Delivery, NotifyState, Settings } from '#lib/personal-agent/api.ts';

// 1.83 (AP J): the banner in the open Agent window and Einstellungen ›
// Mitteilungen (push also while the Agent is open, plus the bell).

beforeEach(() => {
	localStorage.clear();
	setLocale('de');
});
afterEach(() => vi.unstubAllGlobals());

const at = new Date().toISOString();
const notices: Delivery[] = [
	{
		id: 'n1',
		at,
		kind: 'reminder',
		title: 'Erinnerung',
		body: 'Backups einrichten',
		link: '/agent?task=t1',
		status: 'sent',
	},
	{
		id: 'n2',
		at,
		kind: 'approval',
		title: 'Agent',
		body: 'Auftrag „Mails“: 1 Aktion wartet auf deine Freigabe.',
		link: '/agent?approvals=r1',
		status: 'no_devices',
	},
	{ id: 'n3', at, kind: 'result', title: 'Agent', body: 'Auftrag fertig.', status: 'sent' },
];

test('banners of reminders and approvals stay until acknowledged, in words and symbols', async () => {
	const opened: string[] = [];
	const view = render(NoticeBanner, { notices, onopen: (link: string) => opened.push(link) });
	const alerts = view.getAllByRole('alert');
	expect(alerts).toHaveLength(2); // a result is no banner
	expect(alerts[0].textContent).toContain('Erinnerung');
	expect(alerts[0].textContent).toContain('Backups einrichten');
	expect(alerts[1].textContent).toContain('Freigabe nötig');
	expect(alerts[0].querySelector('svg')).not.toBeNull();
	// Nothing goes away by itself: a new poll with the same notices keeps both.
	await view.rerender({ notices: [...notices], onopen: (link: string) => opened.push(link) });
	expect(view.getAllByRole('alert')).toHaveLength(2);
	// "Gesehen" acknowledges one; it stays acknowledged after a reload.
	await fireEvent.click(view.getAllByRole('button', { name: 'Gesehen' })[0]);
	expect(view.getAllByRole('alert')).toHaveLength(1);
	view.unmount();
	const again = render(NoticeBanner, { notices, onopen: (link: string) => opened.push(link) });
	expect(again.getAllByRole('alert')).toHaveLength(1);
	// "Öffnen" goes to the approvals of the run and acknowledges.
	await fireEvent.click(again.getByRole('button', { name: 'Öffnen' }));
	expect(opened).toEqual(['/agent?approvals=r1']);
	expect(again.queryAllByRole('alert')).toHaveLength(0);
});

test('the banner works without browser storage', () => {
	vi.stubGlobal('localStorage', {
		getItem: () => {
			throw new Error('blocked');
		},
		setItem: () => {
			throw new Error('blocked');
		},
	});
	expect(pendingNotices(notices, [])).toHaveLength(2);
	const view = render(NoticeBanner, { notices });
	expect(view.getAllByRole('alert')).toHaveLength(2);
});

const settings: Settings = {
	rights: {},
	paused: false,
	theme: 'system',
	motion: 'full',
	dotSize: 10,
	colors: {},
	notifications: { result: true, blocker: true, approval: true },
};

test('Einstellungen › Mitteilungen: new switches, hint for the open tab, last delivery failed', async () => {
	const saved: Partial<Settings>[] = [];
	const deliveryState: NotifyState = {
		deliveries: [
			{
				id: 'd2',
				at,
				kind: 'failure',
				title: 'Agent',
				body: 'x',
				status: 'failed',
				error: 'webpush: push.example answered 500',
			},
			{ id: 'd1', at, kind: 'reminder', title: 'Erinnerung', body: 'y', status: 'sent' },
		],
		devices: 1,
		notifyMe: { used: 3, limit: 20 },
	};
	const view = render(NoticeSettings, {
		settings,
		pending: false,
		deliveryState,
		onsave: async (s: Partial<Settings>) => {
			saved.push(s);
		},
	});
	expect(view.getByRole('note').textContent).toContain('auch, wenn der Agent gerade offen ist');
	const reminder = view.getByRole('checkbox', { name: 'Erinnerungen' }) as HTMLInputElement;
	const alarm = view.getByRole('checkbox', { name: 'Alarme' }) as HTMLInputElement;
	const content = view.getByRole('checkbox', {
		name: 'Inhalt in der Mitteilung zeigen',
	}) as HTMLInputElement;
	expect([reminder.checked, alarm.checked, content.checked]).toEqual([true, true, false]);
	await fireEvent.click(reminder);
	await waitFor(() => expect(saved).toHaveLength(1));
	expect(saved[0].notifications).toMatchObject({
		result: true,
		blocker: true,
		approval: true,
		reminder: false,
		alarm: true,
		showContent: false,
	});
	expect(view.getByText(/Letzte Zustellung fehlgeschlagen/).textContent).toContain('500');
	expect(view.getByText('Heute gesendet: 3 von 20')).toBeTruthy();
	expect(view.getByText(/Bündel|gebündelte Freigabe/)).toBeTruthy();
});

test('a quiet time being typed survives the next poll of the state', async () => {
	const saved: Partial<Settings>[] = [];
	const props = {
		settings: { ...settings },
		pending: false,
		deliveryState: { deliveries: [], devices: 0, notifyMe: { used: 0, limit: 20 } },
		onsave: async (s: Partial<Settings>) => {
			saved.push(s);
		},
	};
	const view = render(NoticeSettings, props);
	const from = view.getByLabelText('Von') as HTMLInputElement;
	await fireEvent.input(from, { target: { value: '22:00' } });
	// The window polls the state again: a fresh object with the same values.
	await view.rerender({ ...props, settings: { ...settings } });
	expect((view.getByLabelText('Von') as HTMLInputElement).value).toBe('22:00');
	const to = view.getByLabelText('Bis') as HTMLInputElement;
	await fireEvent.input(to, { target: { value: '07:00' } });
	await fireEvent.click(view.getByRole('button', { name: 'Ruhezeit speichern' }));
	await waitFor(() => expect(saved).toHaveLength(1));
	expect(saved[0]).toEqual({ unattended: { quietHours: { from: '22:00', to: '07:00' } } });
	expect(view.getByText(/Kein Gerät für Mitteilungen|kein Gerät eingerichtet/)).toBeTruthy();
});
