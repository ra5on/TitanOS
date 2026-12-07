// What deleting an account takes along of T-Mail (1.05) and of T-Kalender,
// Kontakte and Erinnerungen (1.11, 1.13): the delete dialog names it before
// (GET /users/{name}/account-data). A NAS without the route (an older
// version) answers 404; the dialog then stays as it was, without this list.
import { t } from './i18n/index.svelte.ts';

export type AccountData = {
	/** The account's T-Mail mailboxes. */
	mailAccounts: number;
	/**
	 * Events, contacts and reminders (on the volume of the system data).
	 * Undefined when the NAS does not say (older NAS, or `calendarUnknown`).
	 */
	calendarEvents?: number;
	contacts?: number;
	reminders?: number;
	/** The NAS could not count them now (no data volume): named without numbers. */
	calendarUnknown: boolean;
};

const count = (v: unknown) =>
	typeof v === 'number' && Number.isFinite(v) && v > 0 ? Math.floor(v) : 0;

/** The answer checked; null for anything that is not one (the dialog shows no list then). */
export function sanitizeAccountData(raw: unknown): AccountData | null {
	if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
	const r = raw as Record<string, unknown>;
	if (typeof r.mailAccounts !== 'number') return null;
	const out: AccountData = {
		mailAccounts: count(r.mailAccounts),
		calendarUnknown: r.calendarUnknown === true,
	};
	if (!out.calendarUnknown) {
		if (typeof r.calendarEvents === 'number') out.calendarEvents = count(r.calendarEvents);
		if (typeof r.contacts === 'number') out.contacts = count(r.contacts);
		if (typeof r.reminders === 'number') out.reminders = count(r.reminders);
	}
	return out;
}

export type AccountDataText = {
	/** What goes with the account, one line each. */
	deleted: string[];
	/** Instead of the list: nothing to delete. */
	note: string;
};

/** The lines of the delete dialog. */
export function accountDataText(d: AccountData): AccountDataText {
	const deleted =
		d.mailAccounts > 0 ? [t('users.accountData.mailAccounts', { count: d.mailAccounts })] : [];
	// Without the data volume named, never "0".
	if (d.calendarUnknown) deleted.push(t('users.accountData.part.calendar'));
	else {
		if (d.calendarEvents)
			deleted.push(t('users.accountData.calendarEvents', { count: d.calendarEvents }));
		if (d.contacts) deleted.push(t('users.accountData.contacts', { count: d.contacts }));
		if (d.reminders) deleted.push(t('users.accountData.reminders', { count: d.reminders }));
	}
	return { deleted, note: deleted.length ? '' : t('users.accountData.nothing') };
}
