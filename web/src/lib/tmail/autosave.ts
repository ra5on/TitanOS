// 1.05: the draft of a new e-mail is saved every 30 s while it changes
// (docs/TMAIL.md, "Schreiben"). Nothing is sent while nothing changed, and
// never two saves at once; a change during a save waits for the next turn.

export const DRAFT_EVERY_MS = 30_000;

export type Autosave = {
	/** Something in the form changed. */
	touch(): void;
	/** Saves until no change waits any more (before leaving); rejects when a save fails. */
	flush(): Promise<void>;
	/** Waits for a save under way, however it ends; starts none. */
	settled(): Promise<void>;
	/** Whether changes wait for the next save. */
	dirty(): boolean;
	stop(): void;
};

/** `held`: while it is true the timer starts no save (the e-mail is being sent). */
export function createAutosave(
	save: () => Promise<void>,
	every = DRAFT_EVERY_MS,
	held = () => false,
): Autosave {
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

	async function settled() {
		if (running) await running.catch(() => {});
	}
	async function flush() {
		// A save under way misses what changed since it began: save again.
		if (running) await settled();
		while (changed) await run();
	}

	// A failed turn is told by save itself; the next one tries again.
	const timer = setInterval(() => {
		if (!held()) void run().catch(() => {});
	}, every);
	return {
		touch: () => {
			changed = true;
		},
		flush,
		settled,
		dirty: () => changed,
		stop: () => clearInterval(timer),
	};
}
