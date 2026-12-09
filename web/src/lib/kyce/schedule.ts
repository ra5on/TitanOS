// 1.95: the schedules of Kyce chosen instead of typed (docs/KYCE.md
// "Zeitpläne", as Kyce for Android 0.27). The form builds the machine form
// of `when` titand reads ("weekly mo,mi,fr 07:30", "monthly last 08:00");
// titand answers each schedule with its parts (`form`), from which the page
// writes the rhythm in words ("Täglich um 07:30", "Mo, Mi, Fr um 18:00") and
// the next run ("Do 10.12.2026, 07:30") in the zone of the NAS.
//
// The form (owner 09.12.2026, like an alarm clock): the weekday circles are
// the normal case – all seven are "daily", Mo–Fr "weekdays", else "weekly
// mo,mi,…"; Einmal, Alle … and Monatlich are the other ways to repeat.
import { t, type MessageKey } from '../i18n/index.svelte.ts';

export const REPEATS = ['once', 'every', 'daily', 'weekdays', 'weekly', 'monthly'] as const;
export type Repeat = (typeof REPEATS)[number];
export const DAYS = ['mo', 'di', 'mi', 'do', 'fr', 'sa', 'so'] as const;
export type Day = (typeof DAYS)[number];

/** The parts of a rhythm, as titand sends them (`form` of a schedule). */
export type WhenForm = {
	repeat?: Repeat | string;
	date?: string;
	time?: string;
	every?: number;
	unit?: 'm' | 'h' | string;
	days?: string[];
	monthDay?: number;
};

/** What the form holds while the person chooses. */
export type WhenState = {
	repeat: Repeat;
	date: string;
	time: string;
	every: number;
	unit: 'm' | 'h';
	days: Day[];
	monthDay: number;
};

/** The ways to repeat the form offers; 'weekly' are the weekday circles. */
export const MODES = ['weekly', 'once', 'every', 'monthly'] as const;
export type Mode = (typeof MODES)[number];
export const WORKDAYS: Day[] = ['mo', 'di', 'mi', 'do', 'fr'];
export const WEEKEND: Day[] = ['sa', 'so'];

