// 1.95: projects and schedules of the built-in Kyce – the form of a schedule
// builds the machine form of `when`, the rhythm and the next run in words,
// the places of the projects and schedules (lib/kyce/schedule.ts,
// lib/kyce/levels.ts, lib/kyce/projects/project.ts).
import { beforeAll, expect, test } from 'vitest';
import { i18n, loadLocale } from '#lib/i18n/index.svelte.ts';
import { kyceHref, kycePlace, kyceUp } from '#lib/kyce/levels.ts';
import { stepKind } from '#lib/kyce/logic.ts';
import { deleteText, linesToItems, progressText, splitItems } from '#lib/kyce/projects/project.ts';
import {
	WhenError,
	dayText,
	moment,
	monthDays,
	nextRun,
	rhythm,
	shortMoment,
	summary,
	startState,
	stepEvery,
	whenOf,
	type WhenState,
} from '#lib/kyce/schedule.ts';

beforeAll(async () => {
	await loadLocale('de');
	await loadLocale('en');
	i18n.locale = 'de';
});

const now = new Date(2026, 11, 9, 12, 0);
const base: WhenState = { ...startState(null, now) };
const err = (s: Partial<WhenState>) => {
	try {
		whenOf({ ...base, ...s }, now);
	} catch (e) {
		return e instanceof WhenError ? e.key : String(e);
	}
	return '';
};

test('the form builds the forms of when that titand reads (as Android 0.27)', () => {
	expect(whenOf({ ...base, repeat: 'daily', time: '07:30' }, now)).toBe('daily 07:30');
	expect(whenOf({ ...base, repeat: 'weekdays', time: '06:45' }, now)).toBe('weekdays 06:45');
	// The days in the order of the week, whatever order they were tapped in.
	expect(whenOf({ ...base, repeat: 'weekly', days: ['fr', 'mo', 'mi'], time: '18:00' }, now)).toBe(
		'weekly mo,mi,fr 18:00',
	);
	expect(whenOf({ ...base, repeat: 'monthly', monthDay: 31, time: '08:00' }, now)).toBe(
		'monthly 31 08:00',
	);
	expect(whenOf({ ...base, repeat: 'monthly', monthDay: 0, time: '08:00' }, now)).toBe(
		'monthly last 08:00',
	);
	expect(whenOf({ ...base, repeat: 'every', every: 30, unit: 'm' }, now)).toBe('every 30m');
	expect(whenOf({ ...base, repeat: 'every', every: 2, unit: 'h' }, now)).toBe('every 2h');
	expect(whenOf({ ...base, repeat: 'once', date: '2026-12-24', time: '18:00' }, now)).toBe(
		'2026-12-24T18:00',
	);
});

test('the weekday circles: all seven are daily, Mo–Fr the workdays', () => {
	const week = (days: WhenState['days']) =>
		whenOf({ ...base, repeat: 'weekly', days, time: '07:30' }, now);
	expect(week(['mo', 'di', 'mi', 'do', 'fr', 'sa', 'so'])).toBe('daily 07:30');
	expect(week(['fr', 'do', 'mi', 'di', 'mo'])).toBe('weekdays 07:30');
	expect(week(['sa', 'so'])).toBe('weekly sa,so 07:30');
	expect(week(['mo'])).toBe('weekly mo 07:30');
});

