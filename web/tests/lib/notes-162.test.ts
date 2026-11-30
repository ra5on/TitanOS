// 1.62 (PLAN §147): the encryption of locked notes – the note key comes
// back only with the right PIN, password or recovery key (and the pepper
// for PIN and password), a text opens only in its own note, attachments
// round-trip, the recovery key is 24 characters.
import { expect, test } from 'vitest';
import {
	decryptBytes,
	decryptText,
	encryptBytes,
	encryptText,
	isEnvelope,
	keyID,
	newNoteKey,
	newRecoveryKey,
	unwrapKey,
	wrapKey,
} from '#lib/notes/lock.ts';

const pepper = btoa('nas-pepper-32-bytes-of-randomness');

test('wraps open only with their secret', async () => {
	const key = newNoteKey();
	const pin = await wrapKey(key, 'pin', '4711', pepper);
	expect(Array.from((await unwrapKey(pin, '4711', pepper))!)).toEqual(Array.from(key));
	expect(await unwrapKey(pin, '4712', pepper)).toBeNull();
	expect(await unwrapKey(pin, '4711', btoa('another nas'))).toBeNull();
	const rec = newRecoveryKey();
	expect(rec).toMatch(/^[A-Z2-9]{4}(-[A-Z2-9]{4}){5}$/);
	const wrap = await wrapKey(key, 'recovery', rec, pepper);
	// typed in lower case and without dashes, on a new NAS (other pepper)
	expect(
		await unwrapKey(wrap, rec.toLowerCase().replace(/-/g, ''), btoa('new nas')),
	).not.toBeNull();
	const pk = await wrapKey(key, 'passkey', new Uint8Array(32).fill(7).buffer, '');
	expect(await unwrapKey(pk, new Uint8Array(32).fill(7).buffer, '')).not.toBeNull();
	expect(await unwrapKey(pk, new Uint8Array(32).fill(8).buffer, '')).toBeNull();
}, 30000);

test('a text opens only in its note; attachments round-trip', async () => {
	const key = newNoteKey();
	const env = await encryptText(key, 'note-1', '# Tagebuch\ngeheim');
	expect(isEnvelope(env)).toBe(true);
	expect(env).toContain(`"kid":"${await keyID(key)}"`);
	expect(await keyID(key)).toBe(await keyID(key));
	expect(await keyID(newNoteKey())).not.toBe(await keyID(key));
	expect(env).not.toContain('geheim');
	expect(await decryptText(key, 'note-1', env)).toBe('# Tagebuch\ngeheim');
	expect(await decryptText(key, 'note-2', env)).toBeNull();
	expect(await decryptText(newNoteKey(), 'note-1', env)).toBeNull();
	const blob = await encryptBytes(key, 'note-1', new TextEncoder().encode('bild').buffer);
	const back = await decryptBytes(key, 'note-1', await blob.arrayBuffer());
	expect(new TextDecoder().decode(back!)).toBe('bild');
});
