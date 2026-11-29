// 1.43: the copy, move, extract and download jobs of the file manager. One
// object per page polls /files/jobs (also while the popover is closed) and
// carries out the actions; the pill in the bar, the popover/sheet and the
// completion notices only read from it. Moved from JobsPanel.svelte, the
// requests and their order are unchanged.

import { api, type CopyJob } from '#lib/api.ts';
import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
import { poll } from '#lib/poll.ts';
import { transferSample, type TransferSample } from '#lib/transfer-progress.ts';

export const withErrors = (job: CopyJob) => job.state === 'done' && (job.failed ?? 0) > 0;

export const percent = (job: CopyJob) =>
	job.bytes > 0
		? Math.min(100, Math.round((100 * job.copied) / job.bytes))
		: job.state === 'done'
			? 100
			: 0;

const base = (path: string) => path.split('/').at(-1) ?? path;

/** What a job does, as its title ("„Fotos“ kopieren", "3 Einträge verschieben"). */
export function jobTitle(job: CopyJob) {
	if (job.operation === 'extract') return t('files.jobExtract');
	if (job.operation === 'download') return t('files.jobDownload');
	const one = job.names.length === 1;
	if (job.move)
		return one
			? t('files.jobTitle.moveOne', { name: base(job.names[0]) })
			: t('files.jobTitle.moveMany', { count: job.names.length });
	return one
		? t('files.jobTitle.copyOne', { name: base(job.names[0]) })
		: t('files.jobTitle.copyMany', { count: job.names.length });
}

/** The kind of a job in a word, for the pill ("Kopieren"). */
export function jobKind(job: CopyJob) {
	return t(
		job.operation === 'extract'
			? 'files.jobsPill.extract'
			: job.operation === 'download'
				? 'files.jobsPill.download'
				: job.move
					? 'files.jobsPill.move'
					: 'files.jobsPill.copy',
	);
}

export class FileJobs {
	jobs = $state<CopyJob[]>([]);
	retryError = $state('');
	retrying = $state('');
	controlling = $state('');
	samples = $state<Record<string, TransferSample>>({});
	pollError = $state(false);
	/** Jobs that ended while the page watched, newest first (at most five). */
	notices = $state<CopyJob[]>([]);

	readonly active = $derived(this.jobs.filter((job) => job.state === 'running'));
	readonly totalKnown = $derived(this.active.every((job) => job.bytes > 0));
	readonly totalBytes = $derived(this.active.reduce((sum, job) => sum + job.bytes, 0));
	readonly totalCopied = $derived(this.active.reduce((sum, job) => sum + job.copied, 0));
	readonly overallSpeed = $derived(
		this.active.reduce((sum, job) => sum + (this.samples[job.id]?.speed ?? 0), 0),
	);

	#inFlight = false;
	#refreshAfterPoll = false;
	#pollRevision = 0;
	#known = new Map<string, string>();
	#initialized = false;
	#onfinished: () => void;
	#canRetry: (job: CopyJob) => boolean;

	constructor(onfinished: () => void, canRetry: (job: CopyJob) => boolean) {
		this.#onfinished = onfinished;
		this.#canRetry = canRetry;
	}

	/** Polls every second; call from an effect, which gets the cleanup. */
	watch() {
		return poll(() => this.fetch(), { interval: 1000 });
	}

