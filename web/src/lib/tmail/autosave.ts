// 1.05: the draft of a new e-mail is saved every 30 s while it changes
// (docs/TMAIL.md, "Schreiben"). Nothing is sent while nothing changed, and
// never two saves at once; a change during a save waits for the next turn.

export const DRAFT_EVERY_MS = 30_000;

export type Autosave = {
	/** Something in the form changed. */
	touch(): void;
	/** Saves until no change waits any more (before leaving); rejects when a save fails. */
	flush(): Promise<void>;
	/** Whether changes wait for the next save. */
	dirty(): boolean;
	stop(): void;
};

export function createAutosave(save: () => Promise<void>, every = DRAFT_EVERY_MS): Autosave {
	let changed = false;
	let running: Promise<void> | null = null;

	function run(): Promise<void> {
		if (running) return running;
		if (!changed) return Promise.resolve();
		changed = false;
		running = save()
			.catch((err: unknown) => {
				// Not saved: the change counts again for the next turn.
				changed = true;
				throw err;
			})
			.finally(() => {
				running = null;
			});
		return running;
	}

	async function flush() {
		// A save under way misses what changed since it began: save again.
		if (running) await running.catch(() => {});
		while (changed) await run();
	}

	// A failed turn is told by save itself; the next one tries again.
	const timer = setInterval(() => void run().catch(() => {}), every);
	return {
		touch: () => {
			changed = true;
		},
		flush,
		dirty: () => changed,
		stop: () => clearInterval(timer),
	};
}