export const MIN_MINUTES = 15;
const two = (n: number) => String(n).padStart(2, '0');
export const isoDay = (d: Date) =>
	`${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;

/** The form's start: the schedule's own parts, else daily at 07:30 (once: in an hour). */
export function startState(form: WhenForm | undefined | null, now = new Date()): WhenState {
	const soon = new Date(now.getTime() + 3600e3);
	let repeat: Repeat = (REPEATS as readonly string[]).includes(form?.repeat ?? '')
		? (form!.repeat as Repeat)
		: 'weekly';
	let days = (form?.days ?? []).filter((d): d is Day => (DAYS as readonly string[]).includes(d));
	// Täglich and Werktags are weekday circles too.
	if (repeat === 'daily') days = [...DAYS];
	if (repeat === 'weekdays') days = [...WORKDAYS];
	if (repeat === 'daily' || repeat === 'weekdays') repeat = 'weekly';
	return {
		repeat,
		date: form?.date || isoDay(soon),
		time: form?.time || (repeat === 'once' ? `${two(soon.getHours())}:00` : '07:30'),
		every: form?.every && form.every > 0 ? form.every : 2,
		unit: form?.unit === 'm' ? 'm' : 'h',
		days: days.length ? days : [...WORKDAYS],
		monthDay: typeof form?.monthDay === 'number' ? form.monthDay : 1,
	};
}

/** The stepper of "Alle …": minutes in steps of 15 (15 to 1440), hours 1 to 744. */
export function stepEvery(s: WhenState, by: number): number {
	const step = s.unit === 'm' ? MIN_MINUTES : 1;
	const [min, max] = s.unit === 'm' ? [MIN_MINUTES, 1440] : [1, 744];
	const raw = Math.round(s.every / step) * step + by * step;
	return Math.min(max, Math.max(min, raw || min));
}

export class WhenError extends Error {
	constructor(public key: MessageKey) {
		super(key);
	}
}

/**
 * The machine form of `when` for titand, or a WhenError with the German
 * reason (date in the past, no weekday …). The time is local to the NAS;
 * `now` only checks a one-time date against the browser's clock.
 */
export function whenOf(s: WhenState, now = new Date()): string {
	switch (s.repeat) {
		case 'once': {
			if (!s.date || !s.time) throw new WhenError('kyce.when.err.dateTime');
			const at = new Date(`${s.date}T${s.time}`);
			if (Number.isNaN(at.getTime())) throw new WhenError('kyce.when.err.dateTime');
			if (at.getTime() <= now.getTime()) throw new WhenError('kyce.when.err.past');
			if (at.getTime() - now.getTime() > 366 * 864e5) throw new WhenError('kyce.when.err.ahead');
			return `${s.date}T${s.time}`;
		}
		case 'every': {
			const minutes = s.unit === 'h' ? s.every * 60 : s.every;
			if (!(minutes >= MIN_MINUTES)) throw new WhenError('kyce.when.err.min');
			return `every ${s.every}${s.unit}`;
		}
	}
	if (!/^\d{2}:\d{2}$/.test(s.time)) throw new WhenError('kyce.when.err.time');
	if (s.repeat === 'weekly') {
		const days = DAYS.filter((d) => s.days.includes(d));
		if (!days.length) throw new WhenError('kyce.when.err.days');
		if (days.length === 7) return `daily ${s.time}`;
		if (days.join() === WORKDAYS.join()) return `weekdays ${s.time}`;
		return `weekly ${days.join(',')} ${s.time}`;
	}
	if (s.repeat === 'monthly')
		return `monthly ${s.monthDay === 0 ? 'last' : String(s.monthDay)} ${s.time}`;
	return `${s.repeat} ${s.time}`;
}

const dayShort = (d: string) => t(('kyce.day.' + d) as 'kyce.day.mo');
const dayLong = (d: string) => t(('kyce.dayLong.' + d) as 'kyce.dayLong.mo');

/** "Do., 10.12.2026" for a chosen day (YYYY-MM-DD); '' when there is none. */
export function dayText(v: string): string {
	const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v);
	if (!m) return '';
	const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
	return t('kyce.when.dayDate', {
		day: dayShort(DAYS[(d.getDay() + 6) % 7]),
		date: t('kyce.when.date', { d: m[3], m: m[2], y: m[1] }),
	});
}

/** The rhythm in words: "Täglich um 07:30", "Mo, Mi, Fr um 18:00", "Alle 2 Stunden". */
export function rhythm(f: WhenForm | undefined | null, fallback = ''): string {
	const time = f?.time ?? '';
	switch (f?.repeat) {
		case 'once': {
			const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(f.date ?? '');
			if (!m || !time) return fallback;
			return t('kyce.when.onceAt', {
				date: t('kyce.when.date', { d: m[3], m: m[2], y: m[1] }),
				time,
			});
		}
		case 'every': {
			const n = f.every ?? 0;
			if (n <= 0) return fallback;
			if (f.unit === 'h') {
				if (n % 24 === 0)
					return n === 24
						? t('kyce.when.everyDay')
						: t('kyce.when.everyDays', { n: String(n / 24) });
				return n === 1 ? t('kyce.when.everyHour') : t('kyce.when.everyHours', { n: String(n) });
			}
			return t('kyce.when.everyMinutes', { n: String(n) });
		}
		case 'daily':
			return t('kyce.when.dailyAt', { time });
		case 'weekdays':
			return t('kyce.when.weekdaysAt', { time });
		case 'weekly': {
			const days = DAYS.filter((d) => f.days?.includes(d));
			if (!days.length) return fallback;
			if (days.length === 7) return t('kyce.when.dailyAt', { time });
			if (days.join() === 'mo,di,mi,do,fr') return t('kyce.when.weekdaysAt', { time });
			if (days.length === 1) return t('kyce.when.everyWeekday', { day: dayLong(days[0]), time });
			return t('kyce.when.daysAt', { days: days.map(dayShort).join(', '), time });
		}
		case 'monthly':
			return f.monthDay
				? t('kyce.when.monthlyAt', { n: String(f.monthDay), time })
				: t('kyce.when.monthlyLastAt', { time });
	}
	return fallback;
}

const WEEK_EN = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];

/** A moment in the zone of the NAS: "Do 10.12.2026, 07:30"; '' without one. */
export function moment(iso: string | undefined | null, zone?: string): string {
	if (!iso) return '';
	const d = new Date(iso);
	if (Number.isNaN(d.getTime()) || d.getFullYear() < 2000) return '';
	let parts: Intl.DateTimeFormatPart[];
	try {
		parts = new Intl.DateTimeFormat('en-US', {
			timeZone: zone || undefined,
			weekday: 'short',
			year: 'numeric',
			month: '2-digit',
			day: '2-digit',
			hour: '2-digit',
			minute: '2-digit',
			hourCycle: 'h23',
		}).formatToParts(d);
	} catch {
		return moment(iso);
	}
	const get = (type: string) => parts.find((p) => p.type === type)?.value ?? '';
	const wd = WEEK_EN.indexOf(get('weekday'));
	return t('kyce.when.moment', {
		day: wd >= 0 ? dayShort(DAYS[wd]) : '',
		date: t('kyce.when.date', { d: get('day'), m: get('month'), y: get('year') }),
		time: `${get('hour')}:${get('minute')}`,
	});
}

/** The month days to choose from: 1. … 31. and the last day (0). */
export function monthDays(): { value: number; label: string }[] {
	return [
		...Array.from({ length: 31 }, (_, i) => ({
			value: i + 1,
			label: t('kyce.when.onDay', { n: String(i + 1) }),
		})),
		{ value: 0, label: t('kyce.when.lastDay') },
	];
}

/** The same days, in any order. */
export const sameDays = (a: readonly string[], b: readonly string[]) =>
	a.length === b.length && b.every((d) => a.includes(d));

/**
 * The summary on top of the form, in plain words: "Mo bis Fr um 07:30",
 * "Jeden Tag um 07:30", "Sa und So um 07:30", "Jeden Montag um 07:30",
 * "Mo, Mi und Fr um 07:30"; '' while no weekday is chosen.
 */
export function summary(s: WhenState): string {
	switch (s.repeat) {
		case 'once':
			return rhythm({ repeat: 'once', date: s.date, time: s.time });
		case 'every':
			return rhythm({ repeat: 'every', every: s.every, unit: s.unit });
		case 'monthly':
			return rhythm({ repeat: 'monthly', monthDay: s.monthDay, time: s.time });
	}
	const days = DAYS.filter((d) => s.days.includes(d));
	const time = s.time;
	if (!days.length) return '';
	if (days.length === 7) return t('kyce.sum.daily', { time });
	if (sameDays(days, WORKDAYS)) return t('kyce.sum.workdays', { time });
	if (days.length === 1) return t('kyce.when.everyWeekday', { day: dayLong(days[0]), time });
	const names = days.map(dayShort);
	return t('kyce.sum.days', {
		days: t('kyce.sum.and', { list: names.slice(0, -1).join(', '), last: names.at(-1)! }),
		time,
	});
}

const at = (d: Date, time: string) => {
	const [h, m] = time.split(':').map(Number);
	return new Date(d.getFullYear(), d.getMonth(), d.getDate(), h, m);
};

/**
 * When the form's choice would run next, in the browser's clock (the NAS
 * counts again in its own zone); null when it cannot (no day, in the past).
 */
export function nextRun(s: WhenState, now = new Date()): Date | null {
	let when: string;
	try {
		when = whenOf(s, now);
	} catch {
		return null;
	}
	if (s.repeat === 'once') return new Date(when);
	if (s.repeat === 'every')
		return new Date(now.getTime() + (s.unit === 'h' ? s.every * 60 : s.every) * 60e3);
	if (s.repeat === 'monthly') {
		for (let i = 0; i < 14; i++) {
			const first = new Date(now.getFullYear(), now.getMonth() + i, 1);
			const last = new Date(first.getFullYear(), first.getMonth() + 1, 0).getDate();
			const day = s.monthDay === 0 ? last : Math.min(s.monthDay, last);
			const run = at(new Date(first.getFullYear(), first.getMonth(), day), s.time);
			if (run > now) return run;
		}
		return null;
	}
	for (let i = 0; i < 8; i++) {
		const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() + i);
		const run = at(d, s.time);
		if (s.days.includes(DAYS[(d.getDay() + 6) % 7]) && run > now) return run;
	}
	return null;
}

/** "Do 10.12., 07:30" for the summary of the form. */
export function shortMoment(d: Date): string {
	return t('kyce.sum.moment', {
		day: dayShort(DAYS[(d.getDay() + 6) % 7]),
		d: two(d.getDate()),
		m: two(d.getMonth() + 1),
		time: `${two(d.getHours())}:${two(d.getMinutes())}`,
	});
}