	fetch = async () => {
		if (this.retrying) return;
		if (this.#inFlight) {
			this.#refreshAfterPoll = true;
			return;
		}
		this.#inFlight = true;
		const revision = this.#pollRevision;
		try {
			const list = await api.get<CopyJob[]>('/files/jobs');
			if (revision !== this.#pollRevision) return;
			this.pollError = false;
			const now = performance.now();
			const next: Record<string, TransferSample> = {};
			for (const job of list)
				next[job.id] = transferSample(
					this.samples[job.id],
					job.copied,
					now,
					job.state === 'running' && !job.paused && !job.waiting,
				);
			this.samples = next;
			let ended = false;
			for (const job of list) {
				if (
					job.state !== 'running' &&
					(this.#known.get(job.id) === 'running' || (this.#initialized && !this.#known.has(job.id)))
				) {
					ended = true;
					this.notices = [job, ...this.notices.filter((item) => item.id !== job.id)].slice(0, 5);
				}
				this.#known.set(job.id, job.state);
			}
			this.#initialized = true;
			this.jobs = [
				...list.filter((j) => j.state === 'running'),
				...list.filter((j) => j.state !== 'running'),
			];
			this.notices = this.notices.filter((item) => list.some((job) => job.id === item.id));
			if (ended) this.#onfinished();
		} catch {
			if (revision !== this.#pollRevision) return;
			this.pollError = true;
			this.samples = {};
		} finally {
			this.#inFlight = false;
			if (this.#refreshAfterPoll && !this.retrying) {
				this.#refreshAfterPoll = false;
				void this.fetch();
			}
		}
	};

	dismiss(id: string) {
		this.notices = this.notices.filter((item) => item.id !== id);
	}

	/** Removes the record of an ended job (never its files). */
	forget = async (job: CopyJob) => {
		if (this.retrying) return;
		this.retrying = job.id;
		this.#pollRevision++;
		this.retryError = '';
		try {
			await api.delete(`/files/transfers/${job.id}`);
			this.notices = this.notices.filter((item) => item.id !== job.id);
			this.jobs = this.jobs.filter((item) => item.id !== job.id);
		} catch (err) {
			this.retryError = apiErrorText(err);
		} finally {
			this.retrying = '';
			await this.fetch();
		}
	};

	clearFinished = async () => {
		if (this.retrying) return;
		this.retrying = 'all';
		this.#pollRevision++;
		this.retryError = '';
		try {
			await api.delete('/files/transfers');
			this.notices = [];
			this.jobs = this.jobs.filter((job) => job.state === 'running');
		} catch (err) {
			this.retryError = apiErrorText(err);
		} finally {
			this.retrying = '';
			await this.fetch();
		}
	};

	retry = async (job: CopyJob) => {
		if (!this.#canRetry(job)) return;
		this.retrying = job.id;
		this.#pollRevision++;
		this.retryError = '';
		try {
			await api.post(`/files/jobs/${job.id}/retry`);
		} catch (err) {
			this.retryError = apiErrorText(err);
		} finally {
			this.retrying = '';
			await this.fetch();
		}
	};

	// After a restart of the NAS a saved job cannot be retried: a new job
	// copies what is still missing (or changed) instead.
	copyMissing = async (job: CopyJob) => {
		if (!this.#canRetry(job) || this.retrying) return;
		this.retrying = job.id;
		this.#pollRevision++;
		this.retryError = '';
		try {
			await api.post('/files/copy', {
				root: job.from,
				paths: job.names,
				toRoot: job.to,
				toDir: job.dir,
				move: job.move,
				conflict: 'missing',
			});
		} catch (err) {
			this.retryError = apiErrorText(err);
		} finally {
			this.retrying = '';
			await this.fetch();
		}
	};

	/** Pause/resume, priority and the MB/s limit of a running job. */
	control = async (job: CopyJob, change: Partial<CopyJob>) => {
		if (this.controlling) return;
		this.controlling = job.id;
		this.retryError = '';
		try {
			await api.post(`/files/jobs/${job.id}/control`, {
				paused: job.paused ?? false,
				priority: job.priority ?? 0,
				rate: job.rate ?? 0,
				...change,
			});
			await this.fetch();
		} catch (err) {
			this.retryError = apiErrorText(err);
		} finally {
			this.controlling = '';
		}
	};

	// A refused cancel says why, like the other actions.
	cancel = async (job: CopyJob) => {
		this.retryError = '';
		try {
			await api.post(`/files/jobs/${job.id}/cancel`);
		} catch (err) {
			this.retryError = apiErrorText(err);
		}
		await this.fetch();
	};
}
