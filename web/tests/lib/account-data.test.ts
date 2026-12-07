// 1.92: the delete dialog of an account names what goes with it of Mail,
// Calendar, Contacts and Reminders (GET /users/{name}/account-data).
import { expect, test } from 'vitest';
import { accountDataText, sanitizeAccountData } from '#lib/account-data.ts';
import { i18n } from '#lib/i18n/index.svelte.ts';

test('the mailboxes, events, contacts and reminders that are there', () => {
	i18n.locale = 'de';
	const text = accountDataText(
		sanitizeAccountData({ mailAccounts: 2, calendarEvents: 42, contacts: 7, reminders: 3 })!,
	);
	expect(text.deleted).toEqual([
		'Mail-Postfächer (2) mit Servern, Passwörtern, Signaturen, Regeln und Adressbuch',
		'Termine im Kalender: 42',
		'Kontakte: 7',
		'Erinnerungen: 3',
	]);
	expect(text.note).toBe('');
});

test('an account with nothing stored says so, never a line with 0', () => {
	i18n.locale = 'en';
	const text = accountDataText(
		sanitizeAccountData({ mailAccounts: 0, calendarEvents: 0, contacts: 0, reminders: 0 })!,
	);
	expect(text.deleted).toEqual([]);
	expect(text.note).toMatch(/No mailboxes/);
});

test('not countable (no data volume): named without a number', () => {
	i18n.locale = 'de';
	const d = sanitizeAccountData({ mailAccounts: 1, calendarUnknown: true, calendarEvents: 0 })!;
	expect(d.calendarEvents).toBeUndefined();
	const lines = accountDataText(d).deleted;
	expect(lines).toHaveLength(2);
	expect(lines[1]).toMatch(/^Termine, Kontakte und Erinnerungen aus den Programmen/);
	expect(lines[1]).not.toMatch(/\d/);
});

test('a foreign answer gives no list; odd numbers are made safe', () => {
	expect(sanitizeAccountData(null)).toBeNull();
	expect(sanitizeAccountData('x')).toBeNull();
	expect(sanitizeAccountData([])).toBeNull();
	// The old agent-data answer has no mailAccounts number of its own kind.
	expect(sanitizeAccountData({ available: true, chats: 3 })).toBeNull();
	const d = sanitizeAccountData({ mailAccounts: -2, contacts: 2.7, reminders: 'x' })!;
	expect(d.mailAccounts).toBe(0);
	expect(d.contacts).toBe(2);
	expect(d.reminders).toBeUndefined();
});
