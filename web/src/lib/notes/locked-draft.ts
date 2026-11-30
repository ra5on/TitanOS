// A tab can lose its network connection just as an unlocked note is sealed.
// Only ciphertext is kept, scoped to the account, note and browser tab.
type Draft = { rev: number; conflict: boolean; envelope: string };
const memory = new Map<string, Draft>();
const storageKey = (user: string, id: string) =>
	'titanos.notes.lockedDraft.' + JSON.stringify([user, id]);

export function readLockedDraft(user: string, id: string): Draft | null {
	const key = storageKey(user, id);
	const buffered = memory.get(key);
	if (buffered) return buffered;
	try {
		const value = JSON.parse(sessionStorage.getItem(key) ?? 'null');
		return value &&
			Number.isInteger(value.rev) &&
			typeof value.conflict === 'boolean' &&
			typeof value.envelope === 'string'
			? value
			: null;
	} catch {
		return null;
	}
}

export function keepLockedDraft(user: string, id: string, draft: Draft): boolean {
	const key = storageKey(user, id);
	memory.set(key, draft);
	try {
		sessionStorage.setItem(key, JSON.stringify(draft));
		return true;
	} catch {
		return false;
	}
}

export function clearLockedDraft(user: string, id: string) {
	const key = storageKey(user, id);
	memory.delete(key);
	try {
		sessionStorage.removeItem(key);
	} catch {
		// Storage may be disabled for the lifetime of the tab.
	}
}