test('the summary of the form follows every tap', () => {
	const s = (p: Partial<WhenState>) => summary({ ...base, time: '07:30', ...p });
	expect(s({ repeat: 'weekly', days: ['mo', 'di', 'mi', 'do', 'fr'] })).toBe('Mo bis Fr um 07:30');
	expect(s({ repeat: 'weekly', days: ['mo', 'di', 'mi', 'do', 'fr', 'sa', 'so'] })).toBe(
		'Jeden Tag um 07:30',
	);
	expect(s({ repeat: 'weekly', days: ['so', 'sa'] })).toBe('Sa und So um 07:30');
	expect(s({ repeat: 'weekly', days: ['mo'] })).toBe('Jeden Montag um 07:30');
	expect(s({ repeat: 'weekly', days: ['fr', 'mo', 'mi'] })).toBe('Mo, Mi und Fr um 07:30');
	expect(s({ repeat: 'weekly', days: [] })).toBe('');
	expect(s({ repeat: 'once', date: '2026-12-24', time: '18:00' })).toBe('Am 24.12.2026 um 18:00');
	expect(s({ repeat: 'every', every: 2, unit: 'h' })).toBe('Alle 2 Stunden');
	expect(s({ repeat: 'monthly', monthDay: 1, time: '08:00' })).toBe('Monatlich am 1. um 08:00');
});

test('the next run of the form', () => {
	// Wednesday 09.12.2026, 12:00: Mo–Fr at 07:30 runs Thursday.
	const next = (p: Partial<WhenState>) => nextRun({ ...base, ...p }, now);
	const at = (p: Partial<WhenState>) => shortMoment(next(p)!);
	expect(at({ repeat: 'weekly', days: ['mo', 'di', 'mi', 'do', 'fr'], time: '07:30' })).toBe(
		'Do 10.12., 07:30',
	);
	expect(at({ repeat: 'weekly', days: ['mi'], time: '18:00' })).toBe('Mi 09.12., 18:00');
	expect(at({ repeat: 'weekly', days: ['mi'], time: '07:00' })).toBe('Mi 16.12., 07:00');
	expect(next({ repeat: 'weekly', days: [] })).toBeNull();
	expect(at({ repeat: 'monthly', monthDay: 0, time: '08:00' })).toBe('Do 31.12., 08:00');
	// February has no 31st: its last day.
	const feb = nextRun(
		{ ...base, repeat: 'monthly', monthDay: 31, time: '08:00' },
		new Date(2027, 1, 1),
	);
	expect(shortMoment(feb!)).toBe('So 28.02., 08:00');
	expect(at({ repeat: 'every', every: 30, unit: 'm' })).toBe('Mi 09.12., 12:30');
	expect(next({ repeat: 'once', date: '2026-12-01', time: '10:00' })).toBeNull();
});

test('a wrong choice says why, in German', () => {
	expect(err({ repeat: 'every', every: 10, unit: 'm' })).toBe('kyce.when.err.min');
	expect(err({ repeat: 'weekly', days: [] })).toBe('kyce.when.err.days');
	expect(err({ repeat: 'once', date: '2026-12-01', time: '10:00' })).toBe('kyce.when.err.past');
	expect(err({ repeat: 'once', date: '2028-01-01', time: '10:00' })).toBe('kyce.when.err.ahead');
	expect(err({ repeat: 'once', date: '', time: '10:00' })).toBe('kyce.when.err.dateTime');
	expect(err({ repeat: 'daily', time: '' })).toBe('kyce.when.err.time');
	expect(i18n.locale).toBe('de');
});

test('the stepper of "Alle …" keeps 15 minutes at least', () => {
	const m = { ...base, repeat: 'every' as const, unit: 'm' as const, every: 15 };
	expect(stepEvery(m, -1)).toBe(15);
	expect(stepEvery(m, 1)).toBe(30);
	expect(stepEvery({ ...m, every: 1440 }, 1)).toBe(1440);
	const h = { ...m, unit: 'h' as const, every: 1 };
	expect(stepEvery(h, -1)).toBe(1);
	expect(stepEvery(h, 1)).toBe(2);
});

