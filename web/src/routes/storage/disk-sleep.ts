import type { DiskSleepOrigin, DiskSleepStatus } from '#lib/api.ts';

/**
 * The idle time a disk gets, as titand resolves it: its own value, else the
 * value of its volume, else the default. 0 means never.
 */
export function effectiveSleep(
	defaultMinutes: number,
	volumes: Record<string, number>,
	volume: string | undefined,
	own: number | undefined,
): { minutes: number; origin: DiskSleepOrigin } {
	if (own !== undefined) return { minutes: own, origin: 'disk' };
	if (volume && volumes[volume] !== undefined)
		return { minutes: volumes[volume], origin: 'volume' };
	return { minutes: defaultMinutes, origin: 'default' };
}

/** Only the overrides of keys that exist now, sorted for a stable comparison. */
export function overridesFrom(
	values: Record<string, number>,
	keys: string[],
): Record<string, number> {
	const result: Record<string, number> = {};
	for (const key of [...keys].sort()) if (values[key] !== undefined) result[key] = values[key];
	return result;
}

/** Long serial numbers keep their end, which tells disks apart. */
export function shortSerial(serial: string): string {
	return serial.length > 12 ? `…${serial.slice(-8)}` : serial;
}

/** The idle times titand takes, in minutes (0 is "never"). */
export const SLEEP_MINUTES = [5, 10, 15, 30, 60, 120, 180];

/** The next idle time up or down from a value, within SLEEP_MINUTES. */
export function stepSleep(minutes: number, up: boolean): number {
	if (up) return SLEEP_MINUTES.find((value) => value > minutes) ?? SLEEP_MINUTES.at(-1)!;
	return SLEEP_MINUTES.findLast((value) => value < minutes) ?? SLEEP_MINUTES[0];
}

/**
 * 1.44: the body of PUT /storage/disk-sleep for one change on the page
 * Ruhezustand. Every other value stays as the NAS reported it; only
 * volumes and disks that exist now are sent (overrides of removed ones go
 * with the next save), and without listed disks only the default, which
 * leaves the stored overrides alone.
 */
export function sleepBody(
	status: Pick<
		DiskSleepStatus,
		'idleMinutes' | 'volumes' | 'disks' | 'listed' | 'volumeStatus' | 'diskStatus'
	>,
	change: {
		idleMinutes?: number;
		/** [volume, minutes]; null inherits the default again. */
		volume?: [string, number | null];
		/** [disk id, minutes]; null inherits from the volume or the default. */
		disk?: [string, number | null];
	},
): { idleMinutes: number; volumes?: Record<string, number>; disks?: Record<string, number> } {
	const idleMinutes = change.idleMinutes ?? status.idleMinutes;
	const listed =
		status.listed === true ||
		(status.volumeStatus !== undefined && status.diskStatus !== undefined);
	if (!listed) return { idleMinutes };
	const volumes = { ...(status.volumes ?? {}) };
	const disks = { ...(status.disks ?? {}) };
	const put = (target: Record<string, number>, [key, value]: [string, number | null]) => {
		if (value === null) delete target[key];
		else target[key] = value;
	};
	if (change.volume) put(volumes, change.volume);
	if (change.disk) put(disks, change.disk);
	return {
		idleMinutes,
		volumes: overridesFrom(
			volumes,
			(status.volumeStatus ?? []).map((volume) => volume.name),
		),
		disks: overridesFrom(disks, (status.diskStatus ?? []).map((disk) => disk.id).filter(Boolean)),
	};
}