test('the rhythm in words, as the rows show it', () => {
	expect(rhythm({ repeat: 'daily', time: '07:30' })).toBe('Täglich um 07:30');
	expect(rhythm({ repeat: 'weekdays', time: '07:30' })).toBe('Werktags um 07:30');
	expect(rhythm({ repeat: 'weekly', days: ['mo', 'mi', 'fr'], time: '18:00' })).toBe(
		'Mo, Mi, Fr um 18:00',
	);
	expect(rhythm({ repeat: 'weekly', days: ['fr'], time: '18:00' })).toBe('Jeden Freitag um 18:00');
	expect(rhythm({ repeat: 'weekly', days: ['mo', 'di', 'mi', 'do', 'fr'], time: '08:00' })).toBe(
		'Werktags um 08:00',
	);
	expect(rhythm({ repeat: 'monthly', monthDay: 1, time: '08:00' })).toBe(
		'Monatlich am 1. um 08:00',
	);
	expect(rhythm({ repeat: 'monthly', monthDay: 0, time: '08:00' })).toBe(
		'Monatlich am letzten Tag um 08:00',
	);
	expect(rhythm({ repeat: 'every', every: 2, unit: 'h' })).toBe('Alle 2 Stunden');
	expect(rhythm({ repeat: 'every', every: 1, unit: 'h' })).toBe('Jede Stunde');
	expect(rhythm({ repeat: 'every', every: 24, unit: 'h' })).toBe('Jeden Tag');
	expect(rhythm({ repeat: 'every', every: 45, unit: 'm' })).toBe('Alle 45 Minuten');
	expect(rhythm({ repeat: 'once', date: '2026-12-24', time: '18:00' })).toBe(
		'Am 24.12.2026 um 18:00',
	);
	// Without parts (an older titand): what was written.
	expect(rhythm(undefined, 'daily 07:30')).toBe('daily 07:30');
	i18n.locale = 'en';
	expect(rhythm({ repeat: 'weekly', days: ['mo', 'mi'], time: '18:00' })).toBe('Mon, Wed at 18:00');
	i18n.locale = 'de';
});

test('the next run in the zone of the NAS, with the weekday', () => {
	expect(moment('2026-12-10T06:30:00Z', 'Europe/Berlin')).toBe('Do 10.12.2026, 07:30');
	// Summer time: two hours ahead of UTC.
	expect(moment('2027-07-01T05:30:00Z', 'Europe/Berlin')).toBe('Do 01.07.2027, 07:30');
	expect(moment('', 'Europe/Berlin')).toBe('');
	expect(moment('0001-01-01T00:00:00Z', 'Europe/Berlin')).toBe('');
	expect(dayText('2026-12-10')).toBe('Do., 10.12.2026');
	expect(dayText('')).toBe('');
});

test('the month days end with the last day', () => {
	const days = monthDays();
	expect(days).toHaveLength(32);
	expect(days[0]).toEqual({ value: 1, label: 'Am 1.' });
	expect(days[31]).toEqual({ value: 0, label: 'Am letzten Tag' });
});

test('a schedule opens its form with its own parts', () => {
	const s = startState({ repeat: 'weekly', days: ['mi', 'xx'], time: '18:00' }, now);
	expect(s).toMatchObject({ repeat: 'weekly', days: ['mi'], time: '18:00' });
	expect(startState({ repeat: 'monthly', monthDay: 0, time: '08:00' }, now).monthDay).toBe(0);
	expect(startState(null, now)).toMatchObject({
		repeat: 'weekly',
		days: ['mo', 'di', 'mi', 'do', 'fr'],
		time: '07:30',
		date: '2026-12-09',
	});
	expect(startState({ repeat: 'bogus' }, now).repeat).toBe('weekly');
	// Täglich and Werktags open as weekday circles.
	expect(startState({ repeat: 'daily', time: '06:00' }, now)).toMatchObject({
		repeat: 'weekly',
		days: ['mo', 'di', 'mi', 'do', 'fr', 'sa', 'so'],
	});
	expect(startState({ repeat: 'weekdays', time: '06:00' }, now).days).toEqual([
		'mo',
		'di',
		'mi',
		'do',
		'fr',
	]);
});

const at = (q: string) => new URL('http://nas/kyce' + q);

test('projects and schedules are places of their own, each with its way back', () => {
	expect(kycePlace(at('?projects=1'))).toEqual({ view: 'projects' });
	expect(kycePlace(at('?projects=new'))).toEqual({ view: 'project', project: '', edit: true });
	expect(kycePlace(at('?project=p1'))).toEqual({ view: 'project', project: 'p1' });
	expect(kycePlace(at('?project=p1&edit=1'))).toEqual({
		view: 'project',
		project: 'p1',
		edit: true,
	});
	expect(kycePlace(at('?new=1&project=p1'))).toEqual({ view: 'new', project: 'p1' });
	expect(kycePlace(at('?schedules=1'))).toEqual({ view: 'schedules' });
	// The old address of the settings leads to the schedules.
	expect(kycePlace(at('?settings=schedules'))).toEqual({ view: 'schedules' });
	expect(kycePlace(at('?schedule=s1&project=p1'))).toEqual({
		view: 'schedule',
		schedule: 's1',
		project: 'p1',
	});
	expect(kycePlace(at('?schedule=new&edit=1'))).toEqual({ view: 'schedule', schedule: 'new' });

	for (const q of [
		'?projects=1',
		'?projects=new',
		'?project=p1',
		'?project=p1&edit=1',
		'?new=1&project=p1',
		'?schedules=1',
		'?schedule=s1',
		'?schedule=s1&project=p1&edit=1',
	])
		expect(kyceHref(kycePlace(at(q)))).toBe('/kyce' + q);

	expect(kyceUp(at('?schedule=s1&project=p1&edit=1'))).toBe('/kyce?schedule=s1&project=p1');
	expect(kyceUp(at('?schedule=s1&project=p1'))).toBe('/kyce?project=p1');
	expect(kyceUp(at('?schedule=new&project=p1'))).toBe('/kyce?project=p1');
	expect(kyceUp(at('?schedule=s1'))).toBe('/kyce?schedules=1');
	expect(kyceUp(at('?project=p1&edit=1'))).toBe('/kyce?project=p1');
	expect(kyceUp(at('?project=p1'))).toBe('/kyce?projects=1');
	expect(kyceUp(at('?projects=new'))).toBe('/kyce?projects=1');
	expect(kyceUp(at('?new=1&project=p1'))).toBe('/kyce?project=p1');
	expect(kyceUp(at('?projects=1'))).toBe('/kyce');
	expect(kyceUp(at('?schedules=1'))).toBe('/kyce');
});

test('a project in words: progress, its list, the delete dialog', () => {
	expect(progressText({ items: [] })).toBe('Noch keine Punkte');
	expect(progressText({ items: [{ id: 'a' }, { id: 'b', done: true }, { id: 'c' }] })).toBe(
		'2 offen · 1 erledigt',
	);
	expect(progressText({ items: [{ id: 'a', done: true }] })).toBe('Alles erledigt');
	const parts = splitItems([{ id: 'a', done: true }, { id: 'b' }, { id: '' }]);
	expect(parts.open.map((x) => x.id)).toEqual(['b']);
	expect(parts.done.map((x) => x.id)).toEqual(['a']);
	expect(linesToItems(' Fliesen \n\n Bad ')).toEqual([
		{ text: 'Fliesen', done: false },
		{ text: 'Bad', done: false },
	]);
	expect(deleteText({ name: 'Bad', schedules: 0 })).not.toMatch(/Zeitpl/);
	expect(deleteText({ name: 'Bad', schedules: 1 })).toMatch(/dazu sein Zeitplan/);
	expect(deleteText({ name: 'Bad', schedules: 3 })).toMatch(/dazu seine 3 Zeitpläne/);
	expect(deleteText({ name: 'Bad', schedules: 3 })).toMatch(/Chats bleiben erhalten/);
});

test('the project tool reads, writes and deletes by its op', () => {
	expect(stepKind('project', { op: 'list' })).toBe('read');
	expect(stepKind('project', { op: 'done' })).toBe('write');
	expect(stepKind('project', { op: 'remove' })).toBe('delete');
});
